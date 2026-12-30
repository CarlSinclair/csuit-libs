package uikit

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"net/http"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

//go:embed *.css *.js *.svg
var files embed.FS

const Prefix = "/static/ui/"

const SharedIcons = Prefix + "ui-icons.svg"

type entry struct {
	body []byte
	etag string
	mime string
}

var table = load()

func load() map[string]entry {
	out := map[string]entry{}
	list, err := files.ReadDir(".")
	if err != nil {
		logger.Error("uikit: reading embedded assets failed: %v", err)
		return out
	}
	for _, f := range list {
		b, err := files.ReadFile(f.Name())
		if err != nil {
			logger.Error("uikit: reading %s failed: %v", f.Name(), err)
			continue
		}
		sum := sha256.Sum256(b)
		mime := "text/css; charset=utf-8"
		switch {
		case strings.HasSuffix(f.Name(), ".js"):
			mime = "text/javascript; charset=utf-8"
		case strings.HasSuffix(f.Name(), ".svg"):
			mime = "image/svg+xml"
		}
		out[f.Name()] = entry{body: b, etag: `"` + hex.EncodeToString(sum[:8]) + `"`, mime: mime}
	}
	scoped := scopedCSS()
	sum := sha256.Sum256(scoped)
	out[ScopedCSS] = entry{body: scoped, etag: `"` + hex.EncodeToString(sum[:8]) + `"`, mime: "text/css; charset=utf-8"}
	demos, derr := demoFS.ReadDir("demos")
	if derr != nil {
		logger.Error("uikit: reading demo media failed: %v", derr)
		return out
	}
	for _, f := range demos {
		var mime string
		switch path.Ext(f.Name()) {
		case ".webm":
			mime = "video/webm"
		case ".mp4":
			mime = "video/mp4"
		case ".jpg":
			mime = "image/jpeg"
		default:
			continue
		}
		b, err := demoFS.ReadFile("demos/" + f.Name())
		if err != nil {
			logger.Error("uikit: reading demo %s failed: %v", f.Name(), err)
			continue
		}
		sum := sha256.Sum256(b)
		out[f.Name()] = entry{body: b, etag: `"` + hex.EncodeToString(sum[:8]) + `"`, mime: mime}
	}
	return out
}

func Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !strings.HasPrefix(r.URL.Path, Prefix) {
			http.NotFound(w, r)
			return
		}
		e, ok := table[path.Base(r.URL.Path)]
		if !ok {
			logger.Warn("uikit: unknown asset requested: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", e.mime)
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", e.etag)
		if strings.Contains(r.Header.Get("If-None-Match"), e.etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		if strings.HasPrefix(e.mime, "video/") {
			http.ServeContent(w, r, path.Base(r.URL.Path), time.Time{}, bytes.NewReader(e.body))
			return
		}
		if _, err := w.Write(e.body); err != nil {
			logger.Warn("uikit: serving %s failed: %v", path.Base(r.URL.Path), err)
		}
	})
}

func Assets() []string {
	out := make([]string, 0, len(table))
	for k := range table {
		out = append(out, k)
	}
	return out
}

// CSS is every shared style sheet, one after the other.
func CSS() []byte {
	var out []byte
	list, err := files.ReadDir(".")
	if err != nil {
		logger.Error("uikit: listing the style sheets failed: %v", err)
		return nil
	}
	for _, f := range list {
		if !strings.HasSuffix(f.Name(), ".css") {
			continue
		}
		b, err := files.ReadFile(f.Name())
		if err != nil {
			logger.Error("uikit: reading the style sheet %s failed: %v", f.Name(), err)
			continue
		}
		out = append(append(out, b...), '\n')
	}
	return out
}

var versionOnce sync.Once
var versionValue string

// Version is a short digest of every embedded asset. Link shared assets as
// /static/ui/<file>?v=<Version> so a changed asset is never served from a
// browser or proxy cache.
func Version() string {
	versionOnce.Do(func() {
		names := make([]string, 0, len(table))
		for k := range table {
			names = append(names, k)
		}
		sort.Strings(names)
		h := sha256.New()
		for _, k := range names {
			h.Write([]byte(k + table[k].etag))
		}
		versionValue = hex.EncodeToString(h.Sum(nil)[:6])
	})
	return versionValue
}
