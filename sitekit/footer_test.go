package sitekit

import (
	"strings"
	"testing"
)

func TestSuiteLineLinksBrandInEveryLanguage(t *testing.T) {
	for _, l := range Languages() {
		got := string(SuiteLine(l, "cbots"))
		if !strings.Contains(got, `>CSuit</a>`) || !strings.Contains(got, "utm_source=cbots") || !strings.Contains(got, "utm_medium=referral") {
			t.Fatalf("%s: %s", l, got)
		}
		if strings.Contains(got, "{csuit}") {
			t.Fatalf("%s left the placeholder: %s", l, got)
		}
		if MadeWith(l) == "" || MadeBy(l) == "" {
			t.Fatalf("%s missing signature words", l)
		}
	}
}

func TestRegionalCodesFallBackToLanguage(t *testing.T) {
	if MadeWith("pt-BR") != "Feito com" || MadeWith("xx") != "Made with" {
		t.Fatal("regional fallback broken")
	}
}
