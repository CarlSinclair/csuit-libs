package sitekit

import (
	"encoding/json"
	"fmt"
	"strings"
)

const SettingKey = "landing_content"

type Field struct {
	Key  string
	Kind string
	Max  int
}

type Section struct {
	Key    string
	Fields []Field
}

type Registry struct {
	Sections []Section
}

func (r Registry) Section(key string) (Section, bool) {
	for _, s := range r.Sections {
		if s.Key == key {
			return s, true
		}
	}
	return Section{}, false
}

func (r Registry) field(section, key string) (Field, bool) {
	s, ok := r.Section(section)
	if !ok {
		return Field{}, false
	}
	for _, f := range s.Fields {
		if f.Key == key {
			return f, true
		}
	}
	return Field{}, false
}

type Content struct {
	Disabled map[string]bool              `json:"disabled,omitempty"`
	Values   map[string]map[string]string `json:"values,omitempty"`
}

type Store interface {
	Load() (Content, error)
	Save(Content) error
}

func ParseContent(raw string) (Content, error) {
	var c Content
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return c, nil
	}
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return Content{}, fmt.Errorf("landing content is not valid JSON: %w", err)
	}
	return c, nil
}

func (c Content) Encode() (string, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("encode landing content: %w", err)
	}
	return string(b), nil
}

func valueKey(section, field string) string { return section + "." + field }

func (c Content) Get(lang, section, field string) string {
	return strings.TrimSpace(c.Values[lang][valueKey(section, field)])
}

func (c *Content) Set(lang, section, field, value string) {
	value = strings.TrimSpace(value)
	k := valueKey(section, field)
	if value == "" {
		if m := c.Values[lang]; m != nil {
			delete(m, k)
			if len(m) == 0 {
				delete(c.Values, lang)
			}
		}
		return
	}
	if c.Values == nil {
		c.Values = map[string]map[string]string{}
	}
	if c.Values[lang] == nil {
		c.Values[lang] = map[string]string{}
	}
	c.Values[lang][k] = value
}

func (c *Content) SetEnabled(section string, on bool) {
	if on {
		delete(c.Disabled, section)
		return
	}
	if c.Disabled == nil {
		c.Disabled = map[string]bool{}
	}
	c.Disabled[section] = true
}

type View struct {
	content Content
	lang    string
}

func NewView(c Content, lang string) *View { return &View{content: c, lang: lang} }

func (v *View) On(section string) bool {
	if v == nil {
		return true
	}
	return !v.content.Disabled[section]
}

func (v *View) Text(section, field, fallback string) string {
	if v == nil {
		return fallback
	}
	if s := v.content.Get(v.lang, section, field); s != "" {
		return s
	}
	return fallback
}

func validValue(f Field, v string) error {
	max := f.Max
	if max == 0 {
		switch f.Kind {
		case "textarea":
			max = 2000
		default:
			max = 300
		}
	}
	if len([]rune(v)) > max {
		return fmt.Errorf("%s is longer than %d characters", f.Key, max)
	}
	switch f.Kind {
	case "link", "image":
		if v != "" && !strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "https://") && !strings.HasPrefix(v, "#") {
			return fmt.Errorf("%s must be a site path or an https link", f.Key)
		}
		if strings.HasPrefix(v, "//") {
			return fmt.Errorf("%s must be a site path or an https link", f.Key)
		}
	}
	return nil
}
