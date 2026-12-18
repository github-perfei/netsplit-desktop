package proxy

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"strings"
	"sync"
	"time"

	"netsplit/internal/config"
	"netsplit/internal/winnet"
)

type dnsCacheKey struct {
	scope string
	host  string
}

type dnsCacheEntry struct {
	ips       []string
	expiresAt time.Time
}

type ScopedDNSResolver struct {
	mu        sync.RWMutex
	cache     map[dnsCacheKey]dnsCacheEntry
	fallbacks []string
	maxTTL    time.Duration
}

var (
	_, fakeNet28, _  = net.ParseCIDR("28.0.0.0/8")
	_, fakeNet198, _ = net.ParseCIDR("198.18.0.0/15")
)

func NewScopedDNSResolver(fallbacks []string, maxTTLSec int) *ScopedDNSResolver {
	if maxTTLSec <= 0 {
		maxTTLSec = 120
	}
	return &ScopedDNSResolver{
		cache:     make(map[dnsCacheKey]dnsCacheEntry),
		fallbacks: append([]string(nil), fallbacks...),
		maxTTL:    time.Duration(maxTTLSec) * time.Second,
	}
}

func (r *ScopedDNSResolver) UpdateSettings(fallbacks []string, maxTTLSec int) {
	if maxTTLSec <= 0 {
		maxTTLSec = 120
	}
	r.mu.Lock()
	r.fallbacks = append([]string(nil), fallbacks...)
	r.maxTTL = time.Duration(maxTTLSec) * time.Second
	r.mu.Unlock()
}

func (r *ScopedDNSResolver) ClearScope(scope string) {
	r.mu.Lock()
	if scope == "" {
		r.cache = make(map[dnsCacheKey]dnsCacheEntry)
	} else {
		for k := range r.cache {
			if k.scope == scope {
				delete(r.cache, k)
			}
		}
	}
	r.mu.Unlock()
}

func (r *ScopedDNSResolver) Evict(scope, host string) {
	h := config.ExtractDomain(host)
	r.mu.Lock()
	delete(r.cache, dnsCacheKey{scope: scope, host: h})
	r.mu.Unlock()
}

func isFakeIP(ipStr string) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	return fakeNet28.Contains(ip4) || fakeNet198.Contains(ip4)
}

func BuildDNSQuery(domain string, txid uint16) ([]byte, error) {
	var pkt []byte
	hdr := make([]byte, 12)
	binary.BigEndian.PutUint16(hdr[0:2], txid)
	binary.BigEndian.PutUint16(hdr[2:4], 0x0100) // RD=1
	binary.BigEndian.PutUint16(hdr[4:6], 1)      // QDCOUNT=1
	pkt = append(pkt, hdr...)

	trimmed := strings.TrimSuffix(strings.TrimSpace(domain), ".")
	if trimmed == "" {
		return nil, errors.New("empty domain")
	}
	for _, label := range strings.Split(trimmed, ".") {
		if len(label) == 0 || len(label) > 63 {
			return nil, fmt.Errorf("invalid DNS label in %q", domain)
		}
		pkt = append(pkt, byte(len(label)))
		pkt = append(pkt, label...)
	}
	pkt = append(pkt, 0x00)
	tail := make([]byte, 4)
	binary.BigEndian.PutUint16(tail[0:2], 1) // QTYPE=A
	binary.BigEndian.PutUint16(tail[2:4], 1) // QCLASS=IN
	pkt = append(pkt, tail...)
	return pkt, nil
}

func skipDNSName(pkt []byte, offset int) (int, error) {
	n := len(pkt)
	for offset < n {
		l := int(pkt[offset])
		if l == 0 {
			return offset + 1, nil
		}
		if (l & 0xC0) == 0xC0 {
			if offset+2 > n {
				return 0, errors.New("truncated DNS pointer")
			}
			return offset + 2, nil
		}
		offset += 1 + l
	}
	return 0, errors.New("truncated DNS name")
}

