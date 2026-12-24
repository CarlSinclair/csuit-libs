package auditlog

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// EncodeDetails turns what a caller passes as details into the stored text.
// A value JSON cannot hold is kept as text rather than lost.
func EncodeDetails(action string, details any) string {
	if details == nil {
		return ""
	}
	b, err := json.Marshal(details)
	if err != nil {
		logger.Warn("auditlog: details of %q are not encodable, stored as text: %v", action, err)
		return fmt.Sprintf("%v", details)
	}
	return string(b)
}

func decodeObject(raw string) (map[string]any, bool) {
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil || m == nil {
		return nil, false
	}
	return m, true
}

func sortedKeys(maps ...map[string]any) []string {
	seen := map[string]bool{}
	var keys []string
	for _, m := range maps {
		for k := range m {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	sort.Strings(keys)
	return keys
}

func beforeAfter(m map[string]any) (before, after map[string]any, ok bool) {
	before, okB := m["before"].(map[string]any)
	after, okA := m["after"].(map[string]any)
	return before, after, okB && okA
}

// Change pulls the before and after values out of the details of an entry. A
// changed field is recorded as <field>_old next to <field> or <field>_new, as
// old_<field> next to new_<field>, or in a pair of before and after objects.
func Change(raw string) (oldVal, newVal string) {
	m, ok := decodeObject(raw)
	if !ok {
		return "", ""
	}
	var o, n []string
	add := func(field string, from, to any) {
		o = append(o, fmt.Sprintf("%s: %v", field, from))
		n = append(n, fmt.Sprintf("%s: %v", field, to))
	}
	for _, k := range sortedKeys(m) {
		if base, found := strings.CutSuffix(k, "_old"); found {
			next, ok := m[base+"_new"]
			if !ok {
				next, ok = m[base]
			}
			if ok {
				add(base, m[k], next)
			}
		} else if base, found := strings.CutPrefix(k, "old_"); found {
			if next, ok := m["new_"+base]; ok {
				add(base, m[k], next)
			}
		}
	}
	if before, after, ok := beforeAfter(m); ok {
		for _, k := range sortedKeys(before, after) {
			if from, to := fmt.Sprint(before[k]), fmt.Sprint(after[k]); from != to || from == Masked {
				add(k, from, to)
			}
		}
	}
	return strings.Join(o, "\n"), strings.Join(n, "\n")
}

// Humanizer turns the stored details of an entry into readable lines: a before
// and after pair as one line per changed field, everything else as one line per
// field. Every hook is optional.
type Humanizer struct {
	// Label names a field; "" takes the readable form of its key.
	Label func(key string) string
	// Money formats the value of a field whose key ends in _cents.
	Money func(cents int64) string
	// Value rewrites a text value (status codes, dates, method keys).
	Value func(key, value string) (string, bool)
	// Skip leaves a field out.
	Skip func(key string, value any) bool
	// Yes and No are the wording of booleans.
	Yes, No string
	// Line replaces the whole line of a top-level field.
	Line func(key, value string) (Line, bool)
}

func (h Humanizer) label(key string) string {
	if i := strings.LastIndexByte(key, '.'); i > 0 {
		return h.label(key[i+1:]) + " (" + HumanizeKey(strings.ReplaceAll(key[:i], ".", " ")) + ")"
	}
	if h.Label != nil {
		if v := h.Label(key); v != "" {
			return v
		}
	}
	return HumanizeKey(strings.TrimSuffix(strings.TrimSuffix(key, "_cents"), "_id"))
}

func orText(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func (h Humanizer) value(key string, v any, indent string) string {
	switch t := v.(type) {
	case nil:
		return "-"
	case bool:
		if t {
			return orText(h.Yes, "Yes")
		}
		return orText(h.No, "No")
	case float64:
		if h.Money != nil && strings.HasSuffix(key, "_cents") {
			return h.Money(int64(t))
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case string:
		if h.Value != nil {
			if s, ok := h.Value(key, t); ok {
				return s
			}
		}
		return orText(t, "-")
	case map[string]any:
		var b strings.Builder
		for _, l := range h.fields(t, indent+"  ") {
			b.WriteString("\n" + indent + "  " + l.Label + ": " + l.Value)
		}
		return orText(b.String(), "-")
	case []any:
		var b strings.Builder
		for _, item := range t {
			b.WriteString("\n" + indent + "  - " + strings.TrimSpace(h.value(key, item, indent+"  ")))
		}
		return orText(b.String(), "-")
	}
	return fmt.Sprint(v)
}

func (h Humanizer) fields(m map[string]any, indent string) []Line {
	var out []Line
	for _, k := range sortedKeys(m) {
		if h.Skip != nil && h.Skip(k, m[k]) {
			continue
		}
		if label := h.label(k); label != "" {
			out = append(out, Line{Label: label, Value: h.value(k, m[k], indent)})
		}
	}
	return out
}

// Lines returns the details as labelled values. Text that is not a JSON object
// comes back as one line without a label.
func (h Humanizer) Lines(raw string) []Line {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return nil
	}
	m, ok := decodeObject(raw)
	if !ok {
		return []Line{{Value: raw}}
	}
	var out []Line
	if before, after, ok := beforeAfter(m); ok {
		delete(m, "before")
		delete(m, "after")
		for _, k := range sortedKeys(before, after) {
			from, to := h.value(k, before[k], ""), h.value(k, after[k], "")
			if label := h.label(k); label != "" && (from != to || from == Masked) {
				l := Line{Label: label, Value: from + " → " + to, Changed: true}
				if !empty(before[k]) {
					l.Old = from
				}
				if !empty(after[k]) {
					l.New = to
				}
				out = append(out, l)
			}
		}
	}
	if h.Line == nil {
		return append(out, h.fields(m, "")...)
	}
	texts := detailTexts(m)
	for _, k := range sortedKeys(m) {
		if text, ok := texts[k]; ok {
			if l, ok := h.Line(k, text); ok {
				out = append(out, l)
				continue
			}
		}
		out = append(out, h.fields(map[string]any{k: m[k]}, "")...)
	}
	return out
}

// Text is Lines as one block of text.
func (h Humanizer) Text(raw string) string {
	lines := h.Lines(raw)
	parts := make([]string, 0, len(lines))
	for _, l := range lines {
		if l.Label == "" {
			parts = append(parts, l.Value)
			continue
		}
		parts = append(parts, l.Label+": "+l.Value)
	}
	return strings.Join(parts, "\n")
}
