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
