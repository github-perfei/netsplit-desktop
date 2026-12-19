package winnet_test

import (
	"testing"

	"netsplit/internal/config"
	"netsplit/internal/winnet"
)

func TestListAdaptersAndMetricConflict(t *testing.T) {
	list, err := winnet.ListIPv4Adapters()
	if err != nil {
		t.Fatalf("ListIPv4Adapters: %v", err)
	}
	if len(list) == 0 {
		t.Fatal("expected at least one non-loopback IPv4 adapter")
	}

	comp := &winnet.AdapterInfo{Alias: "以太网", Kind: "ethernet", IsUp: true, Metric: 25, IfIndex: 10}
	usb := &winnet.AdapterInfo{Alias: "以太网 2", Kind: "usb", IsUp: true, Metric: 15, IfIndex: 13}
	if warn := winnet.DetectMetricConflict(comp, usb); warn == "" {
		t.Fatal("expected metric conflict warning when USB metric <= company metric")
	}
}

func TestParseWlanAndChooseTarget(t *testing.T) {
	zh := "名称 : WLAN\n状态 : 已连接\nSSID : office\n信号 : 90%\n配置文件 : office\n"
	st := winnet.ParseWlanInterfacesOutput(zh, "WLAN")
	if !st.IsConnected || st.SSID != "office" || st.Signal != "90%" {
		t.Fatalf("unexpected ParseWlanInterfacesOutput: %+v", st)
	}

	cfg := config.DefaultConfig()
	target := winnet.ChooseToggleTarget(st, cfg, nil)
	if target.SSID != cfg.Networks.Hotspot.SSID {
		t.Fatalf("expected toggle from office to %s, got %s", cfg.Networks.Hotspot.SSID, target.SSID)
	}
}

func TestClassifyAndSelectUSBTetherAdapter(t *testing.T) {
	cases := []struct {
		ifType uint32
		alias  string
		desc   string
		want   string
	}{
		{6, "以太网 3", "Remote NDIS based Internet Sharing Device", "usb"},
		{6, "以太网 4", "远程 NDIS 兼容设备", "usb"},
		{6, "以太网 5", "UsbNcm Host Device", "usb"},
		{6, "以太网 6", "CDC NCM Ethernet", "usb"},
		{6, "以太网 7", "Apple Mobile Device Ethernet", "usb"},
		{6, "以太网", "Intel(R) Ethernet Connection (23) I219-V", "ethernet"},
		{71, "WLAN", "Intel(R) Wi-Fi 6E AX211 160MHz", "wifi"},
	}
	for _, tc := range cases {
		if got := winnet.ClassifyAdapterKind(tc.ifType, tc.alias, tc.desc); got != tc.want {
			t.Errorf("ClassifyAdapterKind(%d, %q, %q) = %q, want %q", tc.ifType, tc.alias, tc.desc, got, tc.want)
		}
	}

	adapters := []winnet.AdapterInfo{
		{Alias: "以太网", Description: "Intel(R) Ethernet Connection (23) I219-V", Kind: "ethernet", IsUp: true, IPv4: "10.0.0.10"},
		{Alias: "以太网 2", Description: "Realtek(R) USB GbE Family Controller", Kind: "usb", IsUp: true, IPv4: "10.0.0.20"},
		{Alias: "以太网 3", Description: "UsbNcm Host Device", Kind: "usb", IsUp: true, IPv4: "192.168.42.10"},
	}
	got := winnet.SelectUSBTetherAdapter(adapters, "")
	if got == nil || got.Alias != "以太网 3" {
		t.Fatalf("expected UsbNcm phone tether adapter '以太网 3' over generic USB GbE, got %+v", got)
	}

	adaptersRemoteNDIS := []winnet.AdapterInfo{
		{Alias: "以太网", Description: "Intel(R) Ethernet Connection (23) I219-V", Kind: "ethernet", IsUp: true, IPv4: "10.0.0.10"},
		{Alias: "以太网 4", Description: "Remote NDIS based Internet Sharing Device", Kind: "usb", IsUp: true, IPv4: "192.168.42.12"},
	}
	got = winnet.SelectUSBTetherAdapter(adaptersRemoteNDIS, "")
	if got == nil || got.Alias != "以太网 4" {
		t.Fatalf("expected Remote NDIS adapter '以太网 4', got %+v", got)
	}

	if got = winnet.SelectUSBTetherAdapter(adaptersRemoteNDIS, "以太网 2"); got != nil {
		t.Fatalf("expected nil for missing explicit alias, got %+v", got)
	}
	if got = winnet.SelectUSBTetherAdapter(adaptersRemoteNDIS, "以太网 4"); got == nil || got.Alias != "以太网 4" {
		t.Fatalf("expected explicit alias match '以太网 4', got %+v", got)
	}
}
