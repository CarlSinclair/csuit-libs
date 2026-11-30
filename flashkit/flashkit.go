// Package flashkit carries a one-shot notification across a redirect without a
// cookie. A handler sets the PendingHeader on its response; Middleware moves
// it into Redis (or, when Redis is unavailable, bounded server memory) keyed by
// a hash of the visitor's existing CSRF cookie; the next page render calls Take.
package flashkit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
	libredis "github.com/CarlSinclair/csuit-libs/redis"
	goredis "github.com/redis/go-redis/v9"
)

const (
	PendingHeader = "X-Flash-Pending"
	TTL           = 5 * time.Minute
	memMax        = 5000
)

type Kit struct {
	csrfCookie string
	mu         sync.Mutex
	mem        map[string]memEntry
}

type memEntry struct {
	value   string
	expires time.Time
}

func New(csrfCookie string) *Kit {
	return &Kit{csrfCookie: csrfCookie, mem: map[string]memEntry{}}
}

func (k *Kit) key(r *http.Request) string {
	c, err := r.Cookie(k.csrfCookie)
	if err != nil || c.Value == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(c.Value))
	return libredis.Key("flash:" + hex.EncodeToString(sum[:]))
}

func (k *Kit) memPut(key, value string) {
	now := time.Now()
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.mem) >= memMax {
		for mk, e := range k.mem {
			if now.After(e.expires) {
				delete(k.mem, mk)
			}
		}
		if len(k.mem) >= memMax {
			logger.Error("flashkit: in-memory fallback full (%d entries), message dropped", len(k.mem))
			return
		}
	}
	k.mem[key] = memEntry{value: value, expires: now.Add(TTL)}
}

func (k *Kit) memTake(key string) (string, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	e, ok := k.mem[key]
	if !ok {
		return "", false
	}
	delete(k.mem, key)
	if time.Now().After(e.expires) {
		return "", false
	}
	return e.value, true
}

// Put stores a message for the visitor's next render.
func (k *Kit) Put(r *http.Request, value string) {
	key := k.key(r)
	if key == "" {
		logger.Error("flashkit: message dropped, request has no %s cookie to key it by path=%s", k.csrfCookie, r.URL.Path)
		return
	}
	client := libredis.Client()
	if client == nil {
		logger.Error("flashkit: redis unavailable, keeping message in memory path=%s", r.URL.Path)
		k.memPut(key, value)
		return
	}
	if err := client.Set(r.Context(), key, value, TTL).Err(); err != nil {
		logger.Error("flashkit: storing message in redis failed, keeping it in memory path=%s: %v", r.URL.Path, err)
		k.memPut(key, value)
	}
}

// Take returns and removes the visitor's pending message.
func (k *Kit) Take(r *http.Request) (string, bool) {
	key := k.key(r)
	if key == "" {
		return "", false
	}
	if client := libredis.Client(); client != nil {
		value, err := client.GetDel(r.Context(), key).Result()
		if err == nil {
			return value, true
		}
		if errors.Is(err, context.Canceled) {
			logger.Debug("flashkit: read abandoned, client went away path=%s", r.URL.Path)
		} else if !errors.Is(err, goredis.Nil) {
			logger.Error("flashkit: reading message from redis failed path=%s: %v", r.URL.Path, err)
		}
	}
	return k.memTake(key)
}

type writer struct {
	http.ResponseWriter
	k    *Kit
	r    *http.Request
	done bool
}

func (w *writer) settle() {
	if w.done {
		return
	}
	w.done = true
	if v := w.Header().Get(PendingHeader); v != "" {
		w.Header().Del(PendingHeader)
		w.k.Put(w.r, v)
	}
}

func (w *writer) WriteHeader(code int) {
	w.settle()
	w.ResponseWriter.WriteHeader(code)
}

func (w *writer) Write(b []byte) (int, error) {
	w.settle()
	return w.ResponseWriter.Write(b)
}

func (w *writer) Flush() {
	w.settle()
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *writer) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Middleware moves a message set in the PendingHeader into the store.
func (k *Kit) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fw := &writer{ResponseWriter: w, k: k, r: r}
		next.ServeHTTP(fw, r)
		fw.settle()
	})
}
