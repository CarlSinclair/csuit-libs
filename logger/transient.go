package logger

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	persistMaxKeys = 500
)

type persistEntry struct {
	hits    []time.Time
	alerted bool
}

var (
	persistMu   sync.Mutex
	persistSeen = map[string]*persistEntry{}
)

func IsClientGone(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.ECONNABORTED) || errors.Is(err, net.ErrClosed) ||
		errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "broken pipe") ||
		strings.Contains(s, "connection reset by peer") ||
		strings.Contains(s, "i/o timeout")
}

func Persistent(key string, threshold int, window time.Duration, format string, v ...interface{}) {
	now := time.Now()
	persistMu.Lock()
	e := persistSeen[key]
	if e == nil {
		if len(persistSeen) >= persistMaxKeys {
			persistSeen = map[string]*persistEntry{}
		}
		e = &persistEntry{}
		persistSeen[key] = e
	}
	cut := now.Add(-window)
	kept := e.hits[:0]
	for _, t := range e.hits {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	recovered := len(kept) == 0 && e.alerted
	if recovered {
		e.alerted = false
	}
	e.hits = append(kept, now)
	n := len(e.hits)
	escalate := n >= threshold && !e.alerted
	if escalate {
		e.alerted = true
	}
	persistMu.Unlock()

	msg := fmt.Sprintf(format, v...)
	if recovered {
		Info("PERSISTENT %s: quiet for %s, alert re-armed", key, window)
	}
	if escalate {
		Error("PERSISTENT %s: %d occurrences within %s, latest: %s", key, n, window, msg)
		return
	}
	Warn("%s", msg)
}

func IsTransientNet(err error) bool {
	if err == nil {
		return false
	}
	if IsClientGone(err) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT) || errors.Is(err, os.ErrNotExist) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	return IsTransientText(err.Error())
}

func IsTransientText(s string) bool {
	s = strings.ToLower(s)
	for _, m := range []string{
		"context deadline exceeded",
		"client.timeout exceeded",
		"tls handshake timeout",
		"i/o timeout",
		"timeout awaiting",
		"deadline exceeded",
		"connection refused",
		"failed to fetch",
		"dial unix",
		"no such file or directory",
	} {
		if strings.Contains(s, m) {
			return true
		}
	}
	return false
}

func PersistentNet(key string, threshold int, window time.Duration, err error, format string, v ...interface{}) {
	if IsTransientNet(err) {
		Persistent(key, threshold, window, format, v...)
		return
	}
	Error(format, v...)
}

func RenderError(tmpl string, err error, r *http.Request, detail string) {
	if !IsClientGone(err) {
		Error("Template Execute Error [%s]: %v %s", tmpl, err, detail)
		return
	}
	if strings.HasPrefix(tmpl, "error") {
		Debug("client gone while writing [%s]: %v %s", tmpl, err, detail)
		return
	}
	if r != nil {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			Error("Response lost to disconnected client after %s [%s]: %v path=%s %s", r.Method, tmpl, err, r.URL.Path, detail)
			return
		}
	}
	Warn("client gone while writing [%s]: %v %s", tmpl, err, detail)
}

func MissingKey(key string) {
	if len(key) <= 80 && key != "" && strings.IndexFunc(key, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '-')
	}) < 0 {
		Error("Missing Translation Key: '%s'", key)
		return
	}
	Warn("Lookup of non-key text ignored (len=%d)", len(key))
}

func WriteFailed(what string, err error, r *http.Request, detail string) {
	if err == nil {
		return
	}
	if !IsClientGone(err) {
		Error("Response write failed [%s]: %v %s", what, err, detail)
		return
	}
	if r != nil {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			Error("Response lost to disconnected client after %s [%s]: %v path=%s %s", r.Method, what, err, r.URL.Path, detail)
			return
		}
	}
	Warn("client gone while writing [%s]: %v %s", what, err, detail)
}
