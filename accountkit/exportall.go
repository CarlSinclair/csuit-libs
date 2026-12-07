package accountkit

import (
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/secretbox"
)

// ExportOptions describes one person's complete data export. Every table that
// carries the person's id, and every table reachable from those through a
// foreign key, is exported whole-row with encrypted-at-rest values opened first.
type ExportOptions struct {
	DB      *sql.DB
	Dialect string // "mysql" or "sqlite"
	UserID  int64

	// UserTable and UserColumn default to "users" and "user_id".
	UserTable  string
	UserColumn string

	// Open decrypts a sealed value for one purpose label.
	Open func(purpose, stored string) (string, error)
	// Purposes are the labels tried, in order, for every sealed value, after
	// the empty (shared) label.
	Purposes []string
	// HintPrefixes add prefix+key labels for a row's setting_key/key column.
	HintPrefixes []string
	// RowPurposes returns labels that depend on the row (a per-user or per-bot
	// label), given the table and the row's raw column values.
	RowPurposes func(table string, row map[string]any) []string

	// Extra seeds further roots for data keyed by something other than the
	// person's id (an account id, say). Tables reachable from them through
	// foreign keys are followed as well. Where uses a single "?".
	Extra []ExtraRoot

	// Scopes add a column every table is filtered on when it has it, for
	// ownership by something other than the person (an account id).
	Scopes []Scope

	// Sensitive opens sealed values. Without it every sealed value is
	// withheld, so a person who is not an admin never receives secrets.
	Sensitive bool
	// Business also exports every table that is not tied to the person, whole
	// (the product's configuration and shared records). Sessions, tokens and
	// caches are always left out, plus BusinessSkip.
	Business     bool
	BusinessSkip []string
	// AdminNotice adds a note that the sensitive and business data are only in
	// the export taken from inside the product.
	AdminNotice bool

	// MaxRowsPerTable bounds one table (default 200000).
	MaxRowsPerTable int
}

// Scope filters every table that has Column to rows where Column equals Arg.
type Scope struct {
	Column string
	Arg    any
}

// ExtraRoot is one additional starting table for ExportAll.
type ExtraRoot struct {
	Table string
	Where string
	Arg   any
}

type fkEdge struct{ childTable, childCol, parentTable, parentCol string }

type tableFilter struct {
	where string
	args  []any
}

