package tenantself

import (
	"errors"
	"net/url"
	"strings"
)

// NormalizeDomain lowercases an entered domain and strips scheme, path, port
// and a trailing dot. It returns "" when the result is not a public FQDN.
func NormalizeDomain(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Host != "" {
			s = u.Host
		}
	}
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, ':'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSuffix(strings.TrimSpace(s), ".")
	if !plausibleFQDN(s) {
		return ""
	}
	return s
}

func plausibleFQDN(s string) bool {
	if len(s) < 4 || len(s) > 253 || strings.Contains(s, "..") {
		return false
	}
	labels := strings.Split(s, ".")
	if len(labels) < 2 {
		return false
	}
	for _, l := range labels {
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for i := 0; i < len(l); i++ {
			c := l[i]
			if c != '-' && (c < '0' || c > '9') && (c < 'a' || c > 'z') {
				return false
			}
		}
	}
	tld := labels[len(labels)-1]
	for i := 0; i < len(tld); i++ {
		if tld[i] >= '0' && tld[i] <= '9' {
			return false
		}
	}
	return true
}

// DomainErrorCode names the reason an attach or detach failed, for the app to
// turn into its own message. Anything unrecognised is "failed".
func DomainErrorCode(err error) string {
	var de *DomainError
	if errors.As(err, &de) {
		switch de.Code {
		case "invalid_host", "platform_zone", "module_required", "host_taken", "host_in_use", "dns_not_ready", "txt_not_ready", "txt_lookup_failed":
			return de.Code
		}
	}
	return "failed"
}
