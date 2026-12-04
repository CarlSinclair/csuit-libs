package sitekit

import "testing"

func TestCompareFieldsHaveLabelsInEveryLanguage(t *testing.T) {
	sec := StandardSections()["compare"]
	if sec.Key != "compare" {
		t.Fatal("compare section missing")
	}
	if _, ok := StandardSections()["whyus"]; ok {
		t.Fatal("whyus must not exist once compare replaces it")
	}
	if got := len(sec.Fields); got != 2+4+8*6 {
		t.Fatalf("unexpected compare field count %d", got)
	}
	for lang := range editorWords {
		if sectionLabel(lang, "compare") == "compare" {
			t.Errorf("%s: no section label", lang)
		}
		for _, f := range sec.Fields {
			if fieldLabel(lang, f.Key) == f.Key {
				t.Errorf("%s: no label for %s", lang, f.Key)
			}
		}
	}
}
