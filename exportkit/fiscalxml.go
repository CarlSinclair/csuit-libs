package exportkit

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// FiscalXML is one issued fiscal document. Kind tells document types apart when
// an export holds more than one ("sale", "return", "nfse"); Ref is what the
// file is recognised by, usually the document or order number.
type FiscalXML struct {
	Kind     string
	Ref      string
	XML      string
	IssuedAt time.Time
}

// RangeSlug names a date range (YYYY-MM-DD, either end may be empty) in a file
// name.
func RangeSlug(from, to string) string {
	from = strings.ReplaceAll(strings.TrimSpace(from), "-", "")
	to = strings.ReplaceAll(strings.TrimSpace(to), "-", "")
	switch {
	case from == "" && to == "":
		return "all"
	case from == "":
		return "until" + to
	case to == "":
		return from + "on"
	}
	return from + "_" + to
}

func fileSafe(s string) string {
	return strings.Map(func(c rune) rune {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			return c
		}
		return '-'
	}, s)
}

// ServeFiscalXML sends the documents issued in a date range as a ZIP with one
// XML file each, named by issue time in loc (the zone the documents are dated
// in), kind and reference. prefix names the download ("nfe-xml").
func ServeFiscalXML(w http.ResponseWriter, prefix, from, to string, loc *time.Location, docs []FiscalXML) []ZipSkip {
	label := fmt.Sprintf("fiscal export %s from=%q to=%q", prefix, from, to)
	if len(docs) == 0 {
		logger.Warn("%s: no issued documents in the range", label)
	}
	entries := make([]ZipEntry, 0, len(docs))
	for i, d := range docs {
		stamp := "undated"
		if d.IssuedAt.IsZero() {
			logger.Warn("%s: %s %s has no issue date, using export time", label, d.Kind, d.Ref)
		} else {
			stamp = d.IssuedAt.In(loc).Format("20060102-150405")
		}
		parts := []string{stamp}
		if d.Kind != "" {
			parts = append(parts, fileSafe(d.Kind))
		}
		parts = append(parts, fmt.Sprintf("%03d", i+1), fileSafe(d.Ref))
		entries = append(entries, ZipEntry{Name: strings.Join(parts, "-") + ".xml", Modified: d.IssuedAt.UTC(), Data: []byte(d.XML)})
	}
	return StreamZip(w, label, prefix+"-"+RangeSlug(from, to)+".zip", entries, nil)
}
