package limiter

import (
	"testing"
	"time"
)

func TestAllowsMaxPerWindow(t *testing.T) {
	var l Window
	for i := 0; i < 3; i++ {
		if !l.Allow("k", 3, time.Minute) {
			t.Fatalf("hit %d refused", i)
		}
	}
	if l.Allow("k", 3, time.Minute) {
		t.Fatal("fourth hit allowed")
	}
	if !l.Allow("other", 3, time.Minute) {
		t.Fatal("other key refused")
	}
	if !l.Allow("k", 3, time.Nanosecond) {
		t.Fatal("expired window still refusing")
	}
}

func TestNonPositiveMaxMeansUnlimited(t *testing.T) {
	var l Window
	for i := 0; i < 5; i++ {
		if !l.Allow("k", 0, time.Minute) {
			t.Fatal("unlimited key refused")
		}
	}
}
