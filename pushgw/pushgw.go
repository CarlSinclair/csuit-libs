// Package pushgw is a Web Push endpoint for the app shell. Phones without a
// push distributor app still get an endpoint: the shell registers here, the
// product's normal Web Push sender posts the encrypted message to the returned
// URL, and the shell collects it with a long poll. The server never holds the
// device's private key, so it cannot read what it queues.
package pushgw

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
	libredis "github.com/CarlSinclair/csuit-libs/redis"
	goredis "github.com/redis/go-redis/v9"
)

const (
	DeviceTTL      = 60 * 24 * time.Hour
	MaxMessageTTL  = 7 * 24 * time.Hour
	DefaultTTL     = 24 * time.Hour
	MaxQueue       = 100
	MaxBody        = 8 << 10
	MaxWait        = 55 * time.Second
	pullBatch      = 20
	registerBudget = 30
	registerWindow = time.Hour
	memDevicesMax  = 5000
)

type entry struct {
	Seq     int64
	Body    []byte
	Expires time.Time
}

type memDevice struct {
	hash    string
	entries []entry
	seq     int64
	expires time.Time
}

type Gateway struct {
	prefix   string
	clientIP func(*http.Request) string

	mu      sync.Mutex
	mem     map[string]*memDevice
	waiters map[string][]chan struct{}
	tries   map[string][]time.Time
}

func New(prefix string, clientIP func(*http.Request) string) *Gateway {
	if clientIP == nil {
		clientIP = func(r *http.Request) string {
			host, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				return r.RemoteAddr
			}
			return host
		}
	}
	return &Gateway{
		prefix:   "/" + strings.Trim(prefix, "/"),
		clientIP: clientIP,
		mem:      map[string]*memDevice{},
		waiters:  map[string][]chan struct{}{},
		tries:    map[string][]time.Time{},
	}
}

