package gitbackup

import (
	"errors"
	"testing"
	"time"
)

func TestIsPushRaceError(t *testing.T) {
	raced := errors.New("git push: exit status 1: ! [rejected] abc -> master (fetch first)")
	if !isPushRaceError(raced) {
		t.Errorf("a fetch-first rejection must count as a push race")
	}
	if !isPushRaceError(errors.New("updates were rejected (non-fast-forward)")) {
		t.Errorf("a non-fast-forward rejection must count as a push race")
	}
	if !isPushRaceError(errors.New("! [remote rejected] master -> master (cannot lock ref 'refs/heads/master': is at a but expected b)")) {
		t.Errorf("a ref lock rejection must count as a push race")
	}
	if isPushRaceError(errors.New("authentication failed")) {
		t.Errorf("an auth failure is not a push race")
	}
	for i := 0; i < 50; i++ {
		if d := pushRaceBackoff(); d < 300*time.Millisecond || d >= 2500*time.Millisecond {
			t.Fatalf("backoff out of range: %v", d)
		}
	}
}
