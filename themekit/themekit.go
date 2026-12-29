// Package themekit lets a tenant override the app's colour variables. The
// overrides are stored as settings, served as a stylesheet and edited through
// Editor. Only values that differ from the app defaults are emitted.
package themekit

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"html/template"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// Keys are the editable variables, in display order.
var Keys = []string{"bg-color", "text-color", "card-bg", "primary-color", "primary-hover", "border-color", "sidebar-bg", "sidebar-text", "error-color", "success-color"}

// Palette is one mode's colours by variable name.
type Palette map[string]string

// Theme holds both modes.
type Theme struct {
	Light Palette
	Dark  Palette
}

// Selectors says which CSS selector carries each mode in the app's styles.
type Selectors struct {
	Light string
	Dark  string
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// SettingKey is the stored setting name for one variable.
func SettingKey(mode, key string) string { return "theme_" + mode + "_" + key }

// SettingKeys lists every setting the theme uses.
func SettingKeys() []string {
	out := make([]string, 0, 2*len(Keys))
	for _, m := range []string{"light", "dark"} {
		for _, k := range Keys {
			out = append(out, SettingKey(m, k))
		}
	}
	return out
}

// Load reads the stored values over the defaults.
func Load(get func(key string) string, defaults Theme) Theme {
	out := Theme{Light: Palette{}, Dark: Palette{}}
	for _, k := range Keys {
		out.Light[k], out.Dark[k] = defaults.Light[k], defaults.Dark[k]
		if v := strings.TrimSpace(get(SettingKey("light", k))); hexColor.MatchString(v) {
			out.Light[k] = strings.ToLower(v)
		}
		if v := strings.TrimSpace(get(SettingKey("dark", k))); hexColor.MatchString(v) {
			out.Dark[k] = strings.ToLower(v)
		}
	}
	return out
}

// Parse reads a posted form. Any value that is not a #rrggbb colour is an
// error, so a bad post never half-saves.
func Parse(form func(name string) string) (map[string]string, error) {
	out := map[string]string{}
	for _, m := range []string{"light", "dark"} {
		for _, k := range Keys {
			v := strings.ToLower(strings.TrimSpace(form(m + "_" + k)))
			if !hexColor.MatchString(v) {
				return nil, fmt.Errorf("themekit: %s %s: %q is not a #rrggbb colour", m, k, v)
			}
			out[SettingKey(m, k)] = v
		}
	}
	return out, nil
}

// CSS renders the overrides: only values that differ from the defaults.
func CSS(t, defaults Theme, sel Selectors) string {
	var b strings.Builder
	block := func(selector string, p, d Palette) {
		var decl strings.Builder
		for _, k := range Keys {
			if p[k] != "" && p[k] != d[k] && hexColor.MatchString(p[k]) {
				decl.WriteString("--" + k + ":" + p[k] + ";")
			}
		}
		if decl.Len() > 0 {
			b.WriteString(selector + "{" + decl.String() + "}\n")
		}
	}
	block(sel.Light, t.Light, defaults.Light)
	block(sel.Dark, t.Dark, defaults.Dark)
	return b.String()
}

// Handler serves the stylesheet. load returns the current theme.
func Handler(load func() (Theme, error), defaults Theme, sel Selectors) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t, err := load()
		if err != nil {
			logger.Error("themekit: load theme host=%s: %v", r.Host, err)
			http.Error(w, "theme unavailable", http.StatusInternalServerError)
			return
		}
		css := CSS(t, defaults, sel)
		version := Version(css)
		etag := `"` + version + `"`
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("ETag", etag)
		if r.URL.Query().Get("v") == version {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		if _, err := w.Write([]byte(css)); err != nil && !logger.IsClientGone(err) {
			logger.Error("themekit: write stylesheet: %v", err)
		}
	}
}

// Version is the cache-busting token for a stylesheet body.
func Version(css string) string {
	sum := sha256.Sum256([]byte(css))
	return hex.EncodeToString(sum[:4])
}

// Pair is two colours that are read one on the other, by the i18n key of each
// name, and the least contrast they need (WCAG AA: 4.5 for text, 3 for a button).
type Pair struct {
	FrontKey, BackKey string
	Front, Back       string
	Min               float64
}

// Contrast is the WCAG ratio of two #rrggbb colours, 1 to 21, or 0 when one of
// them is not a colour.
func Contrast(a, b string) float64 {
	if !hexColor.MatchString(a) || !hexColor.MatchString(b) {
		return 0
	}
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func luminance(c string) float64 {
	channel := func(i int) float64 {
		n, _ := strconv.ParseUint(c[i:i+2], 16, 8) // the caller matched hexColor
		v := float64(n) / 255
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(1) + 0.7152*channel(3) + 0.0722*channel(5)
}

// ContrastWarning names the pairs that are hard to read, or is "" when all are
// fine. T receives theme.contrast and the keys of the pairs.
func ContrastWarning(t func(key string) string, pairs ...Pair) string {
	var low []string
	for _, p := range pairs {
		if c := Contrast(p.Front, p.Back); c > 0 && c < p.Min {
			low = append(low, t(p.FrontKey)+" / "+t(p.BackKey))
		}
	}
	if len(low) == 0 {
		return ""
	}
	return t("theme.contrast") + " " + strings.Join(low, ", ")
}

func varKey(k string) string { return "theme.var." + strings.ReplaceAll(k, "-", "_") }

func (p Palette) pairs() []Pair {
	pair := func(front, back string, min float64) Pair {
		return Pair{varKey(front), varKey(back), p[front], p[back], min}
	}
	return []Pair{pair("text-color", "bg-color", 4.5), pair("text-color", "card-bg", 4.5), pair("sidebar-text", "sidebar-bg", 4.5), pair("primary-color", "card-bg", 3)}
}

// EditorOptions configures Editor. T receives these keys: theme.title,
// theme.hint, theme.light, theme.dark, theme.save, theme.contrast and theme.var.<variable>
// with the variable's dashes turned into underscores.
type EditorOptions struct {
	T       func(key string) string
	Action  string
	CSRF    string
	Theme   Theme
	IconURL string
}

// Editor renders the colour form.
func Editor(o EditorOptions) template.HTML {
	e := html.EscapeString
	var b strings.Builder
	b.WriteString(`<form method="post" action="` + e(o.Action) + `" class="stack"><input type="hidden" name="csrf_token" value="` + e(o.CSRF) + `">`)
	b.WriteString(`<section><h2>` + e(o.T("theme.title")) + `</h2><p class="opacity-70">` + e(o.T("theme.hint")) + `</p><div class="grid">`)
	for _, m := range []struct {
		mode, label string
		p           Palette
	}{{"light", "theme.light", o.Theme.Light}, {"dark", "theme.dark", o.Theme.Dark}} {
		b.WriteString(`<div class="card"><h3>` + e(o.T(m.label)) + `</h3>`)
		if warning := ContrastWarning(o.T, m.p.pairs()...); warning != "" {
			b.WriteString(`<div class="alert alert-warning" role="alert">` + e(warning) + `</div>`)
		}
		for _, k := range Keys {
			id := "theme-" + m.mode + "-" + k
			b.WriteString(`<div class="form-group"><label for="` + id + `">` + e(o.T(varKey(k))) + `</label><input id="` + id + `" name="` + m.mode + "_" + k + `" type="color" value="` + e(m.p[k]) + `"></div>`)
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div></section><button type="submit" class="btn btn-primary btn-icon-only" title="` + e(o.T("theme.save")) + `" aria-label="` + e(o.T("theme.save")) + `"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check"></use></svg></button></form>`)
	return template.HTML(b.String())
}
