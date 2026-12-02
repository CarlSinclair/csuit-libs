package tenantboot

import (
	"fmt"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const demoResetHourUTC = 3

// IsDemo reports whether this process is the platform's demo tenant. The
// controller decides from the tenant's identity, so there is no flag to keep
// in step; a stand-alone install is never a demo.
func IsDemo() bool {
	b := live.Load()
	return b != nil && b.Demo
}

// NextDemoReset is the next nightly reset, 03:00 UTC.
func NextDemoReset(now time.Time) time.Time {
	now = now.UTC()
	next := time.Date(now.Year(), now.Month(), now.Day(), demoResetHourUTC, 0, 0, 0, time.UTC)
	if !next.After(now) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

// DemoCountdown is the time until the nightly reset as whole seconds and
// HH:MM:SS for the demo banner.
func DemoCountdown(now time.Time) (int, string) {
	secs := int(NextDemoReset(now).Sub(now).Seconds())
	if secs < 0 {
		secs = 0
	}
	return secs, fmt.Sprintf("%02d:%02d:%02d", secs/3600, secs%3600/60, secs%60)
}

// StartDemoResets runs reset every night at 03:00 UTC on the demo tenant and
// does nothing on any other instance. reset must return the demo to its
// seeded state; its failure is logged and retried the next night.
func StartDemoResets(reset func() error) {
	if !IsDemo() {
		return
	}
	go func() {
		for {
			time.Sleep(time.Until(NextDemoReset(time.Now())))
			if err := reset(); err != nil {
				logger.Error("demo nightly reset failed: %v", err)
				continue
			}
			logger.Info("demo nightly reset done")
		}
	}()
}

// Override replaces the live bootstrap and returns a function that restores
// the previous one. It exists so product tests can exercise limits and the
// demo flag without a controller socket.
func Override(b *Bootstrap) (restore func()) {
	prev := live.Load()
	live.Store(b)
	return func() { live.Store(prev) }
}
