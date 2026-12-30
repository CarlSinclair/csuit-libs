package appui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/CarlSinclair/csuit-libs/ajaxkit"
	"github.com/CarlSinclair/csuit-libs/logger"
)

// Asked reports whether the request is one of the app for a page as data.
func Asked(r *http.Request) bool { return strings.Contains(r.Header.Get("Accept"), ContentType) }

// Moved answers a request that ends in another page.
type Moved struct {
	Go      string `json:"go,omitempty"`      // a page of this site
	Outside string `json:"outside,omitempty"` // an address of someone else
}

// Middleware goes outside everything that writes a page. For a request of the app
// it turns the page into data and a redirect into a Moved; every other answer, a
// file or JSON, goes through as it is written.
func Middleware(rules *RuleSet) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !Asked(r) {
				next.ServeHTTP(w, r)
				return
			}
			c := &catcher{w: w, rule: rules.answer(r), change: r.Method != http.MethodGet && r.Method != http.MethodHead}
			if rules != nil {
				c.problem = rules.Problem
			}
			next.ServeHTTP(c, r)
			c.decide(http.StatusOK)
			if !c.held {
				return
			}
			finish(w, r, c, rules)
		})
	}
}

// Send writes a page a product built itself.
func Send(w http.ResponseWriter, r *http.Request, status int, p *Page) {
	send(w, r, status, p)
}

// answer is the rule for the JSON of the request's address, if there is one.
func (s *RuleSet) answer(r *http.Request) *AnswerRule {
	if s == nil {
		return nil
	}
	for i, a := range s.Answers {
		if ok, err := path.Match(a.Path, r.URL.Path); err != nil {
			logger.Error("appui: bad address %q in a rule: %v", a.Path, err)
		} else if ok {
			return &s.Answers[i]
		}
	}
	return nil
}

func accepted(status int) bool { return status >= 200 && status < 300 }

func refused(status int, got map[string]any) bool {
	return status >= 400 || got["ok"] == false || got["success"] == false
}

func finishJSON(w http.ResponseWriter, r *http.Request, c *catcher) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(c.body.Bytes()))
	dec.UseNumber()
	err := dec.Decode(&v)
	if err != nil {
		logger.Error("appui: read the JSON of %s %s: %v", r.Method, r.URL.Path, err)
	} else {
		got, ok := v.(map[string]any)
		if !ok {
			got = map[string]any{"items": v}
		}
		var p *Page
		if c.rule != nil && accepted(c.status) {
			p = c.rule.Do(r, got)
		}
		if p != nil {
			p.Over = true
			if p.URL == "" {
				p.URL = r.URL.RequestURI()
			}
			send(w, r, http.StatusOK, p)
			return
		}
		if ok && c.problem != nil && refused(c.status, got) {
			if s := c.problem(r, got); s != "" {
				got["message"] = s
				if b, err := json.Marshal(got); err != nil {
					logger.Error("appui: encode the refusal of %s %s: %v", r.Method, r.URL.Path, err)
				} else {
					c.body.Reset()
					c.body.Write(b)
				}
			}
		}
	}
	w.WriteHeader(c.status)
	if _, err := w.Write(c.body.Bytes()); err != nil {
		logger.WriteFailed("appui answer", err, r, "")
	}
}

func finish(w http.ResponseWriter, r *http.Request, c *catcher, rules *RuleSet) {
	h := w.Header()
	h.Del("Content-Length")
	h.Del("ETag")
	h.Del("Last-Modified")
	h.Add("Vary", "Accept")
	if c.json {
		finishJSON(w, r, c)
		return
	}
	if c.status >= 300 && c.status < 400 {
		target := h.Get("Location")
		h.Del("Location")
		m := Moved{Go: local(r, target)}
		if m.Go == "" {
			m.Outside = ajaxkit.ExternalURL(target)
		}
		if m.Go == "" && m.Outside == "" {
			logger.Error("appui: redirect of %s %s to an address that cannot be opened: %q", r.Method, r.URL.Path, target)
			send(w, r, http.StatusBadGateway, map[string]string{"error": http.StatusText(http.StatusBadGateway)})
			return
		}
		send(w, r, http.StatusOK, m)
		return
	}
	p, err := Compile(c.body.Bytes(), r.URL.RequestURI(), rules)
	if err != nil {
		logger.Error("appui: %s %s: %v", r.Method, r.URL.Path, err)
		send(w, r, http.StatusInternalServerError, map[string]string{"error": http.StatusText(http.StatusInternalServerError)})
		return
	}
	if p.Public && rules != nil && rules.Signed != nil && rules.Signed(r) {
		p.Public = false
	}
	for _, u := range p.Unhandled {
		logger.Warn("appui: %s has a control the app cannot offer: %s", r.URL.Path, u)
	}
	send(w, r, c.status, p)
}

