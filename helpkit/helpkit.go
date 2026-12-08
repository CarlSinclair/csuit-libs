package helpkit

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/tenantboot"
)

const (
	MaxQuestion = 300
	MaxAnswer   = 4000
)

var ErrInvalid = errors.New("helpkit: question and answer are required and must fit the limits")

type Item struct {
	ID       int64
	Lang     string
	Position int
	Question string
	Answer   string
	Enabled  bool
}

type PlatformItem struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

type Store struct {
	DB *sql.DB
}

func (s Store) All() ([]Item, error) {
	rows, err := s.DB.Query(`SELECT id,lang,position,question,answer,enabled FROM support_faq ORDER BY lang,position,id`)
	if err != nil {
		return nil, fmt.Errorf("helpkit: list faq: %w", err)
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var f Item
		var en int
		if err := rows.Scan(&f.ID, &f.Lang, &f.Position, &f.Question, &f.Answer, &en); err != nil {
			return nil, fmt.Errorf("helpkit: scan faq: %w", err)
		}
		f.Enabled = en != 0
		out = append(out, f)
	}
	return out, rows.Err()
}

func View(all []Item, lang string, admin bool) []Item {
	byLang := map[string][]Item{}
	var present []string
	for _, f := range all {
		if !admin && !f.Enabled {
			continue
		}
		if _, seen := byLang[f.Lang]; !seen {
			present = append(present, f.Lang)
		}
		byLang[f.Lang] = append(byLang[f.Lang], f)
	}
	if admin {
		return byLang[lang]
	}
	for _, l := range append([]string{lang, "en"}, present...) {
		if len(byLang[l]) > 0 {
			return byLang[l]
		}
	}
	return nil
}

func Fields(f url.Values) (question, answer string, position int, enabled bool, err error) {
	question, answer = strings.TrimSpace(f.Get("question")), strings.TrimSpace(f.Get("answer"))
	if question == "" || answer == "" || utf8.RuneCountInString(question) > MaxQuestion || utf8.RuneCountInString(answer) > MaxAnswer {
		return "", "", 0, false, ErrInvalid
	}
	position, _ = strconv.Atoi(f.Get("position"))
	return question, answer, position, f.Get("enabled") == "1", nil
}

func (s Store) Add(lang string, f url.Values) error {
	q, a, pos, _, err := Fields(f)
	if err != nil {
		return err
	}
	res, err := s.DB.Exec(`INSERT INTO support_faq(lang,position,question,answer,enabled) VALUES(?,?,?,?,1)`, lang, pos, q, a)
	if err != nil {
		return fmt.Errorf("helpkit: add faq lang=%q: %w", lang, err)
	}
	id, _ := res.LastInsertId()
	s.sync(Item{ID: id, Lang: lang, Position: pos, Question: q, Answer: a, Enabled: true})
	return nil
}

func (s Store) Update(id int64, f url.Values) error {
	q, a, pos, en, err := Fields(f)
	if err != nil {
		return err
	}
	e := 0
	if en {
		e = 1
	}
	res, err := s.DB.Exec(`UPDATE support_faq SET position=?,question=?,answer=?,enabled=? WHERE id=?`, pos, q, a, e, id)
	if err != nil {
		return fmt.Errorf("helpkit: update faq id=%d: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("helpkit: update faq id=%d: no such entry", id)
	}
	var lang string
	if err := s.DB.QueryRow(`SELECT lang FROM support_faq WHERE id=?`, id).Scan(&lang); err != nil {
		logger.Error("helpkit: faq lang lookup for index id=%d: %v", id, err)
		return nil
	}
	s.sync(Item{ID: id, Lang: lang, Position: pos, Question: q, Answer: a, Enabled: en})
	return nil
}

func (s Store) Delete(id int64) error {
	if _, err := s.DB.Exec(`DELETE FROM support_faq WHERE id=?`, id); err != nil {
		return fmt.Errorf("helpkit: delete faq id=%d: %w", id, err)
	}
	s.unindex(id)
	return nil
}

func Platform(app, lang, query string) ([]PlatformItem, error) {
	var resp struct {
		OK      bool           `json:"ok"`
		Error   string         `json:"error"`
		Entries []PlatformItem `json:"entries"`
	}
	if err := tenantboot.PostJSON(tenantboot.SocketPath(app), "/self/faq", map[string]string{"lang": lang, "q": query}, &resp); err != nil {
		return nil, fmt.Errorf("helpkit: platform faq: %w", err)
	}
	if !resp.OK {
		return nil, fmt.Errorf("helpkit: controller refused the platform faq request: %s", resp.Error)
	}
	return resp.Entries, nil
}
