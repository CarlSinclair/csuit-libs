package logger

import (
	"github.com/CarlSinclair/csuit-libs/geo"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
)

var (
	ipv4Pattern = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	ipv6Pattern = regexp.MustCompile(`[0-9a-fA-F:]{3,45}`)
)

const maxRememberedIPs = 4096

var (
	locationMu sync.Mutex
	locations  = map[string]string{}
)

func formatLocation(p geo.Place) string {
	p.Country = strings.ToUpper(strings.TrimSpace(p.Country))
	if p.Country == "" || p.Country == "XX" || p.Country == "T1" {
		return ""
	}
	var parts []string
	if p.City != "" {
		parts = append(parts, p.City)
	}
	if p.Region != "" {
		parts = append(parts, p.Region)
	}
	parts = append(parts, p.Country)
	return "[" + strings.Join(parts, "/") + "]"
}

func RememberLocation(ip string, p geo.Place) {
	loc := formatLocation(p)
	if ip == "" || loc == "" {
		return
	}
	locationMu.Lock()
	defer locationMu.Unlock()
	if len(locations) >= maxRememberedIPs {
		locations = map[string]string{}
	}
	locations[ip] = loc
}

func requestLocation(r *http.Request) string { return formatLocation(geo.RequestPlace(r)) }

func LocationFromRequest(r *http.Request) string {
	if loc := requestLocation(r); loc != "" {
		return loc
	}
	return "[??]"
}

func RememberRequestLocation(r *http.Request, ip string) {
	RememberLocation(ip, geo.RequestPlace(r))
}

func locationOf(ip net.IP) string {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() {
		return ip.String()
	}
	locationMu.Lock()
	defer locationMu.Unlock()
	if l, ok := locations[ip.String()]; ok {
		return l
	}
	return "[??]"
}

func redactIPs(msg string) string {
	msg = ipv4Pattern.ReplaceAllStringFunc(msg, func(m string) string {
		if ip := net.ParseIP(m); ip != nil {
			return locationOf(ip)
		}
		return m
	})
	if !strings.Contains(msg, ":") {
		return msg
	}
	return ipv6Pattern.ReplaceAllStringFunc(msg, func(m string) string {
		if strings.Count(m, ":") >= 2 {
			if ip := net.ParseIP(m); ip != nil {
				return locationOf(ip)
			}
		}
		return m
	})
}

func LocationMiddleware(clientIP func(*http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ip := clientIP(r); ip != "" {
				RememberRequestLocation(r, ip)
			}
			next.ServeHTTP(w, r)
		})
	}
}
