package tenantself

import (
	"errors"
	"os"

	"github.com/CarlSinclair/csuit-libs/logger"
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
	case "invalid_host":
		return "err.domain_invalid"
	case "edge_failed":
		return "err.domain_edge"
	}
	return "err.domain_generic"
}
