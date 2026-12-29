// Package imagestore is the one place that turns an uploaded image into a
// stored object: sanitize through lib/sanitizer, name it by content hash, make
// a thumbnail, and put it into a Store (R2 through lib/objstore, or a folder on
// disk) without re-uploading what is already there. Apps keep only their own
// key prefix and public-URL rules.
package imagestore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"io"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/objstore"
	"github.com/CarlSinclair/csuit-libs/sanitizer"
	xdraw "golang.org/x/image/draw"
)

// Store is what *objstore.Store already provides; DiskStore is the folder
// version.
type Store interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string, extra ...objstore.PutOption) error
	Stat(ctx context.Context, key string) (objstore.Info, bool, error)
	PublicURL(key string) string
}

type Options struct {
	Prefix    string
	NamePart  string
	ThumbSide int
	Limits    sanitizer.Limits
}

type Result struct {
	Key         string
	ThumbKey    string
	URL         string
	Ext         string
	ContentType string
	Bytes       int
	Existed     bool
}

func contentType(ext string) string {
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".avif":
		return "image/avif"
	}
	return "image/png"
}

// Save sanitizes r and stores it. The returned error is already logged with
// the file name; callers surface it to the user.
func Save(ctx context.Context, st Store, r io.Reader, filename string, o Options) (*Result, error) {
	if st == nil {
		return nil, errors.New("image storage is not configured")
	}
	res, err := sanitizer.Process(r, filename, o.Limits)
	if err != nil {
		return nil, err
	}
	if !res.Kind.IsImage() {
		logger.Warn("imagestore: %q is %s, not an image", filename, res.Kind)
		return nil, fmt.Errorf("%w: %q is not an image", sanitizer.ErrUnsupported, filename)
	}
	sum := sha256.Sum256(res.Data)
	part := o.NamePart
	if part == "" {
		part = "img_"
	}
	base := part + hex.EncodeToString(sum[:])[:24]
	out := &Result{Key: o.Prefix + base + res.Ext, Ext: res.Ext, ContentType: contentType(res.Ext), Bytes: len(res.Data)}
	out.URL = st.PublicURL(out.Key)
	if o.ThumbSide > 0 {
		out.ThumbKey = o.Prefix + base + "_thumb.jpg"
	}
	_, exists, serr := st.Stat(ctx, out.Key)
	if serr != nil {
		logger.Warn("imagestore: stat before put failed key=%q: %v", out.Key, serr)
	}
	if exists {
		out.Existed = true
		return out, nil
	}
	if err := st.Put(ctx, out.Key, bytes.NewReader(res.Data), int64(len(res.Data)), out.ContentType); err != nil {
		logger.Error("imagestore: put failed key=%q filename=%q: %v", out.Key, filename, err)
		return nil, fmt.Errorf("store image: %w", err)
	}
	if o.ThumbSide > 0 {
		if err := putThumb(ctx, st, out.ThumbKey, res.Data, o.ThumbSide); err != nil {
			logger.Error("imagestore: thumbnail failed key=%q filename=%q: %v", out.ThumbKey, filename, err)
			return nil, fmt.Errorf("store thumbnail: %w", err)
		}
	}
	logger.Info("imagestore: stored key=%q filename=%q bytes=%d", out.Key, filename, out.Bytes)
	return out, nil
}

func putThumb(ctx context.Context, st Store, key string, data []byte, side int) error {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("decode sanitized image: %w", err)
	}
	rect := image.Rect(0, 0, side, side)
	dst := image.NewRGBA(rect)
	xdraw.BiLinear.Scale(dst, rect, img, img.Bounds(), draw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 70}); err != nil {
		return fmt.Errorf("encode thumbnail: %w", err)
	}
	return st.Put(ctx, key, bytes.NewReader(buf.Bytes()), int64(buf.Len()), "image/jpeg")
}
