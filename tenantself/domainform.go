package tenantself

import (
	"errors"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// DomainChange is what became of a custom-domain form. Code is empty when it
// worked, "bad_action" for a form that asked for nothing known, and otherwise
// the DomainErrorCode each app words for itself.
type DomainChange struct {
	Action  string
	Host    string
	Target  string
	Code    string
	Records string // DNS records still to be created, when that is what is missing
	Err     error
}

func (c DomainChange) OK() bool { return c.Code == "" }

// ChangeDomain attaches rawHost to slot or detaches what the slot holds, and
// logs the outcome. who names the page and user for the log.
func ChangeDomain(slot, action, rawHost, who string) DomainChange {
	c := DomainChange{Action: strings.TrimSpace(action), Host: strings.TrimSpace(rawHost)}
	switch c.Action {
	case "attach":
		var got string
		got, c.Target, c.Err = AttachDomainSlot(slot, c.Host)
		if c.Err == nil && got != "" {
			c.Host = got
		}
	case "detach":
		c.Host = OwnDomainSlot(slot)
		if c.Host == "" {
			return c
		}
		if slot == "" {
			c.Err = RequestDetachDomain(c.Host)
		} else {
			c.Err = RequestDetachDomainSlot(slot, "")
		}
	default:
		logger.Warn("%s: custom domain form with unknown action %q", who, action)
		c.Code = "bad_action"
		return c
	}
	if c.Err == nil {
		logger.Info("%s: custom domain %s ok host=%q slot=%q", who, c.Action, c.Host, slot)
		return c
	}
	c.Code = DomainErrorCode(c.Err)
	var de *DomainError
	if errors.As(c.Err, &de) && (de.Code == "txt_not_ready" || de.Code == "dns_not_ready") {
		c.Records = de.Records()
	}
	if c.Code == "failed" {
		logger.Error("%s: custom domain %s host=%q slot=%q: %v", who, c.Action, c.Host, slot, c.Err)
	} else {
		logger.Warn("%s: custom domain %s host=%q slot=%q refused: %v", who, c.Action, c.Host, slot, c.Err)
	}
	return c
}
