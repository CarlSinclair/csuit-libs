package faq

import (
	"embed"
	"encoding/json"
	"strings"
	"sync"

	"github.com/CarlSinclair/csuit-libs/logger"
)

//go:embed locales/*.json
var stringsFS embed.FS

var (
	stringsOnce sync.Once
	catalogs    map[string]map[string]string
)

func loadStrings() {
	catalogs = map[string]map[string]string{}
	entries, err := stringsFS.ReadDir("locales")
	if err != nil {
		logger.Error("faq: reading shared strings failed: %v", err)
		return
	}
	for _, e := range entries {
		b, err := stringsFS.ReadFile("locales/" + e.Name())
		if err != nil {
			logger.Error("faq: reading %s failed: %v", e.Name(), err)
			continue
		}
		var m map[string]string
		if err := json.Unmarshal(b, &m); err != nil {
			logger.Error("faq: parsing %s failed: %v", e.Name(), err)
			continue
		}
		catalogs[strings.TrimSuffix(e.Name(), ".json")] = m
	}
}

func T(lang, key string) string {
	stringsOnce.Do(loadStrings)
	lang = strings.ToLower(lang)
	if i := strings.IndexAny(lang, "-_"); i > 0 {
		lang = lang[:i]
	}
	if v := catalogs[lang][key]; v != "" {
		return v
	}
	if v := catalogs["en"][key]; v != "" {
		return v
	}
	return key
}

func SharedStrings(lang string) map[string]string {
	stringsOnce.Do(loadStrings)
	out := map[string]string{}
	for k, v := range catalogs["en"] {
		out[k] = v
	}
	for k, v := range catalogs[lang] {
		out[k] = v
	}
	return out
}
