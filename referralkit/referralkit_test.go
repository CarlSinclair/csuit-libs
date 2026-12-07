package referralkit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestSendRetriesUntilDelivered(t *testing.T) {
	var calls atomic.Int32
	got := make(chan Event, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k1" {
			w.WriteHeader(401)
			return
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		var ev Event
		json.NewDecoder(r.Body).Decode(&ev)
		got <- ev
		w.WriteHeader(200)
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Key: func() string { return "k1" }, Delays: []time.Duration{0, 10 * time.Millisecond}, Product: "x"}
	c.Send(Event{EventID: "e1", ExternalRef: "t1", Kind: "payment", AmountCents: 500, Currency: "BRL"})
	select {
	case ev := <-got:
		if ev.EventID != "e1" || ev.AmountCents != 500 {
			t.Fatalf("event %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("event not delivered after retry")
	}
}

func TestSendDoesNothingWhenNotConfigured(t *testing.T) {
	c := &Client{Key: func() string { return "" }}
	if c.Enabled() {
		t.Fatal("must be disabled without address and key")
	}
	c.Send(Event{EventID: "e"})
}

func TestClaim(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"credits":[{"currency":"BRL","cents":700}]}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Key: func() string { return "k" }}
	cr, err := c.Claim(context.Background(), "a@x.com")
	if err != nil || len(cr) != 1 || cr[0].Cents != 700 {
		t.Fatalf("claim %v %v", cr, err)
	}
	if _, err := (&Client{Key: func() string { return "" }}).Claim(context.Background(), "a@x.com"); err == nil {
		t.Fatal("claim without configuration must fail")
	}
}
