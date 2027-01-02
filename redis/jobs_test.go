package redis

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunOncePerRunsOncePerInterval(t *testing.T) {
	mr := start(t)
	var runs atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			RunOncePer("sweep", time.Minute, func() { runs.Add(1); time.Sleep(20 * time.Millisecond) })
		}()
	}
	wg.Wait()
	if runs.Load() != 1 {
		t.Fatalf("runs=%d, want 1", runs.Load())
	}
	if RunOncePer("sweep", time.Minute, func() {}) {
		t.Fatal("ran again within the interval")
	}
	if !RunExclusive("sweep", func() {}) {
		t.Fatal("an asked-for run was skipped although nothing was running")
	}
	mr.FastForward(59 * time.Second)
	if !RunOncePer("sweep", time.Minute, func() {}) {
		t.Fatal("did not run on the next tick")
	}
}

func TestRunThatDiesIsNotCounted(t *testing.T) {
	start(t)
	func() {
		defer func() { _ = recover() }()
		RunOncePer("x", time.Hour, func() { panic("boom") })
	}()
	if !RunOncePer("x", time.Hour, func() {}) {
		t.Fatal("a run that died counted as done")
	}
}

func TestRunExclusiveSkipsWhileRunning(t *testing.T) {
	start(t)
	RunExclusive("x", func() {
		if RunExclusive("x", func() {}) || RunOncePer("x", time.Minute, func() {}) {
			t.Error("ran twice at once")
		}
	})
}

func TestJobRunsWithoutRedis(t *testing.T) {
	mr := start(t)
	mr.Close()
	if !RunOncePer("x", time.Minute, func() {}) || !RunExclusive("x", func() {}) {
		t.Fatal("job skipped because redis is down")
	}
}

func TestRunDailyOnceAcrossServersAndReadsTimeAgain(t *testing.T) {
	start(t)
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	var runs, looks atomic.Int32
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			runDaily(ctx, 10*time.Millisecond, "night", func() time.Duration {
				if looks.Add(1) > 6 {
					return time.Millisecond
				}
				return time.Hour
			}, nil, func() { runs.Add(1) })
		}()
	}
	time.Sleep(300 * time.Millisecond)
	cancel()
	wg.Wait()
	if runs.Load() != 1 {
		t.Fatalf("runs=%d, want 1", runs.Load())
	}
}

func fastLease(t *testing.T) {
	old := leaseLook
	leaseLook = 20 * time.Millisecond
	t.Cleanup(func() { leaseLook = old })
}

func TestLeasePassesToTheNextOnRelease(t *testing.T) {
	start(t)
	fastLease(t)
	never := func() { t.Error("lost") }
	release, err := HoldLease(context.Background(), "bot", 3*time.Second, func() { t.Error("waited for a free lease") }, never)
	if err != nil {
		t.Fatal(err)
	}
	waiting, got := make(chan struct{}), make(chan func(), 1)
	go func() {
		r, err := HoldLease(context.Background(), "bot", 3*time.Second, func() { close(waiting) }, never)
		if err != nil {
			t.Error(err)
		}
		got <- r
	}()
	<-waiting
	select {
	case <-got:
		t.Fatal("two holders")
	case <-time.After(100 * time.Millisecond):
	}
	release()
	release()
	select {
	case r := <-got:
		r()
	case <-time.After(2 * time.Second):
		t.Fatal("the waiting process never took over")
	}
}

func TestLeaseWaitEndsWithContext(t *testing.T) {
	start(t)
	fastLease(t)
	release, err := HoldLease(context.Background(), "bot", 3*time.Second, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if _, err := HoldLease(ctx, "bot", 3*time.Second, nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err=%v", err)
	}
}

func TestLeaseTakenAgainWhenFreeAndLostWhenNot(t *testing.T) {
	mr := start(t)
	fastLease(t)
	lost := make(chan struct{})
	release, err := HoldLease(context.Background(), "bot", time.Second, nil, func() { close(lost) })
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	mr.Del("t:lock:bot")
	time.Sleep(800 * time.Millisecond)
	if !mr.Exists("t:lock:bot") {
		t.Fatal("a free lease was not taken again")
	}
	select {
	case <-lost:
		t.Fatal("reported lost although it was taken again")
	default:
	}
	mr.Set("t:lock:bot", "someone else")
	select {
	case <-lost:
	case <-time.After(2 * time.Second):
		t.Fatal("not told that another process has the lease")
	}
}

func TestConsumeAcksDropsAndTriesAgain(t *testing.T) {
	mr := start(t)
	old := consumePause
	consumePause = 5 * time.Millisecond
	t.Cleanup(func() { consumePause = old })
	for _, v := range []string{"ok", "bad", "panic", "later"} {
		if err := Enqueue("work", v); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	var seen []string
	later := 0
	Consume(ctx, "work", func(p []byte) error {
		v := string(p)
		seen = append(seen, v)
		switch v {
		case `"bad"`:
			return errors.New("no")
		case `"panic"`:
			panic("boom")
		case `"later"`:
			if later++; later < 3 {
				return fmt.Errorf("busy: %w", ErrTryAgain)
			}
			cancel()
		}
		return nil
	})
	if len(seen) != 6 || later != 3 {
		t.Fatalf("seen=%v", seen)
	}
	if mr.Exists("t:work") || mr.Exists("t:"+ProcessingName("work")) {
		t.Fatal("items left behind")
	}
}

func TestEverySharesTheIntervalBetweenServers(t *testing.T) {
	mr := start(t)
	a, b := NewJob("scan", time.Hour, time.Minute), NewJob("scan", time.Hour, time.Minute)
	runs := 0
	run := func() { runs++ }
	if !a.Run(run) || b.Run(run) || a.Run(run) {
		t.Fatalf("runs=%d, want one server to run it once", runs)
	}
	mr.FastForward(time.Hour)
	if !b.Run(run) {
		t.Fatal("the other server did not take over after the interval")
	}
	if NewJob("scan", time.Hour, time.Minute).Run(run) {
		t.Fatal("a restart repeated the run")
	}
}

func TestEveryKeepsItsIntervalWithoutRedis(t *testing.T) {
	setClient(nil, "")
	runs := 0
	job := NewJob("scan", time.Hour, time.Minute)
	for i := 0; i < 3; i++ {
		job.Run(func() { runs++ })
	}
	if runs != 1 {
		t.Fatalf("runs=%d, want 1: the look must not become the interval", runs)
	}
}

func TestEveryStopsWithItsContext(t *testing.T) {
	start(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { Every(ctx, "scan", time.Hour, cancel); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("did not stop")
	}
}
