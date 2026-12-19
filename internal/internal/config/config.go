package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type EgressConfig struct {
	CompanyMode          string `json:"company_mode"`           // "auto" | "adapter"
	CompanyEthernetAlias string `json:"company_ethernet_alias"` // e.g. "以太网"
	CompanyWifiSSID      string `json:"company_wifi_ssid"`      // e.g. "office"
	ExternalMode         string `json:"external_mode"`          // "wifi_hotspot" | "usb_tether" | "upstream_proxy"
	WlanInterface        string `json:"wlan_interface"`         // e.g. "WLAN"
	UsbAdapterAlias      string `json:"usb_adapter_alias"`      // empty = auto-detect RNDIS/NCM/USB
	UpstreamProxyURL     string `json:"upstream_proxy_url"`     // e.g. "http://127.0.0.1:7890" or "socks5://127.0.0.1:7890"
	AdbAutoForward       bool   `json:"adb_auto_forward"`       // auto-detect USB phone and run `adb forward` in upstream_proxy mode
	AdbLocalPort         int    `json:"adb_local_port"`         // default 7890
	AdbRemotePort        int    `json:"adb_remote_port"`        // default 7890
	AdbExePath           string `json:"adb_exe_path"`           // empty = auto-detect adb.exe from PATH / common SDK paths
}

type NetworkProfile struct {
	Label    string   `json:"label"`
	SSID     string   `json:"ssid"`
	Profiles []string `json:"profiles"`
}

type NetworksConfig struct {
	Company NetworkProfile `json:"company"`
	Hotspot NetworkProfile `json:"hotspot"`
}

type ProxyConfig struct {
	Host                     string   `json:"host"`
	Port                     int      `json:"port"`
	RequireHotspotSSID       bool     `json:"require_hotspot_ssid"`
	AutoReconnectHotspot     bool     `json:"auto_reconnect_hotspot"`
	AutoReconnectIntervalSec int      `json:"auto_reconnect_interval_sec"`
	DNSFallbacks             []string `json:"dns_fallbacks"`
	DNSCacheTTLSec           int      `json:"dns_cache_ttl_sec"`
}

type RoutingConfig struct {
	Mode                 string   `json:"mode"`
	StrictCompanyCIDRs   []string `json:"strict_company_cidrs"`
	StrictCompanyDomains []string `json:"strict_company_domains"`
	HotspotDomains       []string `json:"hotspot_domains"`
	LogRoutes            bool     `json:"log_routes"`
}

type UIConfig struct {
	Theme              string `json:"theme"`       // "system" | "light" | "dark"
	ThemeColor         string `json:"theme_color"` // "default" | "nord" | "tokyo-night" | "catppuccin" | "gruvbox" | "everforest"
	StartProxyOnLaunch bool   `json:"start_proxy_on_launch"`
}

type CustomApp struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	ExePath         string `json:"exe_path"`
	Mode            string `json:"mode"` // "both" | "env" | "chromium"
	IsolatedProfile bool   `json:"isolated_profile"`
	ExtraArgs       string `json:"extra_args"`
}

type Config struct {
	Egress           EgressConfig   `json:"egress"`
	Networks         NetworksConfig `json:"networks"`
	SwitchTimeoutSec int            `json:"switch_timeout_sec"`
	Proxy            ProxyConfig    `json:"proxy"`
	Routing          RoutingConfig  `json:"routing"`
	UI               UIConfig       `json:"ui"`
	CustomApps       []CustomApp    `json:"custom_apps"`
}

type Store struct {
	mu         sync.RWMutex
	path       string
	runtimeDir string
	cfg        Config
}

func ResolveBaseDir() string {
	exe, err := os.Executable()
	if err == nil {
		exeDir := filepath.Dir(exe)
		if _, statErr := os.Stat(filepath.Join(exeDir, "config.json")); statErr == nil {
			return exeDir
		}
		// When running via `go run` or `go test`, exe sits in a temp dir.
		low := strings.ToLower(exeDir)
		if !strings.Contains(low, `\temp\go-build`) && !strings.Contains(low, `/tmp/go-build`) {
			return exeDir
		}
	}
	wd, err := os.Getwd()
	if err == nil {
		return wd
	}
	return "."
}

