package ajaxkit

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const (
	HeaderSwap     = "X-UI-Swap"
	HeaderReturn   = "X-UI-Return"
	HeaderLocation = "X-UI-Location"
	HeaderJSON     = "X-UI-Json"
	HeaderExternal = "X-UI-External"
)

type Options struct {
	Flash func(w http.ResponseWriter, r *http.Request, status int, header http.Header, body []byte)
}

type Capture struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func NewCapture() *Capture { return &Capture{header: http.Header{}} }

func (c *Capture) Status() int {
	if c.status == 0 {
		return http.StatusOK
	}
	return c.status
}

func (c *Capture) Body() []byte { return c.body.Bytes() }

func (c *Capture) Header() http.Header { return c.header }

func (c *Capture) WriteHeader(code int) {
	if c.status == 0 {
		c.status = code
	}
}

func (c *Capture) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	return c.body.Write(b)
}

func LocalPath(target string) string {
	target = strings.TrimSpace(target)
	if target == "" || target[0] != '/' || strings.HasPrefix(target, "//") || strings.Contains(target, "\\") {
		return ""
	}
	u, err := url.Parse(target)
	if err != nil || u.Host != "" || u.Scheme != "" {
		return ""
	}
	return target
}

func ExternalURL(target string) string {
	target = strings.TrimSpace(target)
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return ""
	}
	return target
}

func returnURL(r *http.Request) string {
	target := LocalPath(r.FormValue("_swap_next"))
	if target == "" {
		target = LocalPath(r.Header.Get(HeaderReturn))
	}
	return target
}

func hasError(body []byte) bool {
	var payload struct {
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return false
	}
	e := strings.TrimSpace(string(payload.Error))
	return e != "" && e != "null" && e != `""` && e != "false"
}

// FlashFromJSON reads {"flash":{type,title,message,duration}} or {"message":"..."}
// from a JSON answer.
type Flash struct {
	Type     string `json:"type"`
	Title    string `json:"title"`
	Message  string `json:"message"`
	Duration int    `json:"duration"`
}

func FlashFromJSON(body []byte) (Flash, bool) {
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(body, &payload); err != nil {
		return Flash{}, false
	}
	if raw, ok := payload["flash"]; ok {
		var f Flash
		if err := json.Unmarshal(raw, &f); err == nil && (f.Title != "" || f.Message != "") {
			return f, true
		}
	}
	if raw, ok := payload["message"]; ok {
		var msg string
		if err := json.Unmarshal(raw, &msg); err == nil && strings.TrimSpace(msg) != "" {
			return Flash{Type: "success", Title: msg, Duration: 4000}, true
		}
	}
	return Flash{}, false
}

// Middleware answers form posts sent with X-UI-Swap: 1 so the client can swap
// the page without a reload. A redirect, or a successful JSON answer without an
// error, becomes 200 {"ok":true} with the destination in X-UI-Location and the
// app's flash hook run for it. Errors and non-JSON answers pass through.
func Middleware(o Options) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get(HeaderSwap) != "1" || r.Method == http.MethodGet || r.Method == http.MethodHead {
				next.ServeHTTP(w, r)
				return
			}
			c := &Capture{header: http.Header{}}
			next.ServeHTTP(c, r)
			if c.status == 0 {
				c.status = http.StatusOK
			}

			target := ""
			external := ""
			isJSON := strings.Contains(strings.ToLower(c.header.Get("Content-Type")), "application/json")
			switch {
			case c.status >= 300 && c.status < 400:
				target = LocalPath(c.header.Get("Location"))
				if target == "" {
					external = ExternalURL(c.header.Get("Location"))
				}
				if target == "" && external == "" {
					logger.Error("ajaxkit: redirect to non-local location %q from %s %s", c.header.Get("Location"), r.Method, r.URL.Path)
				}
			case c.status >= 200 && c.status < 300 && isJSON && !hasError(c.body.Bytes()):
				target = returnURL(r)
				if target == "" {
					logger.Error("ajaxkit: no valid return url for %s %s", r.Method, r.URL.Path)
				}
			}

			if target == "" && external != "" {
				for k, vv := range c.header {
					if strings.EqualFold(k, "Content-Type") || strings.EqualFold(k, "Content-Length") || strings.EqualFold(k, "Location") {
						continue
					}
					for _, v := range vv {
						w.Header().Add(k, v)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set(HeaderExternal, external)
				w.WriteHeader(http.StatusOK)
				if _, err := w.Write([]byte(`{"ok":true}`)); err != nil {
					logger.WriteFailed("ajaxkit external", err, r, "")
				}
				return
			}

			if target == "" {
				for k, vv := range c.header {
					for _, v := range vv {
						w.Header().Add(k, v)
					}
				}
				w.WriteHeader(c.status)
				if _, err := w.Write(c.body.Bytes()); err != nil {
					logger.WriteFailed("ajaxkit passthrough", err, r, "")
				}
				return
			}

			for k, vv := range c.header {
				if strings.EqualFold(k, "Content-Type") || strings.EqualFold(k, "Content-Length") || strings.EqualFold(k, "Location") {
					continue
				}
				for _, v := range vv {
					w.Header().Add(k, v)
				}
			}
			if o.Flash != nil && c.status < 400 {
				o.Flash(w, r, c.status, c.header, c.body.Bytes())
			}
			if c.status < 300 && isJSON {
				w.Header().Set(HeaderJSON, "1")
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set(HeaderLocation, target)
			w.WriteHeader(http.StatusOK)
			if _, err := w.Write([]byte(`{"ok":true}`)); err != nil {
				logger.WriteFailed("ajaxkit location", err, r, "")
			}
		})
	}
}
