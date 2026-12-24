package faq

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/auditlog"
	"github.com/CarlSinclair/csuit-libs/faqsearch"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/redis"
	"github.com/CarlSinclair/csuit-libs/tenantboot"
)

func (s Store) Apply(op, lang string, r *http.Request) (kind, key string) {
	f := r.PostForm
	f.Set("action", op)
	if op == "edit" {
		f.Set("action", "save")
	}
	if op == "add" {
		f.Set("lang", lang)
	}
	var id int64
	if op != "add" {
		id, _ = strconv.ParseInt(strings.TrimSpace(f.Get("id")), 10, 64)
	}
	auditlog.Observe(r, "faq entry", func(ctx context.Context) (map[string]any, error) {
		return auditlog.ReadRow(ctx, s.DB, `SELECT lang,position,question,answer,enabled FROM support_faq WHERE id=?`, id)
	})
	c, err := s.Change(f, nil)
	if op == "add" {
		id = c.Item.ID
	}
	switch {
	case err == nil:
		return "success", "saved"
	case errors.Is(err, faqsearch.ErrIndex):
		logger.Error("faq: faq %s id=%d stored, search falls back to a scan until the next reconcile: %v", op, c.Item.ID, err)
		return "success", "saved"
	case errors.Is(err, ErrInvalid):
		logger.Warn("faq: faq %s id=%d refused loc=%s: %v", op, c.Item.ID, logger.LocationFromRequest(r), err)
		return "error", "faq_invalid"
	}
	logger.Error("faq: faq %s id=%d: %v", op, c.Item.ID, err)
	return "error", "err_generic"
}

// ServeSearch searches the staff FAQ.
func (s Store) ServeSearch(w http.ResponseWriter, r *http.Request, lang string) {
	s.serveSearch(w, r, lang, true)
}

// ServePublicSearch searches the entries anyone may see.
func (s Store) ServePublicSearch(w http.ResponseWriter, r *http.Request, lang string) {
	s.serveSearch(w, r, lang, false)
}

func (s Store) serveSearch(w http.ResponseWriter, r *http.Request, lang string, staff bool) {
	if r.Method != http.MethodGet {
		http.Error(w, "method_not_allowed", http.StatusMethodNotAllowed)
		return
	}
	q := Query(r)
	items, err := s.Search(lang, q, staff, faqsearch.Options{Limit: SearchLimit})
	if err != nil {
		logger.Error("faq: faq search staff=%t lang=%q query_len=%d: %v", staff, lang, len(q), err)
		http.Error(w, "faq_search_failed", http.StatusInternalServerError)
		return
	}
	WriteEntries(w, r, Entries(items))
}

func ServePlatformSearch(w http.ResponseWriter, r *http.Request, app, lang string) {
	ServePlatformSearchAt(w, r, tenantboot.SocketPath(app), lang)
}

func ServePlatformSearchAt(w http.ResponseWriter, r *http.Request, socketPath, lang string) {
	if r.Method != http.MethodGet {
		http.Error(w, "method_not_allowed", http.StatusMethodNotAllowed)
		return
	}
	q := Query(r)
	entries, err := PlatformAt(socketPath, lang, q)
	if err != nil {
		logger.Error("faq: platform faq search socket=%s lang=%q query_len=%d: %v", socketPath, lang, len(q), err)
		http.Error(w, "faq_search_failed", http.StatusBadGateway)
		return
	}
	WriteEntries(w, r, entries)
}

func SubmitLead(w http.ResponseWriter, r *http.Request, app, clientIP string) (kind, key string) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		logger.Warn("faq: contact form unreadable app=%s loc=%s: %v", app, logger.LocationFromRequest(r), err)
		return "error", "contact_invalid"
	}
	lead, honeypot, err := ParseLead(r.PostForm)
	if honeypot {
		logger.Warn("faq: contact honeypot filled app=%s loc=%s", app, logger.LocationFromRequest(r))
		return "success", "contact_sent"
	}
	if err != nil {
		return "error", "contact_invalid"
	}
	if ok, _, rerr := redis.Allow("contact:"+clientIP, 4, time.Hour); rerr != nil {
		logger.Error("faq: contact rate limiter unavailable app=%s: %v", app, rerr)
	} else if !ok {
		logger.Warn("faq: contact rate limit hit app=%s loc=%s", app, logger.LocationFromRequest(r))
		return "error", "err_too_many"
	}
	if err := lead.Send(app); err != nil {
		logger.Error("faq: contact lead not delivered app=%s name=%q: %v", app, lead.Name, err)
		return "error", "contact_failed"
	}
	logger.Info("faq: contact lead delivered app=%s name=%q", app, lead.Name)
	return "success", "contact_sent"
}
