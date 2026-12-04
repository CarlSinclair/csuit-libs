package edgedomains

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const (
	defaultBaseURL = "https://api.cloudflare.com/client/v4"
	defaultTarget  = "edge.cmask.top"
	requestTimeout = 20 * time.Second
	maxBodyBytes   = 1 << 20
	maxDetailLen   = 200
)

type Config struct {
	Token    string
	ZoneID   string
	Target   string
	OwnZones []string
	HTTP     *http.Client
	BaseURL  string
}

func FromEnv() Config {
	c := Config{
		Token:  strings.TrimSpace(os.Getenv("EDGE_CF_TOKEN")),
		ZoneID: strings.TrimSpace(os.Getenv("EDGE_CF_ZONE_ID")),
		Target: strings.ToLower(strings.TrimSpace(os.Getenv("EDGE_CNAME_TARGET"))),
	}
	if c.Target == "" {
		c.Target = defaultTarget
	}
	for _, z := range strings.Split(os.Getenv("EDGE_OWN_ZONES"), ",") {
		z = strings.ToLower(strings.TrimSpace(z))
		if z != "" {
			c.OwnZones = append(c.OwnZones, z)
		}
	}
	return c
}

func (c Config) Enabled() bool {
	return c.Token != "" && c.ZoneID != ""
}

func (c Config) CNAMETarget() string {
	if c.Target == "" {
		return defaultTarget
	}
	return c.Target
}

type State string

const (
	StateActive      State = "active"
	StatePendingDNS  State = "pending_dns"
	StatePendingCert State = "pending_cert"
	StateFailed      State = "failed"
	StateOwnZone     State = "own_zone"
	StateDisabled    State = "disabled"
)

type Status struct {
	State  State
	CFID   string
	Detail string
}

func (c Config) OwnZone(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	for _, z := range c.OwnZones {
		z = strings.ToLower(strings.TrimSpace(z))
		if z == "" {
			continue
		}
		if h == z || strings.HasSuffix(h, "."+z) {
			return true
		}
	}
	return false
}

var labelRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func normalizeHost(host string) (string, error) {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" || len(h) > 253 {
		return "", fmt.Errorf("edgedomains: host length %d outside 1..253", len(h))
	}
	labels := strings.Split(h, ".")
	if len(labels) < 2 {
		return "", errors.New("edgedomains: host needs at least two labels")
	}
	for _, l := range labels {
		if !labelRe.MatchString(l) {
			return "", fmt.Errorf("edgedomains: invalid host label %q", l)
		}
	}
	if allDigits(labels[len(labels)-1]) {
		return "", errors.New("edgedomains: host looks like an IP address")
	}
	return h, nil
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

type cfError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type cfHostname struct {
	ID                 string   `json:"id"`
	Hostname           string   `json:"hostname"`
	Status             string   `json:"status"`
	SSL                cfSSL    `json:"ssl"`
	VerificationErrors []string `json:"verification_errors"`
}

type cfSSL struct {
	Status string `json:"status"`
}

type envelope[T any] struct {
	Success bool      `json:"success"`
	Errors  []cfError `json:"errors"`
	Result  T         `json:"result"`
}

type registerBody struct {
	Hostname string  `json:"hostname"`
	SSL      sslBody `json:"ssl"`
}

type sslBody struct {
	Method       string      `json:"method"`
	Type         string      `json:"type"`
	Settings     sslSettings `json:"settings"`
	BundleMethod string      `json:"bundle_method"`
}

type sslSettings struct {
	MinTLSVersion string `json:"min_tls_version"`
}

func (c Config) base() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return defaultBaseURL
}

func (c Config) hostnamesPath(suffix string) string {
	return "/zones/" + url.PathEscape(c.ZoneID) + "/custom_hostnames" + suffix
}

func call[T any](ctx context.Context, c Config, method, path string, body any) (envelope[T], int, error) {
	var env envelope[T]
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return env, 0, fmt.Errorf("edgedomains: encode %s %s: %w", method, path, err)
		}
		rdr = bytes.NewReader(b)
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.base()+path, rdr)
	if err != nil {
		return env, 0, fmt.Errorf("edgedomains: build %s %s: %w", method, path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return env, 0, fmt.Errorf("edgedomains: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return env, resp.StatusCode, fmt.Errorf("edgedomains: read %s %s (http %d): %w", method, path, resp.StatusCode, err)
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &env); err != nil {
			return env, resp.StatusCode, fmt.Errorf("edgedomains: decode %s %s (http %d): %w", method, path, resp.StatusCode, err)
		}
	}
	return env, resp.StatusCode, nil
}

