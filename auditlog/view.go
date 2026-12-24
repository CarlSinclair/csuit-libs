package auditlog

import (
	"encoding/json"
	"html/template"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/CarlSinclair/csuit-libs/exportkit"
	"github.com/CarlSinclair/csuit-libs/logger"
)

// Line is one labelled value in the details modal, optionally a link.
type Line struct {
	Label string
	Value string
	Link  string
	// Changed marks a before and after pair; Old or New is empty when the field
	// was not set on that side. Value holds both as text.
	Changed  bool
	Old, New string
}

// Row is one rendered audit entry.
type Row struct {
	ID       int64
	ISO      string
	Fallback string
	User     string
	UserLink string
	Action   string
	Link     string
	Location string
	Agent    string
	Lines    []Line
	Buttons  template.HTML
}

type View struct {
	Rows []Row
	// Entries are the stored records behind Rows, for a product that draws the
	// page itself.
	Entries    []Entry
	Total      int
	Page       int
	Filter     Filter
	DateFrom   string
	DateTo     string
	FilterUser string
	Users      []Option
	Actions    []Option
	// Entities and Entity are the record filter, when the product offers one.
	Entities []Option
	Entity   string
	// Only is set while the "only these actions" button is on; OnlyURL turns it
	// the other way.
	Only        bool
	OnlyURL     string
	HasLocation bool
	HasUsers    bool
	Applied     bool
	Prev        string
	Next        string
	Base        string
	Err         bool
}

// PageOptions is how a product plugs its own wording, routes and record labels
// into the shared page.
const exportLimit = 10000

type PageOptions struct {
	// Base is the page path, used for the filter form and paging links.
	Base string
	// PerPage defaults to 50.
	PerPage int
	// T returns the translation of a key, or the key or "" when unknown.
	T func(key string) string
	// Location sets the day boundaries of the date filters (default UTC).
	Location *time.Location
	// UserLabel names a user whose row has no name (for example deleted).
	UserLabel func(id int64) string
	// UserLink is the admin page of a user, when there is one.
	UserLink func(id int64) string
	// EntityLink is the page of the record an entry touched, when there is one.
	EntityLink func(e Entry) string
	// Line lets a product label or link one detail value; return false to use
	// the default handling.
	Line func(e Entry, key, value string) (Line, bool)
	// Money formats the value of a detail whose key ends in _cents.
	Money func(cents int64) string
	// Icon returns the sprite href of an icon name ("search").
	Icon func(name string) string
	// Within limits the whole page, its filter lists and its export to the
	// entries this viewer may see.
	Within Filter
	// Entities offers a filter by record (sites, for example), labelled
	// EntityLabel.
	Entities    []Option
	EntityLabel string
	// OnlyActions adds a button, labelled OnlyLabel, that hides every other
	// action.
	OnlyActions []string
	OnlyLabel   string
	// Details rewrites the stored details of an entry into the JSON object the
	// page explains, for actions a product stores in its own form.
	Details func(e Entry) string
	// Buttons are extra controls of one entry (view, restore).
	Buttons func(e Entry) template.HTML
}

func (o PageOptions) tr(key, fallback string) string {
	if o.T == nil {
		return fallback
	}
	v := o.T(key)
	if v == "" || v == key {
		return fallback
	}
	return v
}

func (o PageOptions) perPage() int {
	if o.PerPage > 0 {
		return o.PerPage
	}
	return 50
}

func (o PageOptions) loc() *time.Location {
	if o.Location != nil {
		return o.Location
	}
	return time.UTC
}

// HumanizeKey turns "course_id" into "Course Id".
func HumanizeKey(k string) string {
	parts := strings.FieldsFunc(k, func(r rune) bool { return r == '_' || r == '-' || r == '.' })
	for i, p := range parts {
		r := []rune(p)
		if len(r) > 0 {
			r[0] = unicode.ToUpper(r[0])
			parts[i] = string(r)
		}
	}
	return strings.Join(parts, " ")
}

// ActionLabel is the translated name of an action: the product's own
// "audit.action.X", then the shared "auditlog.action.X", then a readable form.
func (o PageOptions) ActionLabel(action string) string {
	if v := o.tr("audit.action."+action, ""); v != "" {
		return v
	}
	// Sign-in and account entries carry an "auth." prefix in some products.
	action = strings.TrimPrefix(action, "auth.")
	if v := o.tr("auditlog.action."+strings.ReplaceAll(action, ".", "_"), ""); v != "" {
		return v
	}
	return HumanizeKey(action)
}

