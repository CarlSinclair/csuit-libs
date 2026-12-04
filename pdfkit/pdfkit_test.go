package pdfkit

import (
	"strings"
	"testing"
)

func TestPageRenders(t *testing.T) {
	p, err := NewPage(Options{Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	p.Rect(10, 10, 100, 50)
	p.Text(FontBold, 10, 20, 20, "Olá (mundo) ção")
	p.BarcodeCode128C("12345678", 10, 100, 200, 30)
	p.FieldN("label", "value", 10, 200, 100, 40, 2, 7)
	p.CenterText(FontRegular, 8, 10, 300, 120, "centered")
	out, err := p.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !IsPDF(out) || !strings.HasSuffix(strings.TrimSpace(string(out)), "%%EOF") {
		t.Fatal("not a pdf")
	}
}

func TestBarcodeRejectsOddLength(t *testing.T) {
	var warned bool
	p, err := NewPage(Options{Warn: func(string, ...any) { warned = true }})
	if err != nil {
		t.Fatal(err)
	}
	p.BarcodeCode128C("123", 0, 0, 100, 10)
	if !warned {
		t.Fatal("expected warning")
	}
}

func TestFitLines(t *testing.T) {
	got := FitLines("uma descricao bem longa que nao cabe numa linha so", 20, 2)
	if len(got) != 2 || !strings.HasSuffix(got[1], "...") {
		t.Fatalf("%q", got)
	}
}