func apiFailure(status int, errs []cfError) string {
	if len(errs) == 0 {
		return fmt.Sprintf("http %d", status)
	}
	parts := make([]string, 0, len(errs))
	for _, e := range errs {
		parts = append(parts, fmt.Sprintf("cloudflare %d %s", e.Code, e.Message))
	}
	return fmt.Sprintf("http %d: %s", status, strings.Join(parts, "; "))
}

func detailFor(status int, errs []cfError) string {
	if len(errs) > 0 && errs[0].Code != 0 {
		return fmt.Sprintf("cloudflare %d", errs[0].Code)
	}
	return fmt.Sprintf("http %d", status)
}

func isDuplicate(errs []cfError) bool {
	for _, e := range errs {
		if e.Code == 1406 || strings.Contains(strings.ToLower(e.Message), "duplicate") {
			return true
		}
	}
	return false
}

func containsAny(s string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}

func mapState(hostStatus, sslStatus string) State {
	hs := strings.ToLower(hostStatus)
	ss := strings.ToLower(sslStatus)
	if containsAny(hs, "failed", "blocked", "deleted", "moved") || containsAny(ss, "failed", "timed_out", "deleted") {
		return StateFailed
	}
	if hs == "active" && ss == "active" {
		return StateActive
	}
	if hs == "active" {
		return StatePendingCert
	}
	return StatePendingDNS
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func statusFrom(rec cfHostname) Status {
	st := Status{State: mapState(rec.Status, rec.SSL.Status), CFID: rec.ID}
	if len(rec.VerificationErrors) > 0 {
		st.Detail = clip(rec.VerificationErrors[0], maxDetailLen)
	}
	if st.State == StateFailed && st.Detail == "" {
		st.Detail = clip("status "+rec.Status+"/"+rec.SSL.Status, maxDetailLen)
	}
	return st
}

func (c Config) findByHostname(ctx context.Context, host string) (cfHostname, bool, error) {
	path := c.hostnamesPath("?hostname=" + url.QueryEscape(host))
	env, status, err := call[[]cfHostname](ctx, c, http.MethodGet, path, nil)
	if err != nil {
		return cfHostname{}, false, err
	}
	if status/100 != 2 || !env.Success {
		return cfHostname{}, false, fmt.Errorf("edgedomains: list host=%s: %s", host, apiFailure(status, env.Errors))
	}
	for _, r := range env.Result {
		if strings.EqualFold(r.Hostname, host) && r.ID != "" {
			return r, true, nil
		}
	}
	return cfHostname{}, false, nil
}

func (c Config) Ensure(ctx context.Context, host string) (Status, error) {
	if !c.Enabled() {
		logger.Info("edgedomains: ensure skipped, not configured host=%q", host)
		return Status{State: StateDisabled}, nil
	}
	h, err := normalizeHost(host)
	if err != nil {
		logger.Error("edgedomains: ensure rejected host=%q: %v", host, err)
		return Status{}, err
	}
	if c.OwnZone(h) {
		logger.Info("edgedomains: ensure skipped, own zone host=%s", h)
		return Status{State: StateOwnZone}, nil
	}
	body := registerBody{
		Hostname: h,
		SSL: sslBody{
			Method:       "http",
			Type:         "dv",
			Settings:     sslSettings{MinTLSVersion: "1.2"},
			BundleMethod: "ubiquitous",
		},
	}
	env, status, err := call[cfHostname](ctx, c, http.MethodPost, c.hostnamesPath(""), body)
	if err != nil {
		logger.Error("edgedomains: register host=%s failed: %v", h, err)
		return Status{State: StateFailed, Detail: "transport"}, err
	}
	if status/100 == 2 && env.Success && env.Result.ID != "" {
		st := statusFrom(env.Result)
		logger.Info("edgedomains: registered host=%s cf_id=%s state=%s", h, st.CFID, st.State)
		return st, nil
	}
	if isDuplicate(env.Errors) {
		rec, found, lerr := c.findByHostname(ctx, h)
		if lerr != nil {
			logger.Error("edgedomains: adopt duplicate host=%s failed: %v", h, lerr)
			return Status{State: StateFailed, Detail: "lookup"}, lerr
		}
		if !found {
			ferr := fmt.Errorf("edgedomains: register host=%s: duplicate reported but no record found", h)
			logger.Error("%v", ferr)
			return Status{State: StateFailed, Detail: "duplicate_not_found"}, ferr
		}
		st := statusFrom(rec)
		logger.Info("edgedomains: adopted existing host=%s cf_id=%s state=%s", h, st.CFID, st.State)
		return st, nil
	}
	detail := detailFor(status, env.Errors)
	ferr := fmt.Errorf("edgedomains: register host=%s: %s", h, apiFailure(status, env.Errors))
	logger.Error("edgedomains: register host=%s failed: %v", h, ferr)
	return Status{State: StateFailed, Detail: detail}, ferr
}

func (c Config) Check(ctx context.Context, cfID, host string) (Status, error) {
	if !c.Enabled() {
		logger.Info("edgedomains: check skipped, not configured host=%q", host)
		return Status{State: StateDisabled}, nil
	}
	h, err := normalizeHost(host)
	if err != nil {
		logger.Error("edgedomains: check rejected host=%q: %v", host, err)
		return Status{}, err
	}
	if c.OwnZone(h) {
		logger.Info("edgedomains: check skipped, own zone host=%s", h)
		return Status{State: StateOwnZone}, nil
	}
	if cfID == "" {
		rec, found, lerr := c.findByHostname(ctx, h)
		if lerr != nil {
			logger.Error("edgedomains: check lookup host=%s failed: %v", h, lerr)
			return Status{State: StateFailed, Detail: "lookup"}, lerr
		}
		if !found {
			logger.Info("edgedomains: check host=%s no record yet state=pending_dns", h)
			return Status{State: StatePendingDNS}, nil
		}
		st := statusFrom(rec)
		logger.Info("edgedomains: checked host=%s cf_id=%s state=%s", h, st.CFID, st.State)
		return st, nil
	}
	env, status, err := call[cfHostname](ctx, c, http.MethodGet, c.hostnamesPath("/"+url.PathEscape(cfID)), nil)
	if err != nil {
		logger.Error("edgedomains: check host=%s cf_id=%s failed: %v", h, cfID, err)
		return Status{State: StateFailed, CFID: cfID, Detail: "transport"}, err
	}
	if status == http.StatusNotFound {
		logger.Warn("edgedomains: check host=%s cf_id=%s not found at cloudflare", h, cfID)
		return Status{State: StateFailed, CFID: cfID, Detail: "not_found"}, nil
	}
	if status/100 != 2 || !env.Success {
		detail := detailFor(status, env.Errors)
		ferr := fmt.Errorf("edgedomains: check host=%s cf_id=%s: %s", h, cfID, apiFailure(status, env.Errors))
		logger.Error("edgedomains: check failed: %v", ferr)
		return Status{State: StateFailed, CFID: cfID, Detail: detail}, ferr
	}
	st := statusFrom(env.Result)
	if st.CFID == "" {
		st.CFID = cfID
	}
	logger.Info("edgedomains: checked host=%s cf_id=%s state=%s", h, st.CFID, st.State)
	return st, nil
}

func (c Config) Remove(ctx context.Context, cfID, host string) error {
	if !c.Enabled() {
		logger.Info("edgedomains: remove skipped, not configured host=%q cf_id=%s", host, cfID)
		return nil
	}
	h, err := normalizeHost(host)
	if err != nil {
		logger.Error("edgedomains: remove rejected host=%q cf_id=%s: %v", host, cfID, err)
		return err
	}
	if c.OwnZone(h) {
		logger.Info("edgedomains: remove skipped, own zone host=%s", h)
		return nil
	}
	if cfID == "" {
		logger.Info("edgedomains: remove skipped, no cf_id host=%s", h)
		return nil
	}
	env, status, err := call[json.RawMessage](ctx, c, http.MethodDelete, c.hostnamesPath("/"+url.PathEscape(cfID)), nil)
	if err != nil {
		rerr := fmt.Errorf("edgedomains: remove host=%s cf_id=%s: %w", h, cfID, err)
		logger.Error("edgedomains: remove failed: %v", rerr)
		return rerr
	}
	if status == http.StatusNotFound {
		logger.Info("edgedomains: remove host=%s cf_id=%s already gone at cloudflare", h, cfID)
		return nil
	}
	if status/100 != 2 || !env.Success {
		rerr := fmt.Errorf("edgedomains: remove host=%s cf_id=%s: %s", h, cfID, apiFailure(status, env.Errors))
		logger.Error("edgedomains: remove failed: %v", rerr)
		return rerr
	}
	logger.Info("edgedomains: removed host=%s cf_id=%s", h, cfID)
	return nil
}
