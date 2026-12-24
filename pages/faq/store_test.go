package faq

import (
	"database/sql"
	"errors"
	"net/url"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func testStore(t *testing.T, audiences bool) Store {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	extra := ""
	if audiences {
		extra = ", staff_only INTEGER NOT NULL DEFAULT 0"
	}
	if _, err := db.Exec(`CREATE TABLE support_faq(id INTEGER PRIMARY KEY AUTOINCREMENT, lang TEXT NOT NULL, position INTEGER NOT NULL DEFAULT 0, question TEXT NOT NULL, answer TEXT NOT NULL, enabled INTEGER NOT NULL DEFAULT 1` + extra + `)`); err != nil {
		t.Fatal(err)
	}
	return Store{DB: db, Audiences: audiences}
}

func add(t *testing.T, s Store, lang, q string, staff bool) int64 {
	t.Helper()
	id, err := s.Create(Item{Lang: lang, Question: q, Answer: "a", Enabled: true, StaffOnly: staff})
	if err != nil {
		t.Fatalf("create %s: %v", q, err)
	}
	return id
}

func TestShownPicksLanguageAndAudience(t *testing.T) {
	s := testStore(t, true)
	add(t, s, "de", "de1", false)
	add(t, s, "de", "de2", false)
	add(t, s, "pt", "pt1", false)
	add(t, s, "pt", "staff1", true)
	def := ""
	s.DefaultLang = func() string { return def }
	for _, c := range []struct {
		name, lang, def, first string
		staff                  bool
		n                      int
	}{
		{"own language wins", "pt", "de", "pt1", false, 1},
		{"no entries falls to the default", "fr", "pt", "pt1", false, 1},
		{"no default falls to the first language with entries", "fr", "", "de1", false, 2},
		{"staff entries stay apart", "de", "", "staff1", true, 1},
	} {
		def = c.def
		got, err := s.Shown(c.lang, c.staff)
		if err != nil || len(got) != c.n || got[0].Question != c.first {
			t.Errorf("%s: got %+v err=%v", c.name, got, err)
		}
	}
}

func TestChange(t *testing.T) {
	s := testStore(t, true)
	s.MaxQuestion = 5
	langs := func(l string) bool { return l == "en" }
	form := func(kv ...string) url.Values {
		f := url.Values{}
		for i := 0; i < len(kv); i += 2 {
			f.Add(kv[i], kv[i+1])
		}
		return f
	}
	c, err := s.Change(form("action", "add", "lang", "en", "question", " q ", "answer", "a", "position", "3", "staff_only", "0", "staff_only", "1"), langs)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Find(c.Item.ID)
	if err != nil || got.Question != "q" || got.Position != 3 || !got.Enabled || !got.StaffOnly {
		t.Fatalf("stored %+v err=%v", got, err)
	}
	if _, err := s.Change(form("action", "save", "id", "1", "question", "q2", "answer", "a"), langs); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.Find(1); got.Lang != "en" || got.Question != "q2" || got.Enabled || got.StaffOnly {
		t.Fatalf("saved %+v", got)
	}
	for name, f := range map[string]url.Values{
		"language":      form("action", "add", "lang", "xx", "question", "q", "answer", "a"),
		"long question": form("action", "add", "lang", "en", "question", strings.Repeat("é", 6), "answer", "a"),
		"no answer":     form("action", "add", "lang", "en", "question", "q"),
		"position":      form("action", "add", "lang", "en", "question", "q", "answer", "a", "position", "x"),
		"missing entry": form("action", "save", "id", "99", "question", "q", "answer", "a"),
		"no id":         form("action", "delete"),
		"action":        form("action", "zap", "id", "1", "question", "q", "answer", "a"),
	} {
		if _, err := s.Change(f, langs); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err=%v", name, err)
		}
	}
	if c, err := s.Change(form("action", "save", "delete", "1", "id", "1"), langs); err != nil || c.Action != "delete" {
		t.Fatalf("delete: %+v %v", c, err)
	}
	if _, err := s.Find(1); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("still there: %v", err)
	}
}

func TestStaffOnlyTable(t *testing.T) {
	s := testStore(t, false)
	add(t, s, "en", "q", false)
	if got, err := s.Shown("en", true); err != nil || len(got) != 1 {
		t.Fatalf("a table without audiences is a staff FAQ: %+v %v", got, err)
	}
}
