// Package tenantself is the tenant-side client for the controller's bootstrap
// Unix socket (/self/* and /subscription/*): identity, custom domain, referral,
// subscription status, plan changes, checkout, invoices. One implementation for
// every product; each app calls Use once at start-up and keeps thin adapters.
package tenantself

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/tenantboot"
)

type Config struct {
	SocketPath string
	PublicHost string
}

var cfg Config

func Use(c Config) { cfg = c }

func SocketPath() string { return cfg.SocketPath }

var (
	bootstrapClientOnce sync.Once
	bootstrapClient     *http.Client
)

func Client() *http.Client {
	bootstrapClientOnce.Do(func() {
		bootstrapClient = &http.Client{
			Timeout: 15 * time.Second,
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					var d net.Dialer
					return d.DialContext(ctx, "unix", cfg.SocketPath)
				},
			},
		}
	})
	return bootstrapClient
}

// FetchPlanCatalogJSON GETs the raw plan_catalog JSON from the controller
// over the bootstrap socket.
func FetchPlanCatalogJSON() (string, error) {
	resp, err := Client().Get("http://unix/subscription/plan-catalog")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("controller returned %d for /subscription/plan-catalog", resp.StatusCode)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

var ErrNotTenant = errors.New("tenantself: this instance is the platform root, not a tenant")

var rootInstance atomic.Bool

// MarkRoot records that this process hosts the controller itself. The controller
// only answers /self/* and /subscription/* for tenant processes, so the root
// instance has no referral code or subscription to look up.
func MarkRoot() { rootInstance.Store(true) }

func GetJSON(path string, respBody interface{}) error {
	if rootInstance.Load() {
		return ErrNotTenant
	}
	resp, err := Client().Get("http://unix" + path)
	if err != nil {
		logger.PersistentNet("bootstrap.request."+path, 3, 10*time.Minute, err, "bootstrap socket: request FAILED path=%q err=%v", path, err)
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		logger.Error("bootstrap socket: non-2xx path=%q status=%d", path, resp.StatusCode)
		return fmt.Errorf("controller returned %d for %s", resp.StatusCode, path)
	}
	if err := json.NewDecoder(resp.Body).Decode(respBody); err != nil {
		logger.Error("bootstrap socket: decode response FAILED path=%q err=%v", path, err)
		return err
	}
	return nil
}

const ownCustomDomainTTL = 10 * time.Second

var ownCustomDomainCache struct {
	mu         sync.Mutex
	host       string
	slots      map[string]string
	fetched    time.Time
	refreshing bool
}

func invalidateCustomDomain() {
	ownCustomDomainCache.mu.Lock()
	ownCustomDomainCache.fetched = time.Time{}
	ownCustomDomainCache.mu.Unlock()
}

// OwnCustomDomain returns the tenant's attached custom domain as the
// controller records it. The controller is the only store of this mapping, so
// the tenant can never disagree with what is actually served.
func OwnCustomDomain() string { return OwnDomainSlot("") }

// OwnDomainSlot returns the host attached under the given slot ("" is the
// primary custom domain; products define their own named slots).
func OwnDomainSlot(slot string) string {
	if GetOwnDirName() == "" {
		return ""
	}
	ownCustomDomainCache.mu.Lock()
	host := ownCustomDomainCache.slots[slot]
	known := !ownCustomDomainCache.fetched.IsZero()
	fresh := known && time.Since(ownCustomDomainCache.fetched) < ownCustomDomainTTL
	refreshing := ownCustomDomainCache.refreshing
	if !fresh && !refreshing {
		ownCustomDomainCache.refreshing = true
	}
	ownCustomDomainCache.mu.Unlock()
	if fresh {
		return host
	}
	if known {
		if !refreshing {
			go refreshCustomDomain()
		}
		return host
	}
	if refreshing {
		return host
	}
	refreshCustomDomain()
	ownCustomDomainCache.mu.Lock()
	defer ownCustomDomainCache.mu.Unlock()
	return ownCustomDomainCache.slots[slot]
}

func refreshCustomDomain() {
	var resp struct {
		OK    bool              `json:"ok"`
		Code  string            `json:"code"`
		Host  string            `json:"host"`
		Slots map[string]string `json:"slots"`
	}
	err := GetJSON("/self/custom-domain", &resp)
	ownCustomDomainCache.mu.Lock()
	defer ownCustomDomainCache.mu.Unlock()
	ownCustomDomainCache.refreshing = false
	ownCustomDomainCache.fetched = time.Now()
	if err != nil || !resp.OK {
		logger.PersistentNet("bootstrap.owncustomdomain", 3, 10*time.Minute, err, "OwnCustomDomain: controller lookup failed ok=%t code=%q err=%v", resp.OK, resp.Code, err)
		return
	}
	slots := map[string]string{}
	for k, v := range resp.Slots {
		slots[k] = strings.ToLower(strings.TrimSpace(v))
	}
	if _, ok := slots[""]; !ok && resp.Host != "" {
		slots[""] = strings.ToLower(strings.TrimSpace(resp.Host))
	}
	ownCustomDomainCache.slots = slots
	ownCustomDomainCache.host = slots[""]
}

// OwnReferral is a tenant's referral standing: the code it shares and who, if
// anyone, referred it. URL is the signup link carrying the code.
type OwnReferral struct {
	Code           string
	URL            string
	ReferredByCode string
	ReferredByHost string
}

var (
	ownReferralMu      sync.Mutex
	ownReferralCache   *OwnReferral
	ownReferralErr     error
	ownReferralFetched time.Time
)

const (
	ownReferralTTL     = 10 * time.Minute
	ownReferralFailTTL = time.Minute
)

// GetOwnReferralCached serves the referral standing from a short-lived cache so
// the account menu can show it on every admin page without a controller round
// trip per render. A failed lookup is logged once and remembered for a minute,
// so a controller outage costs one attempt a minute, not one per page.
func GetOwnReferralCached() (*OwnReferral, error) {
	ownReferralMu.Lock()
	defer ownReferralMu.Unlock()
	if !ownReferralFetched.IsZero() {
		age := time.Since(ownReferralFetched)
		if ownReferralErr == nil && age < ownReferralTTL {
			return ownReferralCache, nil
		}
		if ownReferralErr != nil && age < ownReferralFailTTL {
			return nil, ownReferralErr
		}
	}
	ref, err := GetOwnReferral()
	ownReferralFetched = time.Now()
	ownReferralCache, ownReferralErr = ref, err
	if errors.Is(err, ErrNotTenant) {
		return nil, err
	}
	if err != nil {
		logger.Error("GetOwnReferralCached: referral lookup failed, retrying in %s err=%v", ownReferralFailTTL, err)
		return nil, err
	}
	return ref, nil
}

// GetOwnReferral asks the controller for this tenant's referral code and
// referrer. It is meaningful only for a tenant; the root instance has neither.
func GetOwnReferral() (*OwnReferral, error) {
	var resp struct {
		OK             bool   `json:"ok"`
		Code           string `json:"code"`
		ReferredByCode string `json:"referred_by_code"`
		ReferredByHost string `json:"referred_by_host"`
	}
	if err := GetJSON("/self/referral", &resp); err != nil {
		return nil, err
	}
	if !resp.OK || resp.Code == "" {
		return nil, fmt.Errorf("controller returned no referral code")
	}
	return &OwnReferral{
		Code:           resp.Code,
		URL:            "https://" + cfg.PublicHost + "/?ref=" + resp.Code,
		ReferredByCode: resp.ReferredByCode,
		ReferredByHost: resp.ReferredByHost,
	}, nil
}

// CreateSubscriptionCheckout asks the controller to open a real Stripe
// Checkout Session (subscription or the one-time VIP add-on) and returns
// its hosted URL - the caller just 303-redirects there. No amount is sent;
// the controller resolves price from plan+currency against its own
// authoritative catalog.
func CreateSubscriptionCheckout(kind, plan, interval, addons, method, currency, lang, adminEmail, successURL, cancelURL string) (checkoutURL, sessionID string, err error) {
	req := map[string]string{
		"kind":        kind,
		"plan":        plan,
		"interval":    interval,
		"addons":      addons,
		"method":      method,
		"currency":    currency,
		"lang":        lang,
		"admin_email": adminEmail,
		"success_url": successURL,
		"cancel_url":  cancelURL,
	}
	var resp struct {
		OK          bool   `json:"ok"`
		SessionID   string `json:"session_id"`
		CheckoutURL string `json:"checkout_url"`
	}
	if err := PostJSON("/subscription/checkout", req, &resp); err != nil {
		return "", "", err
	}
	if !resp.OK {
		err := fmt.Errorf("controller rejected checkout creation kind=%q plan=%q", kind, plan)
		logger.Error("CreateSubscriptionCheckout: %v", err)
		return "", "", err
	}
	return resp.CheckoutURL, resp.SessionID, nil
}

// CheckoutSessionStatus is the read-only paid/used state /thanks GET checks
// before ever rendering the provisioning form.
type CheckoutSessionStatus struct {
	OK         bool   `json:"ok"`
	Kind       string `json:"kind"`
	Plan       string `json:"plan"`
	Paid       bool   `json:"paid"`
	Used       bool   `json:"used"`
	AdminEmail string `json:"admin_email"`
}

func GetCheckoutSessionStatus(sessionID string) (*CheckoutSessionStatus, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, fmt.Errorf("empty session id")
	}
	var resp CheckoutSessionStatus
	if err := GetJSON("/subscription/checkout-status?session_id="+sessionID, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// ClaimCheckoutSessionResult mirrors the controller's /subscription/claim
// response - claimed=false with no error means "already used" or "not
// paid", not a request failure.
type ClaimCheckoutSessionResult struct {
	OK           bool   `json:"ok"`
	Kind         string `json:"kind"`
	Claimed      bool   `json:"claimed"`
	NotifyFailed bool   `json:"notify_failed"`
	Code         string `json:"code"`
}

func ClaimCheckoutSession(sessionID, tenantDirName, adminSubdomain string) (*ClaimCheckoutSessionResult, error) {
	req := map[string]string{
		"session_id":      sessionID,
		"tenant_dir_name": tenantDirName,
		"admin_subdomain": adminSubdomain,
	}
	var resp ClaimCheckoutSessionResult
	if err := PostJSON("/subscription/claim", req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// SignupProvision is a public signup whose payment is already claimed.
type SignupProvision struct {
	SessionID      string `json:"session_id"`
	TenantDirName  string `json:"tenant_dir_name"`
	AdminSubdomain string `json:"admin_subdomain"`
	AdminEmail     string `json:"admin_email"`
	ReferralCode   string `json:"referral_code"`
	Lang           string `json:"lang"`
}

// SignupProvisioned is the controller's answer. Code is set when OK is not.
type SignupProvisioned struct {
	OK          bool   `json:"ok"`
	Code        string `json:"code"`
	AdminHost   string `json:"admin_host"`
	PublicHost  string `json:"public_host"`
	EmailFailed bool   `json:"email_failed"`
}

const signupProvisionTimeout = 5 * time.Minute

// ProvisionSignup asks the controller to create the tenant of a paid signup
// and attach what it bought. The controller releases the payment itself when
// the tenant cannot be created.
func ProvisionSignup(in SignupProvision) (*SignupProvisioned, error) {
	var resp SignupProvisioned
	if err := tenantboot.PostJSONWithin(cfg.SocketPath, "/subscription/provision", signupProvisionTimeout, in, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// RequestControllerReload asks the controller (over the bootstrap socket) to
// SIGHUP this tenant's hub, which re-reads its config and starts or stops
// just the store child - the hub, stock and controller keep serving. Used
// when a merchant toggles the storefront in business settings. Best-effort:
// a self-hosted tenant with no controller socket gets an error back and the
// caller tells the operator to reload manually.
func RequestControllerReload(reason string) error {
	return requestHubAction(reason, "reload")
}

// RequestControllerRestart is the same round-trip as RequestControllerReload
// but bounces the whole hub service. Kept for changes that genuinely need a
// full restart rather than a storefront reconcile.
func RequestControllerRestart(reason string) error {
	return requestHubAction(reason, "restart")
}

// RequestAttachDomain asks the controller to point a merchant-owned custom
// domain at this tenant's storefront: it records the mapping, folds the host
// into the tenant's Caddy vhost, and SIGHUPs the hub so the store child is
// running. CNAME-only - the merchant owns their DNS. Returns the CNAME
// target the merchant must point their host at.
func RequestAttachDomain(host string) (string, error) {
	_, target, err := AttachDomain(host)
	return target, err
}

// AttachDomain is RequestAttachDomain that also returns the host exactly as the
// controller recorded it.
func AttachDomain(host string) (attached, cnameTarget string, err error) {
	return AttachDomainSlot("", host)
}

func AttachDomainSlot(slot, host string) (attached, cnameTarget string, err error) {
	a, err := attachDomainSlot(slot, host)
	return a.Host, a.CNAMETarget, err
}

// DomainAttach is the controller's answer to an attach: the host as recorded,
// the CNAME target to point it at, and the Cloudflare edge state (empty when
// the controller predates edge domains).
type DomainAttach struct {
	Host        string
	CNAMETarget string
	State       string
	Detail      string
}

// AttachDomainEdge is AttachDomainSlot("", host) that also returns the edge
// state and detail the controller recorded.
func AttachDomainEdge(host string) (DomainAttach, error) {
	return attachDomainSlot("", host)
}

func attachDomainSlot(slot, host string) (DomainAttach, error) {
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(map[string]string{"host": host, "slot": slot}); err != nil {
		logger.Error("RequestAttachDomain: encode request failed host=%q err=%v", host, err)
		return DomainAttach{}, fmt.Errorf("encode /self/attach-domain host=%q: %w", host, err)
	}
	httpResp, err := Client().Post("http://unix/self/attach-domain", "application/json", &body)
	if err != nil {
		logger.PersistentNet("tenantself.attach-domain."+host, 3, time.Hour, err, "RequestAttachDomain: request failed host=%q err=%v", host, err)
		return DomainAttach{}, fmt.Errorf("POST /self/attach-domain host=%q: %w", host, err)
	}
	defer httpResp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(httpResp.Body, 1<<16))
	if err != nil {
		logger.Error("RequestAttachDomain: read response failed host=%q err=%v", host, err)
		return DomainAttach{}, fmt.Errorf("read /self/attach-domain host=%q: %w", host, err)
	}
	var resp struct {
		OK          bool   `json:"ok"`
		Code        string `json:"code"`
		CNAMETarget string `json:"cname_target"`
		Host        string `json:"host"`
		TXTName     string `json:"txt_name"`
		TXTValue    string `json:"txt_value"`
		EdgeState   string `json:"edge_state"`
		EdgeDetail  string `json:"edge_detail"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		logger.Error("RequestAttachDomain: decode response failed host=%q status=%d err=%v", host, httpResp.StatusCode, err)
		return DomainAttach{}, fmt.Errorf("decode /self/attach-domain host=%q status=%d: %w", host, httpResp.StatusCode, err)
	}
	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 || !resp.OK {
		switch resp.Code {
		case "invalid_host", "platform_zone", "module_required", "host_taken", "host_in_use", "dns_not_ready", "txt_not_ready":
			logger.Warn("RequestAttachDomain: controller declined host=%q status=%d code=%q", host, httpResp.StatusCode, resp.Code)
		default:
			logger.Error("RequestAttachDomain: controller declined host=%q status=%d code=%q", host, httpResp.StatusCode, resp.Code)
		}
		return DomainAttach{}, &DomainError{Code: resp.Code, Target: resp.CNAMETarget, Host: resp.Host, TXTName: resp.TXTName, TXTValue: resp.TXTValue}
	}
	invalidateCustomDomain()
	logger.Info("RequestAttachDomain: attached host=%q cname_target=%q edge_state=%q", host, resp.CNAMETarget, resp.EdgeState)
	return DomainAttach{Host: resp.Host, CNAMETarget: resp.CNAMETarget, State: resp.EdgeState, Detail: resp.EdgeDetail}, nil
}

// DomainStatus asks the controller for the live Cloudflare edge state of a
// custom domain this tenant owns (POST /self/domain-status).
func DomainStatus(host string) (DomainAttach, error) {
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(map[string]string{"host": host}); err != nil {
		logger.Error("DomainStatus: encode request failed host=%q err=%v", host, err)
		return DomainAttach{}, fmt.Errorf("encode /self/domain-status host=%q: %w", host, err)
	}
	httpResp, err := Client().Post("http://unix/self/domain-status", "application/json", &body)
	if err != nil {
		logger.Error("DomainStatus: request failed host=%q err=%v", host, err)
		return DomainAttach{}, fmt.Errorf("POST /self/domain-status host=%q: %w", host, err)
	}
	defer httpResp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(httpResp.Body, 1<<16))
	if err != nil {
		logger.Error("DomainStatus: read response failed host=%q err=%v", host, err)
		return DomainAttach{}, fmt.Errorf("read /self/domain-status host=%q: %w", host, err)
	}
	var resp struct {
		OK          bool   `json:"ok"`
		Code        string `json:"code"`
		CNAMETarget string `json:"cname_target"`
		Host        string `json:"host"`
		EdgeState   string `json:"edge_state"`
		EdgeDetail  string `json:"edge_detail"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		logger.Error("DomainStatus: decode response failed host=%q status=%d err=%v", host, httpResp.StatusCode, err)
		return DomainAttach{}, fmt.Errorf("decode /self/domain-status host=%q status=%d: %w", host, httpResp.StatusCode, err)
	}
	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 || !resp.OK {
		if resp.Code == "" {
			err := fmt.Errorf("/self/domain-status host=%q: unexpected status %d", host, httpResp.StatusCode)
			logger.Error("DomainStatus: %v", err)
			return DomainAttach{}, err
		}
		derr := &DomainError{Code: resp.Code, Host: resp.Host}
		if IsClientDomainError(derr) {
			logger.Warn("DomainStatus: controller refused host=%q status=%d code=%q", host, httpResp.StatusCode, resp.Code)
		} else {
			logger.Error("DomainStatus: controller refused host=%q status=%d code=%q", host, httpResp.StatusCode, resp.Code)
		}
		return DomainAttach{}, derr
	}
	logger.Info("DomainStatus: host=%q edge_state=%q", host, resp.EdgeState)
	return DomainAttach{Host: resp.Host, CNAMETarget: resp.CNAMETarget, State: resp.EdgeState, Detail: resp.EdgeDetail}, nil
}

// DomainError carries the controller's refusal code (for example
// dns_not_ready) and the CNAME target the merchant must point the host at.
func IsClientDomainError(err error) bool {
	var de *DomainError
	return errors.As(err, &de) && de.Code == "not_found"
}

type DomainError struct {
	Code     string
	Target   string
	Host     string
	TXTName  string
	TXTValue string
}

func (e *DomainError) Error() string {
	return "controller declined attach-domain: " + e.Code
}

// RequestDetachDomain removes a custom domain previously attached with
// RequestAttachDomain (empty host clears every custom domain for this
// tenant) and regenerates the Caddy vhost.
func RequestDetachDomain(host string) error { return RequestDetachDomainSlot("", host) }

// RequestDetachDomainSlot detaches every host attached under slot; with an
// empty slot it behaves as RequestDetachDomain(host).
func RequestDetachDomainSlot(slot, host string) error {
	var resp struct {
		OK   bool   `json:"ok"`
		Code string `json:"code"`
	}
	if err := PostJSON("/self/detach-domain", map[string]string{"host": host, "slot": slot}, &resp); err != nil {
		logger.Error("RequestDetachDomain: request failed host=%q err=%v", host, err)
		return err
	}
	if !resp.OK {
		err := fmt.Errorf("controller declined detach-domain host=%q code=%q", host, resp.Code)
		logger.Error("RequestDetachDomain: %v", err)
		return err
	}
	invalidateCustomDomain()
	logger.Info("RequestDetachDomain: detached host=%q", host)
	return nil
}

var (
	ownDirNameCache    string
	ownDirNameResolved bool
)

// GetOwnDirName asks the controller (via the bootstrap socket's
// SO_PEERCRED identity, same as every other self-lookup here) which tenant
// this process is - "" for the root/demo instance, which has no
// tenant_secrets row of its own. Cached after the first answer (positive or
// negative): a process's own identity can't change while it's running, so
// there's no reason to round-trip the socket on every caller.
//
// The ONE non-2xx that is genuinely expected here is 403 not_a_tenant: the
// root/demo instance has no tenant_secrets row, so the controller correctly
// says "you are not a tenant". That single case is swallowed (and cached),
// because it is normal operation, not a fault. Everything else - the socket
// missing when it should be there, a connection refused, any other status,
// an undecodable body - is a real failure of platform infrastructure and is
// logged at ERROR so it alerts, exactly as before. The request is done
// inline rather than through GetJSON only so the 403 can be
// told apart from a real error.
func GetOwnDirName() string {
	if ownDirNameResolved {
		return ownDirNameCache
	}

	// The bootstrap socket is deleted and re-created on every daemon
	// restart (the service unit's ExecStartPre removes it; the controller re-binds it
	// a fraction of a second later). A self-lookup that lands in that window
	// gets a bare "connect: no such file or directory" - not a real outage,
	// and it clears within ~a second. Retry a dial failure a few times before
	// treating it as an alertable error; a non-2xx or an undecodable body is
	// a genuine fault and is still surfaced immediately.
	var resp *http.Response
	var err error
	for attempt := 0; attempt < 6; attempt++ {
		if attempt > 0 {
			time.Sleep(200 * time.Millisecond)
		}
		resp, err = Client().Get("http://unix/self/identity")
		if err == nil {
			break
		}
	}
	if err != nil {
		logger.Persistent("bootstrap.self-identity", 3, 10*time.Minute, "bootstrap socket: /self/identity request FAILED after retries (socket missing or controller down): %v", err)
		return ""
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden {
		ownDirNameResolved = true // root/demo instance is not a tenant - expected
		return ""
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		logger.Error("bootstrap socket: /self/identity non-2xx status=%d", resp.StatusCode)
		return ""
	}

	var body struct {
		OK      bool   `json:"ok"`
		DirName string `json:"dir_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		logger.Error("bootstrap socket: /self/identity decode FAILED: %v", err)
		return ""
	}
	if !body.OK {
		ownDirNameResolved = true
		return ""
	}
	ownDirNameCache = body.DirName
	ownDirNameResolved = true
	return ownDirNameCache
}

// SubscriptionStatus is what /billing reads - scoped server-side to the
// calling tenant's own dir_name via the bootstrap socket's SO_PEERCRED
// identity, so this process can only ever see its own subscription.
// PendingChange is a change of terms that starts at the next renewal.
type PendingChange struct {
	CatalogPlan string         `json:"catalog_plan"`
	Addons      string         `json:"addons"`
	Interval    string         `json:"interval"`
	AmountCents int            `json:"amount_cents"`
	EffectiveAt string         `json:"effective_at"`
	Limits      map[string]int `json:"limits"`
}

type SubscriptionStatus struct {
	OK               bool           `json:"ok"`
	Plan             string         `json:"plan"`
	Status           string         `json:"status"`
	Currency         string         `json:"currency"`
	AmountCents      int            `json:"amount_cents"`
	CurrentPeriodEnd string         `json:"current_period_end"`
	StartedAt        string         `json:"started_at"`
	CanceledAt       string         `json:"canceled_at"`
	HasPortal        bool           `json:"has_portal"`
	CatalogPlan      string         `json:"catalog_plan"`
	Addons           string         `json:"addons"`
	Interval         string         `json:"interval"`
	RecurringMode    string         `json:"recurring_mode"`
	Locations        int            `json:"locations"`
	Pending          *PendingChange `json:"pending"`
	Modules          []Module       `json:"modules"`
	ModulesError     bool           `json:"modules_error"`
}

// Module sources: how the tenant comes to have a module; empty when it does not.
const (
	ModulePlan    = "plan"
	ModuleAddon   = "addon"
	ModuleGranted = "granted"
)

// Module is one of the product's modules as the calling tenant's billing page
// shows it. ChangeAddons is the add-on list to request on the current plan to
// buy (CanAdd) or drop (CanRemove) it. Ending marks an add-on already
// scheduled to stop at the next renewal.
type Module struct {
	Key          string `json:"key"`
	Label        string `json:"label"`
	LabelKey     string `json:"label_key"`
	Source       string `json:"source"`
	CanAdd       bool   `json:"can_add"`
	CanRemove    bool   `json:"can_remove"`
	Ending       bool   `json:"ending"`
	Cents        int    `json:"cents"`
	MonthlyCents int    `json:"monthly_cents"`
	Currency     string `json:"currency"`
	Interval     string `json:"interval"`
	ChangeAddons string `json:"change_addons"`
	// Includes lists the module keys a bundle sells together.
	Includes []string `json:"includes,omitempty"`
}

// PlanChangeQuote is what a plan change would cost: DueNowCents is charged at
// once for an upgrade; otherwise the change starts at EffectiveAt.
type PlanChangeQuote struct {
	OK            bool   `json:"ok"`
	Code          string `json:"code"`
	Unchanged     bool   `json:"unchanged"`
	Immediate     bool   `json:"immediate"`
	DueNowCents   int    `json:"due_now_cents"`
	AmountCents   int    `json:"amount_cents"`
	CurrentAmount int    `json:"current_amount"`
	Currency      string `json:"currency"`
	EffectiveAt   string `json:"effective_at"`
	CatalogPlan   string `json:"catalog_plan"`
	Addons        string `json:"addons"`
	Interval      string `json:"interval"`
	HasMethod     bool   `json:"has_method"`
	// Limits are the caps of the plan being quoted.
	Limits map[string]int `json:"limits"`
}

// PlanChangeResult is the outcome of ChangeOwnPlan: "applied", "scheduled",
// "payment_required" (PayURL), "payment_pending" or "cleared".
type PlanChangeResult struct {
	OK           bool   `json:"ok"`
	Code         string `json:"code"`
	Outcome      string `json:"outcome"`
	ChargedCents int    `json:"charged_cents"`
	PayURL       string `json:"pay_url"`
	EffectiveAt  string `json:"effective_at"`
}

// CancelOwnSubscription ends the calling tenant's subscription at the end of
// the paid period, or with undo takes that back.
func CancelOwnSubscription(undo bool) error {
	var resp struct {
		OK   bool   `json:"ok"`
		Code string `json:"code"`
	}
	if err := PostJSON("/subscription/cancel", map[string]bool{"undo": undo}, &resp); err != nil {
		return err
	}
	if !resp.OK {
		err := fmt.Errorf("controller refused the cancellation undo=%v code=%q", undo, resp.Code)
		logger.Error("CancelOwnSubscription: %v", err)
		return err
	}
	return nil
}

func QuoteOwnPlanChange(catalogPlan, interval, addonsCSV string, locations int) (*PlanChangeQuote, error) {
	req := map[string]any{"catalog_plan": strings.TrimSpace(catalogPlan), "interval": strings.TrimSpace(interval), "addons": strings.TrimSpace(addonsCSV), "locations": locations}
	var resp PlanChangeQuote
	if err := PostJSON("/subscription/change-quote", req, &resp); err != nil {
		return nil, err
	}
	if !resp.OK {
		err := fmt.Errorf("controller rejected the plan change quote plan=%q code=%q", catalogPlan, resp.Code)
		logger.Warn("QuoteOwnPlanChange: %v", err)
		return &resp, err
	}
	return &resp, nil
}

type UpsellAddon struct {
	Available    bool   `json:"available"`
	LabelKey     string `json:"label_key"`
	AddonsCSV    string `json:"addons_csv"`
	Cents        int    `json:"cents"`
	MonthlyCents int    `json:"monthly_cents"`
}

type UpsellPlan struct {
	Available    bool   `json:"available"`
	Key          string `json:"key"`
	LabelKey     string `json:"label_key"`
	AddonsCSV    string `json:"addons_csv"`
	Cents        int    `json:"cents"`
	MonthlyCents int    `json:"monthly_cents"`
	SavingsCents int    `json:"savings_cents"`
	Limit        int    `json:"limit"`
	Unlimited    bool   `json:"unlimited"`
}

type UpsellUnit struct {
	Available    bool   `json:"available"`
	Units        int    `json:"units"`
	AddonsCSV    string `json:"addons_csv"`
	Cents        int    `json:"cents"`
	MonthlyCents int    `json:"monthly_cents"`
}

type UpsellOffer struct {
	Kind     string      `json:"kind"`
	Key      string      `json:"key"`
	LabelKey string      `json:"label_key"`
	Plan     string      `json:"current_plan"`
	Interval string      `json:"interval"`
	Currency string      `json:"currency"`
	Current  int         `json:"current"`
	Addon    UpsellAddon `json:"addon"`
	Upgrade  UpsellPlan  `json:"upgrade"`
	Unit     UpsellUnit  `json:"unit"`
}

func GetUpsellOffer(kind, key string, current int) (*UpsellOffer, error) {
	req := map[string]any{"kind": kind, "key": strings.TrimSpace(key), "current": current}
	var resp struct {
		OK    bool        `json:"ok"`
		Code  string      `json:"code"`
		Offer UpsellOffer `json:"offer"`
	}
	if err := PostJSON("/subscription/upsell", req, &resp); err != nil {
		return nil, err
	}
	if !resp.OK {
		err := fmt.Errorf("controller has no upsell offer kind=%q key=%q code=%q", kind, key, resp.Code)
		logger.Warn("GetUpsellOffer: %v", err)
		return nil, err
	}
	return &resp.Offer, nil
}

func ChangeOwnPlan(catalogPlan, interval, addonsCSV string, locations int) (*PlanChangeResult, error) {
	req := map[string]any{"catalog_plan": strings.TrimSpace(catalogPlan), "interval": strings.TrimSpace(interval), "addons": strings.TrimSpace(addonsCSV), "locations": locations}
	var resp PlanChangeResult
	if err := PostJSON("/subscription/change-plan", req, &resp); err != nil {
		return nil, err
	}
	if !resp.OK {
		err := fmt.Errorf("controller rejected the plan change plan=%q code=%q", catalogPlan, resp.Code)
		logger.Error("ChangeOwnPlan: %v", err)
		return &resp, err
	}
	return &resp, nil
}

func GetOwnSubscriptionStatus() (*SubscriptionStatus, error) {
	var resp SubscriptionStatus
	if err := GetJSON("/subscription/status", &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// CreateOwnBillingPortalSession opens the platform payment page for the
// calling tenant's own subscription: pay the current period and keep the
// payment method on file (or replace it).
func CreateOwnBillingPortalSession(returnURL string) (string, error) {
	req := map[string]string{"return_url": returnURL}
	var resp struct {
		OK  bool   `json:"ok"`
		URL string `json:"url"`
	}
	if err := PostJSON("/subscription/portal", req, &resp); err != nil {
		return "", err
	}
	if !resp.OK || resp.URL == "" {
		err := fmt.Errorf("controller did not return a billing portal url")
		logger.Error("CreateOwnBillingPortalSession: %v", err)
		return "", err
	}
	return resp.URL, nil
}

// InvoiceRecord is one row of GetOwnInvoices - a merged view of local
// payment-ledger rows and live Stripe invoices, same as the controller
// dashboard's own Billing modal shows.
type InvoiceRecord struct {
	ID          int    `json:"id"`
	Kind        string `json:"kind"`
	Method      string `json:"method"`
	AmountCents int    `json:"amount_cents"`
	Currency    string `json:"currency"`
	Status      string `json:"status"`
	PayURL      string `json:"pay_url"`
	Date        string `json:"date"`
}

// GetOwnInvoices is the calling tenant's own billing history - /billing's
// invoice table.
func GetOwnInvoices() ([]InvoiceRecord, error) {
	var resp struct {
		OK       bool            `json:"ok"`
		Invoices []InvoiceRecord `json:"invoices"`
	}
	if err := GetJSON("/subscription/invoices", &resp); err != nil {
		return nil, err
	}
	if !resp.OK {
		err := fmt.Errorf("controller did not return invoices")
		logger.Error("GetOwnInvoices: %v", err)
		return nil, err
	}
	return resp.Invoices, nil
}

func PostJSON(path string, reqBody, respBody any) error {
	return tenantboot.PostJSON(cfg.SocketPath, path, reqBody, respBody)
}

func requestHubAction(reason, mode string) error {
	return tenantboot.RequestHubAction(cfg.SocketPath, reason, mode)
}

// SecretKey asks the controller for this tenant's present encryption key. The
// answer is empty when the controller says this process is not a tenant.
func SecretKey() (string, error) {
	resp, err := Client().Get("http://unix/bootstrap")
	if err != nil {
		return "", fmt.Errorf("tenantself: ask for the encryption key: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		return "", nil
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("tenantself: ask for the encryption key: status %d", resp.StatusCode)
	}
	var body struct {
		Key string `json:"secret_encryption_key"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", fmt.Errorf("tenantself: decode the encryption key answer: %w", err)
	}
	if body.Key == "" {
		return "", errors.New("tenantself: the controller sent no encryption key")
	}
	return body.Key, nil
}
