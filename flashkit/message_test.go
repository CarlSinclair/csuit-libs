package flashkit

import (
	"net/http/httptest"
	"testing"
)

func TestMessageRoundTrip(t *testing.T) {
	tr := func(k string) string {
		return map[string]string{"saved": "Saved.", "sent": "Sent to %s."}[k]
	}
	for _, c := range []struct {
		name string
		set  func(*httptest.ResponseRecorder)
		kind string
		text string
	}{
		{"key", func(w *httptest.ResponseRecorder) { Set(w, Success, "saved") }, Success, "Saved."},
		{"placeholder", func(w *httptest.ResponseRecorder) { SetArg(w, Error, "sent", "a|b:c") }, Error, "Sent to a|b:c."},
		{"detail", func(w *httptest.ResponseRecorder) { SetArg(w, Warning, "saved", "x, y") }, Warning, "Saved. x, y"},
		{"text", func(w *httptest.ResponseRecorder) { SetText(w, Info, "50%s: a|b") }, Info, "50%s: a|b"},
	} {
		w := httptest.NewRecorder()
		c.set(w)
		m, ok := Parse(w.Header().Get(PendingHeader))
		if !ok || m.Kind != c.kind || m.Resolve(tr) != c.text {
			t.Errorf("%s: %+v ok=%t text=%q", c.name, m, ok, m.Resolve(tr))
		}
		if ErrorQueued(w.Header()) != (c.kind == Error) {
			t.Errorf("%s: ErrorQueued wrong", c.name)
		}
	}
	for _, bad := range []string{"", "saved", "zap:saved", "error:"} {
		if _, ok := Parse(bad); ok {
			t.Errorf("%q was accepted", bad)
		}
	}
	if got := Toast(Error, `<b>"x"`, 900); got != `<template data-flash-toast data-type="error" data-duration="900">&lt;b&gt;&#34;x&#34;</template>` {
		t.Errorf("toast markup: %s", got)
	}
}
