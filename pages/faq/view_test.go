package faq

import (
	"errors"
	"strings"
	"testing"
)

func TestViewsRender(t *testing.T) {
	items := []Item{{ID: 1, Lang: "en", Question: "Q<1>", Answer: "A", Enabled: true}}
	for name, out := range map[string]string{
		"help":    string(HelpHTML("en", StaffBlock("en", Public(items, "en"), nil, "/s", "/m"), PlatformBlock("en", nil, errors.New("x"), "/p"))),
		"contact": string(ContactHTML("pt-BR", Contact{App: "CTest", Email: "a@b.c", TelegramURL: "tg://resolve?domain=x", Action: "/contact", Captcha: true, CSRFName: "csrf_token", CSRF: "tok"})),
		"manage":  string(ManageHTML("en", "/help/faq", "csrf_token", "tok", items, nil)),
	} {
		if out == "" || strings.Contains(out, "Q<1>") || strings.Contains(out, "{app}") || strings.Contains(out, "ZgotmplZ") {
			t.Errorf("%s rendered wrong: %s", name, out)
		}
	}
}
