package sanitizer

import (
	"bytes"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"

	"github.com/CarlSinclair/csuit-libs/filesig"
	"github.com/CarlSinclair/csuit-libs/logger"

	_ "golang.org/x/image/webp"
)

const (
	maxGIFFrames = 300
	maxGIFPixels = 150 << 20
)

// sanitizeImage decodes and re-encodes so no metadata, trailing data or
// embedded payload survives. WebP decoding is registered here, so no
// application needs its own blank import. A WebP is stored as JPEG when it
// has no transparency (photos stay small) and as PNG when it does. A GIF keeps
// every frame, its timing and its loop count.
func sanitizeImage(data []byte, kind filesig.Kind, name string, lim Limits) (*Result, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		logger.Error("sanitizer: image config decode failed name=%q kind=%s err=%v", name, kind, err)
		return nil, fmt.Errorf("%w: read image header: %v", ErrUnsupported, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > lim.MaxImageSide || cfg.Height > lim.MaxImageSide {
		logger.Warn("sanitizer: image %q is %dx%d, limit is %d per side", name, cfg.Width, cfg.Height, lim.MaxImageSide)
		return nil, fmt.Errorf("image dimensions %dx%d are outside the allowed range", cfg.Width, cfg.Height)
	}
	if kind == filesig.GIF {
		return sanitizeGIF(data, cfg, name)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		logger.Error("sanitizer: image decode failed name=%q kind=%s err=%v", name, kind, err)
		return nil, fmt.Errorf("%w: decode image: %v", ErrUnsupported, err)
	}
	var buf bytes.Buffer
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
		err = png.Encode(&buf, img)
	}
	if err != nil {
		logger.Error("sanitizer: image re-encode failed name=%q kind=%s err=%v", name, kind, err)
		return nil, fmt.Errorf("encode image: %w", err)
	}
	logger.Info("sanitizer: image sanitized name=%q %s -> %s %dx%d", name, kind, ext, cfg.Width, cfg.Height)
	return &Result{Data: buf.Bytes(), Ext: ext, Kind: kind}, nil
}

func sanitizeGIF(data []byte, cfg image.Config, name string) (*Result, error) {
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		logger.Error("sanitizer: gif decode failed name=%q err=%v", name, err)
		return nil, fmt.Errorf("%w: decode gif: %v", ErrUnsupported, err)
	}
	if len(g.Image) == 0 || len(g.Image) > maxGIFFrames || len(g.Image)*cfg.Width*cfg.Height > maxGIFPixels {
		logger.Warn("sanitizer: gif %q has %d frames of %dx%d, over the allowed budget", name, len(g.Image), cfg.Width, cfg.Height)
		return nil, fmt.Errorf("gif has too many frames for its size")
	}
	clean := &gif.GIF{Image: g.Image, Delay: g.Delay, LoopCount: g.LoopCount, Disposal: g.Disposal, Config: g.Config, BackgroundIndex: g.BackgroundIndex}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, clean); err != nil {
		logger.Error("sanitizer: gif re-encode failed name=%q err=%v", name, err)
		return nil, fmt.Errorf("encode gif: %w", err)
	}
	logger.Info("sanitizer: gif sanitized name=%q frames=%d %dx%d", name, len(g.Image), cfg.Width, cfg.Height)
	return &Result{Data: buf.Bytes(), Ext: ".gif", Kind: filesig.GIF}, nil
}
