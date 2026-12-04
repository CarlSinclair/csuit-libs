package sitekit

import (
	"fmt"
	"strings"
)

func items(prefix string, n int, kinds ...string) []Field {
	var out []Field
	for i := 1; i <= n; i++ {
		for _, k := range kinds {
			out = append(out, Field{Key: fmt.Sprintf("%s%d%s", prefix, i, k), Kind: textKind(k)})
		}
	}
	return out
}

func textKind(suffix string) string {
	if strings.HasSuffix(suffix, "_text") || suffix == "_a" {
		return "textarea"
	}
	return "text"
}

func StandardSections() map[string]Section {
	hero := []Field{
		{Key: "title"}, {Key: "subtitle", Kind: "textarea"}, {Key: "image", Kind: "image"},
		{Key: "primary_label"}, {Key: "primary_link", Kind: "link"},
		{Key: "secondary_label"}, {Key: "secondary_link", Kind: "link"},
	}
	features := append([]Field{{Key: "title"}}, items("item", 6, "_title", "_text")...)
	steps := append([]Field{{Key: "title"}}, items("item", 4, "_title", "_text")...)
	compare := CompareFields(8, 4)
	faq := []Field{{Key: "title"}}
	for i := 1; i <= 5; i++ {
		faq = append(faq, Field{Key: fmt.Sprintf("q%d", i)}, Field{Key: fmt.Sprintf("a%d", i), Kind: "textarea"})
	}
	return map[string]Section{
		"hero":     {Key: "hero", Fields: hero},
		"features": {Key: "features", Fields: features},
		"steps":    {Key: "steps", Fields: steps},
		"compare":  {Key: "compare", Fields: compare},
		"faq":      {Key: "faq", Fields: faq},
		"pricing":  {Key: "pricing", Fields: []Field{{Key: "title"}}},
		"cta": {Key: "cta", Fields: []Field{
			{Key: "title"}, {Key: "text", Kind: "textarea"}, {Key: "primary_label"}, {Key: "primary_link", Kind: "link"},
		}},
		"badges": {Key: "badges"},
	}
}

func Pick(keys ...string) Registry {
	std := StandardSections()
	var r Registry
	for _, k := range keys {
		if s, ok := std[k]; ok {
			r.Sections = append(r.Sections, s)
		}
	}
	return r
}

func sectionLabel(lang, key string) string {
	if v, ok := editorWords[lookupLang(lang)]["s_"+key]; ok {
		return v
	}
	return key
}

func fieldLabel(lang, key string) string {
	n := ""
	base := key
	for i := 0; i < len(key); i++ {
		if key[i] >= '0' && key[i] <= '9' {
			j := i
			for j < len(key) && key[j] >= '0' && key[j] <= '9' {
				j++
			}
			n = key[i:j]
			base = key[:i] + key[j:]
			break
		}
	}
	name := "f_" + base
	switch base {
	case "q":
		name = "f_question"
	case "a":
		name = "f_answer"
	}
	w := word(lang, name)
	if w == "" {
		return key
	}
	return strings.ReplaceAll(w, "{n}", n)
}

func Items(prefix string, n int, kinds ...string) []Field { return items(prefix, n, kinds...) }

func FAQFields(n int) []Field {
	out := []Field{{Key: "title"}}
	for i := 1; i <= n; i++ {
		out = append(out, Field{Key: fmt.Sprintf("q%d", i)}, Field{Key: fmt.Sprintf("a%d", i), Kind: "textarea"})
	}
	return out
}

func CompareFields(rows, competitors int) []Field {
	out := []Field{{Key: "title"}, {Key: "us"}}
	for c := 1; c <= competitors; c++ {
		out = append(out, Field{Key: fmt.Sprintf("competitor%d", c)})
	}
	for r := 1; r <= rows; r++ {
		out = append(out, Field{Key: fmt.Sprintf("row%d_label", r)}, Field{Key: fmt.Sprintf("row%d_us", r)})
		for c := 1; c <= competitors; c++ {
			out = append(out, Field{Key: fmt.Sprintf("row%d_c%d", r, c)})
		}
	}
	return out
}
