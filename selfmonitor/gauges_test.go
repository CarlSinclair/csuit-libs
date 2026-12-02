package selfmonitor

import "testing"

func TestGaugesAppearInSelfAndExtraWins(t *testing.T) {
	Set("g_set", 7)
	Incr("g_inc")
	Incr("g_inc")
	Add("g_add", 2.5)
	s := Self("svc", func() map[string]float64 { return map[string]float64{"g_set": 9, "mine": 1} })
	if s.Extra["g_inc"] != 2 || s.Extra["g_add"] != 2.5 || s.Extra["mine"] != 1 {
		t.Fatalf("extra %+v", s.Extra)
	}
	if s.Extra["g_set"] != 9 {
		t.Fatalf("caller extras must override a gauge of the same name: %v", s.Extra["g_set"])
	}
}
