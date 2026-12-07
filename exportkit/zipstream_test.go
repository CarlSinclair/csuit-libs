package exportkit

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStreamZipSkipsAndReports(t *testing.T) {
	rec := httptest.NewRecorder()
	entries := []ZipEntry{
		{Name: "a.xml", Data: []byte("<a/>")},
		{Name: "bad.bin", Open: func() (io.ReadCloser, error) { return nil, errors.New("boom") }},
		{Name: "dir/c.txt", Open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("c")), nil }},
	}
	sk := StreamZip(rec, "test", "x.zip", entries, []ZipSkip{{Name: "enum", Err: "walk failed"}})
	if len(sk) != 2 {
		t.Fatalf("skipped=%v", sk)
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "x.zip") || rec.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("headers %v", rec.Header())
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		got[f.Name] = string(b)
	}
	if got["a.xml"] != "<a/>" || got["dir/c.txt"] != "c" || len(got) != 3 {
		t.Fatalf("entries %v", got)
	}
	rep := got[ZipErrorsName]
	if !strings.Contains(rep, "bad.bin: boom") || !strings.Contains(rep, "enum: walk failed") {
		t.Fatalf("report %q", rep)
	}
}

func TestStreamZipCleanHasNoReport(t *testing.T) {
	rec := httptest.NewRecorder()
	if sk := StreamZip(rec, "test", "y.zip", []ZipEntry{{Name: "a", Data: []byte("1")}}, nil); len(sk) != 0 {
		t.Fatal(sk)
	}
	if strings.Contains(rec.Body.String(), ZipErrorsName) {
		t.Fatal("unexpected report")
	}
}
