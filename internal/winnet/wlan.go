package winnet

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"

	"netsplit/internal/config"
)

type WlanStatus struct {
	Interface   string `json:"interface"`
	State       string `json:"state"`
	SSID        string `json:"ssid"`
	Profile     string `json:"profile"`
	Signal      string `json:"signal"`
	IsConnected bool   `json:"is_connected"`
}

func runNetsh(args ...string) (int, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "netsh", args...)
	cmd.SysProcAttr = &windows.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	exitCode := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
		}
	}
	text := decodeConsoleOutput(out.Bytes())
	return exitCode, strings.TrimSpace(text), err
}

// decodeConsoleOutput handles UTF-8 or Windows GB18030/CP936 console output without external x/text deps.
func decodeConsoleOutput(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	// Fallback: convert via MultiByteToWideChar using system ACP (CP_ACP = 0)
	if len(b) == 0 {
		return ""
	}
	n, err := multiByteToWideChar(0, b)
	if err == nil {
		return n
	}
	return string(b)
}

func unsafePtr(b []byte) unsafe.Pointer   { return unsafe.Pointer(&b[0]) }
func unsafePtrU16(b []uint16) unsafe.Pointer { return unsafe.Pointer(&b[0]) }

var (
	kernel32                = windows.NewLazySystemDLL("kernel32.dll")
	procMultiByteToWideChar = kernel32.NewProc("MultiByteToWideChar")
)

func multiByteToWideChar(codePage uint32, src []byte) (string, error) {
	if len(src) == 0 {
		return "", nil
	}
	r0, _, err := procMultiByteToWideChar.Call(
		uintptr(codePage),
		0,
		uintptr(unsafePtr(src)),
		uintptr(len(src)),
		0,
		0,
	)
	if r0 == 0 {
		return "", err
	}
	buf := make([]uint16, r0)
	r1, _, err2 := procMultiByteToWideChar.Call(
		uintptr(codePage),
		0,
		uintptr(unsafePtr(src)),
		uintptr(len(src)),
		uintptr(unsafePtrU16(buf)),
		r0,
	)
	if r1 == 0 {
		return "", err2
	}
	return windows.UTF16ToString(buf), nil
}

var (
	reName    = regexp.MustCompile(`(?m)^\s*(?:Name|名称)\s*:\s*(.+?)\s*$`)
	reState   = regexp.MustCompile(`(?m)^\s*(?:State|状态)\s*:\s*(.+?)\s*$`)
	reSSID    = regexp.MustCompile(`(?m)^\s*SSID\s*:\s*(.+?)\s*$`)
	reProfile = regexp.MustCompile(`(?m)^\s*(?:Profile|配置文件)\s*:\s*(.+?)\s*$`)
	reSignal  = regexp.MustCompile(`(?m)^\s*(?:Signal|信号)\s*:\s*(.+?)\s*$`)
	reVisSSID = regexp.MustCompile(`(?m)^\s*SSID\s+\d+\s*:\s*(.*?)\s*$`)
)

func ParseWlanInterfacesOutput(output, targetInterface string) WlanStatus {
	blocks := regexp.MustCompile(`\r?\n\s*\r?\n`).Split(output, -1)
	selected := ""
	for _, b := range blocks {
		if m := reName.FindStringSubmatch(b); len(m) == 2 && strings.EqualFold(strings.TrimSpace(m[1]), targetInterface) {
			selected = b
			break
		}
	}
	if selected == "" {
		selected = output
	}
	extract := func(re *regexp.Regexp) string {
		if m := re.FindStringSubmatch(selected); len(m) == 2 {
			return strings.TrimSpace(m[1])
		}
		return ""
	}
	state := extract(reState)
	if state == "" {
		state = "disconnected"
	}
	sl := strings.ToLower(state)
	connected := sl == "connected" || state == "已连接"
	return WlanStatus{
		Interface:   targetInterface,
		State:       state,
		SSID:        extract(reSSID),
		Profile:     extract(reProfile),
		Signal:      extract(reSignal),
		IsConnected: connected,
	}
}

