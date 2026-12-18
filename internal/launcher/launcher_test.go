package launcher_test

import (
	"strings"
	"testing"

	"netsplit/internal/config"
	"netsplit/internal/launcher"
)

func TestBuildBypassLists(t *testing.T) {
	cfg := config.DefaultConfig()
	chromium, noProxy := launcher.BuildBypassLists(cfg)
	for _, want := range []string{"<local>", "*.corp.example.com", "*.feishu.cn", "*.feishuapp.cn"} {
		if !strings.Contains(chromium, want) {
			t.Fatalf("chromium bypass missing %q: %s", want, chromium)
		}
	}
	for _, want := range []string{".corp.example.com", ".feishu.cn", "10.0.0.0/8"} {
		if !strings.Contains(noProxy, want) {
			t.Fatalf("NO_PROXY missing %q: %s", want, noProxy)
		}
	}
}
