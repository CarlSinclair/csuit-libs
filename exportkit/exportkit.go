// Package exportkit is the shared export layer: one Model, three writers
// (CSV, XLSX, printable HTML for PDF) and the export modal every export
// button opens. Each app builds a Model from its own queries; exportkit
// renders it, so the formats can never drift apart and every product's
// exports look and behave the same.
package exportkit

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const (
	CardPositive = "pos"
	CardNegative = "neg"

	AmountCol = "rp-amt-col"

	StylesheetPath = "/static/shared/reports_print.css"
	ScriptPath     = "/static/shared/reports_print.js"
)

type Card struct {
	Label string
	Value string
	Tone  string
}

type Row struct {
	Cells []string
	Debit bool
}

type Section struct {
	Heading  string
	Cols     []string
	ColClass []string
	Rows     [][]string
}

type Model struct {
	Title    string
	Subtitle string
	FileSlug string
	// FilePrefix defaults to "report"; set it for non-report exports (for example "products").
	FilePrefix string
	// Raw skips spreadsheet-formula neutralising in CSV, for exports that must round-trip into an importer unchanged.
	Raw bool

	Cards []Card

	Columns  []string
	ColClass []string
	Rows     []Row
	TotalRow []string

	Sections []Section

	EmptyLabel     string
	GeneratedLabel string

	OwnerName      string
	OwnerLogoURL   string
	ProductName    string
	ProductLogoURL string
	Lang           string
	Dir            string
	AssetVersion   string
}

type Format string

const (
	FormatCSV   Format = "csv"
	FormatXLSX  Format = "xlsx"
	FormatPDF   Format = "pdf"
	FormatPrint        = FormatPDF
	// FormatZIP only marks archive exports (for example fiscal XML) in the modal; the app builds the archive itself.
	FormatZIP Format = "zip"
	// FormatJSON likewise marks the single-format personal data export.
	FormatJSON Format = "json"
)

func ParseFormat(raw string, fallback Format) Format {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "csv":
		return FormatCSV
	case "xlsx", "xls", "excel":
		return FormatXLSX
	case "pdf", "print":
		return FormatPDF
	}
	return fallback
}

func Write(w http.ResponseWriter, f Format, m *Model) error {
	switch f {
	case FormatXLSX:
		return WriteXLSX(w, m)
	case FormatPDF:
		return WritePrintable(w, m)
	default:
		return WriteCSV(w, m)
	}
}

func NewTable(title, slug string, columns []string, rows [][]string) *Model {
	m := &Model{Title: title, FileSlug: slug, Columns: columns, Rows: make([]Row, len(rows))}
	for i, r := range rows {
		m.Rows[i] = Row{Cells: r}
	}
	return m
}

var numberLikeRe = regexp.MustCompile(`^[+-]\s*[A-Za-z]{0,3}\p{Sc}?\s*[0-9][0-9.,\s]*$`)

func SafeCell(v string) string {
	v = strings.ReplaceAll(v, "\x00", "")
	if v == "" {
		return ""
	}
	switch v[0] {
	case '=', '@', '\t', '\r', '\n':
		return "'" + v
	case '+', '-':
		if numberLikeRe.MatchString(v) {
			return v
		}
		return "'" + v
	}
	return v
}

func (m *Model) cells(in []string) []string {
	if m.Raw {
		return in
	}
	return safeCells(in)
}

func safeCells(in []string) []string {
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = SafeCell(v)
	}
	return out
}

var slugRe = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

func (m *Model) fileSlug() string {
	s := slugRe.ReplaceAllString(strings.TrimSpace(m.FileSlug), "_")
	if s == "" {
		return "export"
	}
	return s
}

func (m *Model) filename(ext string) string {
	prefix := slugRe.ReplaceAllString(strings.TrimSpace(m.FilePrefix), "_")
	if prefix == "" {
		prefix = "report"
	}
	return prefix + "_" + m.fileSlug() + "." + ext
}

func (m *Model) colClass(i int) string {
	if i < len(m.ColClass) {
		return m.ColClass[i]
	}
	return ""
}

func (s Section) colClass(i int) string {
	if i < len(s.ColClass) {
		return s.ColClass[i]
	}
	return ""
}