// ExportAll returns {"tables": {name: [rows]}, "warnings": [...]} for one
// person. A value that cannot be decrypted is reported in warnings and the
// export fails loudly only when the schema itself cannot be read.
func ExportAll(ctx context.Context, o ExportOptions) (map[string]any, error) {
	if o.UserTable == "" {
		o.UserTable = "users"
	}
	if o.UserColumn == "" {
		o.UserColumn = "user_id"
	}
	if o.MaxRowsPerTable <= 0 {
		o.MaxRowsPerTable = 200000
	}
	cols, edges, err := readSchema(ctx, o)
	if err != nil {
		return nil, fmt.Errorf("reading the schema: %w", err)
	}
	if _, ok := cols[o.UserTable]; !ok {
		return nil, fmt.Errorf("table %q not found", o.UserTable)
	}

	filters := map[string]tableFilter{
		o.UserTable: {where: q(o, "id") + " = ?", args: []any{o.UserID}},
	}
	for _, x := range o.Extra {
		if _, ok := cols[x.Table]; !ok {
			return nil, fmt.Errorf("extra root table %q not found", x.Table)
		}
		filters[x.Table] = tableFilter{where: x.Where, args: []any{x.Arg}}
	}
	names := make([]string, 0, len(cols))
	for t := range cols {
		names = append(names, t)
	}
	sort.Strings(names)
	for _, t := range names {
		if t == o.UserTable {
			continue
		}
		for _, c := range cols[t] {
			if c == o.UserColumn {
				filters[t] = tableFilter{where: q(o, c) + " = ?", args: []any{o.UserID}}
				break
			}
		}
	}
	for _, t := range names {
		if _, done := filters[t]; done {
			continue
		}
		for _, sc := range o.Scopes {
			found := false
			for _, c := range cols[t] {
				if c == sc.Column {
					filters[t] = tableFilter{where: q(o, c) + " = ?", args: []any{sc.Arg}}
					found = true
					break
				}
			}
			if found {
				break
			}
		}
	}
	email := ""
	for _, c := range cols[o.UserTable] {
		if c == "email" {
			if err := o.DB.QueryRowContext(ctx, "SELECT "+q(o, "email")+" FROM "+q(o, o.UserTable)+" WHERE "+q(o, "id")+" = ?", o.UserID).Scan(&email); err != nil && err != sql.ErrNoRows {
				return nil, fmt.Errorf("reading the account email: %w", err)
			}
		}
	}
	if email != "" {
		for _, t := range names {
			if _, done := filters[t]; done {
				continue
			}
			for _, c := range cols[t] {
				if c == "email" || c == "customer_email" || c == "user_email" || c == "payer_email" {
					filters[t] = tableFilter{where: "lower(" + q(o, c) + ") = lower(?)", args: []any{email}}
					break
				}
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, e := range edges {
			if _, done := filters[e.childTable]; done {
				continue
			}
			parent, ok := filters[e.parentTable]
			if !ok {
				continue
			}
			filters[e.childTable] = tableFilter{
				where: fmt.Sprintf("%s IN (SELECT %s FROM %s WHERE %s)", q(o, e.childCol), q(o, e.parentCol), q(o, e.parentTable), parent.where),
				args:  parent.args,
			}
			changed = true
		}
	}

	if o.Business {
		for _, t := range names {
			if _, done := filters[t]; done || skipBusinessTable(t, o.BusinessSkip) {
				continue
			}
			filters[t] = tableFilter{where: "1 = 1"}
		}
	}

	out := map[string]any{}
	var warnings []string
	tables := map[string]any{}
	keys := make([]string, 0, len(filters))
	for t := range filters {
		keys = append(keys, t)
	}
	sort.Strings(keys)
	for _, t := range keys {
		f := filters[t]
		rows, w, err := readRows(ctx, o, t, f)
		warnings = append(warnings, w...)
		if err != nil {
			logger.Error("account export: table %s for account %d failed: %v", t, o.UserID, err)
			return nil, fmt.Errorf("exporting %s: %w", t, err)
		}
		if len(rows) > 0 {
			tables[t] = rows
		}
	}
	kept := warnings[:0]
	for _, w := range warnings {
		if !strings.HasSuffix(w, ": withheld") {
			kept = append(kept, w)
		}
	}
	warnings = kept
	if o.AdminNotice {
		warnings = append(warnings, AdminNoticeText)
	}
	out["tables"] = tables
	out["warnings"] = warnings
	return out, nil
}

var businessSkipParts = []string{"session", "token", "csrf", "rate_limit", "ratelimit", "cache", "queue", "migration", "schema_", "login_attempt", "otp", "recovery_code"}

func skipBusinessTable(t string, extra []string) bool {
	lt := strings.ToLower(t)
	for _, p := range businessSkipParts {
		if strings.Contains(lt, p) {
			return true
		}
	}
	for _, x := range extra {
		if lt == strings.ToLower(x) {
			return true
		}
	}
	return false
}

func q(o ExportOptions, ident string) string {
	if o.Dialect == "mysql" {
		return "`" + strings.ReplaceAll(ident, "`", "``") + "`"
	}
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

func readSchema(ctx context.Context, o ExportOptions) (map[string][]string, []fkEdge, error) {
	cols := map[string][]string{}
	var edges []fkEdge
	if o.Dialect == "mysql" {
		rs, err := o.DB.QueryContext(ctx, `SELECT c.table_name, c.column_name FROM information_schema.columns c
			JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name
			WHERE c.table_schema = DATABASE() AND t.table_type = 'BASE TABLE' ORDER BY c.table_name, c.ordinal_position`)
		if err != nil {
			return nil, nil, err
		}
		for rs.Next() {
			var t, c string
			if err := rs.Scan(&t, &c); err != nil {
				rs.Close()
				return nil, nil, err
			}
			cols[t] = append(cols[t], c)
		}
		if err := rs.Err(); err != nil {
			rs.Close()
			return nil, nil, err
		}
		rs.Close()
		fs, err := o.DB.QueryContext(ctx, `SELECT table_name, column_name, referenced_table_name, referenced_column_name
			FROM information_schema.key_column_usage WHERE table_schema = DATABASE() AND referenced_table_name IS NOT NULL`)
		if err != nil {
			return nil, nil, err
		}
		defer fs.Close()
		for fs.Next() {
			var e fkEdge
			if err := fs.Scan(&e.childTable, &e.childCol, &e.parentTable, &e.parentCol); err != nil {
				return nil, nil, err
			}
			edges = append(edges, e)
		}
		return cols, edges, fs.Err()
	}

	ts, err := o.DB.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, nil, err
	}
	var names []string
	for ts.Next() {
		var n string
		if err := ts.Scan(&n); err != nil {
			ts.Close()
			return nil, nil, err
		}
		names = append(names, n)
	}
	if err := ts.Err(); err != nil {
		ts.Close()
		return nil, nil, err
	}
	ts.Close()
	for _, n := range names {
		cs, err := o.DB.QueryContext(ctx, `SELECT name FROM pragma_table_info(?)`, n)
		if err != nil {
			return nil, nil, err
		}
		for cs.Next() {
			var c string
			if err := cs.Scan(&c); err != nil {
				cs.Close()
				return nil, nil, err
			}
			cols[n] = append(cols[n], c)
		}
		if err := cs.Err(); err != nil {
			cs.Close()
			return nil, nil, err
		}
		cs.Close()
		fs, err := o.DB.QueryContext(ctx, `SELECT "from", "table", COALESCE("to", 'id') FROM pragma_foreign_key_list(?)`, n)
		if err != nil {
			return nil, nil, err
		}
		for fs.Next() {
			e := fkEdge{childTable: n}
			if err := fs.Scan(&e.childCol, &e.parentTable, &e.parentCol); err != nil {
				fs.Close()
				return nil, nil, err
			}
			edges = append(edges, e)
		}
		if err := fs.Err(); err != nil {
			fs.Close()
			return nil, nil, err
		}
		fs.Close()
	}
	return cols, edges, nil
}

func readRows(ctx context.Context, o ExportOptions, table string, f tableFilter) ([]map[string]any, []string, error) {
	rs, err := o.DB.QueryContext(ctx, fmt.Sprintf("SELECT * FROM %s WHERE %s LIMIT %d", q(o, table), f.where, o.MaxRowsPerTable), f.args...)
	if err != nil {
		return nil, nil, err
	}
	defer rs.Close()
	names, err := rs.Columns()
	if err != nil {
		return nil, nil, err
	}
	var out []map[string]any
	var warnings []string
	for rs.Next() {
		vals := make([]any, len(names))
		ptrs := make([]any, len(names))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rs.Scan(ptrs...); err != nil {
			return nil, warnings, err
		}
		row := make(map[string]any, len(names))
		var rowLabels []string
		if o.RowPurposes != nil {
			raw := make(map[string]any, len(names))
			for i, n := range names {
				if b, ok := vals[i].([]byte); ok {
					raw[n] = string(b)
				} else {
					raw[n] = vals[i]
				}
			}
			rowLabels = o.RowPurposes(table, raw)
		}
		var keyHint string
		for i, n := range names {
			if n == "setting_key" || n == "key" {
				if b, ok := vals[i].([]byte); ok {
					keyHint = string(b)
				} else if str, ok := vals[i].(string); ok {
					keyHint = str
				}
			}
		}
		for i, n := range names {
			v, w := exportValue(o, vals[i], keyHint, rowLabels)
			if w != "" {
				warnings = append(warnings, fmt.Sprintf("%s.%s: %s", table, n, w))
			}
			row[n] = v
		}
		out = append(out, row)
	}
	return out, warnings, rs.Err()
}

func exportValue(o ExportOptions, v any, keyHint string, rowLabels []string) (any, string) {
	switch x := v.(type) {
	case nil:
		return nil, ""
	case []byte:
		if utf8.Valid(x) {
			return openSealed(o, string(x), keyHint, rowLabels)
		}
		return "base64:" + base64.StdEncoding.EncodeToString(x), ""
	case string:
		return openSealed(o, x, keyHint, rowLabels)
	case time.Time:
		return x.UTC().Format(time.RFC3339), ""
	default:
		return x, ""
	}
}

func openSealed(o ExportOptions, s, keyHint string, rowLabels []string) (any, string) {
	if !strings.HasPrefix(s, secretbox.PrefixV1) && !strings.HasPrefix(s, secretbox.PrefixV2) {
		return s, ""
	}
	if !o.Sensitive {
		return "withheld", "withheld"
	}
	if o.Open == nil {
		return s, "sealed value left sealed (no decryptor)"
	}
	candidates := append([]string{""}, rowLabels...)
	candidates = append(candidates, o.Purposes...)
	if keyHint != "" {
		for _, p := range o.HintPrefixes {
			candidates = append(candidates, p+keyHint)
		}
	}
	for _, p := range candidates {
		if plain, err := o.Open(p, s); err == nil {
			return plain, ""
		}
	}
	logger.Error("account export: a sealed value for account %d could not be opened with any known purpose", o.UserID)
	return s, "sealed value could not be decrypted, exported sealed"
}

// ExportScope is what one export may contain.
type ExportScope struct {
	Sensitive bool
	Business  bool
	Notice    bool
}

// AdminNoticeText is what an admin's central export says about what it leaves out.
const AdminNoticeText = "Sensitive and business data are not part of this export. Download your data from inside this product, as an admin, to get them."

// ScopeFor derives the scope from the signed-in person and the submitted form.
// Sealed values are included for an admin only, and business-wide data only
// when that admin also switched "include all business data" on.
func ScopeFor(ctx context.Context, s Subject) ExportScope {
	sc := ExportScope{Sensitive: s.Admin, Notice: !s.Admin && s.AdminElsewhere}
	if s.Admin && s.BusinessAdmin {
		in := Input(ctx)["business"]
		sc.Business = in == "1" || in == "true" || in == "on"
	}
	return sc
}

// Apply copies the scope into the options of an export.
func (sc ExportScope) Apply(o ExportOptions) ExportOptions {
	o.Sensitive = sc.Sensitive
	o.Business = sc.Business
	o.AdminNotice = sc.Notice
	return o
}
