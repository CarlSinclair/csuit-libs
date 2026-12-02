package sitekit

import (
	"errors"
	"testing"
)

func TestContentCacheServesLastGoodOnFailure(t *testing.T) {
	calls := 0
	fail := false
	c := &ContentCache{Fetch: func() (string, error) {
		calls++
		if fail {
			return "", errors.New("controller down")
		}
		return `{"disabled":{"faq":true}}`, nil
	}}
	got, err := c.Get()
	if err != nil || !got.Disabled["faq"] {
		t.Fatalf("first fetch: %v %+v", err, got)
	}
	if _, err := c.Get(); err != nil || calls != 1 {
		t.Fatalf("second get must hit the cache: calls=%d err=%v", calls, err)
	}
	c.at = c.at.Add(-2 * contentTTL)
	fail = true
	got, err = c.Get()
	if err != nil || !got.Disabled["faq"] {
		t.Fatalf("stale fetch failure must serve last good: %v %+v", err, got)
	}
}

func TestContentCacheNoValueNoCache(t *testing.T) {
	c := &ContentCache{Fetch: func() (string, error) { return "", errors.New("down") }}
	if _, err := c.Get(); err == nil {
		t.Fatalf("expected error with nothing cached")
	}
}