func GetWlanStatus(iface string) WlanStatus {
	if iface == "" {
		iface = "WLAN"
	}
	_, out, err := runNetsh("wlan", "show", "interfaces")
	if err != nil && out == "" {
		return WlanStatus{Interface: iface, State: "error"}
	}
	return ParseWlanInterfacesOutput(out, iface)
}

func GetVisibleSSIDs(iface string) []string {
	if iface == "" {
		iface = "WLAN"
	}
	_, out, _ := runNetsh("wlan", "show", "networks", "interface="+iface)
	seen := map[string]struct{}{}
	var res []string
	for _, m := range reVisSSID.FindAllStringSubmatch(out, -1) {
		name := strings.TrimSpace(m[1])
		if name != "" {
			if _, ok := seen[name]; !ok {
				seen[name] = struct{}{}
				res = append(res, name)
			}
		}
	}
	return res
}

func ConnectWlanProfile(profile, iface string) (bool, string) {
	rc, out, _ := runNetsh("wlan", "connect", "name="+profile, "interface="+iface)
	return rc == 0, out
}

func ChooseToggleTarget(cur WlanStatus, cfg config.Config, visible []string) config.NetworkProfile {
	if cur.IsConnected {
		if cur.SSID == cfg.Networks.Hotspot.SSID {
			return cfg.Networks.Company
		}
		if cur.SSID == cfg.Networks.Company.SSID {
			return cfg.Networks.Hotspot
		}
	}
	for _, s := range visible {
		if s == cfg.Networks.Hotspot.SSID {
			return cfg.Networks.Hotspot
		}
	}
	for _, s := range visible {
		if s == cfg.Networks.Company.SSID {
			return cfg.Networks.Company
		}
	}
	return cfg.Networks.Hotspot
}

type ToggleResult struct {
	TargetSSID  string `json:"target_ssid"`
	TargetLabel string `json:"target_label"`
	IPv4        string `json:"ipv4"`
	Message     string `json:"message"`
}

func ToggleWiFi(cfg config.Config) (*ToggleResult, error) {
	iface := cfg.Egress.WlanInterface
	if iface == "" {
		iface = "WLAN"
	}
	cur := GetWlanStatus(iface)
	var visible []string
	if !cur.IsConnected {
		visible = GetVisibleSSIDs(iface)
	}
	target := ChooseToggleTarget(cur, cfg, visible)
	profiles := target.Profiles
	if len(profiles) == 0 {
		profiles = []string{target.SSID}
	}

	timeout := time.Duration(cfg.SwitchTimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 12 * time.Second
	}

	var lastErr string
	connected := false
	for _, prof := range profiles {
		ok, msg := ConnectWlanProfile(prof, iface)
		if !ok {
			lastErr = msg
			continue
		}
		deadline := time.Now().Add(timeout)
		for time.Now().Before(deadline) {
			time.Sleep(450 * time.Millisecond)
			st := GetWlanStatus(iface)
			if st.IsConnected && st.SSID == target.SSID {
				connected = true
				break
			}
		}
		if connected {
			break
		}
	}

	if !connected {
		if lastErr == "" {
			lastErr = "连接超时，请确认目标网络在信号范围内或已缓存认证"
		}
		return nil, fmt.Errorf("切至 %s 失败: %s", target.SSID, lastErr)
	}

	var ip string
	ipDeadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(ipDeadline) {
		info, _ := GetAdapterByAlias(iface)
		if info != nil && info.IPv4 != "" {
			ip = info.IPv4
			break
		}
		time.Sleep(250 * time.Millisecond)
	}

	label := target.Label
	if label == "" {
		label = target.SSID
	}
	return &ToggleResult{
		TargetSSID:  target.SSID,
		TargetLabel: label,
		IPv4:        ip,
		Message:     fmt.Sprintf("已切换至 %s (%s)", label, ip),
	}, nil
}
