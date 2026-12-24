package tenantboot

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	if b := live.Load(); b != nil && b.DataDir != "" {
		WatchDemoResetFlag(true, filepath.Join(b.DataDir, DemoResetFlagName), reset)
	}
	go func() {
		for {
			time.Sleep(time.Until(NextDemoReset(time.Now())))
			if err := runDemoReset(reset); err != nil {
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

// DemoResetFlagName is the file whose appearance asks a demo instance to reset
// now. Create it in the instance's data directory (for example
// "touch <data>/demo-reset.now" as root); the instance removes it and resets
// within a few seconds. Nothing happens on a non-demo instance.
const DemoResetFlagName = "demo-reset.now"

const demoFlagPoll = 5 * time.Second

var demoResetMu sync.Mutex

func runDemoReset(reset func() error) error {
	demoResetMu.Lock()
	defer demoResetMu.Unlock()
	return reset()
}

// WatchDemoResetFlag runs reset whenever the file at path appears, when isDemo
// is true (apps that do not use the controller demo flag pass their own check). The file is removed before the reset starts, so a failing reset
// is not retried in a loop; the failure is logged and the file can be created
// again. A file that cannot be removed is logged and skipped.
func WatchDemoResetFlag(isDemo bool, path string, reset func() error) {
	if !isDemo || path == "" {
		return
	}
	go func() {
		for {
			time.Sleep(demoFlagPoll)
			if _, err := os.Stat(path); err != nil {
				if !errors.Is(err, fs.ErrNotExist) {
					logger.Error("demo reset flag: cannot check %s: %v", path, err)
				}
				continue
			}
			if err := os.Remove(path); err != nil {
				logger.Error("demo reset flag: found %s but cannot remove it, so the reset is skipped: %v", path, err)
				time.Sleep(time.Minute)
				continue
			}
			logger.Info("demo manual reset requested via %s", path)
			if err := runDemoReset(reset); err != nil {
				logger.Error("demo manual reset failed: %v", err)
				continue
			}
			logger.Info("demo manual reset done")
		}
	}()
}

// DemoResetFlagInCwd is the flag path for apps that run from their own
// working directory instead of a controller data directory. It returns ""
// and logs when the directory cannot be determined.
func DemoResetFlagInCwd() string {
	wd, err := os.Getwd()
	if err != nil {
		logger.Error("demo reset flag: cannot determine the working directory: %v", err)
		return ""
	}
	return filepath.Join(wd, DemoResetFlagName)
}

// IsDemoHost is the one rule for "this process is the platform's own demo
// instance": its admin API URL's host is the platform's bare marketing host
// (www. included), or bare localhost in dev. There is no separate flag.
func IsDemoHost(adminAPIURL, marketingHost string) bool {
	api := HostnameOf(adminAPIURL)
	if api == "" {
		return false
	}
	if api == "localhost" {
		return true
	}
	m := strings.ToLower(strings.TrimSpace(marketingHost))
	if m == "" {
		return false
	}
	return api == m || api == "www."+m
}

// IsPlatformRoot reports whether a request host is the product's bare
// marketing host (www. included) or a loopback address in dev. "/" shows
// marketing there; on every other host it sends visitors to the login page.
func IsPlatformRoot(host, marketingHost string) bool {
	h := HostnameOf("//" + strings.TrimSpace(host))
	if ip := net.ParseIP(h); h == "localhost" || ip != nil && ip.IsLoopback() {
		return true
	}
	m := strings.ToLower(strings.TrimSpace(marketingHost))
	return m != "" && (h == m || h == "www."+m)
}

func HostnameOf(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}