func parseDay(v string, loc *time.Location, nextDay bool) time.Time {
	t, err := time.ParseInLocation("2006-01-02", v, loc)
	if err != nil {
		return time.Time{}
	}
	if nextDay {
		t = t.AddDate(0, 0, 1)
	}
	return t
}

func (o PageOptions) filterFrom(r *http.Request) (Filter, string, string) {
	q := r.URL.Query()
	f := Filter{
		Action:       strings.TrimSpace(q.Get("action")),
		ResourceType: strings.TrimSpace(q.Get("resource")),
		Q:            strings.TrimSpace(q.Get("q")),
	}
	if len(f.Q) > 100 {
		f.Q = f.Q[:100]
	}
	from, to := strings.TrimSpace(q.Get("date_from")), strings.TrimSpace(q.Get("date_to"))
	f.From, f.To = parseDay(from, o.loc(), false), parseDay(to, o.loc(), true)
	f.UserID, _ = strconv.ParseInt(q.Get("user_id"), 10, 64)
	f.ID, _ = strconv.ParseInt(q.Get("id"), 10, 64)
	f.ScopeID, _ = strconv.ParseInt(q.Get("scope"), 10, 64)
	if v := strings.TrimSpace(q.Get("entity")); v != "" && len(o.Entities) > 0 {
		f.Entities = []string{v}
	}
	if o.onlyOn(r) {
		f.Actions = o.OnlyActions
	}
	f.Within = &o.Within
	return f, from, to
}

func (o PageOptions) onlyOn(r *http.Request) bool {
	return len(o.OnlyActions) > 0 && r.URL.Query().Get("only") == "1"
}

func filterQuery(r *http.Request, skip string) string {
	q := r.URL.Query()
	var parts []string
	for _, k := range []string{"date_from", "date_to", "user_id", "action", "resource", "scope", "id", "entity", "only", "q"} {
		if k == skip {
			continue
		}
		if v := strings.TrimSpace(q.Get(k)); v != "" {
			parts = append(parts, k+"="+url.QueryEscape(v))
		}
	}
	return strings.Join(parts, "&")
}

// Page reads the filters of a request and builds everything the page shows.
// Failures are logged and flagged on the view (Err) so the product can show
// its error banner while the page still renders what it could load.
func (l *Log) Page(r *http.Request, o PageOptions) View {
	ctx := r.Context()
	f, from, to := o.filterFrom(r)
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	per := o.perPage()
	v := View{Page: page, Filter: f, DateFrom: from, DateTo: to, FilterUser: strconv.FormatInt(f.UserID, 10), Base: o.Base}
	v.Applied = !f.From.IsZero() || !f.To.IsZero() || f.ID > 0 || f.UserID > 0 || f.Action != "" || f.ScopeID > 0 || f.Q != "" || len(f.Actions) > 0 || len(f.Entities) > 0
	v.HasLocation, v.HasUsers = has(l.c.Location), o.Within.UserID == 0
	v.Entities, v.Only = o.Entities, o.onlyOn(r)
	if len(f.Entities) > 0 {
		v.Entity = f.Entities[0]
	}
	fail := func(err error) {
		logger.Error("auditlog page %s: %v", o.Base, err)
		v.Err = true
	}
	entries, total, err := l.List(ctx, f, per, (page-1)*per)
	if err != nil {
		fail(err)
	}
	v.Total, v.Entries = total, entries
	v.Rows = make([]Row, 0, len(entries))
	for _, e := range entries {
		v.Rows = append(v.Rows, o.row(e))
	}
	if users, err := l.Users(ctx, o.Within); err != nil {
		fail(err)
	} else {
		v.Users = users
	}
	if acts, err := l.Actions(ctx, o.Within); err != nil {
		fail(err)
	} else {
		for _, a := range acts {
			v.Actions = append(v.Actions, Option{Value: a, Label: o.ActionLabel(a)})
		}
		sort.Slice(v.Actions, func(i, j int) bool { return v.Actions[i].Label < v.Actions[j].Label })
	}
	base := o.Base + "?"
	if len(o.OnlyActions) > 0 {
		q := filterQuery(r, "only")
		if !v.Only {
			q = strings.TrimPrefix(q+"&only=1", "&")
		}
		v.OnlyURL = o.Base + "?" + q
	}
	fq := filterQuery(r, "")
	if fq != "" {
		base += fq + "&"
	}
	if page > 1 {
		v.Prev = base + "page=" + strconv.Itoa(page-1)
	}
	if page*per < total {
		v.Next = base + "page=" + strconv.Itoa(page+1)
	}
	return v
}

