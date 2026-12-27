package exportkit

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

func sample() *Model {
	return &Model{
		Title: "Report", Subtitle: "a, b", FileSlug: "summary 2026/01",
		Cards:      []Card{{Label: "Revenue", Value: "10", Tone: CardPositive}},
		Columns:    []string{"Name", "Amount"},
		ColClass:   []string{"", AmountCol},
		Rows:       []Row{{Cells: []string{"x", "1"}, Debit: true}},
		TotalRow:   []string{"Total", "1"},
		Sections:   []Section{{Heading: "Top", Cols: []string{"#", "Name"}, Rows: [][]string{{"1", "x"}}}},
		EmptyLabel: "none", GeneratedLabel: "gen", OwnerName: "Biz", ProductLogoURL: "/l.webp", ProductName: "P",
	}
}

func TestWriteCSV(t *testing.T) {
	rec := httptest.NewRecorder()
	if err := WriteCSV(rec, sample()); err != nil {
		t.Fatal(err)
	}
	body := rec.Body.String()
	for _, want := range []string{"Report", "\"a, b\"", "Revenue,10", "Name,Amount", "x,1", "Total,1", "Top", "1,x"} {
		if !strings.Contains(body, want) {
			t.Errorf("csv missing %q in %q", want, body)
		}
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != "attachment; filename=report_summary_2026_01.csv" {
		t.Errorf("disposition %q", cd)
	}
}

func TestWritePrintable(t *testing.T) {
	rec := httptest.NewRecorder()
	if err := WritePrintable(rec, sample()); err != nil {
		t.Fatal(err)
	}
	body := rec.Body.String()
	for _, want := range []string{"rp-debit", "rp-pos", "rp-amt-col", "rp-logo-product", "rp-total", "/static/shared/reports_print.css", "<h2>Top</h2>"} {
		if !strings.Contains(body, want) {
			t.Errorf("html missing %q", want)
		}
	}
	empty := sample()
	empty.Rows = nil
	rec = httptest.NewRecorder()
	if err := WritePrintable(rec, empty); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rec.Body.String(), "rp-empty") {
		t.Error("empty state missing")
	}
}

func TestSafeCell(t *testing.T) {
	cases := map[string]string{
		"=1+1":       "'=1+1",
		"@x":         "'@x",
		"-12.50":     "-12.50",
		"-R$ 5,00":   "-R$ 5,00",
		"-cmd|calc":  "'-cmd|calc",
		"+5511":      "+5511",
		"plain":      "plain",
		"":           "",
		"a\x00b":     "ab",
		"\t=HYPER()": "'\t=HYPER()",
	}
	for in, want := range cases {
		if got := SafeCell(in); got != want {
			t.Errorf("SafeCell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWriteXLSX(t *testing.T) {
	rec := httptest.NewRecorder()
	if err := WriteXLSX(rec, sample()); err != nil {
		t.Fatal(err)
	}
	body := rec.Body.Bytes()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	var sheet string
	for _, f := range zr.File {
		if f.Name == "xl/worksheets/sheet1.xml" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(rc)
			rc.Close()
			sheet = string(b)
		}
	}
	for _, want := range []string{"Report", "Revenue", "Name", "Amount", "Total", "Top"} {
		if !strings.Contains(sheet, want) {
			t.Errorf("sheet missing %q", want)
		}
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "spreadsheetml.sheet") {
		t.Errorf("content type %q", ct)
	}
}

func TestParseFormat(t *testing.T) {
	if ParseFormat("XLS", FormatCSV) != FormatXLSX || ParseFormat("print", FormatCSV) != FormatPDF || ParseFormat("zzz", FormatCSV) != FormatCSV {
		t.Error("ParseFormat mapping wrong")
	}
}

func TestModal(t *testing.T) {
	out := string(Modal(ModalConfig{
		ID: "exp1", Action: "/x/export",
		Hidden:  []Hidden{{Name: "provider_id", Value: "3"}},
		Choices: []Choice{{Name: "mode", Label: "Mode", Options: []Opt{{"summary", "Summary"}, {"detailed", "Detailed"}}, Selected: "detailed"}},
		Toggles: []Toggle{{Name: "include_expenses", Label: "Expenses", Checked: true}},
		Dates:   &DateRange{From: "2026-01-01", To: "2026-01-31"},
	}, nil))
	for _, want := range []string{`id="exp1"`, `action="/x/export"`, `data-ajax="off"`, `name="provider_id" value="3"`, `name="format"`, `class="seg-toggle seg-full"`, `name="mode" value="detailed" checked`, `name="include_expenses" value="1" checked`, `name="from"`, `export_modal.js`, "CSV", "Excel (XLSX)"} {
		if !strings.Contains(out, want) {
			t.Errorf("modal missing %q", want)
		}
	}
	sel := string(Modal(ModalConfig{ID: "e3", Action: "/z", Choices: []Choice{{Name: "m", Label: "M", Select: true, Options: []Opt{{"a", "A"}, {"b", "B"}}}}}, nil))
	if !strings.Contains(sel, `<select id="e3-c0" name="m"`) {
		t.Error("Select must force a dropdown")
	}
	single := string(Modal(ModalConfig{ID: "e2", Action: "/y", Formats: []Format{FormatCSV}}, nil))
	if strings.Contains(single, "<select") || !strings.Contains(single, `name="format" value="csv"`) {
		t.Error("single-format modal should hide the selector")
	}
	if Modal(ModalConfig{}, nil) != "" {
		t.Error("modal without id/action must render nothing")
	}
}

func TestModalLinks(t *testing.T) {
	got := string(Modal(ModalConfig{ID: "a", Action: "/a", Submit: "Get it", Links: []Link{{Href: "#b", Label: "Other"}}}, nil))
	if !strings.Contains(got, `href="#b"`) || !strings.Contains(got, `aria-label="Get it"`) {
		t.Errorf("modal: %s", got)
	}
}
