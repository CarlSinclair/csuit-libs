package faq

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/CarlSinclair/csuit-libs/faqsearch"
	"github.com/CarlSinclair/csuit-libs/pages"
	"github.com/CarlSinclair/csuit-libs/redis"
)

// Store is an app's support_faq table and its search index. The zero options
// describe a staff-only FAQ.
type Store struct {
	DB *sql.DB
	// Audiences is set where the table has a staff_only column, so public and
	// staff entries live side by side. Each audience has its own index.
	Audiences bool
	// DefaultLang is tried after the reader's language and before English.
	DefaultLang func() string
	// MaxQuestion and MaxAnswer replace the package limits, for a FAQ that a
	// Telegram bot also sends.
	MaxQuestion, MaxAnswer int
	// Stamp is set where created_at and updated_at are plain columns the app fills.
	Stamp func() string
	// IndexName replaces the per-audience index name.
	IndexName string
	// Unindexed is set where nothing searches the FAQ.
	Unindexed bool
}

func (s Store) cols() string {
	if s.Audiences {
		return `id,lang,position,question,answer,enabled,staff_only`
	}
	return `id,lang,position,question,answer,enabled`
}

func (s Store) scan(row interface{ Scan(...any) error }) (Item, error) {
	f := Item{StaffOnly: true}
	dest := []any{&f.ID, &f.Lang, &f.Position, &f.Question, &f.Answer, &f.Enabled}
	if s.Audiences {
		dest = append(dest, &f.StaffOnly)
	}
	err := row.Scan(dest...)
	return f, err
}

func (s Store) All() ([]Item, error) { return s.List("") }

