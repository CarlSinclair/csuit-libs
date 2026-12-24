package auditlog

import (
	"strings"
	"testing"
)

func TestDiffKeepsOnlyChangesAndMasksSecrets(t *testing.T) {
	b, a := Diff(
		map[string]any{"name": "a", "same": 1, "api_key": "sk_old", "plan_key": "pro", "gone": "x"},
		map[string]any{"name": "b", "same": 1, "api_key": "sk_new", "plan_key": "max", "tags": []string{"t"}}, nil)
	raw := EncodeDetails("x", map[string]any{"before": b, "after": a})
	if strings.Contains(raw, "sk_") {
		t.Fatalf("secret stored: %s", raw)
	}
	if _, ok := b["same"]; ok {
		t.Fatalf("unchanged field kept: %s", raw)
	}
	got := map[string]Line{}
	for _, l := range (Humanizer{}).Lines(raw) {
		got[l.Label] = l
	}
	if l := got["Api Key"]; !l.Changed || l.Old != Masked || l.New != Masked {
		t.Fatalf("masked change not shown: %+v", got)
	}
	if l := got["Name"]; l.Old != "a" || l.New != "b" {
		t.Fatalf("name: %+v", l)
	}
	if l := got["Plan Key"]; l.Old != "pro" || l.New != "max" {
		t.Fatalf("plan: %+v", l)
	}
	if l := got["Gone"]; l.Old != "x" || l.New != "" {
		t.Fatalf("gone: %+v", l)
	}
	if l := got["Tags"]; l.Old != "" || l.New == "" {
		t.Fatalf("tags: %+v", l)
	}
}

func TestDiffClipsLongTextsAroundTheChange(t *testing.T) {
	long := strings.Repeat("a", 5000)
	b, a := Diff(map[string]any{"body": long + "old"}, map[string]any{"body": long + "new"}, nil)
	from, to := b["body"].(string), a["body"].(string)
	if from == to || !strings.HasSuffix(from, "old") || !strings.HasSuffix(to, "new") || len(from) > 700 {
		t.Fatalf("from=%q to=%q", from, to)
	}
}

func TestDiffNestedSecret(t *testing.T) {
	_, a := Diff(nil, map[string]any{"hook": map[string]any{"url": "u", "secret": "s3"}}, nil)
	if raw := EncodeDetails("x", a); strings.Contains(raw, "s3") || !strings.Contains(raw, `"url":"u"`) {
		t.Fatal(raw)
	}
}
