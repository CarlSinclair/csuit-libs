package ucp

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const (
	maxBody        = 256 << 10
	maxIdempotency = 191
)

// ServeHTTP answers every /checkout-sessions route.
func (m *Merchant) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !m.on() {
		http.NotFound(w, r)
		return
	}
	id, action, _ := strings.Cut(strings.Trim(strings.TrimPrefix(r.URL.Path, Path), "/"), "/")
	refuse := func(want string) {
		protocolError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", want)
	}
	switch {
	case id == "":
		if r.Method != http.MethodPost {
			refuse("POST to create a checkout session")
			return
		}
		m.create(w, r)
	case action == "":
		switch r.Method {
		case http.MethodGet:
			if s := m.load(w, r, id); s != nil {
				m.respond(w, r, s, nil, "", http.StatusOK)
			}
		case http.MethodPut, http.MethodPatch:
			m.update(w, r, id)
		default:
			refuse("GET or PUT a checkout session")
		}
	case action == "complete" || action == "cancel":
		if r.Method != http.MethodPost {
			refuse("POST to " + action)
			return
		}
		if action == "complete" {
			m.complete(w, r, id)
		} else {
			m.cancel(w, r, id)
		}
	default:
		protocolError(w, r, http.StatusNotFound, "not_found", "unknown route")
	}
}

func readBody(w http.ResponseWriter, r *http.Request) *Request {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		protocolError(w, r, http.StatusBadRequest, "invalid_request", "the body could not be read")
		return nil
	}
	in := &Request{Raw: raw}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, in); err != nil {
			protocolError(w, r, http.StatusBadRequest, "invalid_request", "the body is not valid JSON")
			return nil
		}
	}
	return in
}

func requestID(r *http.Request) string {
	id := strings.TrimSpace(r.Header.Get("Request-Id"))
	return id[:min(len(id), maxIdempotency)]
}

func (m *Merchant) fail(w http.ResponseWriter, r *http.Request, doing, id string, err error) {
	switch {
	case errors.Is(err, ErrUnknown):
		protocolError(w, r, http.StatusNotFound, "not_found", "unknown checkout session")
	case errors.Is(err, ErrState):
		protocolError(w, r, http.StatusConflict, "conflict", "the session can no longer be changed")
	default:
		logger.Error("ucp: %s session %s: %v", doing, id, err)
		protocolError(w, r, http.StatusInternalServerError, "system_error", "could not "+doing+" the checkout session")
	}
}

// load answers the request itself and returns nil when there is no session.
func (m *Merchant) load(w http.ResponseWriter, r *http.Request, id string) *Session {
	s, err := m.Store.Load(id)
	if err != nil {
		m.fail(w, r, "load", id, err)
		return nil
	}
	if m.Sync == nil || !s.open() {
		return s
	}
	ref, err := m.Sync(s)
	if err == nil && ref != "" {
		if err = m.Store.finalize(id, ref, nil, 0); err == nil {
			s, err = m.Store.Load(id)
		}
	}
	if err != nil {
		m.fail(w, r, "load", id, err)
		return nil
	}
	return s
}

func (m *Merchant) create(w http.ResponseWriter, r *http.Request) {
	in := readBody(w, r)
	if in == nil {
		return
	}
	idem := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	idem = idem[:min(len(idem), maxIdempotency)]
	if idem != "" {
		s, err := m.Store.byIdempotencyKey(idem)
		if err != nil {
			m.fail(w, r, "load", "of an idempotency key", err)
			return
		}
		if s != nil {
			// The key alone must not open somebody else's session.
			if same, err := sameJSON(s.Buyer, in.Buyer); err != nil || (!same && len(s.Buyer)+len(in.Buyer) > 0) {
				protocolError(w, r, http.StatusConflict, "idempotency_conflict", "this Idempotency-Key was used for another request")
				return
			}
			m.respond(w, r, s, nil, "", http.StatusOK)
			return
		}
	}
	q, err := m.Price(r, nil, in)
	if err != nil {
		m.fail(w, r, "price", "(new)", err)
		return
	}
	var customer int64
	if m.Customer != nil {
		customer = m.Customer(r)
	}
	id, err := m.Store.create(in, q, customer, idem, requestID(r))
	if err != nil {
		m.fail(w, r, "create", "(new)", err)
		return
	}
	s, err := m.Store.Load(id)
	if err != nil {
		m.fail(w, r, "load", id, err)
		return
	}
	logger.Info("ucp: session %s created status=%s ap2=%v lines=%d", id, s.Status, s.AP2, len(s.LineItems))
	m.respond(w, r, s, q.Messages, "", http.StatusCreated)
}

