package account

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
		logger.Error("account: locales unreadable: %v", err)
		return
	}
	for _, e := range entries {
		raw, err := localeFS.ReadFile("locales/" + e.Name())
		if err != nil {
			logger.Error("account: locale %s unreadable: %v", e.Name(), err)
			continue
		}
		m := map[string]string{}
		if err := json.Unmarshal(raw, &m); err != nil {
			logger.Error("account: locale %s invalid: %v", e.Name(), err)
			continue
		}
		catalogs[strings.TrimSuffix(e.Name(), ".json")] = m
	}
}

// Strings returns the shared wording as a source for i18nkit.MergeShared, with
// {brand} and {slug} replaced by the platform name and id prefix the product passes in.
func Strings(brandName, slug string) func(lang string) map[string]string {
	return func(lang string) map[string]string {
		stringsOnce.Do(loadStrings)
		lang = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(lang, "_", "-")))
		if i := strings.Index(lang, "-"); i > 0 {
			lang = lang[:i]
		}
		m, ok := catalogs[lang]
		if !ok {
			m = catalogs["en"]
		}
		out := make(map[string]string, len(m))
		for k, v := range m {
			out[k] = strings.ReplaceAll(strings.ReplaceAll(v, "{brand}", brandName), "{slug}", slug)
		}
		return out
	}
}
