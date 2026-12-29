package avif

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"testing"

	"github.com/CarlSinclair/csuit-libs/filesig"
)

func TestEncode(t *testing.T) {
	e, err := Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(10, 10, 210, 130))
	for y := 10; y < 130; y++ {
		for x := 10; x < 210; x++ {
			img.Set(x, y, color.NRGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	for range 2 {
		b, err := e.Encode(img, Quality)
		if err != nil {
			t.Fatal(err)
		}
		if filesig.Detect(b) != filesig.AVIF || len(b) > 5000 || !bytes.Contains(b, []byte("ispe\x00\x00\x00\x00\x00\x00\x00\xc8\x00\x00\x00\x78")) {
			t.Fatalf("not a 200x120 AVIF: %d bytes", len(b))
		}
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Encode(img, Quality); err == nil {
		t.Fatal("encoded after closing")
	}
}