func (o PageOptions) row(e Entry) Row {
	user := e.UserLabel
	if user == "" {
		switch {
		case e.UserID <= 0 && e.Details["api_key"] != "":
			user = o.tr("auditlog.key.api_key", "API key") + ": " + e.Details["api_key"]
		case e.UserID <= 0:
			user = o.tr("auditlog.system", "System")
		case o.UserLabel != nil:
			user = o.UserLabel(e.UserID)
		}
		if user == "" {
			user = o.tr("auditlog.deleted_user", "Deleted user")
		}
	}
	row := Row{ID: e.ID, User: user, Action: o.ActionLabel(e.Action), Location: e.Location, Agent: e.UserAgent, Lines: o.lines(e)}
	if !e.At.IsZero() {
		row.ISO = e.At.Format(time.RFC3339)
		row.Fallback = e.At.In(o.loc()).Format("2006-01-02 15:04")
	}
	if o.UserLink != nil && e.UserID > 0 {
		row.UserLink = o.UserLink(e.UserID)
	}
	if o.EntityLink != nil {
		row.Link = o.EntityLink(e)
	}
	if o.Buttons != nil {
		row.Buttons = o.Buttons(e)
	}
	return row
}

func (o PageOptions) lines(e Entry) []Line {
	h := Humanizer{
		Label: func(k string) string { return o.tr("audit.key."+k, o.tr("auditlog.key."+k, "")) },
		Money: o.Money,
		Yes:   o.tr("auditlog.yes", "Yes"),
		No:    o.tr("auditlog.no", "No"),
	}
	if o.Line != nil {
		h.Line = func(k, v string) (Line, bool) { return o.Line(e, k, v) }
	}
	raw := e.RawDetails
	if o.Details != nil {
		raw = o.Details(e)
	}
	out := h.Lines(raw)
	for i := range out {
		if out[i].Label == "" {
			out[i].Label = h.label("message")
		}
	}
	return out
}

// ServeExport writes the filtered trail (up to 10000 rows) in the format the
// request asks for.
func (l *Log) ServeExport(w http.ResponseWriter, r *http.Request, o PageOptions) {
	f, _, _ := o.filterFrom(r)
	entries, _, err := l.List(r.Context(), f, exportLimit, 0)
	if err != nil {
		logger.Error("auditlog export: %v", err)
		http.Error(w, "export failed", http.StatusInternalServerError)
		return
	}
	rows := make([][]string, 0, len(entries))
	for _, e := range entries {
		row := o.row(e)
		if o.Details != nil {
			e.Details = parseDetails(o.Details(e))
		}
		raw, mErr := json.Marshal(e.Details)
		if mErr != nil {
			logger.Error("auditlog export: details of entry %d: %v", e.ID, mErr)
		}
		rows = append(rows, []string{row.ISO, row.User, row.Action, e.ResourceType, e.EntityID, e.Location, string(raw)})
	}
	title := o.tr("auditlog.title", "Audit log")
	model := exportkit.NewTable(title, time.Now().In(o.loc()).Format("2006-01-02_15-04-05"), []string{
		o.tr("auditlog.when", "When"), o.tr("auditlog.user", "User"), o.tr("auditlog.action", "Action"),
		o.tr("auditlog.resource", "Resource"), o.tr("auditlog.entity", "Record"),
		o.tr("auditlog.location", "Location"), o.tr("auditlog.details", "Details"),
	}, rows)
	model.FilePrefix = "audit"
	model.EmptyLabel = o.tr("auditlog.empty", "No activity recorded yet.")
	model.AssetVersion = logger.CurrentVersion()
	format := exportkit.ParseFormat(r.URL.Query().Get("format"), exportkit.FormatCSV)
	w.Header().Set("Cache-Control", "no-store, private")
	if err := exportkit.Write(w, format, model); err != nil {
		logger.Error("auditlog export: write interrupted format=%s rows=%d: %v", format, len(rows), err)
	}
}
