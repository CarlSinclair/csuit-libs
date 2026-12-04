package geo

import (
	"net/http"
	"net/http/httptest"
	"testing"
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
	if got := LocationOfIP("203.0.113.9"); got != "Recife, BR" {
		t.Errorf("remembered location: %q", got)
	}
	if got := LocationOfIP("203.0.113.9:443"); got != "Recife, BR" {
		t.Errorf("host:port form: %q", got)
	}
	if got := LocationOfIP("bogus"); got != "" {
		t.Errorf("invalid ip: %q", got)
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
