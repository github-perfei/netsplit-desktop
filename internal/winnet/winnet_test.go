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
