package sse

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type wrapped struct{ http.ResponseWriter }

func (w wrapped) Unwrap() http.ResponseWriter { return w.ResponseWriter }

type opaque struct{ http.ResponseWriter }

func next(t *testing.T, sc *bufio.Scanner) string {
	t.Helper()
	for sc.Scan() {
		if e, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
			return e
		}
	}
	return ""
}

func TestWatchTellsPagesAndStopsWithoutThem(t *testing.T) {
	var value, reads atomic.Int64
	wt := &Watch{Name: "test", Every: 5 * time.Millisecond, Read: func(context.Context) (string, error) {
		reads.Add(1)
		return strings.Repeat("x", int(value.Load())), nil
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { wt.ServeHTTP(wrapped{w}, r) }))
	defer srv.Close()
	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(res.Body)
	if e := next(t, sc); e != "connected" {
		t.Fatalf("first event %q", e)
	}
	if e := next(t, sc); e != "change" {
		t.Fatalf("after opening %q", e)
	}
	value.Store(3)
	if e := next(t, sc); e != "change" {
		t.Fatalf("after a change %q", e)
	}
	res.Body.Close()
	deadline := time.Now().Add(2 * time.Second)
	for {
		wt.mu.Lock()
		idle := wt.cancel == nil
		wt.mu.Unlock()
		if idle {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("still checking with no page open")
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	n := reads.Load()
	time.Sleep(40 * time.Millisecond)
	if reads.Load() != n {
		t.Fatal("reads went on with no page open")
	}
}

func TestCloseEndsStreams(t *testing.T) {
	wt := &Watch{Name: "test", Every: time.Hour, Read: func(context.Context) (string, error) { return "", nil }}
	srv := httptest.NewServer(wt)
	defer srv.Close()
	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	next(t, sc)
	wt.Close()
	for next(t, sc) != "" {
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestUnflushableWriterIsRefused(t *testing.T) {
	rec := httptest.NewRecorder()
	wt := &Watch{Name: "test", Every: time.Hour, Read: func(context.Context) (string, error) { return "", nil }}
	wt.ServeHTTP(opaque{rec}, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Header().Get("Content-Type"), "event-stream") {
		t.Fatalf("code %d type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestLaterPageIsToldToCatchUp(t *testing.T) {
	wt := &Watch{Name: "test", Every: time.Hour, Read: func(context.Context) (string, error) { return "", nil }}
	srv := httptest.NewServer(wt)
	defer srv.Close()
	defer wt.Close()
	for range 2 {
		res, err := http.Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		sc := bufio.NewScanner(res.Body)
		if a, b := next(t, sc), next(t, sc); a != "connected" || b != "change" {
			t.Fatalf("got %q, %q", a, b)
		}
	}
}