func DefaultConfig() Config {
	return Config{
		Egress: EgressConfig{
			CompanyMode:          "auto",
			CompanyEthernetAlias: "以太网",
			CompanyWifiSSID:      "office",
			ExternalMode:         "wifi_hotspot",
			WlanInterface:        "WLAN",
			UsbAdapterAlias:      "",
			UpstreamProxyURL:     "http://127.0.0.1:7890",
			AdbAutoForward:       false,
			AdbLocalPort:         7890,
			AdbRemotePort:        7890,
			AdbExePath:           "",
		},
		Networks: NetworksConfig{
			Company: NetworkProfile{Label: "公司WiFi(office)", SSID: "office", Profiles: []string{"office"}},
			Hotspot: NetworkProfile{Label: "手机热点", SSID: "MyHotspot", Profiles: []string{"MyHotspot"}},
		},
		SwitchTimeoutSec: 12,
		Proxy: ProxyConfig{
			Host:                     "127.0.0.1",
			Port:                     17890,
			RequireHotspotSSID:       true,
			AutoReconnectHotspot:     true,
			AutoReconnectIntervalSec: 8,
			DNSFallbacks:             []string{"1.1.1.1", "8.8.8.8"},
			DNSCacheTTLSec:           120,
		},
		Routing: RoutingConfig{
			Mode:                 "strict_whitelist",
			StrictCompanyCIDRs:   []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10"},
			StrictCompanyDomains: []string{"corp.example.com", "intranet.local", "local", "feishu.cn", "feishuapp.cn", "feishucdn.com", "larkoffice.com", "feishu.net"},
			HotspotDomains:       []string{"google.com", "googleapis.com", "gstatic.com", "github.com"},
			LogRoutes:            true,
		},
		UI: UIConfig{
			Theme:              "system",
			ThemeColor:         "default",
			StartProxyOnLaunch: true,
		},
	}
}

func LoadStore(configPath string) (*Store, error) {
	if configPath == "" {
		configPath = filepath.Join(ResolveBaseDir(), "config.json")
	}
	absPath, err := filepath.Abs(configPath)
	if err == nil {
		configPath = absPath
	}
	s := &Store{
		path:       configPath,
		runtimeDir: filepath.Join(filepath.Dir(configPath), "runtime"),
	}
	if err := s.Reload(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) Path() string       { return s.path }
func (s *Store) RuntimeDir() string { return s.runtimeDir }

func (s *Store) Reload() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			def := DefaultConfig()
			s.mu.Lock()
			s.cfg = def
			s.mu.Unlock()
			return s.Save(def)
		}
		return err
	}
	cfg := DefaultConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("parse config.json: %w", err)
	}
	normalizeConfig(&cfg)
	s.mu.Lock()
	s.cfg = cfg
	s.mu.Unlock()
	return nil
}

func normalizeConfig(cfg *Config) {
	if cfg.Egress.CompanyEthernetAlias == "" {
		cfg.Egress.CompanyEthernetAlias = "以太网"
	}
	if cfg.Egress.WlanInterface == "" {
		cfg.Egress.WlanInterface = "WLAN"
	}
	if cfg.Egress.ExternalMode == "" {
		cfg.Egress.ExternalMode = "wifi_hotspot"
	}
	if cfg.Egress.CompanyMode == "" {
		cfg.Egress.CompanyMode = "auto"
	}
	if cfg.Egress.AdbLocalPort <= 0 || cfg.Egress.AdbLocalPort > 65535 {
		cfg.Egress.AdbLocalPort = 7890
	}
	if cfg.Egress.AdbRemotePort <= 0 || cfg.Egress.AdbRemotePort > 65535 {
		cfg.Egress.AdbRemotePort = 7890
	}
	cfg.Egress.AdbExePath = strings.TrimSpace(cfg.Egress.AdbExePath)
	if cfg.Proxy.Host == "" {
		cfg.Proxy.Host = "127.0.0.1"
	}
	if cfg.Proxy.Port <= 0 {
		cfg.Proxy.Port = 17890
	}
	if cfg.Proxy.AutoReconnectIntervalSec < 4 {
		cfg.Proxy.AutoReconnectIntervalSec = 8
	}
	if cfg.Proxy.DNSCacheTTLSec <= 0 {
		cfg.Proxy.DNSCacheTTLSec = 120
	}
	if cfg.SwitchTimeoutSec <= 0 {
		cfg.SwitchTimeoutSec = 12
	}
	if cfg.Routing.Mode == "" {
		cfg.Routing.Mode = "strict_whitelist"
	}
	switch strings.ToLower(strings.TrimSpace(cfg.UI.Theme)) {
	case "system", "light", "dark":
		cfg.UI.Theme = strings.ToLower(strings.TrimSpace(cfg.UI.Theme))
	default:
		cfg.UI.Theme = "system"
	}
	switch strings.ToLower(strings.TrimSpace(cfg.UI.ThemeColor)) {
	case "default", "nord", "tokyo-night", "catppuccin", "gruvbox", "everforest":
		cfg.UI.ThemeColor = strings.ToLower(strings.TrimSpace(cfg.UI.ThemeColor))
	default:
		cfg.UI.ThemeColor = "default"
	}
}

