package intlkit

import (
	"errors"
	"strings"
	"testing"
)

func TestApplyNamesAndPricesAreIndependent(t *testing.T) {
	langs := []string{"en", "fr"}
	names, prices, err := Apply("", "", "USD", langs, Change{Choice: "fr", Value: "Chaise"})
	if err != nil {
		t.Fatal(err)
	}
	names, prices, err = Apply(names, prices, "USD", langs, Change{Choice: "brl", Value: "12,50"})
	if err != nil || prices != `{"BRL":1250}` {
		t.Fatalf("prices=%q err=%v", prices, err)
	}
	if got := Name(true, names, "fr-CA", "Chair"); got != "Chaise" {
		t.Fatal(got)
	}
	if got := Name(false, names, "fr", "Chair"); got != "Chair" {
		t.Fatal(got)
	}
	if v, ok := Override(true, prices, "BRL"); !ok || v != 1250 {
		t.Fatal(v, ok)
	}
	if _, ok := Override(false, prices, "BRL"); ok {
		t.Fatal("module off")
	}
	for _, c := range []Change{{Choice: "USD", Value: "1"}, {Choice: "zz", Value: "1"}, {Choice: "BRL", Value: "abc"}, {Choice: "fr"}} {
		if _, _, err := Apply(names, prices, "USD", langs, c); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v: %v", c, err)
		}
	}
	html := string(Render(Dialog{ID: "intl-1", Title: "Chair", Lang: "pt-BR", BaseCur: "USD", Targets: []Target{{ID: "1", Names: names, Prices: prices}}}))
	if !strings.Contains(html, "12.50") || !strings.Contains(html, "Chaise") {
		t.Fatal(html)
	}
	names, prices, err = Apply(names, prices, "USD", langs, Change{Choice: "BRL", Remove: true})
	if err != nil || prices != "" || names == "" {
		t.Fatalf("names=%q prices=%q err=%v", names, prices, err)
	}
}

func TestPricesOnlyDialogOffersNoLanguages(t *testing.T) {
	d := Dialog{ID: "intl-1", Title: "Course", BaseCur: "USD", PricesOnly: true, Languages: []Language{{Code: "fr", Name: "French"}}, Targets: []Target{{ID: "1", Prices: `{"BRL":1250}`}}}
	for _, lang := range []string{"en", "pt", "es", "fr", "it", "ja", "ru", "zh", "ar"} {
		d.Lang = lang
		html := string(Render(d))
		if !strings.Contains(html, "12.50") || strings.Contains(html, "French") {
			t.Errorf("%s: %s", lang, html)
		}
		if w := text(lang); w["intl_title_price"] == "" || !strings.Contains(html, w["intl_choice_price"]) || strings.Contains(html, w["intl_value"]) {
			t.Errorf("%s: price wording missing", lang)
		}
	}
}