func ParseDNSResponse(pkt []byte, expectedTxID uint16) (ips []string, minTTL uint32, truncated bool, err error) {
	if len(pkt) < 12 {
		return nil, 0, false, errors.New("DNS response too short")
	}
	txid := binary.BigEndian.Uint16(pkt[0:2])
	if txid != expectedTxID {
		return nil, 0, false, errors.New("DNS TXID mismatch")
	}
	flags := binary.BigEndian.Uint16(pkt[2:4])
	truncated = (flags & 0x0200) != 0
	rcode := flags & 0x000F
	if rcode != 0 {
		return nil, 0, truncated, nil
	}
	qd := int(binary.BigEndian.Uint16(pkt[4:6]))
	an := int(binary.BigEndian.Uint16(pkt[6:8]))

	offset := 12
	for i := 0; i < qd; i++ {
		offset, err = skipDNSName(pkt, offset)
		if err != nil {
			return nil, 0, truncated, err
		}
		offset += 4
		if offset > len(pkt) {
			return nil, 0, truncated, errors.New("truncated DNS question")
		}
	}

	minTTL = 300
	seen := map[string]struct{}{}
	for i := 0; i < an; i++ {
		if offset >= len(pkt) {
			break
		}
		offset, err = skipDNSName(pkt, offset)
		if err != nil || offset+10 > len(pkt) {
			break
		}
		rtype := binary.BigEndian.Uint16(pkt[offset : offset+2])
		rclass := binary.BigEndian.Uint16(pkt[offset+2 : offset+4])
		ttl := binary.BigEndian.Uint32(pkt[offset+4 : offset+8])
		rdlen := int(binary.BigEndian.Uint16(pkt[offset+8 : offset+10]))
		offset += 10
		if offset+rdlen > len(pkt) {
			break
		}
		if rtype == 1 && rclass == 1 && rdlen == 4 {
			ipStr := net.IPv4(pkt[offset], pkt[offset+1], pkt[offset+2], pkt[offset+3]).String()
			if _, ok := seen[ipStr]; !ok {
				seen[ipStr] = struct{}{}
				ips = append(ips, ipStr)
			}
			if ttl > 0 && ttl < minTTL {
				minTTL = ttl
			}
		}
		offset += rdlen
	}
	return ips, minTTL, truncated, nil
}

func queryDNSUDP(ctx context.Context, domain, server string, adapter winnet.AdapterInfo) ([]string, uint32, bool, error) {
	txid := uint16(1 + rand.Intn(65534))
	query, err := BuildDNSQuery(domain, txid)
	if err != nil {
		return nil, 0, false, err
	}
	dialer := winnet.NewBoundUDPDialer(adapter, 2*time.Second)
	conn, err := dialer.DialContext(ctx, "udp4", net.JoinHostPort(server, "53"))
	if err != nil {
		return nil, 0, false, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Write(query); err != nil {
		return nil, 0, false, err
	}
	buf := make([]byte, 4096)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, 0, false, err
	}
	return ParseDNSResponse(buf[:n], txid)
}