// Forward answers the app, on an address that only has a page for the web, with the
// one to open instead. It reports whether the request came from the app.
func Forward(w http.ResponseWriter, r *http.Request, to string) bool {
	if !Asked(r) {
		return false
	}
	w.Header().Add("Vary", "Accept")
	send(w, r, http.StatusOK, Moved{Go: to})
	return true
}

func send(w http.ResponseWriter, r *http.Request, status int, v any) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		logger.Error("appui: encode %s %s: %v", r.Method, r.URL.Path, err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", ContentType)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if _, err := w.Write(b.Bytes()); err != nil {
		logger.WriteFailed("appui page", err, r, "")
	}
}

// SignedBy is a RuleSet's Signed out of the session lookup of a product.
func SignedBy(current func(*http.Request) (int64, string, bool, error)) func(*http.Request) bool {
	return func(r *http.Request) bool {
		_, _, ok, err := current(r)
		if err != nil {
			logger.Error("appui: look up the session for %s: %v", r.URL.Path, err)
		}
		return ok && err == nil
	}
}

// local is target as a path of this site, or "" when it leads elsewhere.
func local(r *http.Request, target string) string {
	if p := ajaxkit.LocalPath(target); p != "" {
		return p
	}
	u, err := url.Parse(strings.TrimSpace(target))
	if err != nil {
		return ""
	}
	if u.Host == "" && u.Scheme == "" {
		return ajaxkit.LocalPath(r.URL.ResolveReference(u).RequestURI())
	}
	if strings.EqualFold(u.Host, r.Host) && (u.Scheme == "https" || u.Scheme == "http") {
		return ajaxkit.LocalPath(u.RequestURI())
	}
	return ""
}

// catcher holds pages and redirects back and lets everything else through.
type catcher struct {
	w       http.ResponseWriter
	body    bytes.Buffer
	status  int
	decided bool
	held    bool
	json    bool
	rule    *AnswerRule
	change  bool
	problem func(r *http.Request, got map[string]any) string
}

func (c *catcher) Header() http.Header { return c.w.Header() }

func (c *catcher) decide(status int) {
	if c.decided {
		return
	}
	c.decided, c.status = true, status
	kind := strings.ToLower(c.w.Header().Get("Content-Type"))
	c.held = status >= 300 && status < 400 && status != http.StatusNotModified && c.w.Header().Get("Location") != "" ||
		strings.HasPrefix(kind, "text/html")
	wanted := c.rule != nil && accepted(status) || c.problem != nil && status != http.StatusUnauthorized && (status >= 400 || c.change)
	if !c.held && wanted && strings.HasPrefix(kind, "application/json") {
		c.held, c.json = true, true
	}
	if !c.held {
		c.w.WriteHeader(status)
	}
}

func (c *catcher) WriteHeader(status int) {
	if status >= 100 && status < 200 {
		c.w.WriteHeader(status)
		return
	}
	c.decide(status)
}

func (c *catcher) Write(b []byte) (int, error) {
	if !c.decided && c.w.Header().Get("Content-Type") == "" {
		c.w.Header().Set("Content-Type", http.DetectContentType(b))
	}
	c.decide(http.StatusOK)
	if c.held {
		return c.body.Write(b)
	}
	return c.w.Write(b)
}

func (c *catcher) Flush() {
	if !c.decided && c.w.Header().Get("Content-Type") == "" {
		return
	}
	c.decide(http.StatusOK)
	if f, ok := c.w.(http.Flusher); ok && !c.held {
		f.Flush()
	}
}

func (c *catcher) Unwrap() http.ResponseWriter { return c.w }
