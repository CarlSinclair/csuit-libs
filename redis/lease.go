package redis

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

var leaseLook = 2 * time.Second

// HoldLease waits until no other process holds the named lease, then keeps it
// until release is called. It is for work only one process may do for as long as
// it lives, such as one connection to an outside service: the same program can
// wait on other servers and take over when the holder stops. ttl is how long
// that takes when the holder died without releasing.
//
// lost is called, once, when another process took the lease over (Redis was out
// of reach for longer than ttl). The caller has to stop the work then.
//
// waiting is called once if the lease is not free. The error is the one of ctx,
// or ErrLockUnavailable when Redis could not be asked.
func HoldLease(ctx context.Context, name string, ttl time.Duration, waiting, lost func()) (release func(), err error) {
	lock, err := TryLock(name, ttl)
	if errors.Is(err, ErrLockBusy) {
		if waiting != nil {
			waiting()
		}
		lock, err = waitLease(ctx, name, ttl)
	}
	if err != nil {
		return nil, err
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				lock.Release()
				return
			case <-lock.gone:
			}
			next, ok := retakeLease(name, ttl, stop)
			if !ok {
				return
			}
			if next == nil {
				logger.Error("redis lease %s: another process took it over", name)
				lost()
				return
			}
			lock = next
			logger.Warn("redis lease %s: had expired, taken again", name)
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() { close(stop) })
		<-done
	}, nil
}

// waitLease keeps asking, also while Redis is away: someone held the lease a
// moment ago, so starting without it is not safe.
func waitLease(ctx context.Context, name string, ttl time.Duration) (*Lock, error) {
	for {
		lock, err := acquire(ctx, name, ttl, leaseLook)
		if err == nil {
			return lock, nil
		}
		if ctx.Err() != nil {
			return nil, fmt.Errorf("lease %s: %w", name, ctx.Err())
		}
		logger.Persistent("redis.lease:"+name, 5, 10*time.Minute, "redis lease %s: still waiting: %v", name, err)
		select {
		case <-ctx.Done():
		case <-time.After(leaseLook):
		}
	}
}

// retakeLease returns nil and true when someone else has the lease, and false
// when it was told to stop.
func retakeLease(name string, ttl time.Duration, stop <-chan struct{}) (*Lock, bool) {
	for {
		lock, err := TryLock(name, ttl)
		if err == nil {
			return lock, true
		}
		if errors.Is(err, ErrLockBusy) {
			return nil, true
		}
		logger.Persistent("redis.lease:"+name, 5, 10*time.Minute, "redis lease %s: cannot tell who holds it: %v", name, err)
		select {
		case <-stop:
			return nil, false
		case <-time.After(leaseLook):
		}
	}
}
