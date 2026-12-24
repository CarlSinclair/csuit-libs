package ucp

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/CarlSinclair/csuit-libs/logger"
)

var (
	ErrUnknown = errors.New("ucp: unknown checkout session")
	// ErrState reports that the session is no longer in a state that allows
	// the change.
	ErrState = errors.New("ucp: the session can no longer be changed")
)

type DB interface {
	Exec(query string, args ...any) (sql.Result, error)
	QueryRow(query string, args ...any) *sql.Row
}

// Store keeps sessions in the app's ucp_checkout_sessions table. The names are
// constants of the app, never input.
type Store struct {
	DB          DB
	OrderColumn string
	Extra       []string

	EventTable, EventOrder, EventSession string
}

type Session struct {
	ID, Status, Currency string
	LineItems, Totals    []map[string]any
	Buyer                map[string]any
	AP2                  bool
	Customer             int64
	OrderRef             string
	Extra                map[string]string
}

func (s *Session) BuyerField(key string) string {
	v, _ := s.Buyer[key].(string)
	return strings.TrimSpace(v)
}

func (s *Session) Email() string { return s.BuyerField("email") }

// Name is the buyer's name from whichever of the usual fields was sent.
func (s *Session) Name() string {
	for _, k := range []string{"name", "full_name"} {
		if v := s.BuyerField(k); v != "" {
			return v
		}
	}
	return strings.TrimSpace(s.BuyerField("first_name") + " " + s.BuyerField("last_name"))
}

func (s *Session) open() bool { return s.Status == StatusIncomplete || s.Status == StatusReady }

func statusFor(buyer map[string]any, q *Quote) string {
	email, _ := buyer["email"].(string)
	if len(q.LineItems) == 0 || strings.TrimSpace(email) == "" || q.failed() {
		return StatusIncomplete
	}
	return StatusReady
}

func column(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("ucp: encode a session field: %w", err)
	}
	switch string(raw) {
	case "null", "{}", "[]":
		return nil, nil
	}
	return string(raw), nil
}

