package proxy

import (
	"net"
	"strings"
	"sync"

	"netsplit/internal/config"
)

type RouteDecision struct {
	Egress string `json:"egress"` // "loopback" | "company" | "hotspot"
	Reason string `json:"reason"`
	Strict bool   `json:"strict"`
}

type RouteEngine struct {
	mu                   sync.RWMutex
	mode                 string
	logRoutes            bool
	strictCompanyCIDRs   []*net.IPNet
	strictCompanyDomains []string
	hotspotDomains       []string
}

func NewRouteEngine(cfg config.Config) *RouteEngine {
	r := &RouteEngine{}
	r.Update(cfg)
	return r
}

func (r *RouteEngine) Update(cfg config.Config) {
	mode := strings.ToLower(strings.TrimSpace(cfg.Routing.Mode))
	if mode == "" {
		mode = "strict_whitelist"
	}

	var cidrs []*net.IPNet
	for _, raw := range cfg.Routing.StrictCompanyCIDRs {
		_, ipNet, err := net.ParseCIDR(strings.TrimSpace(raw))
		if err == nil {
			cidrs = append(cidrs, ipNet)
		}
	}

	var strictDom []string
	for _, raw := range cfg.Routing.StrictCompanyDomains {
		if d := config.ExtractDomain(raw); d != "" {
			strictDom = append(strictDom, d)
		}
	}

	var hotspotDom []string
	for _, raw := range cfg.Routing.HotspotDomains {
		if d := config.ExtractDomain(raw); d != "" {
			hotspotDom = append(hotspotDom, d)
		}
	}

	r.mu.Lock()
	r.mode = mode
	r.logRoutes = cfg.Routing.LogRoutes
	r.strictCompanyCIDRs = cidrs
	r.strictCompanyDomains = strictDom
	r.hotspotDomains = hotspotDom
	r.mu.Unlock()
}

func (r *RouteEngine) LogRoutes() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.logRoutes
}

func (r *RouteEngine) Mode() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.mode
}

func (r *RouteEngine) Decide(rawHost string) RouteDecision {
	h := config.ExtractDomain(rawHost)
	if h == "" || h == "localhost" || h == "::1" {
		return RouteDecision{Egress: "loopback", Reason: "loopback", Strict: true}
	}

	r.mu.RLock()
	cidrs := r.strictCompanyCIDRs
	strictDom := r.strictCompanyDomains
	hotspotDom := r.hotspotDomains
	mode := r.mode
	r.mu.RUnlock()

	// 1. Literal IP check
	if ip := net.ParseIP(h); ip != nil {
		if ip.IsLoopback() {
			return RouteDecision{Egress: "loopback", Reason: "loopback", Strict: true}
		}
		if ip4 := ip.To4(); ip4 != nil {
			for _, cidr := range cidrs {
				if cidr.Contains(ip4) {
					return RouteDecision{Egress: "company", Reason: "private-ip", Strict: true}
				}
			}
		}
		return RouteDecision{Egress: "company", Reason: "default-company", Strict: false}
	}

	// 2. Single-label intranet hostnames (e.g. git-internal)
	if !strings.Contains(h, ".") {
		return RouteDecision{Egress: "company", Reason: "single-label", Strict: true}
	}

	// 3. Strictly isolated company & Feishu domains (NEVER leak to external VPN)
	for _, s := range strictDom {
		if config.MatchesDomainSuffix(h, s) {
			return RouteDecision{Egress: "company", Reason: "strict-company-domain", Strict: true}
		}
	}

	// 4. Explicit overseas / Gemini hotspot whitelist
	for _, s := range hotspotDom {
		if config.MatchesDomainSuffix(h, s) {
			return RouteDecision{Egress: "hotspot", Reason: "hotspot-whitelist", Strict: false}
		}
	}

	// 5. Fallback
	if mode == "strict_whitelist" {
		return RouteDecision{Egress: "company", Reason: "default-company", Strict: false}
	}
	return RouteDecision{Egress: "hotspot", Reason: "default-hotspot", Strict: false}
}
