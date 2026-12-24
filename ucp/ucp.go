// Package ucp is the merchant side of the Universal Commerce Protocol checkout
// with the AP2 mandates extension: the /checkout-sessions state machine, the
// signed responses, the mandate checks and the discovery documents. An app
// supplies a Merchant that prices a request and places the order; money and
// availability are always the app's own numbers, never the request's.
package ucp

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/CarlSinclair/csuit-libs/agentnotice"
	"github.com/CarlSinclair/csuit-libs/ap2"
	"github.com/CarlSinclair/csuit-libs/logger"
)

const (
	Version = "2026-08-25"
	Path    = "/checkout-sessions"

	StatusIncomplete = "incomplete"
	StatusReady      = "ready_for_complete"
	StatusCompleting = "complete_in_progress"
	StatusCompleted  = "completed"
	StatusCanceled   = "canceled"

	CapabilityCheckout = "dev.ucp.shopping.checkout"
	CapabilityMandate  = "dev.ucp.shopping.ap2_mandate"
)

// Message is one entry of the messages[] array.
type Message struct {
	Type     string `json:"type"`
	Code     string `json:"code"`
	Path     string `json:"path,omitempty"`
	Content  string `json:"content"`
	Severity string `json:"severity,omitempty"`
}

// Recoverable is an error message the agent can fix by updating the session.
func Recoverable(code, path, content string) Message {
	return Message{Type: "error", Code: code, Path: path, Content: content, Severity: "recoverable"}
}

type LineItemInput struct {
	Item struct {
		ID string `json:"id"`
	} `json:"item"`
	Quantity int `json:"quantity"`
}

// Request is the body of a create, update or complete call. Raw keeps the
// whole body for the fields only one app knows.
type Request struct {
	LineItems   []LineItemInput `json:"line_items"`
	Buyer       map[string]any  `json:"buyer"`
	Fulfillment map[string]any  `json:"fulfillment"`
	UCP         struct {
		Capabilities map[string]any `json:"capabilities"`
	} `json:"ucp"`
	AP2 struct {
		CheckoutMandate string `json:"checkout_mandate"`
		PaymentMandate  string `json:"payment_mandate"`
		Negotiate       any    `json:"negotiate"`
	} `json:"ap2"`
	Payment struct {
		Instruments []struct {
			Credential struct {
				Token string `json:"token"`
			} `json:"credential"`
		} `json:"instruments"`
	} `json:"payment"`
	Raw json.RawMessage `json:"-"`
}

func (b *Request) negotiates() bool {
	if b.AP2.Negotiate != nil || strings.TrimSpace(b.AP2.CheckoutMandate) != "" {
		return true
	}
	_, ok := b.UCP.Capabilities[CapabilityMandate]
	return ok
}

func (b *Request) paymentMandate() string {
	if m := strings.TrimSpace(b.AP2.PaymentMandate); m != "" {
		return m
	}
	for _, in := range b.Payment.Instruments {
		if t := strings.TrimSpace(in.Credential.Token); t != "" && ap2.LooksLikeMandateJWT(t) {
			return t
		}
	}
	return ""
}

// Quote is what an app answers to a create or update: the priced lines, the
// totals in minor units and its own columns.
type Quote struct {
	Currency  string
	LineItems []map[string]any
	Totals    []map[string]any
	Messages  []Message
	Extra     map[string]any
}

func (q *Quote) failed() bool {
	for _, m := range q.Messages {
		if m.Type == "error" {
			return true
		}
	}
	return false
}

// Totals builds the totals array. A negative fee means no fulfillment line.
func Totals(subtotal, discount, fee int) []map[string]any {
	totals := []map[string]any{{"type": "subtotal", "amount": subtotal}}
	if discount > 0 {
		totals = append(totals, map[string]any{"type": "discount", "amount": discount})
	}
	total := subtotal - discount
	if fee >= 0 {
		totals = append(totals, map[string]any{"type": "fulfillment", "amount": fee})
		total += fee
	}
	return append(totals, map[string]any{"type": "total", "amount": total})
}

// Amount reads one entry of a totals array.
func Amount(totals []map[string]any, kind string) int {
	for _, t := range totals {
		if t["type"] == kind {
			return Int(t["amount"])
		}
	}
	return 0
}

// Int reads a number that may have been through JSON.
func Int(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i)
		}
	}
	return 0
}

// Mandate is the verified approval an agent presented. It is nil when the
// session was not negotiated for AP2 and none was sent.
type Mandate struct {
	Checkout string
	Payment  string
	Claims   map[string]any
}

// Placed is a finished purchase. After runs once the session is stored.
type Placed struct {
	Ref      string
	Customer int64
	Messages []Message
	After    func(s *Session)
}

// Halt stops a completion. With Code it is a protocol error; without, the
// session is returned with Messages and, when set, a ContinueURL where a
// person finishes the purchase.
type Halt struct {
	Status      int
	Code        string
	Message     string
	Messages    []Message
	ContinueURL string
}

func Refuse(status int, code, message string) *Halt {
	return &Halt{Status: status, Code: code, Message: message}
}