func orNull(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func (st *Store) quoteColumns(buyer map[string]any, q *Quote) (cols []string, args []any, err error) {
	cols, args = []string{"status", "currency"}, []any{statusFor(buyer, q), q.Currency}
	for _, f := range []struct {
		name string
		v    any
	}{{"buyer_json", buyer}, {"line_items_json", q.LineItems}, {"totals_json", q.Totals}} {
		v, err := column(f.v)
		if err != nil {
			return nil, nil, err
		}
		cols, args = append(cols, f.name), append(args, v)
	}
	used := 0
	for _, name := range st.Extra {
		if v, ok := q.Extra[name]; ok {
			cols, args, used = append(cols, name), append(args, v), used+1
		}
	}
	if used != len(q.Extra) {
		return nil, nil, fmt.Errorf("ucp: the quote sets a column the store does not declare: %v", q.Extra)
	}
	return cols, args, nil
}

func (st *Store) create(in *Request, q *Quote, customer int64, idem, requestID string) (string, error) {
	id := "chk_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	cols, args, err := st.quoteColumns(in.Buyer, q)
	if err != nil {
		return "", err
	}
	var owner any
	if customer > 0 {
		owner = customer
	}
	cols = append(cols, "id", "ap2_negotiated", "customer_user_id", "idempotency_key", "request_id")
	args = append(args, id, in.negotiates(), owner, orNull(idem), orNull(requestID))
	if _, err := st.DB.Exec(`INSERT INTO ucp_checkout_sessions (`+strings.Join(cols, ", ")+`) VALUES (?`+strings.Repeat(", ?", len(cols)-1)+`)`, args...); err != nil {
		return "", fmt.Errorf("ucp: store session %s: %w", id, err)
	}
	return id, nil
}

func (st *Store) Load(id string) (*Session, error) {
	s := &Session{Extra: map[string]string{}}
	var buyer, lines, totals, ref sql.NullString
	var customer sql.NullInt64
	extra := make([]sql.NullString, len(st.Extra))
	cols := append([]string{"id", "status", "currency", "buyer_json", "line_items_json", "totals_json", "ap2_negotiated", "customer_user_id", st.OrderColumn}, st.Extra...)
	dst := []any{&s.ID, &s.Status, &s.Currency, &buyer, &lines, &totals, &s.AP2, &customer, &ref}
	for i := range extra {
		dst = append(dst, &extra[i])
	}
	err := st.DB.QueryRow(`SELECT `+strings.Join(cols, ", ")+` FROM ucp_checkout_sessions WHERE id = ?`, strings.TrimSpace(id)).Scan(dst...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnknown
	}
	if err != nil {
		return nil, fmt.Errorf("ucp: load session %q: %w", id, err)
	}
	for _, f := range []struct {
		name string
		raw  sql.NullString
		dst  any
	}{{"buyer", buyer, &s.Buyer}, {"line items", lines, &s.LineItems}, {"totals", totals, &s.Totals}} {
		if strings.TrimSpace(f.raw.String) == "" {
			continue
		}
		if err := json.Unmarshal([]byte(f.raw.String), f.dst); err != nil {
			return nil, fmt.Errorf("ucp: stored %s of session %s: %w", f.name, s.ID, err)
		}
	}
	s.Customer, s.OrderRef = customer.Int64, ref.String
	for i, name := range st.Extra {
		s.Extra[name] = extra[i].String
	}
	return s, nil
}

func (st *Store) byIdempotencyKey(key string) (*Session, error) {
	var id string
	err := st.DB.QueryRow(`SELECT id FROM ucp_checkout_sessions WHERE idempotency_key = ? ORDER BY created_at DESC LIMIT 1`, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("ucp: look up an idempotency key: %w", err)
	}
	return st.Load(id)
}

// change updates an open session and fails with ErrState when it is not open.
func (st *Store) change(id string, cols []string, args []any) error {
	args = append(args, id, StatusIncomplete, StatusReady)
	res, err := st.DB.Exec(`UPDATE ucp_checkout_sessions SET `+strings.Join(cols, " = ?, ")+` = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ? AND status IN (?, ?)`, args...)
	if err != nil {
		return fmt.Errorf("ucp: update session %s: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("ucp: update session %s: %w", id, err)
	}
	if n == 1 {
		return nil
	}
	// MySQL also reports 0 when the new values equal the old ones.
	s, err := st.Load(id)
	if err != nil {
		return err
	}
	if !s.open() {
		return ErrState
	}
	return nil
}

func (st *Store) update(id string, buyer map[string]any, q *Quote, requestID string) error {
	cols, args, err := st.quoteColumns(buyer, q)
	if err != nil {
		return err
	}
	if v := orNull(requestID); v != nil {
		cols, args = append(cols, "request_id"), append(args, v)
	}
	return st.change(id, cols, args)
}

// Set writes some of the app's own columns, whatever the session's status.
func (st *Store) Set(id string, extra map[string]any) error {
	var cols []string
	var args []any
	for _, name := range st.Extra {
		if v, ok := extra[name]; ok {
			cols, args = append(cols, name+" = ?"), append(args, v)
		}
	}
	if len(cols) == 0 || len(cols) != len(extra) {
		return fmt.Errorf("ucp: session %s: unknown columns in %v", id, extra)
	}
	if _, err := st.DB.Exec(`UPDATE ucp_checkout_sessions SET `+strings.Join(cols, ", ")+`, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, append(args, id)...); err != nil {
		return fmt.Errorf("ucp: update session %s: %w", id, err)
	}
	return nil
}

func (st *Store) cancel(id string) error {
	return st.change(id, []string{"status"}, []any{StatusCanceled})
}

// claim lets one completion through at a time.
func (st *Store) claim(id string) error {
	res, err := st.DB.Exec(`UPDATE ucp_checkout_sessions SET status = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ? AND status IN (?, ?)`, StatusCompleting, id, StatusIncomplete, StatusReady)
	if err != nil {
		return fmt.Errorf("ucp: claim session %s: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("ucp: claim session %s: %w", id, err)
	}
	if n != 1 {
		return ErrState
	}
	return nil
}

func (st *Store) release(id, status string) error {
	if _, err := st.DB.Exec(`UPDATE ucp_checkout_sessions SET status = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ? AND status = ?`, status, id, StatusCompleting); err != nil {
		return fmt.Errorf("ucp: release session %s: %w", id, err)
	}
	return nil
}

func (st *Store) finalize(id, ref string, m *Mandate, customer int64) error {
	cols, args := []string{"status = ?", st.OrderColumn + " = ?"}, []any{StatusCompleted, ref}
	if m != nil {
		cols, args = append(cols, "checkout_mandate = ?", "payment_mandate = ?"), append(args, orNull(m.Checkout), orNull(m.Payment))
	}
	if customer > 0 {
		cols, args = append(cols, "customer_user_id = ?"), append(args, customer)
	}
	if _, err := st.DB.Exec(`UPDATE ucp_checkout_sessions SET `+strings.Join(cols, ", ")+`, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, append(args, id)...); err != nil {
		return fmt.Errorf("ucp: finalize session %s order %s: %w", id, ref, err)
	}
	return nil
}

func (st *Store) nonceSeen(nonce string) (bool, error) {
	var n int
	err := st.DB.QueryRow(`SELECT COUNT(*) FROM ucp_seen_nonces WHERE nonce = ?`, nonce).Scan(&n)
	return n > 0, err
}

// rememberNonce fails on a duplicate, so of two copies of a mandate sent at the
// same moment only one passes.
func (st *Store) rememberNonce(nonce string) error {
	if _, err := st.DB.Exec(`INSERT INTO ucp_seen_nonces (nonce) VALUES (?)`, nonce); err != nil {
		return err
	}
	if _, err := st.DB.Exec(`DELETE FROM ucp_seen_nonces WHERE created_at < ?`, time.Now().UTC().AddDate(0, 0, -2).Format("2006-01-02 15:04:05")); err != nil {
		logger.Error("ucp: prune old nonces: %v", err)
	}
	return nil
}

const maxEvidence = 60000

// record appends one row of dispute evidence.
func (st *Store) record(orderRef, sessionID, kind, value, detail string) {
	if len(value) > maxEvidence {
		value = value[:maxEvidence]
	}
	if _, err := st.DB.Exec(`INSERT INTO `+st.EventTable+` (`+st.EventOrder+`, `+st.EventSession+`, kind, value, detail) VALUES (?, ?, ?, ?, ?)`, orderRef, sessionID, kind, value, detail); err != nil {
		logger.Error("ucp: record evidence session=%s order=%s kind=%s: %v", sessionID, orderRef, kind, err)
	}
}