func WriteCSV(w http.ResponseWriter, m *Model) error {
	if m == nil {
		return fmt.Errorf("exportkit: nil model")
	}
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	blank := []string{""}
	var firstErr error
	write := func(rec []string) {
		if err := cw.Write(m.cells(rec)); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	write([]string{m.Title})
	write([]string{m.Subtitle})
	write(blank)
	for _, c := range m.Cards {
		write([]string{c.Label, c.Value})
	}
	if len(m.Cards) > 0 {
		write(blank)
	}
	write(m.Columns)
	for _, row := range m.Rows {
		write(row.Cells)
	}
	if len(m.TotalRow) > 0 {
		write(m.TotalRow)
	}
	for _, s := range m.Sections {
		write(blank)
		write([]string{s.Heading})
		write(s.Cols)
		for _, r := range s.Rows {
			write(r)
		}
	}
	cw.Flush()
	if firstErr != nil {
		return fmt.Errorf("exportkit: csv write: %w", firstErr)
	}
	if err := cw.Error(); err != nil {
		return fmt.Errorf("exportkit: csv flush: %w", err)
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename="+m.filename("csv"))
	_, err := w.Write(buf.Bytes())
	if err != nil {
		return fmt.Errorf("exportkit: csv response: %w", err)
	}
	return nil
}

func WritePrintable(w http.ResponseWriter, m *Model) error {
	if m == nil {
		return fmt.Errorf("exportkit: nil model")
	}
	view := struct {
		*Model
		Stylesheet string
		Script     string
	}{m, StylesheetPath + "?v=" + url.QueryEscape(m.AssetVersion), ScriptPath}
	if view.Lang == "" {
		view.Lang = "en"
	}
	if view.Dir == "" {
		view.Dir = "ltr"
	}
	var buf bytes.Buffer
	if err := printableTmpl.Execute(&buf, view); err != nil {
		return fmt.Errorf("exportkit: render: %w", err)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Disposition", "inline; filename="+m.filename("html"))
	if _, err := w.Write(buf.Bytes()); err != nil {
		return fmt.Errorf("exportkit: response: %w", err)
	}
	return nil
}

var printableTmpl = template.Must(template.New("exportkit_printable").Funcs(template.FuncMap{
	"col":  func(m *Model, i int) string { return m.colClass(i) },
	"scol": func(s Section, i int) string { return s.colClass(i) },
}).Parse(`<!doctype html>
<html lang="{{.Lang}}" dir="{{.Dir}}"><head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<link rel="stylesheet" href="{{.Stylesheet}}">
</head><body>
<header class="rp-head">
<div class="rp-brand">
{{if .OwnerLogoURL}}<img class="rp-logo" src="{{.OwnerLogoURL}}" alt="{{.OwnerName}}">{{end}}
<div class="rp-brand-text">
<h1>{{.Title}}</h1>
{{if .OwnerName}}<p class="rp-store">{{.OwnerName}}</p>{{end}}
<p class="rp-sub">{{.Subtitle}}</p>
</div>
</div>
{{if .ProductLogoURL}}<img class="rp-logo rp-logo-product" src="{{.ProductLogoURL}}" alt="{{.ProductName}}">{{end}}
</header>
{{if .Cards}}<section class="rp-cards">
{{range .Cards}}<div class="rp-card"><span class="rp-num{{if eq .Tone "pos"}} rp-pos{{else if eq .Tone "neg"}} rp-neg{{end}}">{{.Value}}</span><span class="rp-label">{{.Label}}</span></div>
{{end}}</section>{{end}}
<table class="rp-table">
<thead><tr>{{range $i, $c := .Columns}}<th class="{{col $.Model $i}}">{{$c}}</th>{{end}}</tr></thead>
<tbody>
{{range $row := .Rows}}<tr{{if $row.Debit}} class="rp-debit"{{end}}>{{range $i, $cell := $row.Cells}}<td class="{{col $.Model $i}}">{{$cell}}</td>{{end}}</tr>
{{else}}<tr><td colspan="{{len .Columns}}" class="rp-empty">{{.EmptyLabel}}</td></tr>
{{end}}
</tbody>
{{if .TotalRow}}<tfoot><tr class="rp-total">{{range $i, $c := .TotalRow}}<td class="{{col $.Model $i}}">{{$c}}</td>{{end}}</tr></tfoot>{{end}}
</table>
{{if .Sections}}<section class="rp-leaders">
{{range $s := .Sections}}<div class="rp-leader">
<h2>{{$s.Heading}}</h2>
<table class="rp-table"><thead><tr>{{range $i, $c := $s.Cols}}<th class="{{scol $s $i}}">{{$c}}</th>{{end}}</tr></thead><tbody>
{{range $r := $s.Rows}}<tr>{{range $i, $cell := $r}}<td class="{{scol $s $i}}">{{$cell}}</td>{{end}}</tr>
{{end}}</tbody></table>
</div>
{{end}}</section>{{end}}
<footer class="rp-foot">{{.GeneratedLabel}}</footer>
<script src="{{.Script}}"></script>
</body></html>`))
