package bannerkit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/CarlSinclair/csuit-libs/objstore"
)

const objTimeout = 20 * time.Second

type ObjectBlobs struct {
	Store  *objstore.Store
	Prefix string
}

func (o ObjectBlobs) key(id int64) string { return o.Prefix + strconv.FormatInt(id, 10) }

func (o ObjectBlobs) Put(id int64, data []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), objTimeout)
	defer cancel()
	return o.Store.Put(ctx, o.key(id), bytes.NewReader(data), int64(len(data)), "application/octet-stream")
}

func (o ObjectBlobs) Remove(id int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), objTimeout)
	defer cancel()
	return o.Store.Delete(ctx, o.key(id))
}

func (o ObjectBlobs) Read(id int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), objTimeout)
	defer cancel()
	rc, _, err := o.Store.Get(ctx, o.key(id))
	if err != nil {
		if errors.Is(err, objstore.ErrNotFound) {
			return nil, fmt.Errorf("%w: %v", os.ErrNotExist, err)
		}
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, MaxBytes+1))
}

func (o ObjectBlobs) ModTime(id int64) (time.Time, error) {
	ctx, cancel := context.WithTimeout(context.Background(), objTimeout)
	defer cancel()
	info, ok, err := o.Store.Stat(ctx, o.key(id))
	if err != nil {
		return time.Time{}, err
	}
	if !ok {
		return time.Time{}, os.ErrNotExist
	}
	return info.LastModified, nil
}
