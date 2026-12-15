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
	"net/http"
	"regexp"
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

// EditorOptions configures Editor. T receives these keys: theme.title,
// theme.hint, theme.light, theme.dark, theme.save and theme.var.<variable>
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
		for _, k := range Keys {
			id := "theme-" + m.mode + "-" + k
			b.WriteString(`<div class="form-group"><label for="` + id + `">` + e(o.T("theme.var."+strings.ReplaceAll(k, "-", "_"))) + `</label><input id="` + id + `" name="` + m.mode + "_" + k + `" type="color" value="` + e(m.p[k]) + `"></div>`)
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div></section><button type="submit" class="btn btn-primary">` + e(o.T("theme.save")) + `</button></form>`)
	return template.HTML(b.String())
}
