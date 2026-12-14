package sanitizer

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pngBytes(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return append(b.Bytes(), []byte("TRAILING-PAYLOAD")...)
}

func TestProcessImageStripsTrailingData(t *testing.T) {
	res, err := Process(bytes.NewReader(pngBytes(8, 8)), "a.png", Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Ext != ".png" || bytes.Contains(res.Data, []byte("TRAILING-PAYLOAD")) {
		t.Fatalf("not sanitized: ext=%s", res.Ext)
	}
}

func TestProcessRejectsExtensionMismatch(t *testing.T) {
	if _, err := Process(bytes.NewReader(pngBytes(8, 8)), "a.jpg", Limits{}); err == nil {
		t.Fatal("expected mismatch error")
	}
}

func TestProcessRejectsOversizeDimensions(t *testing.T) {
	if _, err := Process(bytes.NewReader(pngBytes(50, 50)), "a.png", Limits{MaxImageSide: 10}); err == nil {
		t.Fatal("expected dimension error")
	}
}

func TestProcessRejectsUnknown(t *testing.T) {
	if _, err := Process(strings.NewReader("hello world, not a file"), "a.png", Limits{}); err == nil {
		t.Fatal("expected unsupported error")
	}
}

func TestBuildPDF(t *testing.T) {
	dir := t.TempDir()
	var pages []string
	for i := 0; i < 2; i++ {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 30, 40)), nil); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, "p"+string(rune('a'+i))+".jpg")
		if err := os.WriteFile(p, b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		pages = append(pages, p)
	}
	out, err := buildPDF(pages, 150)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.HasPrefix(s, "%PDF-1.4") || !strings.Contains(s, "/Count 2") || !strings.HasSuffix(s, "%%EOF\n") {
		t.Fatalf("unexpected pdf structure")
	}
}

func TestProcessKeepsAnimatedGIF(t *testing.T) {
	pal := color.Palette{color.RGBA{0, 0, 0, 255}, color.RGBA{255, 255, 255, 255}}
	g := &gif.GIF{LoopCount: 3}
	for i := 0; i < 3; i++ {
		f := image.NewPaletted(image.Rect(0, 0, 6, 6), pal)
		f.SetColorIndex(i, i, 1)
		g.Image = append(g.Image, f)
		g.Delay = append(g.Delay, 7)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	raw := append(b.Bytes(), []byte("TRAILING-PAYLOAD")...)
	res, err := Process(bytes.NewReader(raw), "a.gif", Limits{})
	if err != nil {
		t.Fatal(err)
	}
	out, err := gif.DecodeAll(bytes.NewReader(res.Data))
	if err != nil || len(out.Image) != 3 || out.Delay[0] != 7 || out.LoopCount != 3 || bytes.Contains(res.Data, []byte("TRAILING-PAYLOAD")) {
		t.Fatalf("gif not preserved: err=%v frames=%d", err, len(out.Image))
	}
}

func TestProcessAcceptsWebP(t *testing.T) {
	raw, err := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Process(bytes.NewReader(raw), "a.webp", Limits{})
	if err != nil {
		t.Fatalf("webp rejected: %v", err)
	}
	if res.Ext != ".png" && res.Ext != ".jpg" {
		t.Fatalf("unexpected ext %s", res.Ext)
	}
}
