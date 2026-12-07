package edgedomains

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const lookupTimeout = 8 * time.Second

var ErrNoChallengeKey = errors.New("edgedomains: ownership key is not configured")

var ErrNoNamespace = errors.New("edgedomains: ownership namespace is not configured")

// Ownership is the DNS proof a customer publishes to show they control a
// domain. Namespace is the platform's lowercase name: it becomes the TXT label
// "_<namespace>", the value prefix "<namespace>=" and part of the signed text,
// so it must never change once customers have published records.
type Ownership struct{ Namespace string }

func trimHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
}

func (o Ownership) ChallengeName(host string) string {
	return "_" + o.Namespace + "." + trimHost(host)
}

func (o Ownership) ChallengeValue(key []byte, tenant, host string) (string, error) {
	if o.Namespace == "" {
		return "", ErrNoNamespace
	}
	if len(key) == 0 {
		return "", ErrNoChallengeKey
	}
	h := hmac.New(sha256.New, key)
	h.Write([]byte(o.Namespace + "-domain-ownership\x00" + tenant + "\x00" + trimHost(host)))
	return o.Namespace + "=" + hex.EncodeToString(h.Sum(nil))[:32], nil
}

var lookupTXT = func(ctx context.Context, name string) ([]string, error) {
	return net.DefaultResolver.LookupTXT(ctx, name)
}

func (o Ownership) Verify(ctx context.Context, key []byte, tenant, host string) (bool, error) {
	want, err := o.ChallengeValue(key, tenant, host)
	if err != nil {
		logger.Error("edgedomains: ownership challenge tenant=%q host=%q: %v", tenant, host, err)
		return false, err
	}
	name := o.ChallengeName(host)
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	records, err := lookupTXT(ctx, name)
	if err != nil {
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			logger.Info("edgedomains: ownership txt not found tenant=%q name=%s", tenant, name)
			return false, nil
		}
		logger.Error("edgedomains: ownership txt lookup tenant=%q name=%s: %v", tenant, name, err)
		return false, fmt.Errorf("edgedomains: txt lookup %s: %w", name, err)
	}
	for _, r := range records {
		if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(r)), []byte(want)) == 1 {
			return true, nil
		}
	}
	logger.Info("edgedomains: ownership txt present but no match tenant=%q name=%s records=%d", tenant, name, len(records))
	return false, nil
}
