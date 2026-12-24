package exportkit

import (
	"archive/zip"
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestServeFiscalXML(t *testing.T) {
	rec := httptest.NewRecorder()
	brt := time.FixedZone("BRT", -3*3600)
	skipped := ServeFiscalXML(rec, "nfe-xml", "2026-12-01", "2026-12-31", brt, []FiscalXML{
		{Kind: "sale", Ref: "a/b", XML: "<x/>", IssuedAt: time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC)},
		{Kind: "nfse", Ref: "7", XML: "<y/>"},
	})
	if len(skipped) != 0 || !strings.Contains(rec.Header().Get("Content-Disposition"), "nfe-xml-20261201_20261231.zip") {
		t.Fatalf("skipped=%v header=%v", skipped, rec.Header())
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) != 2 || zr.File[0].Name != "20261201-220000-sale-001-a-b.xml" || zr.File[1].Name != "undated-nfse-002-7.xml" {
		t.Fatalf("names: %v %v", zr.File[0].Name, zr.File[1].Name)
	}
}
