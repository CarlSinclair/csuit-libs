// Package images cleans pictures by decoding and encoding them again. It logs
// nothing and needs nothing but the standard library and the image codecs, so
// programs that run on other people's devices can use it. Servers use package
// sanitizer, which adds logging and the other kinds of files.
package images

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"

	"github.com/CarlSinclair/csuit-libs/filesig"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	maxGIFFrames = 300
	maxGIFPixels = 150 << 20
)

var (
	ErrUnsupported = errors.New("unsupported or unrecognized file type")
	// ErrOverLimit means that the picture is fine but has too many pixels.
	ErrOverLimit = errors.New("the allowed range")
)

// Limits bounds the work one picture may cause. Zero fields take the defaults.
type Limits struct {
	MaxSide     int
	JPEGQuality int

	// Encode, if set, writes every picture instead of the format it came in,
	// for example as AVIF with package avif. A moving GIF becomes a still.
	Encode func(image.Image) ([]byte, error)
	// ShortSide shrinks pictures whose shorter side is longer than this.
	ShortSide int
	// ThumbSide asks for a second, smaller picture with a shorter side of at
	// most this.
	ThumbSide int
}

// Result is a sanitized file ready to be stored.
type Result struct {
	Data []byte
	Ext  string
	Kind filesig.Kind
	// Width and Height are set for pictures, Thumb if ThumbSide was.
	Width, Height int
	Thumb         []byte
}

// Sanitize decodes and re-encodes so no metadata, trailing data or
// embedded payload survives. WebP decoding is registered here, so no
// application needs its own blank import. A WebP is stored as JPEG when it
// has no transparency (photos stay small) and as PNG when it does. A GIF keeps
// every frame, its timing and its loop count. Limits.Encode replaces all that
// with one format, and a photo is turned the way it was taken.
func Sanitize(data []byte, kind filesig.Kind, lim Limits) (*Result, error) {
	if lim.MaxSide <= 0 {
		lim.MaxSide = 10000
	}
	if lim.JPEGQuality <= 0 {
		lim.JPEGQuality = 85
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: read image header: %v", ErrUnsupported, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > lim.MaxSide || cfg.Height > lim.MaxSide {
		return nil, fmt.Errorf("image dimensions %dx%d are outside %w", cfg.Width, cfg.Height, ErrOverLimit)
	}
	if kind == filesig.GIF && lim.Encode == nil && lim.ShortSide == 0 {
		return sanitizeGIF(data, cfg)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: decode image: %v", ErrUnsupported, err)
	}
	img = shrink(img, lim.ShortSide)
	if kind == filesig.JPEG {
		// Phones store photos as the sensor saw them and note how to turn them.
		// That note goes with the rest of the metadata.
		img = turn(img, orientation(data))
	}
	out, err := encodeImage(img, kind, lim)
	if err == nil && lim.ThumbSide > 0 {
		var t *Result
		if t, err = encodeImage(shrink(img, lim.ThumbSide), out.Kind, lim); err == nil {
			out.Thumb = t.Data
		}
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

func encodeImage(img image.Image, kind filesig.Kind, lim Limits) (*Result, error) {
	out := &Result{Width: img.Bounds().Dx(), Height: img.Bounds().Dy()}
	if lim.Encode != nil {
		b, err := lim.Encode(img)
		if err != nil {
			return nil, fmt.Errorf("encode image: %w", err)
		}
		out.Data, out.Kind = b, filesig.Detect(b)
		switch out.Kind {
		case filesig.AVIF, filesig.WebP, filesig.PNG:
			out.Ext = "." + string(out.Kind)
		case filesig.JPEG:
			out.Ext = ".jpg"
		default:
			return nil, fmt.Errorf("encode image: the encoder wrote something that is not an image")
		}
		return out, nil
	}
	var buf bytes.Buffer
	var err error
	ext := ".png"
	switch kind {
	case filesig.JPEG:
		ext = ".jpg"
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: lim.JPEGQuality})
	case filesig.WebP:
		if o, ok := img.(interface{ Opaque() bool }); ok && o.Opaque() {
			ext = ".jpg"
			kind = filesig.JPEG
			err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: lim.JPEGQuality})
		} else {
			kind = filesig.PNG
			err = png.Encode(&buf, img)
		}
	default:
		kind = filesig.PNG
		err = png.Encode(&buf, img)
	}
	if err != nil {
		return nil, fmt.Errorf("encode image: %w", err)
	}
	out.Data, out.Ext, out.Kind = buf.Bytes(), ext, kind
	return out, nil
}

// shrink makes the shorter side at most side long. 0 leaves the picture alone.
func shrink(img image.Image, side int) image.Image {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	short := min(w, h)
	if side <= 0 || short <= side {
		return img
	}
	r := image.Rect(0, 0, max(1, (w*side+short/2)/short), max(1, (h*side+short/2)/short))
	if o, ok := img.(interface{ Opaque() bool }); ok && !o.Opaque() {
		dst := image.NewNRGBA(r)
		xdraw.CatmullRom.Scale(dst, r, img, img.Bounds(), xdraw.Src, nil)
		return dst
	}
	dst := image.NewRGBA(r)
	xdraw.CatmullRom.Scale(dst, r, img, img.Bounds(), xdraw.Src, nil)
	return dst
}

func sanitizeGIF(data []byte, cfg image.Config) (*Result, error) {
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: decode gif: %v", ErrUnsupported, err)
	}
	if len(g.Image) == 0 || len(g.Image) > maxGIFFrames || len(g.Image)*cfg.Width*cfg.Height > maxGIFPixels {
		return nil, fmt.Errorf("gif has %d frames, for its size outside %w", len(g.Image), ErrOverLimit)
	}
	clean := &gif.GIF{Image: g.Image, Delay: g.Delay, LoopCount: g.LoopCount, Disposal: g.Disposal, Config: g.Config, BackgroundIndex: g.BackgroundIndex}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, clean); err != nil {
		return nil, fmt.Errorf("encode gif: %w", err)
	}
	return &Result{Data: buf.Bytes(), Ext: ".gif", Kind: filesig.GIF}, nil
}
