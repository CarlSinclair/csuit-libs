package acctauth

import (
	"embed"
	"encoding/json"
	"strings"
	"sync"

	"github.com/CarlSinclair/csuit-libs/logger"
)

//go:embed locales/*.json
var localeFS embed.FS

var (
	stringsOnce sync.Once
	catalogs    = map[string]map[string]string{}
)

func loadStrings() {
	entries, err := localeFS.ReadDir("locales")
	if err != nil {
		logger.Error("acctauth: locales unreadable: %v", err)
		return
	}
	for _, e := range entries {
		raw, err := localeFS.ReadFile("locales/" + e.Name())
		if err != nil {
			logger.Error("acctauth: locale %s unreadable: %v", e.Name(), err)
			continue
		}
		m := map[string]string{}
		if err := json.Unmarshal(raw, &m); err != nil {
			logger.Error("acctauth: locale %s invalid: %v", e.Name(), err)
			continue
		}
		catalogs[strings.TrimSuffix(e.Name(), ".json")] = m
	}
}

func SharedStrings(lang string) map[string]string {
	stringsOnce.Do(loadStrings)
	lang = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(lang, "_", "-")))
	if i := strings.Index(lang, "-"); i > 0 {
		lang = lang[:i]
	}
	if m, ok := catalogs[lang]; ok {
		return m
	}
	return catalogs["en"]
}