// HandOff sends the buyer to a page to finish the purchase.
func HandOff(url, why string) *Halt {
	return &Halt{Status: http.StatusOK, ContinueURL: url, Messages: []Message{{
		Type: "warning", Code: "missing", Path: "$.payment", Content: why, Severity: "recoverable"}}}
}

// Merchant is one app's checkout. Store, BaseURL, Price and Place are required.
type Merchant struct {
	Store     *Store
	BaseURL   func(r *http.Request) string
	TermsPath string
	// Terms finds the path of the terms page when it is the app's data and not
	// a constant. An empty answer means there is no such page to link to.
	Terms func() string

	// Enabled turns the whole surface off when it answers false.
	Enabled func() bool
	// RequireReady refuses to complete a session that is still incomplete.
	RequireReady bool
	// AllowUnpinned accepts a mandate that carries its own key. Development only.
	AllowUnpinned func() bool
	// Egress may refuse the host of a platform profile.
	Egress func(host string) error

	// Price quotes a new session (cur is nil) or an updated one.
	Price func(r *http.Request, cur *Session, in *Request) (*Quote, error)
	// Requote prices an open session again as it is stored. A completion whose
	// lines or totals changed is refused with the new ones, so nobody is
	// charged an amount that was not shown and approved.
	Requote func(r *http.Request, s *Session) (*Quote, error)
	// Prepare may stop a completion before the session is claimed.
	Prepare func(r *http.Request, s *Session, m *Mandate) *Halt
	// Place creates the order. It runs for one request at a time per session.
	Place func(r *http.Request, s *Session, m *Mandate) (*Placed, *Halt)
	// Sync reports the order of a session that was finished elsewhere.
	Sync func(s *Session) (ref string, err error)
	// Extend adds the app's own fields to a rendered session.
	Extend func(base string, s *Session, obj map[string]any)
	// Customer is the account a new session belongs to, 0 for none.
	Customer func(r *http.Request) int64
	OnCancel func(s *Session)

	profiles profileCache
}

func (m *Merchant) base(r *http.Request) string { return strings.TrimRight(m.BaseURL(r), "/") }

func (m *Merchant) on() bool { return m.Enabled == nil || m.Enabled() }

func capabilities() map[string]any {
	v := []map[string]any{{"version": Version}}
	return map[string]any{CapabilityCheckout: v, CapabilityMandate: v}
}

func (m *Merchant) links(base string) []map[string]any {
	path := m.TermsPath
	if m.Terms != nil {
		path = m.Terms()
	}
	if path == "" {
		return []map[string]any{}
	}
	return []map[string]any{{"type": "terms_of_service", "url": base + path}}
}

func (m *Merchant) render(base string, s *Session, msgs []Message) map[string]any {
	obj := map[string]any{
		"ucp":        map[string]any{"version": Version, "status": "success", "capabilities": capabilities(), "payment_handlers": map[string]any{}},
		"id":         s.ID,
		"status":     s.Status,
		"currency":   s.Currency,
		"line_items": orEmpty(s.LineItems),
		"totals":     orEmpty(s.Totals),
		"links":      m.links(base),
	}
	if len(s.Buyer) > 0 {
		obj["buyer"] = s.Buyer
	}
	if len(msgs) > 0 {
		obj["messages"] = msgs
	}
	if m.Extend != nil {
		m.Extend(base, s, obj)
	}
	return obj
}

func orEmpty(v []map[string]any) []map[string]any {
	if v == nil {
		return []map[string]any{}
	}
	return v
}

// sign attaches ap2.merchant_authorization over obj as it is sent. The object
// goes through JSON first so the signature covers the wire form.
func sign(obj map[string]any) (map[string]any, string, error) {
	raw, err := json.Marshal(obj)
	if err != nil {
		return nil, "", err
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, "", err
	}
	jws, err := ap2.MerchantAuthorizationJWS(wire)
	if err != nil {
		return nil, "", err
	}
	wire["ap2"] = map[string]any{"merchant_authorization": jws}
	return wire, jws, nil
}

// Discovery serves /.well-known/ucp.
func (m *Merchant) Discovery() http.Handler {
	return agentnotice.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !m.on() {
			http.NotFound(w, r)
			return
		}
		keys, err := ap2.AP2PublicJWKS()
		if err != nil {
			logger.Error("ucp: discovery signing keys host=%s: %v", r.Host, err)
			protocolError(w, r, http.StatusInternalServerError, "system_error", "signing keys are unavailable")
			return
		}
		base := m.base(r)
		w.Header().Set("Cache-Control", "public, max-age=300")
		writeJSON(w, http.StatusOK, map[string]any{
			"ucp":          map[string]any{"version": Version, "status": "success"},
			"capabilities": capabilities(),
			"rest":         map[string]any{"endpoint": base + Path},
			"jwks_uri":     base + "/.well-known/jwks.json",
			"signing_keys": keys,
		})
	}))
}

// JWKS serves /.well-known/jwks.json, the public halves only.
func JWKS(w http.ResponseWriter, r *http.Request) {
	keys, err := ap2.AP2PublicJWKS()
	if err != nil {
		logger.Error("ucp: jwks host=%s: %v", r.Host, err)
		protocolError(w, r, http.StatusInternalServerError, "system_error", "signing keys are unavailable")
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	writeJSON(w, http.StatusOK, map[string]any{"keys": keys})
}
