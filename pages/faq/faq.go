package faq

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/CarlSinclair/csuit-libs/tenantboot"
)

const (
	MaxQuestion = 300
	MaxAnswer   = 4000
)

var ErrInvalid = errors.New("faq: question and answer are required and must fit the limits")

type Item struct {
	ID        int64
	Lang      string
	Position  int
	Question  string
	Answer    string
	Enabled   bool
	StaffOnly bool
}

type PlatformItem struct {
	ID       int64  `json:"id,omitempty"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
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
	for _, l := range append(append([]string{lang}, append(kin(lang, present), "en")...), present...) {
		if len(byLang[l]) > 0 {
			return byLang[l]
		}
	}
	return nil
}

// kin are the languages of present that share lang's base, as pt-br does with pt.
func kin(lang string, present []string) []string {
	base := func(l string) string { b, _, _ := strings.Cut(l, "-"); return b }
	var out []string
	for _, l := range present {
		if l != lang && base(l) == base(lang) {
			out = append(out, l)
		}
	}
	return out
}

const platformCacheTTL = time.Minute

type platformCached struct {
	entries []PlatformItem
	at      time.Time
}

var (
	platformMu    sync.Mutex
	platformCache = map[string]platformCached{}
)

// Platform is the platform's own FAQ, which app's controller keeps.
func Platform(app, lang, query string) ([]PlatformItem, error) {
	return PlatformAt(tenantboot.SocketPath(app), lang, query)
}

// PlatformAt asks the controller on socketPath for the platform FAQ in lang: all
// of it when query is empty, otherwise the entries that match it, best first.
func PlatformAt(socketPath, lang, query string) ([]PlatformItem, error) {
	key := socketPath + "\x00" + lang
	if query == "" {
		platformMu.Lock()
		hit, ok := platformCache[key]
		platformMu.Unlock()
		if ok && time.Since(hit.at) < platformCacheTTL {
			return hit.entries, nil
		}
	}
	var resp struct {
		OK      bool           `json:"ok"`
		Error   string         `json:"error"`
		Entries []PlatformItem `json:"entries"`
	}
	if err := tenantboot.PostJSON(socketPath, "/self/faq", map[string]string{"lang": lang, "q": query}, &resp); err != nil {
		return nil, fmt.Errorf("faq: platform faq: %w", err)
	}
	if !resp.OK {
		return nil, fmt.Errorf("faq: controller refused the platform faq request: %s", resp.Error)
	}
	if query == "" {
		platformMu.Lock()
		platformCache[key] = platformCached{entries: resp.Entries, at: time.Now()}
		platformMu.Unlock()
	}
	return resp.Entries, nil
}
