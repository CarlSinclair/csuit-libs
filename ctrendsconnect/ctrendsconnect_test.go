package ctrendsconnect

import "testing"

func TestBase(t *testing.T) {
	for in, want := range map[string]string{"ace": "https://ace.ctrends.top", " Ace.CTrends.top ": "https://ace.ctrends.top"} {
		got, err := Base(in)
		if err != nil || got != want {
			t.Errorf("Base(%q)=%q,%v want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "a b", "-x", "a..b/", "stats.example.com", "https://evil.com/x", "ctrends.top.evil.com", "xctrends.top"} {
		if _, err := Base(bad); err == nil {
			t.Errorf("Base(%q) should fail", bad)
		}
	}
}
