// Package ctrendsconnect is the app side of linking an app to CTrends: the
// hosted address, and the call that turns a license key into the other keys
// an app needs.
package ctrendsconnect

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const (
	Domain    = "ctrends.top"
	SignupURL = "https://" + Domain

	FormAction = "'self' https://" + Domain + " https://*." + Domain
)

var hostRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)

// Base turns what a person typed into a CTrends instance address: a bare name
// becomes <name>.ctrends.top, a full host must be ctrends.top or one of its
// subdomains: only our own instances are supported.
func Base(input string) (string, error) {
	h := strings.ToLower(strings.TrimSpace(input))
	h = strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://")
	h = strings.TrimRight(strings.SplitN(h, "/", 2)[0], ".")
	if h == "" || !hostRe.MatchString(h) {
		return "", fmt.Errorf("ctrendsconnect: %q is not a CTrends instance name or host", input)
	}
	if !strings.Contains(h, ".") {
		h += "." + Domain
	}
	if h != Domain && !strings.HasSuffix(h, "."+Domain) {
		return "", fmt.Errorf("ctrendsconnect: %q is not a %s instance, only our own instances can be connected", input, Domain)
	}
	return "https://" + h, nil
}

type Keys struct {
	SiteID     string `json:"site_id"`
	ReadKey    string `json:"read_key"`
	BrowserKey string `json:"browser_key"`
}

func Fetch(ctx context.Context, base, licenseKey, site string, kinds, domains []string) (Keys, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	payload, err := json.Marshal(map[string]any{"site": site, "keys": kinds, "domains": domains})
	if err != nil {
		return Keys{}, fmt.Errorf("encode connect request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/connect", bytes.NewReader(payload))
	if err != nil {
		return Keys{}, fmt.Errorf("build connect request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+licenseKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Keys{}, fmt.Errorf("connect request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return Keys{}, fmt.Errorf("read connect response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return Keys{}, fmt.Errorf("CTrends answered %s", resp.Status)
	}
	var out Keys
	if err := json.Unmarshal(body, &out); err != nil {
		return Keys{}, fmt.Errorf("connect response unreadable: %w", err)
	}
	for _, k := range kinds {
		if (k == "read" && out.ReadKey == "") || (k == "browser" && out.BrowserKey == "") {
			return Keys{}, fmt.Errorf("connect response is missing the %s key", k)
		}
	}
	return out, nil
}
