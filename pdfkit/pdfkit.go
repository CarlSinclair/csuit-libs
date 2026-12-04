package pdfkit

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"unicode/utf8"
)

func IsPDF(b []byte) bool { return len(b) >= 5 && string(b[:5]) == "%PDF-" }

func Ellipsize(value string, max int) string {
	value = strings.TrimSpace(value)
	if max <= 0 || utf8.RuneCountInString(value) <= max {
		return value
	}
	r := []rune(value)
	if max <= 3 {
		return string(r[:max])
	}
	return strings.TrimSpace(string(r[:max-3])) + "..."
}

func FitLines(line string, width, maxLines int) []string {
	line = strings.TrimSpace(line)
	if line == "" {
		return []string{"-"}
	}
	if width <= 0 {
		width = 40
	}
	if maxLines <= 0 {
		maxLines = 1
	}
	out := []string{}
	r := []rune(line)
	for len(r) > width && len(out) < maxLines {
		cut := width
		if idx := strings.LastIndex(string(r[:width]), " "); idx > 8 {
			cut = utf8.RuneCountInString(string(r[:width])[:idx])
		}
		part := strings.TrimSpace(string(r[:cut]))
		r = []rune(strings.TrimSpace(string(r[cut:])))
		if len(out) == maxLines-1 && len(r) > 0 {
			part = Ellipsize(part+" "+string(r), width)
			r = nil
		}
		out = append(out, part)
	}
	if len(r) > 0 && len(out) < maxLines {
		out = append(out, Ellipsize(string(r), width))
	}
	if len(out) == 0 {
		return []string{"-"}
	}
	return out
}

func CharsForWidth(width float64, size int) int {
	if size <= 0 {
		size = 7
	}
	n := int(width / (float64(size) * 0.58))
	if n < 3 {
		n = 3
	}
	return n
}

func ImageFrom(src image.Image, maxW, maxH int) (*Image, error) {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return nil, fmt.Errorf("pdfkit: invalid image dimensions %dx%d", sw, sh)
	}
	dw, dh := sw, sh
	if maxW > 0 && dw > maxW {
		dh = int(float64(dh) * (float64(maxW) / float64(dw)))
		dw = maxW
	}
	if maxH > 0 && dh > maxH {
		dw = int(float64(dw) * (float64(maxH) / float64(dh)))
		dh = maxH
	}
	if dw <= 0 {
		dw = 1
	}
	if dh <= 0 {
		dh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		sy := b.Min.Y + (y * sh / dh)
		for x := 0; x < dw; x++ {
			sx := b.Min.X + (x * sw / dw)
			r, g, bl, a := src.At(sx, sy).RGBA()
			af := float64(a) / 65535.0
			mix := func(v uint32) uint8 {
				f := (float64(v)/65535.0)*af + (1.0 - af)
				return uint8(f*255.0 + 0.5)
			}
			dst.Set(x, y, color.RGBA{mix(r), mix(g), mix(bl), 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, fmt.Errorf("pdfkit: encode image: %w", err)
	}
	return &Image{Type: "PNG", Width: dw, Height: dh, Data: buf.Bytes()}, nil
}

func digitsOnly(v string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.TrimSpace(v))
}

var code128Patterns = []string{
	"212222", "222122", "222221", "121223", "121322", "131222", "122213", "122312", "132212", "221213",
	"221312", "231212", "112232", "122132", "122231", "113222", "123122", "123221", "223211", "221132",
	"221231", "213212", "223112", "312131", "311222", "321122", "321221", "312212", "322112", "322211",
	"212123", "212321", "232121", "111323", "131123", "131321", "112313", "132113", "132311", "211313",
	"231113", "231311", "112133", "112331", "132131", "113123", "113321", "133121", "313121", "211331",
	"231131", "213113", "213311", "213131", "311123", "311321", "331121", "312113", "312311", "332111",
	"314111", "221411", "431111", "111224", "111422", "121124", "121421", "141122", "141221", "112214",
	"112412", "122114", "122411", "142112", "142211", "241211", "221114", "413111", "241112", "134111",
	"111242", "121142", "121241", "114212", "124112", "124211", "411212", "421112", "421211", "212141",
	"214121", "412121", "111143", "111341", "131141", "114113", "114311", "411113", "411311", "113141",
	"114131", "311141", "411131", "211412", "211214", "211232", "2331112",
}
