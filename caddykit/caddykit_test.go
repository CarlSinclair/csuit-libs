package caddykit

import (
	"errors"
	"testing"
)

func TestMatches(t *testing.T) {
	cases := []struct {
		pattern, host string
		want          bool
	}{
		{"picovian.com", "picovian.com", true},
		{"*.cshop.top", "shop.cshop.top", true},
		{"*.cshop.top", "a.b.cshop.top", false},
		{"*.cshop.top", "cshop.top", false},
		{"*.cshop.top", "evilcshop.top", false},
		{"carls.top", "other.top", false},
	}
	for _, c := range cases {
		if got := matches(c.pattern, c.host); got != c.want {
			t.Errorf("matches(%q,%q)=%v want %v", c.pattern, c.host, got, c.want)
		}
	}
}

func TestCollectFindsMatchHosts(t *testing.T) {
	cfg := map[string]any{"apps": map[string]any{"http": map[string]any{"servers": map[string]any{"srv0": map[string]any{
		"routes": []any{map[string]any{"match": []any{map[string]any{"host": []any{"Picovian.com", "blog.picovian.com"}}}}},
	}}}}}
	out := map[string]bool{}
	collect(cfg, out)
	if !out["picovian.com"] || !out["blog.picovian.com"] || len(out) != 2 {
		t.Fatalf("collected %v", out)
	}
}

func TestServed(t *testing.T) {
	prev := hostsFn
	hostsFn = func() (map[string]bool, error) { return map[string]bool{"*.ctrends.top": true}, nil }
	t.Cleanup(func() { hostsFn = prev })
	if ok, err := Served("ace.ctrends.top"); err != nil || !ok {
		t.Fatalf("expected served, got %v %v", ok, err)
	}
	if ok, err := Served("elsewhere.example"); err != nil || ok {
		t.Fatalf("expected not served, got %v %v", ok, err)
	}
	hostsFn = func() (map[string]bool, error) { return nil, errors.New("down") }
	if _, err := Served("x.example"); err == nil {
		t.Fatal("expected the config error to be returned")
	}
}