func (m *Merchant) update(w http.ResponseWriter, r *http.Request, id string) {
	in := readBody(w, r)
	if in == nil {
		return
	}
	s := m.load(w, r, id)
	if s == nil {
		return
	}
	if !s.open() {
		m.fail(w, r, "update", id, ErrState)
		return
	}
	if in.Buyer == nil {
		in.Buyer = s.Buyer
	}
	q, err := m.Price(r, s, in)
	if err == nil {
		err = m.Store.update(id, in.Buyer, q, requestID(r))
	}
	if err == nil {
		s, err = m.Store.Load(id)
	}
	if err != nil {
		m.fail(w, r, "update", id, err)
		return
	}
	m.respond(w, r, s, q.Messages, "", http.StatusOK)
}

func (m *Merchant) cancel(w http.ResponseWriter, r *http.Request, id string) {
	s := m.load(w, r, id)
	if s == nil {
		return
	}
	if s.Status != StatusCanceled {
		err := m.Store.cancel(id)
		if err != nil {
			m.fail(w, r, "cancel", id, err)
			return
		}
		s.Status = StatusCanceled
		if m.OnCancel != nil {
			m.OnCancel(s)
		}
	}
	m.respond(w, r, s, nil, "", http.StatusOK)
}

func (m *Merchant) complete(w http.ResponseWriter, r *http.Request, id string) {
	in := readBody(w, r)
	if in == nil {
		return
	}
	s := m.load(w, r, id)
	if s == nil {
		return
	}
	switch {
	case s.Status == StatusCompleted:
		m.respond(w, r, s, nil, "", http.StatusOK)
		return
	case !s.open():
		protocolError(w, r, http.StatusConflict, "conflict", "the session is not completable")
		return
	case len(s.LineItems) == 0 || (m.RequireReady && s.Status != StatusReady):
		protocolError(w, r, http.StatusBadRequest, "incomplete", "the session is incomplete: it needs priced line items without errors and buyer.email")
		return
	}
	if m.Requote != nil && !m.unchanged(w, r, s) {
		return
	}
	mandate, err := m.verify(r, s, in)
	if err != nil {
		mandateError(w, r, id, err)
		return
	}
	if m.Prepare != nil {
		if h := m.Prepare(r, s, mandate); h != nil {
			m.halt(w, r, s, h)
			return
		}
	}
	if err := m.Store.claim(id); err != nil {
		m.fail(w, r, "complete", id, err)
		return
	}
	placed, h := m.place(r, s, mandate)
	if h != nil {
		if h.ContinueURL != "" && mandate != nil {
			m.Store.record("", id, "checkout_mandate", mandate.Checkout, "buyer sent to a payment page")
		}
		if err := m.Store.release(id, s.Status); err != nil {
			logger.Error("%v", err)
		}
		if again, err := m.Store.Load(id); err != nil {
			logger.Error("ucp: reload session %s after a stopped completion: %v", id, err)
		} else {
			s = again
		}
		m.halt(w, r, s, h)
		return
	}
	// The order exists from here on: a failed write is reported to the operator
	// and the agent still gets its order.
	if err := m.Store.finalize(id, placed.Ref, mandate, placed.Customer); err != nil {
		logger.Error("%v", err)
	}
	s.Status, s.OrderRef = StatusCompleted, placed.Ref
	if mandate != nil {
		m.Store.record(placed.Ref, id, "checkout_mandate", mandate.Checkout, "order created")
	}
	logger.Info("ucp: session %s completed order=%s ap2=%v", id, placed.Ref, mandate != nil)
	if placed.After != nil {
		placed.After(s)
	}
	jws := m.respond(w, r, s, placed.Messages, "", http.StatusOK)
	if mandate != nil && jws != "" {
		m.Store.record(placed.Ref, id, "merchant_authorization", jws, "order created")
	}
}

