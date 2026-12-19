package winnet

import (
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	ipUnicastIF = 31 // WinSock2 IPPROTO_IP option: force egress to IPv4 interface index
)

// AdapterInfo describes a Windows IPv4 network interface.
type AdapterInfo struct {
	Alias       string   `json:"alias"`
	Description string   `json:"description"`
	IfIndex     uint32   `json:"if_index"`
	IfType      uint32   `json:"if_type"`
	Kind        string   `json:"kind"` // "ethernet" | "wifi" | "usb" | "tunnel" | "other"
	IsUp        bool     `json:"is_up"`
	IPv4        string   `json:"ipv4"`
	DNSServers  []string `json:"dns_servers"`
	Metric      uint32   `json:"metric"`
}

func isUsableIPv4(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	if v4.IsUnspecified() || v4.IsLoopback() || v4.IsLinkLocalUnicast() || v4.IsMulticast() {
		return false
	}
	return true
}

func isPhoneTetherAdapter(alias, desc string) bool {
	lower := strings.ToLower(alias + " " + desc)
	keywords := []string{
		"rndis",
		"remote ndis",
		"远程 ndis",
		"远程ndis",
		"usbncm",
		"usb ncm",
		"cdc ncm",
		"internet sharing",
		"网络共享",
		"android",
		"iphone",
		"apple mobile",
		"mobile device ethernet",
		"tether",
	}
	for _, kw := range keywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

// ClassifyAdapterKind classifies a Windows adapter into "usb" | "wifi" | "tunnel" | "ethernet" | "other".
func ClassifyAdapterKind(ifType uint32, alias, desc string) string {
	lower := strings.ToLower(alias + " " + desc)
	if isPhoneTetherAdapter(alias, desc) ||
		strings.Contains(lower, "mobile") ||
		strings.Contains(lower, "usb ethernet") ||
		strings.Contains(lower, "usb gbe") {
		return "usb"
	}
	if ifType == windows.IF_TYPE_IEEE80211 || strings.Contains(lower, "wi-fi") || strings.Contains(lower, "wlan") || strings.Contains(lower, "wireless") {
		return "wifi"
	}
	if strings.Contains(lower, "tunnel") || strings.Contains(lower, "vpn") || strings.Contains(lower, "sdp") || strings.Contains(lower, "wintun") || strings.Contains(lower, "wireguard") || ifType == 53 || ifType == 131 {
		return "tunnel"
	}
	if ifType == windows.IF_TYPE_ETHERNET_CSMACD {
		return "ethernet"
	}
	return "other"
}

func sockaddrToIPv4(sa *windows.SocketAddress) string {
	if sa == nil || sa.Sockaddr == nil {
		return ""
	}
	raw := (*windows.RawSockaddrAny)(unsafe.Pointer(sa.Sockaddr))
	if raw.Addr.Family != windows.AF_INET {
		return ""
	}
	in := (*windows.RawSockaddrInet4)(unsafe.Pointer(sa.Sockaddr))
	ip := net.IPv4(in.Addr[0], in.Addr[1], in.Addr[2], in.Addr[3])
	if !isUsableIPv4(ip) {
		return ""
	}
	return ip.String()
}

// ListIPv4Adapters enumerates all non-loopback Windows IPv4 adapters using iphlpapi GetAdaptersAddresses.
func ListIPv4Adapters() ([]AdapterInfo, error) {
	flags := uint32(windows.GAA_FLAG_INCLUDE_PREFIX)
	var size uint32 = 16384
	var buf []byte
	for i := 0; i < 4; i++ {
		buf = make([]byte, size)
		err := windows.GetAdaptersAddresses(windows.AF_INET, flags, 0, (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])), &size)
		if err == nil {
			break
		}
		if err != windows.ERROR_BUFFER_OVERFLOW {
			return nil, fmt.Errorf("GetAdaptersAddresses: %w", err)
		}
	}

	var result []AdapterInfo
	for aa := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])); aa != nil; aa = aa.Next {
		if aa.IfType == windows.IF_TYPE_SOFTWARE_LOOPBACK {
			continue
		}
		alias := windows.UTF16PtrToString(aa.FriendlyName)
		desc := windows.UTF16PtrToString(aa.Description)
		isUp := aa.OperStatus == windows.IfOperStatusUp

		var ipv4 string
		for ua := aa.FirstUnicastAddress; ua != nil; ua = ua.Next {
			if ipStr := sockaddrToIPv4(&ua.Address); ipStr != "" {
				ipv4 = ipStr
				break
			}
		}

		var dnsList []string
		seenDNS := map[string]struct{}{}
		for da := aa.FirstDnsServerAddress; da != nil; da = da.Next {
			if ipStr := sockaddrToIPv4(&da.Address); ipStr != "" {
				if _, ok := seenDNS[ipStr]; !ok {
					seenDNS[ipStr] = struct{}{}
					dnsList = append(dnsList, ipStr)
				}
			}
		}

		result = append(result, AdapterInfo{
			Alias:       alias,
			Description: desc,
			IfIndex:     aa.IfIndex,
			IfType:      aa.IfType,
			Kind:        ClassifyAdapterKind(aa.IfType, alias, desc),
			IsUp:        isUp,
			IPv4:        ipv4,
			DNSServers:  dnsList,
			Metric:      aa.Ipv4Metric,
		})
	}
	return result, nil
}

