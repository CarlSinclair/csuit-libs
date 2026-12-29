package sanitizer

import (
	"encoding/binary"
	"image"
	"image/draw"
)

// orientation reads how a JPEG wants to be turned, 1 to 8 as Exif numbers it.
// Anything unreadable counts as 1, upright.
func orientation(b []byte) int {
	for i := 2; i+4 <= len(b) && b[i] == 0xFF; {
		mark, size := b[i+1], int(binary.BigEndian.Uint16(b[i+2:]))
		if mark == 0xDA || size < 2 || i+2+size > len(b) {
			return 1
		}
		if seg := b[i+4 : i+2+size]; mark == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return exifOrientation(seg[6:])
		}
		i += 2 + size
	}
	return 1
}

func exifOrientation(b []byte) int {
	var e binary.ByteOrder = binary.LittleEndian
	if string(b[:2]) == "MM" {
		e = binary.BigEndian
	}
	at := int64(e.Uint32(b[4:]))
	if at+2 > int64(len(b)) {
		return 1
	}
	n := int(e.Uint16(b[at:]))
	b = b[at+2:]
	for ; n > 0 && len(b) >= 12; n, b = n-1, b[12:] {
		if e.Uint16(b) == 0x0112 {
			if v := int(e.Uint16(b[8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

// turn sets a picture upright.
func turn(img image.Image, o int) image.Image {
	if o <= 1 || o > 8 {
		return img
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	src, ok := img.(*image.RGBA)
	if !ok || src.Rect.Min != (image.Point{}) {
		src = image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(src, src.Rect, img, img.Bounds().Min, draw.Src)
	}
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		for x := range w {
			var to int
			switch o {
			case 2:
				to = dst.PixOffset(w-1-x, y)
			case 3:
				to = dst.PixOffset(w-1-x, h-1-y)
			case 4:
				to = dst.PixOffset(x, h-1-y)
			case 5:
				to = dst.PixOffset(y, x)
			case 6:
				to = dst.PixOffset(h-1-y, x)
			case 7:
				to = dst.PixOffset(h-1-y, w-1-x)
			case 8:
				to = dst.PixOffset(y, w-1-x)
			}
			from := src.PixOffset(x, y)
			copy(dst.Pix[to:to+4], src.Pix[from:from+4])
		}
	}
	return dst
}
