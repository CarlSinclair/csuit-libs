package themekit

import (
	"strings"
	"testing"
)

var defs = Theme{
	Light: Palette{"bg-color": "#ffffff", "primary-color": "#03c03c"},
	Dark:  Palette{"bg-color": "#000000", "primary-color": "#27d65a"},
}

func TestCSSOnlyOverrides(t *testing.T) {
	got := Load(func(k string) string {
		if k == SettingKey("light", "primary-color") {
			return "#FF0000"
		}
		if k == SettingKey("dark", "bg-color") {
			return "javascript:x"
		}
		return ""
	}, defs)
	css := CSS(got, defs, Selectors{Light: ":root", Dark: "body.dark-mode"})
	if css != ":root{--primary-color:#ff0000;}\n" {
		t.Fatalf("css: %q", css)
	}
}

func TestParseRejectsBadColour(t *testing.T) {
	ok := func(n string) string { return "#112233" }
	if _, err := Parse(ok); err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(func(n string) string {
		if n == "dark_card-bg" {
			return "red;}"
		}
		return "#112233"
	}); err == nil {
		t.Fatal("expected error")
	}
}

func TestEditorEscapes(t *testing.T) {
	h := string(Editor(EditorOptions{T: func(k string) string { return "<" + k }, Action: "/x", CSRF: `"`, Theme: defs}))
	if strings.Contains(h, "<theme") || !strings.Contains(h, "&lt;theme.title") {
		t.Fatalf("not escaped: %s", h[:200])
	}
}

func TestContrastWarning(t *testing.T) {
	if c := Contrast("#000000", "#ffffff"); c != 21 {
		t.Errorf("black on white = %v, want 21", c)
	}
	if Contrast("red", "#ffffff") != 0 {
		t.Error("not a colour must have no contrast")
	}
	key := func(k string) string { return k }
	good := Palette{"bg-color": "#f4f6f8", "text-color": "#2c3e50", "card-bg": "#ffffff", "primary-color": "#8e44ad", "sidebar-bg": "#243447", "sidebar-text": "#ecf0f1"}
	if w := ContrastWarning(key, good.pairs()...); w != "" {
		t.Errorf("readable palette warned: %s", w)
	}
	bad := Palette{"bg-color": "#ffffff", "text-color": "#111111", "card-bg": "#16213e", "primary-color": "#8e44ad"}
	if w := ContrastWarning(key, bad.pairs()...); w != "theme.contrast theme.var.text_color / theme.var.card_bg, theme.var.primary_color / theme.var.card_bg" {
		t.Errorf("warning = %q", w)
	}
}