// unchanged prices the session once more. When the quote moved it stores the
// new one, answers with it and returns false.
func (m *Merchant) unchanged(w http.ResponseWriter, r *http.Request, s *Session) bool {
	q, err := m.Requote(r, s)
	if err != nil {
		m.fail(w, r, "price", s.ID, err)
		return false
	}
	lines, err := sameJSON(s.LineItems, q.LineItems)
	if err == nil && lines && !q.failed() && q.Currency == s.Currency {
		var totals bool
		if totals, err = sameJSON(s.Totals, q.Totals); err == nil && totals {
			return true
		}
	}
	if err == nil {
		err = m.Store.update(s.ID, s.Buyer, q, "")
	}
	var now *Session
	if err == nil {
		now, err = m.Store.Load(s.ID)
	}
	if err != nil {
		m.fail(w, r, "price", s.ID, err)
		return false
	}
	logger.Warn("ucp: session %s changed since it was priced, completion refused", s.ID)
	m.respond(w, r, now, append(q.Messages, Recoverable("total_changed", "$.totals",
		"The price or availability changed. Review the session and complete it again, with a mandate for the new total if one is used.")), "", http.StatusConflict)
	return false
}

// place turns a panic of the app into a refusal, so the session is released.
func (m *Merchant) place(r *http.Request, s *Session, mandate *Mandate) (p *Placed, h *Halt) {
	defer func() {
		if rec := recover(); rec != nil {
			logger.Error("ucp: session %s: placing the order panicked: %v", s.ID, rec)
			p, h = nil, Refuse(http.StatusInternalServerError, "system_error", "could not create the order")
		}
	}()
	p, h = m.Place(r, s, mandate)
	if h == nil && (p == nil || p.Ref == "") {
		logger.Error("ucp: session %s: the app returned no order", s.ID)
		h = Refuse(http.StatusInternalServerError, "system_error", "could not create the order")
	}
	return p, h
}

func (m *Merchant) halt(w http.ResponseWriter, r *http.Request, s *Session, h *Halt) {
	if h.Code != "" {
		protocolError(w, r, h.Status, h.Code, h.Message)
		return
	}
	m.respond(w, r, s, h.Messages, h.ContinueURL, h.Status)
}

// respond renders, signs and writes a session. It returns the signature, or
// nothing when the answer could not be signed and an error was sent instead.
func (m *Merchant) respond(w http.ResponseWriter, r *http.Request, s *Session, msgs []Message, next string, status int) string {
	obj := m.render(m.base(r), s, msgs)
	if next != "" {
		obj["continue_url"] = next
	}
	wire, jws, err := sign(obj)
	if err != nil {
		logger.Error("ucp: sign session %s status=%s order=%s: %v", s.ID, s.Status, s.OrderRef, err)
		protocolError(w, r, http.StatusInternalServerError, "merchant_authorization_missing", "the response could not be signed")
		return ""
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, wire)
	return jws
}

func protocolError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	logger.Warn("ucp: %s %s refused status=%d code=%s: %s", r.Method, r.URL.Path, status, code, message)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, map[string]any{
		"ucp":      map[string]any{"version": Version, "status": "error"},
		"messages": []Message{{Type: "error", Code: code, Content: message, Severity: "unrecoverable"}},
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		logger.Error("ucp: encode a response: %v", err)
		http.Error(w, `{"ucp":{"status":"error"}}`, http.StatusInternalServerError)
		return
	}
	sum := sha256.Sum256(body)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Digest", "sha-256=:"+base64.StdEncoding.EncodeToString(sum[:])+":")
	w.WriteHeader(status)
	if _, err := w.Write(body); err != nil && !logger.IsClientGone(err) {
		logger.Warn("ucp: write a response status=%d: %v", status, err)
	}
}
