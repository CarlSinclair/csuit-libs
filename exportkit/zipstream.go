package exportkit

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const ZipErrorsName = "EXPORT-ERRORS.txt"

type ZipEntry struct {
	Name     string
	Modified time.Time
	Data     []byte
	Open     func() (io.ReadCloser, error)
}

type ZipSkip struct {
	Name string
	Err  string
}

type zipWriter struct {
	w   io.Writer
	err error
}

func (z *zipWriter) Write(p []byte) (int, error) {
	if z.err != nil {
		return 0, z.err
	}
	n, err := z.w.Write(p)
	if err != nil {
		z.err = err
	}
	return n, err
}

func zipSkipLine(s ZipSkip) string {
	return s.Name + ": " + s.Err
}

func closeEntry(label, name string, rc io.Closer) {
	if err := rc.Close(); err != nil {
		logger.Warn("%s: zip entry %s: close failed: %v", label, name, err)
	}
}

func StreamZip(w http.ResponseWriter, label, filename string, entries []ZipEntry, prior []ZipSkip) []ZipSkip {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	w.Header().Set("Cache-Control", "no-store")
	out := &zipWriter{w: w}
	zw := zip.NewWriter(out)
	skipped := append([]ZipSkip(nil), prior...)
	for _, s := range prior {
		logger.Error("%s: zip %s: skipped %s", label, filename, zipSkipLine(s))
	}
	skip := func(name string, err error) {
		s := ZipSkip{Name: name, Err: err.Error()}
		skipped = append(skipped, s)
		logger.Error("%s: zip %s: skipped %s", label, filename, zipSkipLine(s))
	}
	now := time.Now().UTC()
	for _, e := range entries {
		if out.err != nil {
			skip(e.Name, out.err)
			continue
		}
		var src io.Reader = bytes.NewReader(e.Data)
		var rc io.ReadCloser
		if e.Open != nil {
			var err error
			rc, err = e.Open()
			if err != nil {
				skip(e.Name, err)
				continue
			}
			src = rc
		}
		mod := e.Modified
		if mod.IsZero() {
			mod = now
		}
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: e.Name, Method: zip.Deflate, Modified: mod})
		if err != nil {
			skip(e.Name, err)
			if rc != nil {
				closeEntry(label, e.Name, rc)
			}
			continue
		}
		if _, err := io.Copy(fw, src); err != nil {
			skip(e.Name, err)
		}
		if rc != nil {
			closeEntry(label, e.Name, rc)
		}
	}
	if len(skipped) > 0 && out.err == nil {
		var b strings.Builder
		fmt.Fprintf(&b, "%d file(s) could not be exported:\n\n", len(skipped))
		for _, s := range skipped {
			b.WriteString(zipSkipLine(s) + "\n")
		}
		if fw, err := zw.CreateHeader(&zip.FileHeader{Name: ZipErrorsName, Method: zip.Deflate, Modified: now}); err != nil {
			logger.Error("%s: zip %s: writing %s failed: %v", label, filename, ZipErrorsName, err)
		} else if _, err := fw.Write([]byte(b.String())); err != nil {
			logger.Error("%s: zip %s: writing %s failed: %v", label, filename, ZipErrorsName, err)
		}
	}
	if err := zw.Close(); err != nil {
		logger.Error("%s: zip %s: close failed entries=%d skipped=%d: %v", label, filename, len(entries), len(skipped), err)
	}
	return skipped
}
