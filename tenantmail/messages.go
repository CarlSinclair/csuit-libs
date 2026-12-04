package tenantmail

import (
	"embed"
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	"github.com/CarlSinclair/csuit-libs/logger"
)

//go:embed locales/*.json
var localeFS embed.FS

var (
	catOnce  sync.Once
	catalogs map[string]map[string]string
)

func loadCatalogs() {
	catalogs = map[string]map[string]string{}
	entries, err := localeFS.ReadDir("locales")
	if err != nil {
		logger.Error("tenantmail: reading mail catalogs failed: %v", err)
		return
	}
	for _, e := range entries {
		b, err := localeFS.ReadFile("locales/" + e.Name())
		if err != nil {
			logger.Error("tenantmail: reading %s failed: %v", e.Name(), err)
			continue
		}
		var m map[string]string
		if err := json.Unmarshal(b, &m); err != nil {
			logger.Error("tenantmail: parsing %s failed: %v", e.Name(), err)
			continue
		}
		catalogs[strings.TrimSuffix(e.Name(), ".json")] = m
	}
}

func baseCode(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(raw, "_", "-")))
	if i := strings.IndexAny(raw, "-;,"); i > 0 {
		raw = raw[:i]
	}
	return raw
}

func Lang(raw string) string {
	catOnce.Do(loadCatalogs)
	if _, ok := catalogs[baseCode(raw)]; ok {
		return baseCode(raw)
	}
	return "en"
}

func SupportedLang(raw string) (string, bool) {
	catOnce.Do(loadCatalogs)
	c := baseCode(raw)
	_, ok := catalogs[c]
	return c, ok
}

func LangFromRequest(r *http.Request) string {
	if c, ok := SupportedLang(r.Header.Get("X-CS-Lang")); ok {
		return c
	}
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		if c, ok := SupportedLang(part); ok {
			return c
		}
	}
	return "en"
}

func Text(lang, key string, vars map[string]string) string {
	catOnce.Do(loadCatalogs)
	s, ok := catalogs[Lang(lang)][key]
	if !ok {
		s, ok = catalogs["en"][key]
	}
	if !ok {
		logger.Error("tenantmail: no wording for %q", key)
		return key
	}
	for k, v := range vars {
		s = strings.ReplaceAll(s, "{"+k+"}", v)
	}
	return s
}

func (s *Sender) SendKey(to, lang, id string, vars map[string]string, link string) error {
	v := map[string]string{"brand": s.Brand}
	for k, x := range vars {
		v[k] = x
	}
	m := Mail{To: to, Lang: Lang(lang), Subject: Text(lang, id+".subject", v), Title: Text(lang, id+".title", v), Body: Text(lang, id+".body", v), Link: link}
	if link != "" {
		m.Button = Text(lang, id+".button", v)
	}
	return s.Send(m)
}
