package imagestore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/CarlSinclair/csuit-libs/objstore"
)

// DiskStore keeps objects as files under Root. URLBase is the public path or
// URL the folder is served from, without a trailing slash.
type DiskStore struct {
	Root    string
	URLBase string
	Mode    os.FileMode
}

func (d DiskStore) file(key string) (string, error) {
	clean := path.Clean("/" + key)
	if clean == "/" || strings.Contains(clean, "/.") {
		return "", fmt.Errorf("invalid image key %q", key)
	}
	return filepath.Join(d.Root, filepath.FromSlash(clean)), nil
}

func (d DiskStore) PublicURL(key string) string {
	return d.URLBase + "/" + strings.TrimPrefix(path.Clean("/"+key), "/")
}

func (d DiskStore) Stat(_ context.Context, key string) (objstore.Info, bool, error) {
	p, err := d.file(key)
	if err != nil {
		return objstore.Info{}, false, err
	}
	st, err := os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return objstore.Info{}, false, nil
	}
	if err != nil {
		return objstore.Info{}, false, err
	}
	return objstore.Info{Key: key, Size: st.Size()}, true, nil
}

func (d DiskStore) Put(_ context.Context, key string, r io.Reader, _ int64, _ string, _ ...objstore.PutOption) error {
	p, err := d.file(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o775); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(p), err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return fmt.Errorf("temp file in %s: %w", filepath.Dir(p), err)
	}
	name := tmp.Name()
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		os.Remove(name)
		return fmt.Errorf("write %s: %w", name, err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return fmt.Errorf("close %s: %w", name, err)
	}
	mode := d.Mode
	if mode == 0 {
		mode = 0o664
	}
	if err := os.Chmod(name, mode); err != nil {
		os.Remove(name)
		return fmt.Errorf("chmod %s: %w", name, err)
	}
	if err := os.Rename(name, p); err != nil {
		os.Remove(name)
		return fmt.Errorf("rename %s: %w", p, err)
	}
	return nil
}
