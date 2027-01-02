package sanitizer

import (
	"errors"

	"github.com/CarlSinclair/csuit-libs/filesig"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/sanitizer/images"
)

// sanitizeImage leaves the work to package images and logs how it went.
func sanitizeImage(data []byte, kind filesig.Kind, name string, lim Limits) (*Result, error) {
	out, err := images.Sanitize(data, kind, images.Limits{MaxSide: lim.MaxImageSide, JPEGQuality: lim.JPEGQuality,
		Encode: lim.Encode, ShortSide: lim.ShortSide, ThumbSide: lim.ThumbSide})
	if errors.Is(err, images.ErrOverLimit) {
		logger.Warn("sanitizer: image refused name=%q kind=%s: %v", name, kind, err)
		return nil, err
	}
	if err != nil {
		logger.Error("sanitizer: image failed name=%q kind=%s err=%v", name, kind, err)
		return nil, err
	}
	logger.Info("sanitizer: image sanitized name=%q %s -> %s %dx%d", name, kind, out.Ext, out.Width, out.Height)
	return out, nil
}
