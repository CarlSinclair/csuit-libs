package tenantself

import (
	"errors"
	"os"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/tenantboot"
)

func ControllerSocketPresent() bool {
	p := SocketPath()
	if p == "" {
		return false
	}
	if _, err := os.Stat(p); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			logger.Warn("tenantself: stat controller socket %s: %v", p, err)
		}
		return false
	}
	return true
}

func PendingOwnership(err error) (*DomainError, bool) {
	var de *DomainError
	if errors.As(err, &de) && de.Code == "txt_not_ready" {
		return de, true
	}
	return nil, false
}

func EdgeErrorKey(err error) string {
	var de *DomainError
	if !errors.As(err, &de) {
		return "err.domain_generic"
	}
	switch de.Code {
	case "host_in_use":
		return "err.domain_in_use"
	case "host_taken":
		return "err.domain_taken"
	case "platform_zone":
		return "err.domain_platform"
	case "module_required":
		return "err.domain_module"
	case "invalid_host":
		return "err.domain_invalid"
	case "edge_failed":
		return "err.domain_edge"
	case "txt_not_ready":
		return "err.domain_txt"
	case "txt_lookup_failed":
		return "err.domain_txt_lookup"
	case "dns_not_ready":
		return "err.domain_dns"
	}
	return "err.domain_generic"
}

func (e *DomainError) Records() string {
	var parts []string
	if e.TXTName != "" && e.TXTValue != "" {
		parts = append(parts, "TXT  "+e.TXTName+"  →  "+e.TXTValue)
	}
	if e.Host != "" && e.Target != "" {
		parts = append(parts, "CNAME  "+e.Host+"  →  "+e.Target)
	}
	return strings.Join(parts, "   |   ")
}

const ModuleCustomDomains = "custom_domains"

func DomainsAllowed() bool { return tenantboot.Has(ModuleCustomDomains) }

func IsApexHost(host string) bool {
	labels := strings.Split(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), "."), ".")
	switch len(labels) {
	case 2:
		return true
	case 3:
		switch labels[1] {
		case "co", "com", "org", "net", "gov", "edu", "ac":
			return true
		}
	}
	return false
}
