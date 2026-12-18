package config_test

import (
	"path/filepath"
	"testing"

	"netsplit/internal/config"
)

func TestExtractDomainAndRulesCRUD(t *testing.T) {
	cases := map[string]string{
		"https://App.Corp.Example.com:8443/path?a=1": "app.corp.example.com",
		"*.Feishu.cn.":                                "feishu.cn",
		"  github.com/octocat/Hello-World  ":          "github.com",
		"10.10.20.30:22":                              "10.10.20.30",
	}
	for in, want := range cases {
		if got := config.ExtractDomain(in); got != want {
			t.Fatalf("ExtractDomain(%q) = %q, want %q", in, got, want)
		}
	}

	tmpPath := filepath.Join(t.TempDir(), "config.json")
	st, err := config.LoadStore(tmpPath)
	if err != nil {
		t.Fatalf("LoadStore: %v", err)
	}

	// Strict company domains MUST be rejected from hotspot list
	if _, err := st.AddDomain("hotspot", "https://portal.corp.example.com/app"); err == nil {
		t.Fatal("expected error adding strict company domain to hotspot list")
	}
	if _, err := st.AddDomain("hotspot", "open.feishu.cn"); err == nil {
		t.Fatal("expected error adding feishu.cn to hotspot list")
	}

	dom, err := st.AddDomain("hotspot", "https://claude.ai/chats")
	if err != nil || dom != "claude.ai" {
		t.Fatalf("AddDomain hotspot failed: dom=%q err=%v", dom, err)
	}

	// Adding company domain strips conflicting hotspot entry
	if _, err := st.AddDomain("company", "claude.ai"); err != nil {
		t.Fatalf("AddDomain company failed: %v", err)
	}
	for _, d := range st.Get().Routing.HotspotDomains {
		if d == "claude.ai" {
			t.Fatal("expected claude.ai to be removed from hotspot list after adding to company list")
		}
	}

	if err := st.RemoveDomain("company", "claude.ai"); err != nil {
		t.Fatalf("RemoveDomain failed: %v", err)
	}
}

func TestUIThemeNormalization(t *testing.T) {
	tmpPath := filepath.Join(t.TempDir(), "config.json")
	st, err := config.LoadStore(tmpPath)
	if err != nil {
		t.Fatalf("LoadStore: %v", err)
	}

	def := st.Get()
	if def.UI.Theme != "system" || def.UI.ThemeColor != "default" {
		t.Fatalf("unexpected default UI config: %+v", def.UI)
	}

	def.UI.Theme = "DARK"
	def.UI.ThemeColor = "tokyo-night"
	if err := st.Save(def); err != nil {
		t.Fatalf("Save valid UI config: %v", err)
	}
	got := st.Get()
	if got.UI.Theme != "dark" || got.UI.ThemeColor != "tokyo-night" {
		t.Fatalf("expected normalized dark/tokyo-night, got %+v", got.UI)
	}

	got.UI.Theme = "invalid-theme"
	got.UI.ThemeColor = "unknown-pack"
	if err := st.Save(got); err != nil {
		t.Fatalf("Save invalid UI config: %v", err)
	}
	reloaded, err := config.LoadStore(tmpPath)
	if err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if reloaded.Get().UI.Theme != "system" || reloaded.Get().UI.ThemeColor != "default" {
		t.Fatalf("expected fallback system/default, got %+v", reloaded.Get().UI)
	}

	reloadedCfg := reloaded.Get()
	reloadedCfg.Egress.AdbAutoForward = true
	reloadedCfg.Egress.AdbLocalPort = 0
	reloadedCfg.Egress.AdbRemotePort = 70000
	if err := reloaded.Save(reloadedCfg); err != nil {
		t.Fatalf("Save adb config: %v", err)
	}
	gotAdb := reloaded.Get().Egress
	if !gotAdb.AdbAutoForward || gotAdb.AdbLocalPort != 7890 || gotAdb.AdbRemotePort != 7890 {
		t.Fatalf("expected normalized adb ports 7890/7890, got %+v", gotAdb)
	}
}