// GetAdapterByAlias finds a specific IPv4 adapter by friendly name (case-insensitive).
func GetAdapterByAlias(alias string) (*AdapterInfo, error) {
	list, err := ListIPv4Adapters()
	if err != nil {
		return nil, err
	}
	for i := range list {
		if strings.EqualFold(list[i].Alias, alias) {
			return &list[i], nil
		}
	}
	return nil, nil
}

// SelectUSBTetherAdapter selects the best USB tethering adapter from a snapshot list.
// When explicitAlias is empty, genuine phone tethering adapters (Remote NDIS / UsbNcm / Android / iPhone)
// are preferred over generic USB Ethernet dongles (e.g. Realtek USB GbE).
func SelectUSBTetherAdapter(list []AdapterInfo, explicitAlias string) *AdapterInfo {
	if explicitAlias != "" {
		for i := range list {
			if strings.EqualFold(list[i].Alias, explicitAlias) {
				cp := list[i]
				return &cp
			}
		}
		return nil
	}
	for i := range list {
		if list[i].IsUp && list[i].IPv4 != "" && isPhoneTetherAdapter(list[i].Alias, list[i].Description) {
			cp := list[i]
			return &cp
		}
	}
	for i := range list {
		if list[i].Kind == "usb" && list[i].IsUp && list[i].IPv4 != "" {
			cp := list[i]
			return &cp
		}
	}
	return nil
}

// FindUSBTetherAdapter finds an active USB/RNDIS/NCM tethering adapter (by explicit alias or heuristic).
func FindUSBTetherAdapter(explicitAlias string) (*AdapterInfo, error) {
	list, err := ListIPv4Adapters()
	if err != nil {
		return nil, err
	}
	return SelectUSBTetherAdapter(list, explicitAlias), nil
}

// DialControlForInterface returns a net.Dialer.Control callback that locks an IPv4 socket
// strictly to the specified physical adapter via IP_UNICAST_IF (no Administrator required).
func DialControlForInterface(ifIndex uint32, enableKeepAlive bool) func(network, address string, c syscall.RawConn) error {
	return func(network, address string, c syscall.RawConn) error {
		var sockErr error
		err := c.Control(func(fd uintptr) {
			// Windows expects IP_UNICAST_IF as 4-byte network-byte-order integer.
			var be [4]byte
			binary.BigEndian.PutUint32(be[:], ifIndex)
			val := *(*int32)(unsafe.Pointer(&be[0]))
			if e := windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IP, ipUnicastIF, int(val)); e != nil {
				sockErr = fmt.Errorf("setsockopt IP_UNICAST_IF(ifIndex=%d): %w", ifIndex, e)
				return
			}
			if enableKeepAlive {
				_ = windows.SetsockoptInt(windows.Handle(fd), windows.SOL_SOCKET, windows.SO_KEEPALIVE, 1)
				ka := windows.TCPKeepalive{
					OnOff:    1,
					Time:     10000, // 10s
					Interval: 3000,  // 3s
				}
				var bytesReturned uint32
				_ = windows.WSAIoctl(
					windows.Handle(fd),
					windows.SIO_KEEPALIVE_VALS,
					(*byte)(unsafe.Pointer(&ka)),
					uint32(unsafe.Sizeof(ka)),
					nil,
					0,
					&bytesReturned,
					nil,
					0,
				)
			}
		})
		if err != nil {
			return err
		}
		return sockErr
	}
}

// NewBoundTCPDialer creates a net.Dialer bound strictly to the adapter's IPv4 and IfIndex.
func NewBoundTCPDialer(adapter AdapterInfo, timeout time.Duration) *net.Dialer {
	return &net.Dialer{
		Timeout:   timeout,
		LocalAddr: &net.TCPAddr{IP: net.ParseIP(adapter.IPv4)},
		Control:   DialControlForInterface(adapter.IfIndex, true),
	}
}

// NewBoundUDPDialer creates a net.Dialer for UDP DNS queries strictly bound to the adapter.
func NewBoundUDPDialer(adapter AdapterInfo, timeout time.Duration) *net.Dialer {
	return &net.Dialer{
		Timeout:   timeout,
		LocalAddr: &net.UDPAddr{IP: net.ParseIP(adapter.IPv4)},
		Control:   DialControlForInterface(adapter.IfIndex, false),
	}
}

// DetectMetricConflict returns a warning message if the external USB tether adapter has
// equal or lower IPv4 metric than the company adapter (meaning Windows might route default traffic via phone).
func DetectMetricConflict(company, external *AdapterInfo) string {
	if company == nil || external == nil || !company.IsUp || !external.IsUp {
		return ""
	}
	if company.IfIndex == external.IfIndex {
		return ""
	}
	if external.Kind == "usb" && external.Metric <= company.Metric {
		return fmt.Sprintf(
			"注意：手机 USB 网卡 [%s](Metric=%d) 优先级不低于公司网卡 [%s](Metric=%d)，未走代理的软件可能默认走手机流量；建议改用「上游代理端口 (adb)」或留意直连软件。",
			external.Alias, external.Metric, company.Alias, company.Metric,
		)
	}
	return ""
}
