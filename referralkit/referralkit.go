// Package referralkit is the client every product uses to report referred
// customers and their payments to the referral service, and to claim the
// credit rewards an affiliate has earned in that product.
package referralkit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

type Event struct {
	Code        string `json:"code,omitempty"`
	EventID     string `json:"event_id"`
	ExternalRef string `json:"external_ref"`
	Kind        string `json:"kind"`
	AmountCents int    `json:"amount_cents,omitempty"`
	Currency    string `json:"currency,omitempty"`
}

type Credit struct {
	Currency string `json:"currency"`
	Cents    int    `json:"cents"`
}

type Client struct {
	Key func() string
	// BaseURL is the referral service address; the client stays disabled
	// while it is empty.
	BaseURL string
	HTTP    *http.Client
	Delays  []time.Duration
	Product string
}

var defaultDelays = []time.Duration{0, 10 * time.Second, time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}

func (c *Client) target() (string, string, bool) {
	if c == nil || c.Key == nil {
		return "", "", false
	}
	key := strings.TrimSpace(c.Key())
	return c.BaseURL, key, key != "" && c.BaseURL != ""
}

func (c *Client) Enabled() bool {
	_, _, ok := c.target()
	return ok
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}

var errRejected = errors.New("rejected by the referral service")

func (c *Client) post(ctx context.Context, path string, in any, out any) error {
	base, key, ok := c.target()
	if !ok {
		return errors.New("referral service is not configured")
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("encode request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := c.client().Do(req)
	if err != nil {
		return fmt.Errorf("reach %s: %w", base, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("%w: status %d: %s", errRejected, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("read reply: %w", err)
		}
	}
	return nil
}

// EventID derives a stable id so a retried or replayed report never counts twice.
func EventID(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:16])
}

// Send reports one event. It returns at once: delivery is retried in the
// background and every failure is logged with what was being reported. The
// service ignores a repeated event id, so retries are safe. Events still
// undelivered when the process stops are lost, which the log line says.
func (c *Client) Send(ev Event) {
	if !c.Enabled() {
		return
	}
	delays := c.Delays
	if delays == nil {
		delays = defaultDelays
	}
	go func() {
		var last error
		for i, d := range delays {
			time.Sleep(d)
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			last = c.post(ctx, "/api/v1/events", ev, nil)
			cancel()
			if last == nil {
				return
			}
			logger.Warn("referral: report not delivered product=%s kind=%s ref=%s event=%s attempt=%d/%d: %v", c.Product, ev.Kind, ev.ExternalRef, ev.EventID, i+1, len(delays), last)
			if errors.Is(last, errRejected) {
				break
			}
		}
		logger.Error("referral: report dropped product=%s kind=%s ref=%s event=%s, the affiliate will not be credited for it: %v", c.Product, ev.Kind, ev.ExternalRef, ev.EventID, last)
	}()
}

// Claim marks the credit rewards earned by the affiliate with this email as
// paid out and returns them. The caller must apply the credit in the same
// request: the service will not return the same reward again.
func (c *Client) Claim(ctx context.Context, email string) ([]Credit, error) {
	var out struct {
		Credits []Credit `json:"credits"`
	}
	if err := c.post(ctx, "/api/v1/credits/claim", map[string]string{"email": email}, &out); err != nil {
		return nil, fmt.Errorf("claim referral credit for %q: %w", email, err)
	}
	return out.Credits, nil
}
