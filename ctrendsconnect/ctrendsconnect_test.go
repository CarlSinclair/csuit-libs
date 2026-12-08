package ctrendsconnect

import "testing"

func TestBase(t *testing.T) {
	for in, want := range map[string]string{"ace": "https://ace.ctrends.top", " Ace.CTrends.top ": "https://ace.ctrends.top", "https://stats.example.com/x": "https://stats.example.com"} {
		got, err := Base(in)
		if err != nil || got != want {
			t.Errorf("Base(%q)=%q,%v want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "a b", "-x", "a..b/"} {
		if _, err := Base(bad); err == nil {
			t.Errorf("Base(%q) should fail", bad)
		}
	}
}
