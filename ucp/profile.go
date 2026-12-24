package ucp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/CarlSinclair/csuit-libs/apikit"
	"github.com/CarlSinclair/csuit-libs/logger"
)

const (
	profileTimeout = 2 * time.Second
	profileMaxBody = 64 << 10
	profileTTL     = 10 * time.Minute
	profileFailTTL = time.Minute
	profileMax     = 500
)

type profileEntry struct {
	keys    []map[string]any
	expires time.Time
}

type profileCache struct {
	mu     sync.Mutex
	client *http.Client
	seen   map[string]profileEntry
}

// platformKeys returns the signing keys of the platform named in a UCP-Agent
// header (profile="https://..."). A profile that cannot be read gives none, and
// the mandate then has to prove its key another way.
func (m *Merchant) platformKeys(ctx context.Context, header string) []map[string]any {
	profile := profileURL(header)
	if profile == "" {
		return nil
	}
	c := &m.profiles
	c.mu.Lock()
	if c.client == nil {
		c.client = apikit.NewSafeClient(m.Egress)
		c.client.Timeout = profileTimeout
		c.client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) > 1 || req.URL.Scheme != "https" {
				return errors.New("redirect refused")
			}
			return nil
		}
	}
	client, e := c.client, c.seen[profile]
	c.mu.Unlock()
	if time.Now().Before(e.expires) {
		return e.keys
	}
	keys, err := fetchProfile(ctx, client, profile)
	ttl := profileTTL
	if err != nil {
		logger.Warn("ucp: platform profile %q: %v", profile, err)
		keys, ttl = nil, profileFailTTL
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen == nil || len(c.seen) >= profileMax {
		c.seen = map[string]profileEntry{}
	}
	c.seen[profile] = profileEntry{keys: keys, expires: time.Now().Add(ttl)}
	return keys
}

func profileURL(header string) string {
	header = strings.TrimSpace(header)
	for _, part := range strings.Split(header, ";") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(part), "profile="); ok {
			return strings.TrimSpace(strings.Trim(v, `"`))
		}
	}
	if strings.HasPrefix(header, "https://") {
		return header
	}
	return ""
}

func fetchProfile(ctx context.Context, client *http.Client, profile string) ([]map[string]any, error) {
	u, err := url.Parse(profile)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "https" || u.Host == "" {
		return nil, errors.New("the profile must be an https URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("answered %s", resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, profileMaxBody))
	if err != nil {
		return nil, err
	}
	var doc struct {
		SigningKeys []map[string]any `json:"signing_keys"`
		Platform    struct {
			SigningKeys []map[string]any `json:"signing_keys"`
		} `json:"platform"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if len(doc.SigningKeys) > 0 {
		return doc.SigningKeys, nil
	}
	return doc.Platform.SigningKeys, nil
}
