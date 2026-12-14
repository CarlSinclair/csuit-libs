package imagestore

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pngData() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 20, 10))
	img.Set(1, 1, color.RGBA{200, 0, 0, 255})
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return append(b.Bytes(), []byte("TRAILING")...)
}

func TestSaveDedupesAndMakesThumb(t *testing.T) {
	dir := t.TempDir()
	st := DiskStore{Root: dir, URLBase: "/media"}
	o := Options{Prefix: "up/", ThumbSide: 30}
	a, err := Save(context.Background(), st, bytes.NewReader(pngData()), "x.png", o)
	if err != nil {
		t.Fatal(err)
	}
	if a.Existed || !strings.HasPrefix(a.URL, "/media/up/img_") || !strings.HasSuffix(a.URL, ".png") {
		t.Fatalf("first save: %+v", a)
	}
	for _, k := range []string{a.Key, a.ThumbKey} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(k))); err != nil {
			t.Fatalf("missing %s: %v", k, err)
		}
	}
	data, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(a.Key)))
	if bytes.Contains(data, []byte("TRAILING")) {
		t.Fatal("stored file was not sanitized")
	}
	b, err := Save(context.Background(), st, bytes.NewReader(pngData()), "y.png", o)
	if err != nil || !b.Existed || b.Key != a.Key {
		t.Fatalf("second save: %+v %v", b, err)
	}
}

func TestSaveRejectsNonImage(t *testing.T) {
	st := DiskStore{Root: t.TempDir()}
	if _, err := Save(context.Background(), st, strings.NewReader("<svg onload=x>"), "x.svg", Options{}); err == nil {
		t.Fatal("svg accepted")
	}
	if _, err := Save(context.Background(), st, strings.NewReader("not an image"), "x.png", Options{}); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestDiskStoreRejectsEscapes(t *testing.T) {
	st := DiskStore{Root: t.TempDir()}
	if err := st.Put(context.Background(), "../x.png", strings.NewReader("a"), 1, ""); err != nil {
		t.Logf("escape refused: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(st.Root), "x.png")); err == nil {
		t.Fatal("wrote outside root")
	}
	if err := st.Put(context.Background(), "up/.hidden", strings.NewReader("a"), 1, ""); err == nil {
		t.Fatal("dotfile accepted")
	}
}
