package emailkit

import (
	"html/template"
	"strings"
	"testing"
	"testing/fstest"
)

func TestMerchantOverridesAndContrast(t *testing.T) {
	th := Merchant("Brand", Overrides{BrandName: "Shop", Primary: "#ffee00", Text: "red;}</style>"})
	if th.BrandName != "Shop" || th.Primary != "#ffee00" || th.PrimaryHover != "#ffee00" {
		t.Fatalf("unexpected theme %+v", th)
	}
	if th.Text != DefaultText {
		t.Fatalf("unsafe color accepted: %q", th.Text)
	}
	if th.ButtonText != "#111827" {
		t.Fatalf("light primary needs dark text, got %q", th.ButtonText)
	}
	if Platform("B").ButtonText != "#ffffff" {
		t.Fatal("platform button text must be white")
	}
}

func TestRenderWrapsFragment(t *testing.T) {
	th := Platform("Brand")
	fsys := fstest.MapFS{"x.html": {Data: []byte(`{{ heading .T }}{{ button .U "Go" }}`)}}
	tpl, err := ParseFS(th, fsys, "x.html")
	if err != nil {
		t.Fatal(err)
	}
	out, err := Render(tpl, map[string]any{"T": "<b>Hi</b>", "U": "javascript:alert(1)"}, th, Page{Lang: "pt", Title: "S", Year: 2026})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<html lang="pt">`, `name="viewport"`, `Brand &lt;b&gt;Hi&lt;/b&gt;`, `href="#"`, `&copy; 2026`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output", want)
		}
	}
}

func TestWrapPoweredByLogo(t *testing.T) {
	th := Platform("Brand")
	out := string(Wrap(th, Page{PoweredBy: template.HTML("Powered by X"), PoweredByLogoURL: "https://example.com/l.png"}, template.HTML("body")))
	if !strings.Contains(out, `<img src="https://example.com/l.png"`) {
		t.Fatalf("powered-by logo missing: %s", out)
	}
	out = string(Wrap(th, Page{PoweredBy: template.HTML("Powered by X"), PoweredByLogoURL: "javascript:alert(1)"}, template.HTML("body")))
	if strings.Contains(out, "javascript") {
		t.Fatalf("unsafe logo url rendered: %s", out)
	}
	out = string(Wrap(th, Page{PoweredByLogoURL: "https://example.com/l.png"}, template.HTML("body")))
	if strings.Contains(out, "l.png") {
		t.Fatalf("logo rendered without powered-by text: %s", out)
	}
}

func TestFromTextEscapesAndButtons(t *testing.T) {
	th := Platform("Brand")
	out := FromText(th, Page{Title: "T"}, "Hi <b>x</b>\nline2\n\nhttps://example.com/a?b=1&c=2")
	if strings.Contains(out, "<b>x</b>") || !strings.Contains(out, "&lt;b&gt;x&lt;/b&gt;<br>line2") {
		t.Fatalf("text was not escaped: %s", out)
	}
	if !strings.Contains(out, `href="https://example.com/a?b=1&amp;c=2"`) || !strings.Contains(out, "Brand") {
		t.Fatalf("link button or brand missing: %s", out)
	}
}

func TestWrapRelativeLogoBecomesAbsolute(t *testing.T) {
	th := Platform("Brand")
	th.LogoURL = "/static/logo.webp"
	out := string(Wrap(th, Page{BrandURL: "https://shop.example.com/app"}, "x"))
	if !strings.Contains(out, `src="https://shop.example.com/static/logo.webp"`) {
		t.Fatalf("relative logo not made absolute: %s", out)
	}
	if strings.Contains(out, `src="#"`) {
		t.Fatalf("logo rendered as placeholder: %s", out)
	}
}

func TestWrapFooterIsPoweredByLogoCopyright(t *testing.T) {
	out := string(Wrap(Platform("Brand"), Page{Year: 2026, PoweredBy: template.HTML("Powered by X"), PoweredByLogoURL: "https://example.com/l.png"}, "x"))
	if !strings.Contains(out, "Powered by X <img") || !strings.Contains(out, "&copy; 2026</div>") || strings.Contains(out, "Brand.") {
		t.Fatalf("footer not Powered by X [logo] copyright year: %s", out)
	}
}
