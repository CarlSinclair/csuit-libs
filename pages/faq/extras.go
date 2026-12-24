package faq

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/CarlSinclair/csuit-libs/localemeta"
	"github.com/CarlSinclair/csuit-libs/logger"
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

func WriteEntries(w http.ResponseWriter, r *http.Request, entries []PlatformItem) {
	type out struct {
		ID       int64  `json:"id"`
		Question string `json:"question"`
		Answer   string `json:"answer"`
	}
	list := make([]out, 0, len(entries))
	for _, e := range entries {
		list = append(list, out{ID: e.ID, Question: e.Question, Answer: e.Answer})
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(list); err != nil && !logger.IsClientGone(err) {
		logger.Warn("faq: write search response: %v", err)
	}
}

var ErrLeadInvalid = errors.New("faq: a lead needs a name and a phone, handle or email")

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
		return errors.New("faq: platform telegram is not configured, lead not delivered")
	}
	text := fmt.Sprintf("New lead from %s /contact\nName: %s\nContact: %s\nEmail: %s\nMessage: %s", origin, l.Name, l.Contact, l.Email, l.Message)
	ok, _, detail := logger.PostTelegram(chat, text, "")
	if !ok {
		return fmt.Errorf("faq: lead telegram send failed: %s", detail)
	}
	return nil
}
