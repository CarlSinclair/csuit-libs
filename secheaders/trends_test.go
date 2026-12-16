package secheaders

import (
	"strings"
	"testing"
)

func TestAllowTrends(t *testing.T) {
	c := Defaults()
	c.CSP = ParseCSP("default-src 'self'; script-src-elem 'self'; script-src 'self'; connect-src 'self'")
	c.AllowTrends()
	got := c.CSP.String()
	if !strings.Contains(got, "script-src-elem 'self' "+TrendsOrigin) || !strings.Contains(got, "connect-src 'self' "+TrendsOrigin) {
		t.Fatalf("trends origin missing: %s", got)
	}
	if strings.Contains(got, "script-src 'self' "+TrendsOrigin) {
		t.Fatalf("script-src must stay untouched when script-src-elem exists: %s", got)
	}
	c.CSP = ParseCSP("default-src 'self'")
	c.AllowTrends()
	if strings.Contains(c.CSP.String(), "trends") {
		t.Fatalf("no new directives may be created: %s", c.CSP.String())
	}
}