// List is every entry in lang, or in every language when lang is empty, in the
// order the operator set.
func (s Store) List(lang string) ([]Item, error) {
	rows, err := s.DB.Query(`SELECT `+s.cols()+` FROM support_faq WHERE (?='' OR lang=?) ORDER BY lang,position,id`, lang, lang)
	if err != nil {
		return nil, fmt.Errorf("faq: list faq lang=%q: %w", lang, err)
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		f, err := s.scan(rows)
		if err != nil {
			return nil, fmt.Errorf("faq: scan faq: %w", err)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("faq: list faq lang=%q: %w", lang, err)
	}
	return out, nil
}

// Find returns one entry; the error wraps sql.ErrNoRows when there is none.
func (s Store) Find(id int64) (Item, error) {
	f, err := s.scan(s.DB.QueryRow(`SELECT `+s.cols()+` FROM support_faq WHERE id=?`, id))
	if err != nil {
		return Item{}, fmt.Errorf("faq: load faq id=%d: %w", id, err)
	}
	return f, nil
}

// Shown is the FAQ a reader sees: the enabled entries of one audience, in the
// reader's language or the nearest one that has any.
func (s Store) Shown(lang string, staff bool) ([]Item, error) {
	all, err := s.List("")
	if err != nil {
		return nil, err
	}
	return s.pick(all, lang, staff), nil
}

func (s Store) pick(all []Item, lang string, staff bool) []Item {
	byLang := map[string][]Item{}
	var present []string
	for _, f := range all {
		if !f.Enabled || f.StaffOnly != staff {
			continue
		}
		if _, seen := byLang[f.Lang]; !seen {
			present = append(present, f.Lang)
		}
		byLang[f.Lang] = append(byLang[f.Lang], f)
	}
	order := append([]string{lang}, kin(lang, present)...)
	if s.DefaultLang != nil {
		order = append(order, s.DefaultLang())
	}
	for _, l := range append(append(order, "en"), present...) {
		if len(byLang[l]) > 0 {
			return byLang[l]
		}
	}
	return nil
}

func (s Store) valid(f Item) bool {
	maxQ, maxA := s.MaxQuestion, s.MaxAnswer
	if maxQ <= 0 {
		maxQ = MaxQuestion
	}
	if maxA <= 0 {
		maxA = MaxAnswer
	}
	return f.Question != "" && f.Answer != "" && utf8.RuneCountInString(f.Question) <= maxQ && utf8.RuneCountInString(f.Answer) <= maxA
}

// Create stores a new entry and returns its id. An error wrapping
// faqsearch.ErrIndex means it was stored and only the search index is behind.
func (s Store) Create(f Item) (int64, error) {
	if !s.valid(f) || f.Lang == "" {
		return 0, ErrInvalid
	}
	cols, marks, args := `lang,position,question,answer,enabled`, `?,?,?,?,?`, []any{f.Lang, f.Position, f.Question, f.Answer, f.Enabled}
	if s.Audiences {
		cols, marks, args = cols+`,staff_only`, marks+`,?`, append(args, f.StaffOnly)
	} else {
		f.StaffOnly = true
	}
	if s.Stamp != nil {
		now := s.Stamp()
		cols, marks, args = cols+`,created_at,updated_at`, marks+`,?,?`, append(args, now, now)
	}
	res, err := s.DB.Exec(`INSERT INTO support_faq(`+cols+`) VALUES(`+marks+`)`, args...)
	if err != nil {
		return 0, fmt.Errorf("faq: add faq lang=%q: %w", f.Lang, err)
	}
	if f.ID, err = res.LastInsertId(); err != nil {
		return 0, fmt.Errorf("faq: new faq lang=%q has no id: %w: %v", f.Lang, faqsearch.ErrIndex, err)
	}
	return f.ID, s.sync(f)
}

// Save stores a changed entry; an empty Lang keeps the one it has. Errors are
// as for Create, and wrap sql.ErrNoRows when the entry is gone.
func (s Store) Save(f Item) error {
	if !s.valid(f) {
		return ErrInvalid
	}
	old, err := s.Find(f.ID)
	if err != nil {
		return err
	}
	if f.Lang == "" {
		f.Lang = old.Lang
	}
	set, args := `lang=?,position=?,question=?,answer=?,enabled=?`, []any{f.Lang, f.Position, f.Question, f.Answer, f.Enabled}
	if s.Audiences {
		set, args = set+`,staff_only=?`, append(args, f.StaffOnly)
	} else {
		f.StaffOnly = true
	}
	if s.Stamp != nil {
		set, args = set+`,updated_at=?`, append(args, s.Stamp())
	}
	if _, err := s.DB.Exec(`UPDATE support_faq SET `+set+` WHERE id=?`, append(args, f.ID)...); err != nil {
		return fmt.Errorf("faq: save faq id=%d: %w", f.ID, err)
	}
	return s.sync(f)
}

func (s Store) Remove(id int64) error {
	if _, err := s.DB.Exec(`DELETE FROM support_faq WHERE id=?`, id); err != nil {
		return fmt.Errorf("faq: delete faq id=%d: %w", id, err)
	}
	return s.sync(Item{ID: id})
}

// Change is what an operator's form did.
type Change struct {
	Action string // "add", "save" or "delete"
	Item   Item
}

// Change applies an operator's form: action add, save or delete, where save with
// delete=1 also deletes. A new entry is enabled unless the form says otherwise. langOK, when given,
// decides which languages may be stored. ErrInvalid means the form was refused.
func (s Store) Change(f url.Values, langOK func(string) bool) (Change, error) {
	c := Change{Action: f.Get("action")}
	var err error
	if raw := strings.TrimSpace(f.Get("id")); raw != "" {
		if c.Item.ID, err = strconv.ParseInt(raw, 10, 64); err != nil {
			return c, fmt.Errorf("%w: id %q", ErrInvalid, raw)
		}
	}
	if c.Action == "save" && f.Get("delete") == "1" {
		c.Action = "delete"
	}
	if c.Action != "add" && c.Item.ID <= 0 {
		return c, fmt.Errorf("%w: no entry given for action %q", ErrInvalid, c.Action)
	}
	if c.Action == "delete" {
		return c, s.Remove(c.Item.ID)
	}
	if raw := strings.TrimSpace(f.Get("position")); raw != "" {
		if c.Item.Position, err = strconv.Atoi(raw); err != nil {
			return c, fmt.Errorf("%w: position %q", ErrInvalid, raw)
		}
	}
	c.Item.Lang, _ = pages.NormalizeLang(f.Get("lang"))
	c.Item.Question, c.Item.Answer = strings.TrimSpace(f.Get("question")), strings.TrimSpace(f.Get("answer"))
	c.Item.Enabled, c.Item.StaffOnly = on(f, "enabled"), on(f, "staff_only")
	if langOK != nil && !(c.Item.Lang == "" && c.Action == "save") && !langOK(c.Item.Lang) {
		return c, fmt.Errorf("%w: language %q", ErrInvalid, c.Item.Lang)
	}
	switch c.Action {
	case "add":
		if _, given := f["enabled"]; !given {
			c.Item.Enabled = true
		}
		c.Item.ID, err = s.Create(c.Item)
	case "save":
		if err = s.Save(c.Item); errors.Is(err, sql.ErrNoRows) {
			err = fmt.Errorf("%w: %v", ErrInvalid, err)
		}
	default:
		err = fmt.Errorf("%w: action %q", ErrInvalid, c.Action)
	}
	return c, err
}

// on reads a checkbox that may come with a hidden fallback field.
func on(f url.Values, name string) bool {
	for _, v := range f[name] {
		if strings.TrimSpace(v) == "1" {
			return true
		}
	}
	return false
}

// Index is the search index of one audience.
func (s Store) Index(staff bool) faqsearch.Index {
	name, prefix := s.IndexName, s.IndexName
	if name == "" {
		scope := "pub"
		if staff {
			scope = "staff"
		}
		name, prefix = "faq:"+scope, "faq:"+scope
	}
	return faqsearch.Index{Name: redis.Key("idx:" + name), Prefix: redis.Key(prefix + ":"), Client: redis.Client}
}

func (s Store) audiences() []bool {
	if s.Unindexed {
		return nil
	}
	if s.Audiences {
		return []bool{false, true}
	}
	return []bool{true}
}

func entry(f Item) faqsearch.Entry {
	return faqsearch.Entry{ID: f.ID, Lang: f.Lang, Question: f.Question, Answer: f.Answer}
}

// sync makes the index agree with one stored entry: it is indexed for its own
// audience when enabled and removed everywhere else.
func (s Store) sync(f Item) error {
	var errs []error
	for _, staff := range s.audiences() {
		var err error
		if f.Enabled && f.StaffOnly == staff {
			err = s.Index(staff).Sync(entry(f))
		} else {
			err = s.Index(staff).Remove(f.ID)
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("faq: faq id=%d stored: %w: %v", f.ID, faqsearch.ErrIndex, err)
	}
	return nil
}

// Reconcile makes the index hold exactly the enabled entries, touching only
// those that are missing, changed or gone. Apps run it daily.
func (s Store) Reconcile() error {
	if redis.Client() == nil {
		return nil
	}
	all, err := s.List("")
	if err != nil {
		return err
	}
	var errs []error
	for _, staff := range s.audiences() {
		var entries []faqsearch.Entry
		for _, f := range all {
			if f.Enabled && f.StaffOnly == staff {
				entries = append(entries, entry(f))
			}
		}
		if err := s.Index(staff).Reconcile(entries); err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("faq: reconcile faq search index: %w", err)
	}
	return nil
}

// Search ranks what Shown returns against what someone typed.
func (s Store) Search(lang, query string, staff bool, opts faqsearch.Options) ([]Item, error) {
	view, err := s.Shown(lang, staff)
	if err != nil {
		return nil, err
	}
	entries := make([]faqsearch.Entry, 0, len(view))
	byID := make(map[int64]Item, len(view))
	for _, f := range view {
		entries = append(entries, entry(f))
		byID[f.ID] = f
	}
	var out []Item
	for _, e := range s.Index(staff).Search(entries, query, opts).Entries {
		if f, ok := byID[e.ID]; ok {
			out = append(out, f)
		}
	}
	return out, nil
}

// Entries is what a page shows of a list of items.
func Entries(items []Item) []PlatformItem {
	out := make([]PlatformItem, 0, len(items))
	for _, f := range items {
		out = append(out, PlatformItem{ID: f.ID, Question: f.Question, Answer: f.Answer})
	}
	return out
}
