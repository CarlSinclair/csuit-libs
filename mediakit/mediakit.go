package mediakit

import (
	"embed"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"sort"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

//go:embed kit.css
var assets embed.FS

var langs = []string{"en", "pt"}

var words = map[string]map[string]string{
	"en": {"title": "Media kit", "public": "Public pages", "app": "Product screens", "desktop": "Desktop", "mobile": "Mobile", "copy": "Copy and descriptions", "guide": "Seller guide", "videos": "Videos", "open": "Open"},
	"pt": {"title": "Kit de mídia", "public": "Páginas públicas", "app": "Telas do produto", "desktop": "Desktop", "mobile": "Mobile", "copy": "Textos e descrições", "guide": "Guia do vendedor", "videos": "Vídeos", "open": "Abrir"},
}

type group struct {
	Label  string
	Device string
	Files  []string
}

type view struct {
	Product string
	Lang    string
	Langs   []string
	W       map[string]string
	Copy    string
	Guide   string
	Videos  []string
	Groups  []group
}

var page = template.Must(template.New("kit").Parse(`<!doctype html>
<html lang="{{.Lang}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta name="robots" content="noindex, nofollow"><title>{{.Product}} - {{.W.title}}</title><link rel="stylesheet" href="/media/_/kit.css"></head><body>
<header><h1>{{.Product}} <span>{{.W.title}}</span></h1><nav>{{range .Langs}}<a href="/media/?lang={{.}}"{{if eq . $.Lang}} aria-current="true"{{end}}>{{.}}</a>{{end}}</nav></header>
<main><p>{{if .Guide}}<a class="copy" href="/media/{{.Lang}}/{{.Guide}}">{{.W.guide}}</a> {{end}}{{if .Copy}}<a class="copy" href="/media/{{.Lang}}/{{.Copy}}">{{.W.copy}}</a>{{end}}</p>
{{range .Groups}}<section><h2>{{.Label}}</h2><div class="shots {{.Device}}">{{range .Files}}<a href="/media/{{.}}"><img loading="lazy" src="/media/{{.}}" alt=""></a>{{end}}</div></section>{{end}}
{{if .Videos}}<section><h2>{{.W.videos}}</h2><div class="videos">{{range .Videos}}<figure><video controls muted playsinline preload="none" src="/media/{{.}}"></video><figcaption>{{.}}</figcaption></figure>{{end}}</div></section>{{end}}
</main></body></html>`))

func pngs(kit fs.FS, dir string) []string {
	ents, err := fs.ReadDir(kit, dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".png") {
			out = append(out, path.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out
}

func videos(kit fs.FS) []string {
	ents, err := fs.ReadDir(kit, "videos")
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() && (strings.HasSuffix(e.Name(), ".webm") || strings.HasSuffix(e.Name(), ".mp4")) {
			out = append(out, path.Join("videos", e.Name()))
		}
	}
	sort.Strings(out)
	return out
}

func Handler(kit fs.FS, product string) http.Handler {
	files := http.StripPrefix("/media/", http.FileServer(http.FS(kit)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		rel := strings.TrimPrefix(r.URL.Path, "/media")
		rel = strings.Trim(rel, "/")
		if rel == "_/kit.css" {
			b, err := assets.ReadFile("kit.css")
			if err != nil {
				logger.Error("mediakit %s: reading stylesheet: %v", product, err)
				http.Error(w, "unavailable", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
			w.Header().Set("Cache-Control", "public, max-age=3600")
			if _, err := w.Write(b); err != nil {
				logger.Warn("mediakit %s: stylesheet write interrupted: %v", product, err)
			}
			return
		}
		if rel != "" {
			if st, err := fs.Stat(kit, rel); err != nil || st.IsDir() {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "public, max-age=3600")
			files.ServeHTTP(w, r)
			return
		}
		lang := r.URL.Query().Get("lang")
		if _, ok := words[lang]; !ok {
			lang = "en"
		}
		if page, err := fs.ReadFile(kit, lang+"/index.html"); err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			if _, err := w.Write(page); err != nil {
				logger.Warn("mediakit %s: presentation write interrupted (lang %s): %v", product, lang, err)
			}
			return
		}
		w_ := words[lang]
		v := view{Product: product, Lang: lang, Langs: langs, W: w_}
		if _, err := fs.Stat(kit, lang+"/kit.md"); err == nil {
			v.Copy = "kit.md"
		}
		if _, err := fs.Stat(kit, lang+"/guide.md"); err == nil {
			v.Guide = "guide.md"
		}
		v.Videos = videos(kit)
		for _, g := range []struct{ dir, label, dev string }{
			{lang + "/desktop", w_["public"] + " - " + w_["desktop"], "desktop"},
			{lang + "/mobile", w_["public"] + " - " + w_["mobile"], "mobile"},
			{lang + "/desktop/app", w_["app"] + " - " + w_["desktop"], "desktop"},
			{lang + "/mobile/app", w_["app"] + " - " + w_["mobile"], "mobile"},
		} {
			if f := pngs(kit, g.dir); len(f) > 0 {
				v.Groups = append(v.Groups, group{Label: g.label, Device: g.dev, Files: f})
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		if err := page.Execute(w, v); err != nil {
			logger.Error("mediakit %s: rendering index (lang %s): %v", product, lang, err)
		}
	})
}
