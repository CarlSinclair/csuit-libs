package tenantboot

import (
	"errors"
	"testing"
	"time"
)

func withLive(t *testing.T, b *Bootstrap) {
	t.Helper()
	prev := live.Load()
	live.Store(b)
	t.Cleanup(func() { live.Store(prev) })
}

func TestStandaloneIsUnlimitedAndNotDemo(t *testing.T) {
	withLive(t, nil)
	if Limit("max_sites") != 0 || !Allows("max_sites", 1_000_000) || IsDemo() || Plan() != "" {
		t.Fatal("a stand-alone install must be unlimited, not demo, planless")
	}
}

func TestAllowsEnforcesCap(t *testing.T) {
	withLive(t, &Bootstrap{Plan: "std", Limits: map[string]int{"max_sites": 3, "max_users": 0}})
	for used, want := range map[int]bool{0: true, 2: true, 3: false, 4: false} {
		if got := Allows("max_sites", used); got != want {
			t.Fatalf("Allows(max_sites,%d)=%v want %v", used, got, want)
		}
	}
	if !Allows("max_users", 99) || !Allows("unknown_key", 99) {
		t.Fatal("zero or missing limit means unlimited")
	}
	if Plan() != "std" || Limit("max_sites") != 3 {
		t.Fatal("plan or limit not exposed")
	}
}

func TestLimitsFollowRefresh(t *testing.T) {
	withLive(t, &Bootstrap{Limits: map[string]int{"max_sites": 1}})
	if Allows("max_sites", 1) {
		t.Fatal("cap not applied")
	}
	live.Store(&Bootstrap{Limits: map[string]int{"max_sites": 5}})
	if !Allows("max_sites", 1) {
		t.Fatal("raised cap not picked up")
	}
}

func TestLimitErrorMessage(t *testing.T) {
	var err error = &LimitError{Key: "max_sites", Limit: 3}
	var le *LimitError
	if !errors.As(err, &le) || le.Limit != 3 || err.Error() == "" {
		t.Fatal("LimitError not usable with errors.As")
	}
}

func TestDemoFlagAndCountdown(t *testing.T) {
	withLive(t, &Bootstrap{Demo: true})
	if !IsDemo() {
		t.Fatal("demo flag lost")
	}
	at := time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC)
	if got := NextDemoReset(at); !got.Equal(time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC)) {
		t.Fatalf("next reset %v", got)
	}
	after := time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC)
	if got := NextDemoReset(after); !got.Equal(time.Date(2026, 12, 3, 3, 0, 0, 0, time.UTC)) {
		t.Fatalf("reset at exactly 03:00 must roll to tomorrow, got %v", got)
	}
	secs, hms := DemoCountdown(at)
	if secs != 7200 || hms != "02:00:00" {
		t.Fatalf("countdown %d %s", secs, hms)
	}
}

func TestStartDemoResetsOnlyOnDemo(t *testing.T) {
	withLive(t, &Bootstrap{})
	called := make(chan struct{}, 1)
	StartDemoResets(func() error { called <- struct{}{}; return nil })
	select {
	case <-called:
		t.Fatal("reset must not run on a non-demo tenant")
	case <-time.After(50 * time.Millisecond):
	}
}