func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneConfig(s.cfg)
}

func cloneConfig(c Config) Config {
	out := c
	out.Networks.Company.Profiles = append([]string(nil), c.Networks.Company.Profiles...)
	out.Networks.Hotspot.Profiles = append([]string(nil), c.Networks.Hotspot.Profiles...)
	out.Proxy.DNSFallbacks = append([]string(nil), c.Proxy.DNSFallbacks...)
	out.Routing.StrictCompanyCIDRs = append([]string(nil), c.Routing.StrictCompanyCIDRs...)
	out.Routing.StrictCompanyDomains = append([]string(nil), c.Routing.StrictCompanyDomains...)
	out.Routing.HotspotDomains = append([]string(nil), c.Routing.HotspotDomains...)
	out.CustomApps = append([]CustomApp(nil), c.CustomApps...)
	return out
}

func (s *Store) Save(cfg Config) error {
	normalizeConfig(&cfg)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	s.mu.Lock()
	s.cfg = cloneConfig(cfg)
	s.mu.Unlock()
	return nil
}

// ExtractDomain extracts and normalizes a domain name from raw text or a pasted URL.
func ExtractDomain(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			s = u.Hostname()
		}
	} else if idx := strings.IndexByte(s, '/'); idx >= 0 {
		s = s[:idx]
	}
	if strings.HasPrefix(s, "[") && strings.Contains(s, "]") {
		end := strings.IndexByte(s, ']')
		s = s[1:end]
	} else if idx := strings.LastIndexByte(s, ':'); idx > 0 {
		s = s[:idx]
	}
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimLeft(s, "*.")
	s = strings.TrimRight(s, ".")
	return s
}

func MatchesDomainSuffix(host, suffix string) bool {
	return host == suffix || strings.HasSuffix(host, "."+suffix)
}

func (s *Store) AddDomain(listType string, raw string) (string, error) {
	dom := ExtractDomain(raw)
	if dom == "" || !strings.Contains(dom, ".") {
		return "", fmt.Errorf("无效域名: %q", raw)
	}
	cfg := s.Get()

	switch listType {
	case "hotspot":
		for _, sd := range cfg.Routing.StrictCompanyDomains {
			sdNorm := ExtractDomain(sd)
			if sdNorm != "" && MatchesDomainSuffix(dom, sdNorm) {
				return "", fmt.Errorf("%s 属于严格公司隔离域 (%s)，禁止加入热点白名单", dom, sdNorm)
			}
		}
		for _, existing := range cfg.Routing.HotspotDomains {
			if ExtractDomain(existing) == dom {
				return dom, nil
			}
		}
		cfg.Routing.HotspotDomains = append(cfg.Routing.HotspotDomains, dom)
	case "company":
		for _, existing := range cfg.Routing.StrictCompanyDomains {
			if ExtractDomain(existing) == dom {
				return dom, nil
			}
		}
		cfg.Routing.StrictCompanyDomains = append(cfg.Routing.StrictCompanyDomains, dom)
		// Also strip from hotspot list if present so strict company isolation wins cleanly
		filtered := cfg.Routing.HotspotDomains[:0]
		for _, hd := range cfg.Routing.HotspotDomains {
			hdNorm := ExtractDomain(hd)
			if !MatchesDomainSuffix(hdNorm, dom) {
				filtered = append(filtered, hd)
			}
		}
		cfg.Routing.HotspotDomains = filtered
	default:
		return "", fmt.Errorf("未知规则列表: %s", listType)
	}

	if err := s.Save(cfg); err != nil {
		return "", err
	}
	return dom, nil
}

func (s *Store) RemoveDomain(listType string, raw string) error {
	dom := ExtractDomain(raw)
	cfg := s.Get()
	switch listType {
	case "hotspot":
		out := make([]string, 0, len(cfg.Routing.HotspotDomains))
		for _, item := range cfg.Routing.HotspotDomains {
			if ExtractDomain(item) != dom {
				out = append(out, item)
			}
		}
		cfg.Routing.HotspotDomains = out
	case "company":
		out := make([]string, 0, len(cfg.Routing.StrictCompanyDomains))
		for _, item := range cfg.Routing.StrictCompanyDomains {
			if ExtractDomain(item) != dom {
				out = append(out, item)
			}
		}
		cfg.Routing.StrictCompanyDomains = out
	default:
		return fmt.Errorf("未知规则列表: %s", listType)
	}
	return s.Save(cfg)
}