func (g *Gateway) Prefix() string { return g.prefix }

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, g.prefix)
	switch {
	case rest == "/devices" && r.Method == http.MethodPost:
		g.register(w, r)
	case rest == "/devices" && r.Method == http.MethodDelete:
		g.unregister(w, r)
	case rest == "/pull" && r.Method == http.MethodGet:
		g.pull(w, r)
	case strings.HasPrefix(rest, "/m/") && r.Method == http.MethodPost:
		g.deliver(w, r, strings.TrimPrefix(rest, "/m/"))
	default:
		reply(w, http.StatusNotFound, map[string]string{"error": "not_found"})
	}
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store, private")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		logger.Warn("pushgw: reply not delivered: %v", err)
	}
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func validID(id string) bool {
	if len(id) != 22 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func devKey(id string) string { return libredis.Key("pushgw:dev:" + id) }
func qKey(id string) string   { return libredis.Key("pushgw:q:" + id) }
func seqKey(id string) string { return libredis.Key("pushgw:seq:" + id) }

func (g *Gateway) allowRegister(ip string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	kept := g.tries[ip][:0]
	for _, t := range g.tries[ip] {
		if now.Sub(t) < registerWindow {
			kept = append(kept, t)
		}
	}
	if len(kept) >= registerBudget {
		g.tries[ip] = kept
		return false
	}
	g.tries[ip] = append(kept, now)
	if len(g.tries) > 20000 {
		for k, v := range g.tries {
			if len(v) == 0 || now.Sub(v[len(v)-1]) >= registerWindow {
				delete(g.tries, k)
			}
		}
	}
	return true
}

func (g *Gateway) register(w http.ResponseWriter, r *http.Request) {
	ip := g.clientIP(r)
	if !g.allowRegister(ip) {
		logger.Warn("pushgw: registration rate limited loc=%s", logger.LocationFromRequest(r))
		reply(w, http.StatusTooManyRequests, map[string]string{"error": "rate_limited"})
		return
	}
	id, err := randomToken(16)
	if err != nil {
		logger.Error("pushgw: generating device id failed: %v", err)
		reply(w, http.StatusInternalServerError, map[string]string{"error": "system_error"})
		return
	}
	token, err := randomToken(32)
	if err != nil {
		logger.Error("pushgw: generating device token failed: %v", err)
		reply(w, http.StatusInternalServerError, map[string]string{"error": "system_error"})
		return
	}
	if err := g.storeDevice(r.Context(), id, hashToken(token)); err != nil {
		logger.Error("pushgw: storing device failed id=%s: %v", id, err)
		reply(w, http.StatusInternalServerError, map[string]string{"error": "system_error"})
		return
	}
	reply(w, http.StatusCreated, map[string]string{
		"id":       id,
		"token":    token,
		"endpoint": "https://" + r.Host + g.prefix + "/m/" + id,
	})
}

func (g *Gateway) storeDevice(ctx context.Context, id, hash string) error {
	if client := libredis.Client(); client != nil {
		err := client.Set(ctx, devKey(id), hash, DeviceTTL).Err()
		if err == nil {
			return nil
		}
		logger.Error("pushgw: storing device in redis failed, keeping it in memory id=%s: %v", id, err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.mem) >= memDevicesMax {
		now := time.Now()
		for k, d := range g.mem {
			if now.After(d.expires) {
				delete(g.mem, k)
			}
		}
		if len(g.mem) >= memDevicesMax {
			return errors.New("in-memory device table full")
		}
	}
	g.mem[id] = &memDevice{hash: hash, expires: time.Now().Add(DeviceTTL)}
	return nil
}

func (g *Gateway) deviceHash(ctx context.Context, id string) (string, bool) {
	if client := libredis.Client(); client != nil {
		hash, err := client.Get(ctx, devKey(id)).Result()
		if err == nil {
			return hash, true
		}
		if !errors.Is(err, goredis.Nil) {
			logger.Error("pushgw: reading device from redis failed id=%s: %v", id, err)
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	d, ok := g.mem[id]
	if !ok || time.Now().After(d.expires) {
		return "", false
	}
	return d.hash, true
}

func (g *Gateway) authed(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := strings.TrimSpace(r.Header.Get("X-Device-Id"))
	token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if !validID(id) || token == "" {
		reply(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return "", false
	}
	hash, ok := g.deviceHash(r.Context(), id)
	if !ok || subtle.ConstantTimeCompare([]byte(hash), []byte(hashToken(token))) != 1 {
		logger.Warn("pushgw: device rejected id=%s known=%v", id, ok)
		reply(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return "", false
	}
	return id, true
}

func (g *Gateway) unregister(w http.ResponseWriter, r *http.Request) {
	id, ok := g.authed(w, r)
	if !ok {
		return
	}
	if client := libredis.Client(); client != nil {
		if err := client.Del(r.Context(), devKey(id), qKey(id), seqKey(id)).Err(); err != nil {
			logger.Error("pushgw: removing device from redis failed id=%s: %v", id, err)
			reply(w, http.StatusInternalServerError, map[string]string{"error": "system_error"})
			return
		}
	}
	g.mu.Lock()
	delete(g.mem, id)
	g.mu.Unlock()
	reply(w, http.StatusOK, map[string]bool{"ok": true})
}

func parseTTL(raw string) time.Duration {
	secs, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || secs < 0 {
		return DefaultTTL
	}
	d := time.Duration(secs) * time.Second
	if d > MaxMessageTTL {
		return MaxMessageTTL
	}
	return d
}

func (g *Gateway) deliver(w http.ResponseWriter, r *http.Request, id string) {
	if !validID(id) {
		reply(w, http.StatusNotFound, map[string]string{"error": "not_found"})
		return
	}
	if _, ok := g.deviceHash(r.Context(), id); !ok {
		reply(w, http.StatusGone, map[string]string{"error": "gone"})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBody))
	if err != nil || len(body) < 40 {
		logger.Warn("pushgw: message rejected id=%s size=%d err=%v", id, len(body), err)
		reply(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})
		return
	}
	ttl := parseTTL(r.Header.Get("TTL"))
	if err := g.enqueue(r.Context(), id, body, time.Now().Add(ttl)); err != nil {
		logger.Error("pushgw: queueing message failed id=%s: %v", id, err)
		reply(w, http.StatusInternalServerError, map[string]string{"error": "system_error"})
		return
	}
	g.wake(id)
	reply(w, http.StatusCreated, map[string]bool{"ok": true})
}

func encodeMember(seq int64, body []byte, expires time.Time) string {
	return strconv.FormatInt(expires.Unix(), 10) + ":" + base64.RawURLEncoding.EncodeToString(body) + ":" + strconv.FormatInt(seq, 10)
}

func decodeMember(member string, score float64) (entry, bool) {
	parts := strings.Split(member, ":")
	if len(parts) != 3 {
		return entry{}, false
	}
	exp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return entry{}, false
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return entry{}, false
	}
	return entry{Seq: int64(score), Body: body, Expires: time.Unix(exp, 0)}, true
}

func (g *Gateway) enqueue(ctx context.Context, id string, body []byte, expires time.Time) error {
	if client := libredis.Client(); client != nil {
		seq, err := client.Incr(ctx, seqKey(id)).Result()
		if err == nil {
			err = client.ZAdd(ctx, qKey(id), goredis.Z{Score: float64(seq), Member: encodeMember(seq, body, expires)}).Err()
		}
		if err == nil {
			client.ZRemRangeByRank(ctx, qKey(id), 0, -MaxQueue-1)
			client.Expire(ctx, qKey(id), MaxMessageTTL)
			client.Expire(ctx, seqKey(id), DeviceTTL)
			return nil
		}
		logger.Error("pushgw: queueing in redis failed, keeping message in memory id=%s: %v", id, err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	d, ok := g.mem[id]
	if !ok {
		d = &memDevice{expires: time.Now().Add(DeviceTTL)}
		g.mem[id] = d
	}
	d.seq++
	d.entries = append(d.entries, entry{Seq: d.seq, Body: body, Expires: expires})
	if len(d.entries) > MaxQueue {
		d.entries = d.entries[len(d.entries)-MaxQueue:]
	}
	return nil
}

func (g *Gateway) wake(id string) {
	g.mu.Lock()
	chans := g.waiters[id]
	delete(g.waiters, id)
	g.mu.Unlock()
	for _, ch := range chans {
		close(ch)
	}
}

func (g *Gateway) fetch(ctx context.Context, id string, after int64) []entry {
	var out []entry
	now := time.Now()
	if client := libredis.Client(); client != nil {
		if after > 0 {
			if err := client.ZRemRangeByScore(ctx, qKey(id), "-inf", strconv.FormatInt(after, 10)).Err(); err != nil {
				logger.Error("pushgw: trimming acknowledged messages failed id=%s: %v", id, err)
			}
		}
		rows, err := client.ZRangeByScoreWithScores(ctx, qKey(id), &goredis.ZRangeBy{
			Min: "(" + strconv.FormatInt(after, 10), Max: "+inf", Count: pullBatch,
		}).Result()
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				logger.Error("pushgw: reading queue from redis failed id=%s: %v", id, err)
			}
		}
		for _, z := range rows {
			member, _ := z.Member.(string)
			e, ok := decodeMember(member, z.Score)
			if !ok {
				logger.Warn("pushgw: dropping unreadable queue entry id=%s", id)
				continue
			}
			if now.After(e.Expires) {
				continue
			}
			out = append(out, e)
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	d, ok := g.mem[id]
	if !ok {
		return out
	}
	kept := d.entries[:0]
	for _, e := range d.entries {
		if e.Seq > after && now.Before(e.Expires) {
			kept = append(kept, e)
		}
	}
	d.entries = kept
	for _, e := range kept {
		if len(out) >= pullBatch {
			break
		}
		out = append(out, e)
	}
	return out
}

func (g *Gateway) pull(w http.ResponseWriter, r *http.Request) {
	id, ok := g.authed(w, r)
	if !ok {
		return
	}
	after, _ := strconv.ParseInt(r.URL.Query().Get("ack"), 10, 64)
	wait := time.Duration(0)
	if secs, err := strconv.Atoi(r.URL.Query().Get("wait")); err == nil && secs > 0 {
		wait = time.Duration(secs) * time.Second
		if wait > MaxWait {
			wait = MaxWait
		}
	}
	if client := libredis.Client(); client != nil {
		if err := client.Expire(r.Context(), devKey(id), DeviceTTL).Err(); err != nil {
			logger.Warn("pushgw: refreshing device lifetime failed id=%s: %v", id, err)
		}
	}
	deadline := time.Now().Add(wait)
	for {
		entries := g.fetch(r.Context(), id, after)
		if len(entries) > 0 || !time.Now().Before(deadline) {
			type outMsg struct {
				Seq  int64  `json:"seq"`
				Body string `json:"body"`
			}
			msgs := make([]outMsg, 0, len(entries))
			for _, e := range entries {
				msgs = append(msgs, outMsg{Seq: e.Seq, Body: base64.RawURLEncoding.EncodeToString(e.Body)})
			}
			reply(w, http.StatusOK, map[string]any{"messages": msgs})
			return
		}
		ch := make(chan struct{})
		g.mu.Lock()
		g.waiters[id] = append(g.waiters[id], ch)
		g.mu.Unlock()
		tick := time.NewTimer(2 * time.Second)
		select {
		case <-ch:
		case <-tick.C:
		case <-r.Context().Done():
			tick.Stop()
			g.dropWaiter(id, ch)
			return
		}
		tick.Stop()
		g.dropWaiter(id, ch)
	}
}

func (g *Gateway) dropWaiter(id string, ch chan struct{}) {
	g.mu.Lock()
	defer g.mu.Unlock()
	list := g.waiters[id]
	for i, c := range list {
		if c == ch {
			g.waiters[id] = append(list[:i], list[i+1:]...)
			break
		}
	}
	if len(g.waiters[id]) == 0 {
		delete(g.waiters, id)
	}
}