func queryDNSTCP(ctx context.Context, domain, server string, adapter winnet.AdapterInfo) ([]string, uint32, error) {
	txid := uint16(1 + rand.Intn(65534))
	query, err := BuildDNSQuery(domain, txid)
	if err != nil {
		return nil, 0, err
	}
	dialer := winnet.NewBoundTCPDialer(adapter, 3*time.Second)
	conn, err := dialer.DialContext(ctx, "tcp4", net.JoinHostPort(server, "53"))
	if err != nil {
		return nil, 0, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	lenHdr := make([]byte, 2)
	binary.BigEndian.PutUint16(lenHdr, uint16(len(query)))
	if _, err := conn.Write(append(lenHdr, query...)); err != nil {
		return nil, 0, err
	}
	if _, err := io.ReadFull(conn, lenHdr); err != nil {
		return nil, 0, err
	}
	respLen := int(binary.BigEndian.Uint16(lenHdr))
	if respLen <= 0 || respLen > 65535 {
		return nil, 0, errors.New("invalid DNS TCP length")
	}
	resp := make([]byte, respLen)
	if _, err := io.ReadFull(conn, resp); err != nil {
		return nil, 0, err
	}
	ips, ttl, _, err := ParseDNSResponse(resp, txid)
	return ips, ttl, err
}

func resolveSystemIPv4(ctx context.Context, host string) ([]string, error) {
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIP(c, "ip4", host)
	if err != nil {
		return nil, err
	}
	var out []string
	seen := map[string]struct{}{}
	for _, a := range addrs {
		if ip4 := a.To4(); ip4 != nil {
			s := ip4.String()
			if _, ok := seen[s]; !ok {
				seen[s] = struct{}{}
				out = append(out, s)
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no IPv4 found for %s", host)
	}
	return out, nil
}

func (r *ScopedDNSResolver) Resolve(
	ctx context.Context,
	host string,
	adapter winnet.AdapterInfo,
	scope string,
	allowSystemFallback bool,
	useFallbacks bool,
) ([]string, error) {
	h := config.ExtractDomain(host)
	if ip := net.ParseIP(h); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			return []string{ip4.String()}, nil
		}
	}

	key := dnsCacheKey{scope: scope, host: h}
	now := time.Now()
	r.mu.RLock()
	cached, ok := r.cache[key]
	fallbacks := r.fallbacks
	maxTTL := r.maxTTL
	r.mu.RUnlock()

	if ok && cached.expiresAt.After(now) {
		return cached.ips, nil
	}

	// Single-label intranet hostnames rely on Windows DNS suffix search
	if !strings.Contains(h, ".") && allowSystemFallback {
		ips, err := resolveSystemIPv4(ctx, h)
		if err == nil && len(ips) > 0 {
			r.mu.Lock()
			r.cache[key] = dnsCacheEntry{ips: ips, expiresAt: now.Add(60 * time.Second)}
			r.mu.Unlock()
			return ips, nil
		}
	}

	var servers []string
	seenSrv := map[string]struct{}{}
	for _, s := range adapter.DNSServers {
		if s != "" {
			if _, exists := seenSrv[s]; !exists {
				seenSrv[s] = struct{}{}
				servers = append(servers, s)
			}
		}
	}
	if useFallbacks {
		for _, s := range fallbacks {
			if s != "" {
				if _, exists := seenSrv[s]; !exists {
					seenSrv[s] = struct{}{}
					servers = append(servers, s)
				}
			}
		}
	}

	var lastErr error
	for _, srv := range servers {
		ips, ttl, tc, err := queryDNSUDP(ctx, h, srv, adapter)
		if err == nil && tc && len(ips) == 0 {
			ips, ttl, err = queryDNSTCP(ctx, h, srv, adapter)
		}
		if err == nil && len(ips) > 0 {
			maxAllowed := maxTTL
			for _, ip := range ips {
				if isFakeIP(ip) {
					maxAllowed = 10 * time.Second
					break
				}
			}
			eff := time.Duration(ttl) * time.Second
			if eff <= 0 {
				eff = maxAllowed
			}
			if eff > maxAllowed {
				eff = maxAllowed
			}
			if eff < 5*time.Second {
				eff = 5 * time.Second
			}
			r.mu.Lock()
			r.cache[key] = dnsCacheEntry{ips: ips, expiresAt: now.Add(eff)}
			r.mu.Unlock()
			return ips, nil
		}
		if err != nil {
			lastErr = err
		}
	}

	if allowSystemFallback {
		ips, err := resolveSystemIPv4(ctx, h)
		if err == nil && len(ips) > 0 {
			r.mu.Lock()
			r.cache[key] = dnsCacheEntry{ips: ips, expiresAt: now.Add(60 * time.Second)}
			r.mu.Unlock()
			return ips, nil
		}
		if err != nil {
			lastErr = err
		}
	}

	return nil, fmt.Errorf("%s DNS 解析失败: %s (%v)", scope, host, lastErr)
}
