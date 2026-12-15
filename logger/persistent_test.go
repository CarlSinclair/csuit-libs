package logger

import (
	"testing"
	"time"
)

func TestPersistentAlertsOncePerOutage(t *testing.T) {
	key := "test.once"
	ResetPersistent(key)
	defer ResetPersistent(key)
	for i := 0; i < 10; i++ {
		Persistent(key, 3, time.Minute, "fail %d", i)
	}
	persistMu.Lock()
	e := persistSeen[key]
	alerted := e != nil && e.alerted
	persistMu.Unlock()
	if !alerted {
		t.Fatal("expected one alert after threshold")
	}
	ResetPersistent(key)
	persistMu.Lock()
	_, still := persistSeen[key]
	persistMu.Unlock()
	if still {
		t.Fatal("reset must clear the entry so the next outage alerts again")
	}
}
