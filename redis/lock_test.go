package redis

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func lockWithin(t *testing.T, name string, wait time.Duration) (*Lock, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	return AcquireLock(ctx, name, 3*time.Second)
}

func TestLockLetsOneHolderInAtATime(t *testing.T) {
	start(t)
	var mu sync.Mutex
	inside, peak, total := 0, 0, 0
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, err := lockWithin(t, "slots", 10*time.Second)
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			inside++
			total++
			if inside > peak {
				peak = inside
			}
			mu.Unlock()
			time.Sleep(5 * time.Millisecond)
			mu.Lock()
			inside--
			mu.Unlock()
			l.Release()
		}()
	}
	wg.Wait()
	if peak != 1 || total != 8 {
		t.Fatalf("peak=%d total=%d, want 1 and 8", peak, total)
	}
}

func TestLockBusyAndReleasedTwice(t *testing.T) {
	start(t)
	a, err := lockWithin(t, "x", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockWithin(t, "x", 80*time.Millisecond); !errors.Is(err, ErrLockBusy) {
		t.Fatalf("err=%v, want ErrLockBusy", err)
	}
	a.Release()
	b, err := lockWithin(t, "x", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	a.Release()
	if _, err := lockWithin(t, "x", 80*time.Millisecond); !errors.Is(err, ErrLockBusy) {
		t.Fatalf("a second Release freed someone else's lock: err=%v", err)
	}
	b.Release()
}

func TestExpiredLockDoesNotRemoveTheNextHolder(t *testing.T) {
	mr := start(t)
	a, err := lockWithin(t, "x", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	mr.FastForward(4 * time.Second)
	b, err := lockWithin(t, "x", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	a.Release()
	if !a.Lost() {
		t.Fatal("the expired holder was not told")
	}
	if !mr.Exists("t:lock:x") {
		t.Fatal("the expired holder deleted the next holder's lock")
	}
	b.Release()
}

func TestLockIsRenewedWhileHeld(t *testing.T) {
	mr := start(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	l, err := AcquireLock(ctx, "x", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	mr.FastForward(800 * time.Millisecond)
	time.Sleep(500 * time.Millisecond)
	if ttl := mr.TTL("t:lock:x"); ttl != time.Second {
		t.Fatalf("ttl=%s, the lock was not renewed", ttl)
	}
}

func TestLockWithoutRedis(t *testing.T) {
	mr := start(t)
	mr.Close()
	if _, err := lockWithin(t, "x", 5*time.Second); !errors.Is(err, ErrLockUnavailable) {
		t.Fatalf("err=%v, want ErrLockUnavailable", err)
	}
}
