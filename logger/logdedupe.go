package logger

import (
	"fmt"
	"regexp"
	"sync"
	"time"
)

const (
	dedupeBaseWindow = time.Minute
	dedupeMaxWindow  = 15 * time.Minute
	dedupeMaxKeys    = 1000
	dedupeKeyMaxLen  = 240
)

var dedupeDigits = regexp.MustCompile(`[0-9]+`)

type dedupeEntry struct {
	windowStart time.Time
	window      time.Duration
	suppressed  int
	lastSeen    time.Time
}

var (
	dedupeMu    sync.Mutex
	dedupeState = map[string]*dedupeEntry{}
	dedupeNow   = time.Now
)

func dedupeKey(level LogLevel, file string, line int, msg string) string {
	norm := dedupeDigits.ReplaceAllString(msg, "#")
	if len(norm) > dedupeKeyMaxLen {
		norm = norm[:dedupeKeyMaxLen]
	}
	return fmt.Sprintf("%d|%s:%d|%s", level, file, line, norm)
}

func dedupeLogLine(level LogLevel, file string, line int, msg string) (string, bool) {
	if level < LevelWarn {
		return msg, true
	}
	now := dedupeNow()
	key := dedupeKey(level, file, line, msg)

	dedupeMu.Lock()
	defer dedupeMu.Unlock()

	e := dedupeState[key]
	if e == nil {
		if len(dedupeState) >= dedupeMaxKeys {
			dedupePruneLocked(now)
		}
		dedupeState[key] = &dedupeEntry{windowStart: now, window: dedupeBaseWindow, lastSeen: now}
		return msg, true
	}

	if now.Sub(e.lastSeen) > 2*e.window {
		e.windowStart = now
		e.window = dedupeBaseWindow
		e.suppressed = 0
		e.lastSeen = now
		return msg, true
	}
	e.lastSeen = now

	if now.Sub(e.windowStart) < e.window {
		e.suppressed++
		return "", false
	}

	out := msg
	if e.suppressed > 0 {
		out = fmt.Sprintf("%s (same message repeated %d more times in the last %s)", msg, e.suppressed, now.Sub(e.windowStart).Round(time.Second))
		e.window *= 2
		if e.window > dedupeMaxWindow {
			e.window = dedupeMaxWindow
		}
	}
	e.suppressed = 0
	e.windowStart = now
	return out, true
}

func dedupePruneLocked(now time.Time) {
	for k, e := range dedupeState {
		if now.Sub(e.lastSeen) > 2*e.window {
			delete(dedupeState, k)
		}
	}
	if len(dedupeState) >= dedupeMaxKeys {
		dedupeState = map[string]*dedupeEntry{}
	}
}
