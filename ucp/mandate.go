package ucp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/CarlSinclair/csuit-libs/ap2"
	"github.com/CarlSinclair/csuit-libs/logger"
)

// verify checks the mandates of a completion against the session as this
// merchant priced it. It records every outcome as evidence.
func (m *Merchant) verify(r *http.Request, s *Session, in *Request) (*Mandate, error) {
	raw := strings.TrimSpace(in.AP2.CheckoutMandate)
	if raw == "" {
		if !s.AP2 {
			return nil, nil
		}
		m.Store.record("", s.ID, "verify_failure", "", "AP2 negotiated but no checkout_mandate")
		return nil, ap2.ErrMandateRequired
	}
	refuse := func(value, detail string, err error) (*Mandate, error) {
		m.Store.record("", s.ID, "verify_failure", value, detail)
		return nil, err
	}
	opts := ap2.MandateVerifyOpts{
		ExpectedAudience: m.base(r),
		PlatformKeys:     m.platformKeys(r.Context(), r.Header.Get("UCP-Agent")),
		AllowUnpinnedKey: m.AllowUnpinned != nil && m.AllowUnpinned(),
	}
	payment := in.paymentMandate()
	if payment != "" {
		issuer, _, _ := strings.Cut(raw, "~")
		if err := ap2.VerifyPaymentMandate(payment, issuer, opts); err != nil {
			return refuse(payment, "payment_mandate: "+err.Error(), err)
		}
	}
	opts.NonceSeen, opts.RememberNonce = m.Store.nonceSeen, m.Store.rememberNonce
	res, err := ap2.VerifyCheckoutMandate(raw, opts)
	if err != nil {
		return refuse(raw, "checkout_mandate: "+err.Error(), err)
	}
	if err := binds(s, res.Claims); err != nil {
		return refuse(raw, "checkout_mandate: "+err.Error(), err)
	}
	m.Store.record("", s.ID, "checkout_mandate", raw, "verified key_source="+res.KeySource)
	if payment != "" {
		m.Store.record("", s.ID, "payment_mandate", payment, "verified")
	}
	return &Mandate{Checkout: raw, Payment: payment, Claims: res.Claims}, nil
}

// binds checks that the approved checkout is one this merchant signed and that
// it is this session at its present lines and totals. A valid signature on the
// mandate alone says nothing about which purchase was approved.
func binds(s *Session, claims map[string]any) error {
	var approved map[string]any
	for _, k := range []string{"checkout", "cart", "checkout_response"} {
		if v, ok := claims[k].(map[string]any); ok {
			approved = v
			break
		}
	}
	if approved == nil {
		return fmt.Errorf("%w: the mandate embeds no checkout", ap2.ErrMandateScopeMismatch)
	}
	if err := sameTerms(s, approved); err != nil {
		return fmt.Errorf("%w: %v", ap2.ErrMandateScopeMismatch, err)
	}
	signed, _ := approved["ap2"].(map[string]any)
	jws, _ := signed["merchant_authorization"].(string)
	if jws == "" {
		return ap2.ErrMerchantAuthorizationInvalid
	}
	if err := ap2.VerifyMerchantAuthorizationJWS(approved, jws); err != nil {
		logger.Warn("ucp: session %s: the approved checkout does not carry our signature: %v", s.ID, err)
		return ap2.ErrMerchantAuthorizationInvalid
	}
	return nil
}

func sameTerms(s *Session, approved map[string]any) error {
	if id, _ := approved["id"].(string); id != s.ID {
		return fmt.Errorf("checkout id %q is not session %q", id, s.ID)
	}
	if cur, _ := approved["currency"].(string); !strings.EqualFold(cur, s.Currency) {
		return fmt.Errorf("currency %q is not %q", cur, s.Currency)
	}
	if len(s.Totals) == 0 || len(s.LineItems) == 0 {
		return errors.New("the session has nothing to approve")
	}
	for _, f := range []struct {
		name string
		ours any
	}{{"totals", s.Totals}, {"line_items", s.LineItems}} {
		same, err := sameJSON(f.ours, approved[f.name])
		if err != nil {
			return err
		}
		if !same {
			return fmt.Errorf("%s changed since the approval", f.name)
		}
	}
	return nil
}

func sameJSON(a, b any) (bool, error) {
	var out [2]any
	for i, v := range []any{a, b} {
		raw, err := json.Marshal(v)
		if err != nil {
			return false, err
		}
		if err := json.Unmarshal(raw, &out[i]); err != nil {
			return false, err
		}
	}
	return reflect.DeepEqual(out[0], out[1]), nil
}

func mandateError(w http.ResponseWriter, r *http.Request, id string, err error) {
	for _, c := range []struct {
		err    error
		code   string
		status int
	}{
		{ap2.ErrMandateRequired, "mandate_required", http.StatusBadRequest},
		{ap2.ErrMandateInvalidSignature, "mandate_invalid_signature", http.StatusUnauthorized},
		{ap2.ErrMandateExpired, "mandate_expired", http.StatusUnauthorized},
		{ap2.ErrMandateScopeMismatch, "mandate_scope_mismatch", http.StatusForbidden},
		{ap2.ErrMerchantAuthorizationInvalid, "merchant_authorization_invalid", http.StatusUnauthorized},
		{ap2.ErrAgentMissingKey, "agent_missing_key", http.StatusUnauthorized},
		{ap2.ErrMandateMalformed, "mandate_malformed", http.StatusBadRequest},
	} {
		if errors.Is(err, c.err) {
			logger.Warn("ucp: session %s: mandate refused code=%s: %v", id, c.code, err)
			protocolError(w, r, c.status, c.code, "the checkout mandate was refused")
			return
		}
	}
	logger.Error("ucp: session %s: the mandate could not be checked: %v", id, err)
	protocolError(w, r, http.StatusInternalServerError, "system_error", "the mandate could not be checked")
}
