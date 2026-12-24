package auditlog

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// Masked stands in for a secret value in a stored entry.
const Masked = "••••••"

const (
	clipLen     = 600
	clipContext = 40
)

var secretParts = []string{"password", "passwd", "passphrase", "secret", "token", "credential", "private", "preshared", "apikey"}

// urlLogin is the password inside an address such as https://user:pass@host.
var urlLogin = regexp.MustCompile(`(://[^/\s:@]*:)[^/\s@]+@`)

// SecretField reports whether a field name looks like it holds a secret.
func SecretField(key string) bool {
	k := strings.ToLower(key)
	for _, p := range secretParts {
		if strings.Contains(k, p) {
			return true
		}
	}
	return strings.HasSuffix(k, "_key") && !strings.HasSuffix(k, "public_key") && !strings.HasSuffix(k, "publishable_key") && !strings.HasSuffix(k, "plan_key")
}

func normalize(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		logger.Error("auditlog: a snapshot could not be encoded, the change is stored without values: %v", err)
		return nil
	}
	out, _ := decodeObject(string(b))
	return out
}

func empty(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == ""
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}

func maskIn(key string, v any, secret func(string) bool) any {
	if _, isBool := v.(bool); !isBool && !empty(v) && (SecretField(key) || (secret != nil && secret(key))) {
		return Masked
	}
	switch t := v.(type) {
	case string:
		return urlLogin.ReplaceAllString(t, "${1}"+Masked+"@")
	case map[string]any:
		for k := range t {
			t[k] = maskIn(k, t[k], secret)
		}
	case []any:
		for i := range t {
			t[i] = maskIn("", t[i], secret)
		}
	}
	return v
}

// clipPair shortens two long texts to the part where they differ.
func clipPair(a, b string) (string, string) {
	x, y := []rune(a), []rune(b)
	if len(x) <= clipLen && len(y) <= clipLen {
		return a, b
	}
	n := 0
	for n < len(x) && n < len(y) && x[n] == y[n] {
		n++
	}
	from := max(n-clipContext, 0)
	cut := func(r []rune) string {
		out := r[min(from, len(r)):]
		tail := ""
		if len(out) > clipLen {
			out, tail = out[:clipLen], "…"
		}
		s := string(out) + tail
		if from > 0 {
			s = "…" + s
		}
		return s
	}
	return cut(x), cut(y)
}

// Diff keeps the fields that differ between two snapshots of a record, with
// secrets masked and long texts cut to the part that changed. A nil before is
// a new record, a nil after a removed one. secret names more secret fields
// than SecretField knows; it may be nil.
func Diff(before, after map[string]any, secret func(key string) bool) (map[string]any, map[string]any) {
	before, after = normalize(before), normalize(after)
	b, a := map[string]any{}, map[string]any{}
	for _, k := range sortedKeys(before, after) {
		from, to := before[k], after[k]
		if empty(from) && empty(to) {
			continue
		}
		if fj, tj := EncodeDetails(k, from), EncodeDetails(k, to); fj == tj {
			continue
		}
		from, to = maskIn(k, from, secret), maskIn(k, to, secret)
		fs, okF := from.(string)
		ts, okT := to.(string)
		if (okF || from == nil) && (okT || to == nil) {
			fs, ts = clipPair(fs, ts)
			if okF {
				from = fs
			}
			if okT {
				to = ts
			}
		}
		if from != nil {
			b[k] = from
		}
		if to != nil {
			a[k] = to
		}
	}
	return b, a
}

// Snap reads the current state of a record as named fields; nil when the
// record does not exist.
type Snap func(ctx context.Context) (map[string]any, error)

func cell(v any) any {
	switch t := v.(type) {
	case []byte:
		return string(t)
	case time.Time:
		return t.UTC().Format(time.RFC3339)
	}
	return v
}

// Queryer is a *sql.DB or a *sql.Tx.
type Queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// ReadRow returns the first row of a query as named fields, nil without one.
func ReadRow(ctx context.Context, db Queryer, query string, args ...any) (map[string]any, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("audit snapshot: %w", err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("audit snapshot columns: %w", err)
	}
	if !rows.Next() {
		return nil, rows.Err()
	}
	vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return nil, fmt.Errorf("audit snapshot scan: %w", err)
	}
	out := make(map[string]any, len(cols))
	for i, c := range cols {
		out[c] = cell(vals[i])
	}
	return out, rows.Err()
}

// RowSnap is a Snap over ReadRow.
func RowSnap(db Queryer, query string, args ...any) Snap {
	return func(ctx context.Context) (map[string]any, error) { return ReadRow(ctx, db, query, args...) }
}

type watched struct {
	what   string
	snap   Snap
	before map[string]any
}

// trail collects the records a request is changing.
type trail struct {
	mu    sync.Mutex
	items []watched
	// seen and unread tell a request that changed nothing from one whose
	// changes are not known.
	seen, unread bool
}

type trailKey struct{}

func trailOf(r *http.Request) *trail {
	if r == nil {
		return nil
	}
	t, _ := r.Context().Value(trailKey{}).(*trail)
	return t
}

// Middleware lets the handlers of a request report the records they change with
// Observe; the entry the request stores then carries the values before and
// after.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, WithTrail(r))
	})
}

// WithTrail is Middleware for a caller that stores the entry itself: the
// handlers get the returned request, Changes then reads what they changed.
func WithTrail(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), trailKey{}, &trail{}))
}

// Changes returns the values before and after of the records a request
// observed. known is false when no record was observed or one could not be
// read, so empty values do not mean that nothing changed.
func Changes(r *http.Request, secret func(key string) bool) (before, after map[string]any, known bool) {
	t := trailOf(r)
	if t == nil {
		return nil, nil, false
	}
	before, after = t.drain(r, secret)
	t.mu.Lock()
	defer t.mu.Unlock()
	return before, after, t.seen && !t.unread
}

// Observe reads the state of a record before a handler changes it. The state
// after is read when the entry is stored, so snap must read live data. It does
// nothing outside Middleware. A failed read is logged and leaves the entry
// without values: it must not stop the action.
func Observe(r *http.Request, what string, snap Snap) {
	t := trailOf(r)
	if t == nil {
		return
	}
	before, err := snap(context.WithoutCancel(r.Context()))
	if err != nil {
		t.mu.Lock()
		t.unread = true
		t.mu.Unlock()
		logger.Error("auditlog: %s not read before the change, the entry will have no values: %v", what, err)
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.seen = true
	t.items = append(t.items, watched{what: what, snap: snap, before: normalize(before)})
}

// drain returns what changed in the observed records and forgets them.
func (t *trail) drain(r *http.Request, secret func(key string) bool) (before, after map[string]any) {
	t.mu.Lock()
	items := t.items
	t.items = nil
	t.mu.Unlock()
	before, after = map[string]any{}, map[string]any{}
	for _, w := range items {
		now, err := w.snap(context.WithoutCancel(r.Context()))
		if err != nil {
			logger.Error("auditlog: %s not read after the change, the entry will have no values: %v", w.what, err)
			t.mu.Lock()
			t.unread = true
			t.mu.Unlock()
			continue
		}
		b, a := Diff(w.before, now, secret)
		for k, v := range b {
			before[k] = v
		}
		for k, v := range a {
			after[k] = v
		}
	}
	return before, after
}
