package redis

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// Every server runs the same timers. What keeps a job from running twice is a
// claim taken per run, so any server can do it and none is special: when one
// stops, the next one to look does the work.
//
// Without Redis a job still runs, on every server. Work that must never happen
// twice (moving money) also needs its own guard in the database.

const jobLockTTL = 30 * time.Second

// dailyGuard is for how long a daily run counts as done. It only has to be
// longer than the clocks of two servers can differ.
const dailyGuard = time.Hour

// dailyLook is how often RunDaily reads the configured time again, which may
// have been changed through another server.
const dailyLook = 5 * time.Minute

func jobDoneKey(name string) string { return Key("job:done:" + name) }

// RunOncePer runs the job unless it is running, or has run within the last
// every, on any server. Call it from a timer with that same interval. A run
// that dies is not counted, so the next caller does it again. It reports
// whether the job ran here.
func RunOncePer(name string, every time.Duration, run func()) bool {
	// A little under the interval, or the timer that set the mark would find it
	// again and skip every second run.
	return runOncePer(name, every-every/10, run)
}

func runOncePer(name string, window time.Duration, run func()) bool {
	client := Client()
	if client == nil {
		runUnclaimed(name, ErrLockUnavailable, run)
		return true
	}
	done := func() (bool, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		n, err := client.Exists(ctx, jobDoneKey(name)).Result()
		if err != nil {
			return false, fmt.Errorf("%w: %w", ErrLockUnavailable, err)
		}
		return n > 0, nil
	}
	recent, err := done()
	if err != nil {
		runUnclaimed(name, err, run)
		return true
	}
	if recent {
		return false
	}
	ran := false
	RunExclusive(name, func() {
		// Another server may have finished it between the look and the claim.
		if recent, err := done(); err == nil && recent {
			return
		}
		ran = true
		start := time.Now()
		run()
		left := window - time.Since(start)
		if left < time.Millisecond {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := client.Set(ctx, jobDoneKey(name), "1", left).Err(); err != nil {
			logger.Warn("job %s: recording the run failed, another server may run it again: %v", name, err)
		}
	})
	return ran
}

// RunExclusive runs the job now unless it is already running somewhere, no
// matter when it last ran. It reports whether the job ran here.
func RunExclusive(name string, run func()) bool {
	lock, err := TryLock("job:"+name, jobLockTTL)
	if errors.Is(err, ErrLockBusy) {
		logger.Debug("job %s: already running elsewhere", name)
		return false
	}
	if err != nil {
		runUnclaimed(name, err, run)
		return true
	}
	logger.ResetPersistent("redis.job:" + name)
	defer lock.Release()
	run()
	return true
}

func runUnclaimed(name string, why error, run func()) {
	logger.Persistent("redis.job:"+name, 5, time.Hour, "job %s: running without a claim, another server may run it too: %v", name, why)
	run()
}

// Job is a job that is due once per interval over all servers. Each server asks
// often, so the work of one that stopped is soon done by another. The
// last run is kept in Redis, so a restart does not repeat it.
type Job struct {
	name   string
	window time.Duration
	last   time.Time
}

// NewJob describes a job due once per every, asked for once per look. Keep it
// for as long as the timer that asks; it is for one goroutine.
func NewJob(name string, every, look time.Duration) *Job {
	return &Job{name: name, window: every - min(look, every)/10}
}

// Run runs the job if it is due and no other server has done it. It reports
// whether the job ran here. Without Redis only the runs of this process count.
func (j *Job) Run(run func()) bool {
	if !j.last.IsZero() && time.Since(j.last) < j.window {
		return false
	}
	start := time.Now()
	if !runOncePer(j.name, j.window, run) {
		return false
	}
	j.last = start
	return true
}

// Every runs the job now if it is due, and then once per every, on one server.
// It returns when ctx ends.
func Every(ctx context.Context, name string, every time.Duration, run func()) {
	look := min(every, dailyLook)
	job := NewJob(name, every, look)
	t := time.NewTicker(look)
	defer t.Stop()
	for ctx.Err() == nil {
		job.Run(run)
		select {
		case <-ctx.Done():
		case <-t.C:
		}
	}
}

// RunDaily runs the job each time until reaches zero, on one server. until is
// the wait for the next run; a value on changed makes it read until again at
// once. It does not return.
func RunDaily(name string, until func() time.Duration, changed <-chan struct{}, run func()) {
	runDaily(context.Background(), dailyLook, name, until, changed, run)
}

func runDaily(ctx context.Context, look time.Duration, name string, until func() time.Duration, changed <-chan struct{}, run func()) {
	for {
		wait := until()
		due := wait <= look
		if !due {
			wait = look
		}
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
			if due {
				RunOncePer(name, dailyGuard, run)
			}
		case <-changed:
			timer.Stop()
		case <-ctx.Done():
			timer.Stop()
			return
		}
	}
}
