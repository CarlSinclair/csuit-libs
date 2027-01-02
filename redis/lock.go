package redis

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const lockRetryEvery = 25 * time.Millisecond

var (
	// ErrLockBusy: someone else held the lock for the whole wait.
	ErrLockBusy = errors.New("lock is held by another process")
	// ErrLockUnavailable: Redis could not be asked, so nobody knows who holds it.
	ErrLockUnavailable = errors.New("lock unavailable: redis did not answer")
)

// A holder only ever extends or deletes its own lock: after an expiry the key
// may already belong to someone else.
var (
	lockExtendScript = goredis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
  return redis.call("PEXPIRE", KEYS[1], ARGV[2])
end
return 0`)
	lockReleaseScript = goredis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
  return redis.call("DEL", KEYS[1])
end
return 0`)
)

// Lock is a mutual exclusion shared by every process, on any server, that uses
// the same Redis and prefix. It is renewed while held and expires by itself
// when the holder dies.
//
// Redis replicates asynchronously, so a failover can lose a lock that was just
// taken. Work that must never happen twice (moving money) also needs a unique
// key or a conditional update in the database.
type Lock struct {
	client *goredis.Client
	name   string
	key    string
	token  string
	ttl    time.Duration
	lost   atomic.Bool
	gone   chan struct{}
	stop   chan struct{}
	done   chan struct{}
	once   sync.Once
}

// AcquireLock waits for the named lock until ctx ends. ttl is how long the lock
// outlives a holder that died. The error is ErrLockBusy or ErrLockUnavailable.
// A lock is not reentrant.
func AcquireLock(ctx context.Context, name string, ttl time.Duration) (*Lock, error) {
	return acquire(ctx, name, ttl, lockRetryEvery)
}

// TryLock takes the lock if it is free and does not wait for it.
func TryLock(name string, ttl time.Duration) (*Lock, error) {
	return acquire(context.Background(), name, ttl, 0)
}

// acquire asks for the lock again every retry; zero asks once.
func acquire(ctx context.Context, name string, ttl, every time.Duration) (*Lock, error) {
	client := Client()
	if client == nil {
		return nil, fmt.Errorf("lock %s: %w", name, ErrLockUnavailable)
	}
	if ttl < time.Second {
		return nil, fmt.Errorf("lock %s: ttl %s is below one second", name, ttl)
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return nil, fmt.Errorf("lock %s: token: %w", name, err)
	}
	l := &Lock{
		client: client, name: name, key: Key("lock:" + name), token: hex.EncodeToString(raw), ttl: ttl,
		gone: make(chan struct{}), stop: make(chan struct{}), done: make(chan struct{}),
	}
	var retry <-chan time.Time
	if every > 0 {
		tick := time.NewTicker(every)
		defer tick.Stop()
		retry = tick.C
	}
	for {
		ok, err := client.SetNX(ctx, l.key, l.token, ttl).Result()
		if err != nil {
			// The command may have arrived although its answer did not.
			l.forget()
			if ctx.Err() != nil {
				return nil, fmt.Errorf("lock %s: %w", name, ErrLockBusy)
			}
			return nil, fmt.Errorf("lock %s: %w: %w", name, ErrLockUnavailable, err)
		}
		if ok {
			go l.renew()
			return l, nil
		}
		if retry == nil {
			return nil, fmt.Errorf("lock %s: %w", name, ErrLockBusy)
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("lock %s: %w", name, ErrLockBusy)
		case <-retry:
		}
	}
}

// LockWithin is AcquireLock with a limit on the wait instead of a context. The
// returned release may be called more than once.
func LockWithin(name string, wait, ttl time.Duration) (release func(), err error) {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	l, err := AcquireLock(ctx, name, ttl)
	if err != nil {
		return nil, err
	}
	return l.Release, nil
}

func (l *Lock) forget() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := lockReleaseScript.Run(ctx, l.client, []string{l.key}, l.token).Err(); err != nil {
		logger.Warn("redis lock %s: clearing after a failed attempt: %v", l.name, err)
	}
}

func (l *Lock) renew() {
	defer close(l.done)
	tick := time.NewTicker(l.ttl / 3)
	defer tick.Stop()
	for {
		select {
		case <-l.stop:
			return
		case <-tick.C:
			ctx, cancel := context.WithTimeout(context.Background(), l.ttl/3)
			n, err := lockExtendScript.Run(ctx, l.client, []string{l.key}, l.token, l.ttl.Milliseconds()).Int()
			cancel()
			if err != nil {
				logger.Warn("redis lock %s: renewal failed, will retry: %v", l.name, err)
				continue
			}
			if n == 0 {
				l.lost.Store(true)
				close(l.gone)
				logger.Error("redis lock %s: lost while still working, another process may have entered", l.name)
				return
			}
		}
	}
}

// Lost reports that the lock is known to have expired while it was held.
func (l *Lock) Lost() bool { return l.lost.Load() }

// Release gives the lock back. Calling it again does nothing.
func (l *Lock) Release() {
	l.once.Do(func() {
		close(l.stop)
		<-l.done
		if l.lost.Load() {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		n, err := lockReleaseScript.Run(ctx, l.client, []string{l.key}, l.token).Int()
		if err != nil {
			logger.Error("redis lock %s: release failed, it expires within %s: %v", l.name, l.ttl, err)
			return
		}
		if n == 0 {
			l.lost.Store(true)
			logger.Error("redis lock %s: had already expired at release, another process may have entered", l.name)
		}
	})
}
