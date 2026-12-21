// Package seokit serves robots.txt and sitemap.xml for an app's public site.
package seokit

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// Options describes one app's public site.
type Options struct {
	// Base returns the public origin, no trailing slash.
	Base func() string
	// BaseFor derives the origin from the request when it is not fixed.
	// It takes precedence over Base.
	BaseFor func(r *http.Request) string
	// Public reports whether the request is for the public site. On any
	// other host (admin, backend) robots.txt blocks everything and the
	// sitemap answers 404.
	Public func(r *http.Request) bool
	// Closed reports whether the whole site is closed to crawlers, for
	// example while in maintenance mode. Optional.
	Closed func() bool
	// Disallow lists path prefixes that crawlers must skip.
	Disallow []string
	// Allow lists extra path prefixes that crawlers may fetch, written
	// after the blanket "Allow: /".
	Allow []string
	// Paths returns every public path for the sitemap, starting with "/".
	Paths func() ([]string, error)
}

func (o Options) base(r *http.Request) string {
	if o.BaseFor != nil {
		return o.BaseFor(r)
	}
	return o.Base()
}

func (o Options) open(r *http.Request) bool {
	if o.Public != nil && !o.Public(r) {
		return false
	}
	return o.Closed == nil || !o.Closed()
}

// Robots serves /robots.txt.
func Robots(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body := "User-agent: *\nDisallow: /\n"
		if o.open(r) {
			var b strings.Builder
			b.WriteString("User-agent: *\n")
			for _, p := range o.Disallow {
				fmt.Fprintf(&b, "Disallow: %s\n", p)
			}
			b.WriteString("Allow: /\n")
			for _, p := range o.Allow {
				fmt.Fprintf(&b, "Allow: %s\n", p)
			}
			b.WriteString("\nSitemap: " + o.base(r) + "/sitemap.xml\n")
			body = b.String()
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if _, err := fmt.Fprint(w, body); err != nil && !logger.IsClientGone(err) {
			logger.Error("seokit robots.txt: write: %v", err)
		}
	}
}

var xmlEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "'", "&apos;", `"`, "&quot;")

// Sitemap serves /sitemap.xml.
func Sitemap(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !o.open(r) {
			http.NotFound(w, r)
			return
		}
		paths, err := o.Paths()
		if err != nil {
			logger.Error("seokit sitemap.xml: list paths host=%s: %v", r.Host, err)
			http.Error(w, "sitemap unavailable", http.StatusInternalServerError)
			return
		}
		base := o.base(r)
		seen := map[string]bool{}
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
		for _, p := range paths {
			if p == "" || seen[p] {
				continue
			}
			seen[p] = true
			fmt.Fprintf(&b, "  <url><loc>%s</loc></url>\n", xmlEscape.Replace(base+p))
		}
		b.WriteString("</urlset>\n")
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		if _, err := w.Write([]byte(b.String())); err != nil && !logger.IsClientGone(err) {
			logger.Error("seokit sitemap.xml: write: %v", err)
		}
	}
}
