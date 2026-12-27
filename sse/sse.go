// Package sse serves Server-Sent Events and lets many open pages share one
// server-side check for changes, so browsers do not have to poll.
package sse

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const heartbeat = 20 * time.Second

// Stream is one open event stream.
type Stream struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

// Open sends the stream headers and a "connected" event. It returns an error,
// with nothing written, when the response cannot be flushed.
func Open(w http.ResponseWriter) (*Stream, error) {
	s := &Stream{w: w, rc: http.NewResponseController(w)}
	if err := s.rc.SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return nil, fmt.Errorf("clearing the write deadline: %w", err)
	}
	h := w.Header()
	old := h.Clone()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("X-Accel-Buffering", "no")
	if !canFlush(w) {
		clear(h)
		for k, v := range old {
			h[k] = v
		}
		return nil, errors.New("response writer cannot flush")
	}
	return s, s.write("retry: 2000\nevent: connected\ndata: {}\n\n")
}

func canFlush(w http.ResponseWriter) bool {
	for w != nil {
		switch w.(type) {
		case http.Flusher, interface{ FlushError() error }:
			return true
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return false
		}
		w = u.Unwrap()
	}
	return false
}

func (s *Stream) write(text string) error {
	if _, err := s.w.Write([]byte(text)); err != nil {
		return err
	}
	return s.rc.Flush()
}

// Send writes one event. data must be a single line, such as JSON.
func (s *Stream) Send(event string, data []byte) error {
	return s.write("event: " + event + "\ndata: " + string(data) + "\n\n")
}

// Beat keeps the connection alive through proxies.
func (s *Stream) Beat() error { return s.write(": heartbeat\n\n") }

// Watch checks a value on the server and tells every open stream when it
// changes. The check runs only while at least one stream is open.
type Watch struct {
	Name  string
	Every time.Duration
	// Life ends a stream after this long; the browser reconnects, which runs
	// the route's access checks again.
	Life time.Duration
	Read func(context.Context) (string, error)

	mu     sync.Mutex
	subs   map[chan struct{}]bool
	cancel context.CancelFunc
	closed bool
}

func (wt *Watch) subscribe() chan struct{} {
	wt.mu.Lock()
	defer wt.mu.Unlock()
	if wt.closed {
		return nil
	}
	if wt.subs == nil {
		wt.subs = map[chan struct{}]bool{}
	}
	ch := make(chan struct{}, 1)
	// The page may have missed changes before it connected.
	ch <- struct{}{}
	wt.subs[ch] = true
	if wt.cancel == nil {
		ctx, cancel := context.WithCancel(context.Background())
		wt.cancel = cancel
		go wt.run(ctx)
	}
	return ch
}

func (wt *Watch) unsubscribe(ch chan struct{}) {
	wt.mu.Lock()
	defer wt.mu.Unlock()
	delete(wt.subs, ch)
	if len(wt.subs) == 0 && wt.cancel != nil {
		wt.cancel()
		wt.cancel = nil
	}
}

func (wt *Watch) publish() {
	wt.mu.Lock()
	defer wt.mu.Unlock()
	for ch := range wt.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// Close ends every open stream and refuses new ones. Pass it to
// http.Server.RegisterOnShutdown, which otherwise waits for open streams.
func (wt *Watch) Close() {
	wt.mu.Lock()
	defer wt.mu.Unlock()
	wt.closed = true
	for ch := range wt.subs {
		close(ch)
		delete(wt.subs, ch)
	}
	if wt.cancel != nil {
		wt.cancel()
		wt.cancel = nil
	}
}

func (wt *Watch) run(ctx context.Context) {
	t := time.NewTicker(wt.Every)
	defer t.Stop()
	last, known, failing := "", false, false
	for {
		v, err := wt.Read(ctx)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			if !failing {
				logger.Error("sse: watch %s failed, open pages are told to reload: %v", wt.Name, err)
				wt.publish()
			}
			failing = true
		default:
			// The first value may already be newer than what a page shows,
			// and so may the first one after a failure.
			if !known || failing || v != last {
				wt.publish()
			}
			last, known, failing = v, true, false
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ServeHTTP streams a "change" event for every change until the browser leaves.
func (wt *Watch) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ch := wt.subscribe()
	if ch == nil {
		http.Error(w, "shutting down", http.StatusServiceUnavailable)
		return
	}
	defer wt.unsubscribe(ch)
	s, err := Open(w)
	if err != nil {
		logger.Error("sse: watch %s could not open a stream path=%s: %v", wt.Name, r.URL.Path, err)
		http.Error(w, "stream unavailable", http.StatusInternalServerError)
		return
	}
	beat := time.NewTicker(heartbeat)
	defer beat.Stop()
	var end <-chan time.Time
	if wt.Life > 0 {
		life := time.NewTimer(wt.Life)
		defer life.Stop()
		end = life.C
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case <-end:
			return
		case _, ok := <-ch:
			if !ok {
				return
			}
			err = s.Send("change", []byte("{}"))
		case <-beat.C:
			err = s.Beat()
		}
		if err != nil {
			logger.Info("sse: watch %s stream ended path=%s: %v", wt.Name, r.URL.Path, err)
			return
		}
	}
}
