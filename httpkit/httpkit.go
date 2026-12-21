package httpkit

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const (
	MaxBodyBytes      int64 = 10 << 20
	MaxMultipartBytes int64 = 32 << 20
)

func WriteJSONBody(w http.ResponseWriter, r *http.Request, v any) {
	if err := json.NewEncoder(w).Encode(v); err != nil {
		path := ""
		if r != nil {
			path = r.URL.Path
		}
		logger.Warn("response body encode failed path=%s type=%T err=%v", path, v, err)
	}
}

func BodyLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil && r.Body != http.NoBody && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			limit := MaxBodyBytes
			if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
				limit = MaxMultipartBytes
			}
			if r.ContentLength > limit {
				logger.Warn("request body too large method=%s path=%s length=%d limit=%d loc=%s", r.Method, r.URL.Path, r.ContentLength, limit, logger.LocationFromRequest(r))
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		next.ServeHTTP(w, r)
	})
}

type noStoreErrors struct {
	http.ResponseWriter
	wrote bool
}

func (n *noStoreErrors) WriteHeader(code int) {
	if !n.wrote {
		n.wrote = true
		if code >= 400 && n.Header().Get("Cache-Control") == "" {
			n.Header().Set("Cache-Control", "no-store")
		}
	}
	n.ResponseWriter.WriteHeader(code)
}

func (n *noStoreErrors) Write(b []byte) (int, error) {
	if !n.wrote {
		n.WriteHeader(http.StatusOK)
	}
	return n.ResponseWriter.Write(b)
}

func (n *noStoreErrors) Unwrap() http.ResponseWriter { return n.ResponseWriter }

func (n *noStoreErrors) Flush() {
	if f, ok := n.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// NoStoreErrors marks every 4xx and 5xx response that sets no Cache-Control
// as no-store. Without it, a CDN in front of the app (Cloudflare's browser
// cache TTL) invents a max-age, and a briefly missing page or file stays
// broken in browsers for hours. Place it outermost so it sees the final status.
func NoStoreErrors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&noStoreErrors{ResponseWriter: w}, r)
	})
}

// StrictHeaders sets the locked-down response headers for services that serve only their own scripts and styles: no third-party sources, no framing, HSTS.
func StrictHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		next.ServeHTTP(w, r)
	})
}
