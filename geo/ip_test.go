package geo

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func req(remote string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = remote
	r.Header.Set("CF-IPCountry", "BR")
	r.Header.Set("CF-IPCity", "Recife")
	r.Header.Set("CF-Connecting-IP", "203.0.113.9")
	r.Header.Set("CF-Timezone", "America/Recife")
	return r
}

func TestTrustedPeerOnly(t *testing.T) {
	if got := ClientIP(req("198.51.100.4:1")); got != "198.51.100.4" {
		t.Errorf("untrusted peer headers must be ignored: %q", got)
	}
	if got := ClientLocation(req("198.51.100.4:1")); got != "" {
		t.Errorf("untrusted peer must not set location: %q", got)
	}
	if got := ClientIP(req("127.0.0.1:1")); got != "203.0.113.9" {
		t.Errorf("trusted proxy: %q", got)
	}
}

func TestTimezoneDefault(t *testing.T) {
	if got := ClientTimezone(req("127.0.0.1:1")); got != "America/Recife" {
		t.Errorf("tz: %q", got)
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("CF-Timezone", "Nowhere/Bad")
	if got := ClientTimezone(r); got != DefaultTimezone {
		t.Errorf("bad tz must default: %q", got)
	}
}

func TestClientIPHeaderPrecedence(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "127.0.0.1:9"
	r.Header.Set("X-Forwarded-For", "192.0.2.7, 10.0.0.1")
	if got := ClientIP(r); got != "192.0.2.7" {
		t.Errorf("xff first hop: %q", got)
	}
	r.Header.Set("X-Real-IP", "192.0.2.8")
	if got := ClientIP(r); got != "192.0.2.8" {
		t.Errorf("x-real-ip beats xff: %q", got)
	}
	r.Header.Set("CF-Connecting-IP", "192.0.2.9")
	if got := ClientIP(r); got != "192.0.2.9" {
		t.Errorf("cf beats x-real-ip: %q", got)
	}
}

func TestClientIPRejectsGarbageHeader(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "127.0.0.1:9"
	r.Header.Set("CF-Connecting-IP", "not-an-ip")
	if got := ClientIP(r); got != "127.0.0.1" {
		t.Errorf("garbage header must fall back to the peer: %q", got)
	}
}

func TestClientIPNoPortAndIPv6(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "198.51.100.4"
	if got := ClientIP(r); got != "198.51.100.4" {
		t.Errorf("no port: %q", got)
	}
	r.RemoteAddr = "[::1]:80"
	r.Header.Set("CF-Connecting-IP", "2001:db8::1")
	if got := ClientIP(r); got != "2001:db8::1" {
		t.Errorf("ipv6 via loopback: %q", got)
	}
}

func TestClientLocationNilRequest(t *testing.T) {
	if ClientLocation(nil) != "" {
		t.Error("nil request must give empty location")
	}
}

func TestTrustedProxyCIDRHook(t *testing.T) {
	old := TrustedProxyCIDRs
	oldBad := BadCIDR
	defer func() {
		TrustedProxyCIDRs, BadCIDR = old, oldBad
		proxyMu.Lock()
		proxyLoaded = time.Time{}
		proxyMu.Unlock()
	}()
	var bad []string
	BadCIDR = func(c string, _ error) { bad = append(bad, c) }
	TrustedProxyCIDRs = func() string { return "198.51.100.0/24, nonsense" }
	proxyMu.Lock()
	proxyLoaded = time.Time{}
	proxyMu.Unlock()
	if !TrustedPeer(req("198.51.100.4:1")) {
		t.Error("hook CIDR must be trusted")
	}
	if len(bad) != 1 || bad[0] != "nonsense" {
		t.Errorf("bad CIDR not reported: %v", bad)
	}
}
