package uikit

import (
	"regexp"
	"strings"
	"testing"
)

func TestLoginStringsParity(t *testing.T) {
	loginOnce.Do(loadLoginStrings)
	en := loginCat["en"]
	if len(en) == 0 {
		t.Fatal("english login catalog empty")
	}
	for lang, m := range loginCat {
		for k := range en {
			if strings.TrimSpace(m[k]) == "" {
				t.Errorf("%s misses %s", lang, k)
			}
		}
		for k := range m {
			if _, ok := en[k]; !ok {
				t.Errorf("%s has extra key %s", lang, k)
			}
		}
	}
}

func TestLoginFormUsesOnlyKnownKeys(t *testing.T) {
	loginOnce.Do(loadLoginStrings)
	for _, m := range regexp.MustCompile(`index \$t "([a-z_]+)"`).FindAllStringSubmatch(loginFormTemplate, -1) {
		if _, ok := loginCat["en"][m[1]]; !ok {
			t.Errorf("template uses unknown key %s", m[1])
		}
	}
}

func TestRenderLoginForm(t *testing.T) {
	out := string(RenderLoginForm(LoginForm{Lang: "pt-BR", CSRF: "tok", SSO: true, SSOHref: "/login/sso", SSOLabel: "SSO", Telegram: true}))
	for _, want := range []string{`name="csrf_token" value="tok"`, `data-magic-form`, `data-passkey-login`, `data-tg-login`, `href="/login/sso"`, `captcha-game-container`, `action="/login"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(out, "failed") {
		t.Errorf("render failed: %s", out)
	}
	if strings.Contains(string(RenderLoginForm(LoginForm{Lang: "en"})), "data-tg-login") {
		t.Error("telegram block rendered when off")
	}
}
