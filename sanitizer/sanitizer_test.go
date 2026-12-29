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

// withExif puts an orientation into a JPEG.
func withExif(b []byte, o byte) []byte {
	seg := append([]byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00"), o, 0, 0, 0, 0, 0, 0)
	out := append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0, byte(len(seg) + 2)}, seg...)
	return append(out, b[2:]...)
}

func TestPhotoIsTurnedAndShrunk(t *testing.T) {
	// The left half is white.
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	for y := range 200 {
		for x := range 400 {
			c := color.RGBA{0, 0, 0, 255}
			if x < 200 {
				c = color.RGBA{255, 255, 255, 255}
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	// Where white has to be afterwards, as a point in percent.
	for o, at := range map[byte][2]int{1: {25, 50}, 2: {75, 50}, 3: {75, 50}, 4: {25, 50}, 5: {50, 25}, 6: {50, 25}, 7: {50, 75}, 8: {50, 75}} {
		var made []image.Image
		lim := Limits{ShortSide: 100, ThumbSide: 20, Encode: func(m image.Image) ([]byte, error) {
			made = append(made, m)
			var b bytes.Buffer
			err := png.Encode(&b, m)
			return b.Bytes(), err
		}}
		res, err := Process(bytes.NewReader(withExif(b.Bytes(), o)), "a.jpg", lim)
		if err != nil {
			t.Fatal(err)
		}
		w, h := 200, 100
		if o >= 5 {
			w, h = h, w
		}
		if res.Ext != ".png" || res.Width != w || res.Height != h || len(res.Thumb) == 0 || len(made) != 2 || min(made[1].Bounds().Dx(), made[1].Bounds().Dy()) != 20 {
			t.Fatalf("orientation %d: %s %dx%d, thumb %d", o, res.Ext, res.Width, res.Height, len(res.Thumb))
		}
		if r, _, _, _ := made[0].At(w*at[0]/100, h*at[1]/100).RGBA(); r < 0xF000 {
			t.Errorf("orientation %d: white is not at %v", o, at)
		}
	}
	for _, bad := range [][]byte{{}, {0xFF, 0xD8, 0xFF, 0xE1, 0, 40}, withExif(b.Bytes(), 9)} {
		if o := orientation(bad); o != 1 {
			t.Errorf("orientation %d from a broken note", o)
		}
	}
}

func TestDefaultsAreUnchanged(t *testing.T) {
	res, err := Process(bytes.NewReader(pngBytes(8, 6)), "a.png", Limits{})
	if err != nil || res.Ext != ".png" || res.Width != 8 || res.Height != 6 || res.Thumb != nil {
		t.Fatalf("%+v %v", res, err)
	}
}
