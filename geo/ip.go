package geo

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const proxyCIDRTTL = time.Minute

var TrustedProxyCIDRs = func() string { return "" }

var (
	proxyMu     sync.Mutex
	proxyNets   []*net.IPNet
	proxyLoaded time.Time
	proxyRaw    string
	BadCIDR     = func(cidr string, err error) {}
)

func trustedNets() []*net.IPNet {
	proxyMu.Lock()
	if !proxyLoaded.IsZero() && time.Since(proxyLoaded) < proxyCIDRTTL {
		n := proxyNets
		proxyMu.Unlock()
		return n
	}
	proxyMu.Unlock()
	raw := strings.TrimSpace(TrustedProxyCIDRs())
	proxyMu.Lock()
	defer proxyMu.Unlock()
	if !proxyLoaded.IsZero() && raw == proxyRaw {
		proxyLoaded = time.Now()
		return proxyNets
	}
	cidrs := []string{"127.0.0.1/8", "::1/128"}
	for _, c := range strings.Split(raw, ",") {
		if c = strings.TrimSpace(c); c != "" {
			cidrs = append(cidrs, c)
		}
	}
	nets := make([]*net.IPNet, 0, len(cidrs))
	for _, c := range cidrs {
		if _, n, err := net.ParseCIDR(c); err == nil {
			nets = append(nets, n)
		} else {
			BadCIDR(c, err)
		}
	}
	proxyNets, proxyLoaded, proxyRaw = nets, time.Now(), raw
	return proxyNets
}

func peerHost(remoteAddr string) string {
	remoteAddr = strings.TrimSpace(remoteAddr)
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return h
	}
	return remoteAddr
}

func TrustedPeer(r *http.Request) bool {
	ip := net.ParseIP(peerHost(r.RemoteAddr))
	if ip == nil {
		return false
	}
	for _, n := range trustedNets() {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func ClientIP(r *http.Request) string {
	host := peerHost(r.RemoteAddr)
	if !TrustedPeer(r) {
		return host
	}
	ip := host
	if v := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); v != "" {
		ip = v
	} else if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); v != "" {
		ip = v
	} else if v := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0]); v != "" {
		ip = v
	}
	if net.ParseIP(ip) == nil {
		return host
	}
	return ip
}

func ClientLocation(r *http.Request) string {
	if r == nil {
		return ""
	}
	if TrustedPeer(r) {
		return RequestLocation(r)
	}
	return ""
}
