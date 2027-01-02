package images

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"testing"

	"github.com/CarlSinclair/csuit-libs/filesig"
)

func TestBrokenOrientationIsUpright(t *testing.T) {
	note := append([]byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00"), 9, 0, 0, 0, 0, 0, 0)
	outOfRange := append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0, byte(len(note) + 2)}, note...)
	for _, bad := range [][]byte{{}, {0xFF, 0xD8, 0xFF, 0xE1, 0, 40}, outOfRange} {
		if o := orientation(bad); o != 1 {
			t.Errorf("orientation %d from a broken note", o)
		}
	}
}

func TestLimitsAndErrors(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 30, 20))); err != nil {
		t.Fatal(err)
	}
	if _, err := Sanitize(b.Bytes(), filesig.PNG, Limits{MaxSide: 25}); !errors.Is(err, ErrOverLimit) {
		t.Errorf("too large: %v", err)
	}
	if _, err := Sanitize([]byte("no picture"), filesig.PNG, Limits{}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("not a picture: %v", err)
	}
	r, err := Sanitize(b.Bytes(), filesig.PNG, Limits{})
	if err != nil || r.Width != 30 || r.Height != 20 {
		t.Errorf("%+v %v", r, err)
	}
}
