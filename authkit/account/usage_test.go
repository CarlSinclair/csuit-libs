package account

import "testing"

func TestUsageCrossed(t *testing.T) {
	cases := []struct {
		used, limit int
		want        bool
	}{{7, 10, false}, {8, 10, true}, {9, 10, false}, {10, 10, false}, {0, 10, false}, {5, 0, false}, {4, 5, true}, {3, 5, false}}
	for _, c := range cases {
		if got := UsageCrossed(c.used, c.limit); got != c.want {
			t.Errorf("UsageCrossed(%d,%d)=%v want %v", c.used, c.limit, got, c.want)
		}
	}
}
