package helpkit

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/CarlSinclair/csuit-libs/faqsearch"
	"github.com/CarlSinclair/csuit-libs/localemeta"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/redis"
	"github.com/CarlSinclair/csuit-libs/tenantboot"
)

const (
	MaxQueryRunes = 200
	SearchLimit   = 20
)

type Channels struct {
	Email       string
	TelegramURL string
}

func ChannelsFor(lang, domain string) Channels {
	ch := Channels{Email: localemeta.GetOr(lang, "locale_contact_local", "contact") + "@" + domain}
	if b := tenantboot.Current(); b != nil {
		if bot := strings.TrimPrefix(strings.TrimSpace(b.Settings["telegram_bot_username"]), "@"); bot != "" {
			ch.TelegramURL = "tg://resolve?domain=" + url.QueryEscape(bot) + "&start=support"
		}
	}
	return ch
}

func Query(r *http.Request) string {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(q) > MaxQueryRunes {
		q = string([]rune(q)[:MaxQueryRunes])
	}
	return q
}

func WriteEntries(w http.ResponseWriter, r *http.Request, entries []PlatformItem, ids []int64) {
	type out struct {
		ID       int64  `json:"id"`
		Question string `json:"question"`
		Answer   string `json:"answer"`
	}
	list := make([]out, 0, len(entries))
	for i, e := range entries {
		var id int64
		if i < len(ids) {
			id = ids[i]
		}
		list = append(list, out{ID: id, Question: e.Question, Answer: e.Answer})
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(list); err != nil {
		logger.Warn("helpkit: write search response: %v", err)
	}
}

func (s Store) index() faqsearch.Index {
	return faqsearch.Index{Name: redis.Key("idx:faq:staff"), Prefix: redis.Key("faq:staff:"), Client: redis.Client}
}

func entry(f Item) faqsearch.Entry {
	return faqsearch.Entry{ID: f.ID, Lang: f.Lang, Question: f.Question, Answer: f.Answer}
}

func (s Store) sync(f Item) {
	var err error
	if f.Enabled {
		err = s.index().Sync(entry(f))
	} else {
		err = s.index().Remove(f.ID)
	}
	if err != nil {
		logger.Error("helpkit: faq search index not updated id=%d (search falls back to a scan): %v", f.ID, err)
	}
}

func (s Store) unindex(id int64) {
	if err := s.index().Remove(id); err != nil {
		logger.Error("helpkit: faq search index entry not removed id=%d: %v", id, err)
	}
}

func (s Store) Reconcile() error {
	all, err := s.All()
	if err != nil {
		return err
	}
	var entries []faqsearch.Entry
	for _, f := range all {
		if f.Enabled {
			entries = append(entries, entry(f))
		}
	}
	if err := s.index().Reconcile(entries); err != nil {
		return fmt.Errorf("helpkit: reconcile faq search index: %w", err)
	}
	return nil
}

func (s Store) Search(lang, query string, admin bool) ([]Item, error) {
	all, err := s.All()
	if err != nil {
		return nil, err
	}
	view := View(all, lang, admin)
	var enabled []Item
	var entries []faqsearch.Entry
	for _, f := range view {
		if f.Enabled {
			enabled = append(enabled, f)
			entries = append(entries, entry(f))
		}
	}
	byID := map[int64]Item{}
	for _, f := range enabled {
		byID[f.ID] = f
	}
	var out []Item
	for _, e := range s.index().Search(entries, query, faqsearch.Options{Limit: SearchLimit}).Entries {
		if f, ok := byID[e.ID]; ok {
			out = append(out, f)
		}
	}
	return out, nil
}

var ErrLeadInvalid = errors.New("helpkit: a lead needs a name and a phone, handle or email")

type Lead struct {
	Name, Contact, Email, Message string
}

func clean(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func ParseLead(f url.Values) (l Lead, honeypot bool, err error) {
	if strings.TrimSpace(f.Get("website")) != "" {
		return l, true, nil
	}
	l = Lead{Name: clean(f.Get("name"), 100), Contact: clean(f.Get("contact"), 200), Email: clean(f.Get("email"), 200), Message: strings.TrimSpace(f.Get("use_case"))}
	if rs := []rune(l.Message); len(rs) > 3000 {
		l.Message = string(rs[:3000])
	}
	if l.Name == "" || (l.Contact == "" && l.Email == "") {
		return l, false, ErrLeadInvalid
	}
	return l, false, nil
}

func (l Lead) Send(origin string) error {
	chat := logger.GetTelegramChatID()
	if logger.GetTelegramBotToken() == "" || chat == "" {
		return errors.New("helpkit: platform telegram is not configured, lead not delivered")
	}
	text := fmt.Sprintf("New lead from %s /contact\nName: %s\nContact: %s\nEmail: %s\nMessage: %s", origin, l.Name, l.Contact, l.Email, l.Message)
	ok, _, detail := logger.PostTelegram(chat, text, "")
	if !ok {
		return fmt.Errorf("helpkit: lead telegram send failed: %s", detail)
	}
	return nil
}
