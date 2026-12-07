// Package limiter is the in-memory sliding-window counter every service uses
// for brute-force and abuse guards. It is per process; a limit that must hold
// across processes needs Redis.
package limiter

import (
	"sync"
	"time"
)

const sweepAt = 20000

// Window counts hits per key. The zero value is ready to use.
type Window struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

// Allow records a hit for key and reports whether it stays within max hits per
// window. A max of zero or less means no limit. A refused hit is not recorded.
func (l *Window) Allow(key string, max int, per time.Duration) bool {
	if max <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hits == nil {
		l.hits = map[string][]time.Time{}
	}
	now := time.Now()
	cut := now.Add(-per)
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= max {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	if len(l.hits) > sweepAt {
		for k, v := range l.hits {
			if len(v) == 0 || !v[len(v)-1].After(cut) {
				delete(l.hits, k)
			}
		}
	}
	return true
}
