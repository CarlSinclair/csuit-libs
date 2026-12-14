// Package bannerkit is the one storefront banner implementation: link
// validation, upload sanitising, the SQL row store, the on-disk image store,
// the image handler and the add/delete orchestration with rollback. Apps keep
// only their routes, flash keys and audit lines.
package bannerkit

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/filesig"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/sanitizer"
)

const (
	MaxBytes = 4 << 20
	// MaxForm is the multipart body limit for the add form.
	MaxForm = MaxBytes + 1<<20
)

var (
	ErrLinkInvalid = errors.New("bannerkit: link invalid")
	ErrNoFile      = errors.New("bannerkit: no file")
	ErrTooLarge    = errors.New("bannerkit: file too large")
	ErrBadImage    = errors.New("bannerkit: not a jpeg, png or webp image")
	ErrBadID       = errors.New("bannerkit: bad id")
)

type Banner struct {
	ID   int64
	Link string
	Ver  string
}

type Repo interface {
	Insert(link string) (int64, error)
	Delete(id int64) error
	List() ([]Banner, error)
}

type Blobs interface {
	Put(id int64, data []byte) error
	Remove(id int64) error
	Read(id int64) ([]byte, error)
	ModTime(id int64) (time.Time, error)
}

type Service struct {
	Repo  Repo
	Blobs Blobs
}

func New(db *sql.DB, dir string) *Service {
	return &Service{Repo: SQLRepo{DB: db}, Blobs: DiskBlobs{Dir: dir}}
}

// SafeLink returns the cleaned link: empty, a site-relative path, or http(s).
func SafeLink(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	if len(v) > 500 {
		return "", ErrLinkInvalid
	}
	if strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "//") {
		return v, nil
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", ErrLinkInvalid
	}
	return u.String(), nil
}

// List returns the banners that have an image, each with a cache-busting Ver.
func (s *Service) List() ([]Banner, error) {
	all, err := s.Repo.List()
	if err != nil {
		return nil, err
	}
	out := make([]Banner, 0, len(all))
	for _, b := range all {
		mod, rerr := s.Blobs.ModTime(b.ID)
		if rerr != nil {
			logger.Warn("bannerkit: banner %d has no image: %v", b.ID, rerr)
			continue
		}
		b.Ver = strconv.FormatInt(mod.Unix(), 10)
		out = append(out, b)
	}
	return out, nil
}

// Add validates the link and image, stores both, and returns the new id and
// the stored size. A failure after the row insert rolls the row back.
func (s *Service) Add(file io.Reader, filename, link string) (int64, int, error) {
	clean, err := SafeLink(link)
	if err != nil {
		return 0, 0, err
	}
	if file == nil {
		return 0, 0, ErrNoFile
	}
	res, err := sanitizer.Process(io.LimitReader(file, MaxBytes+1), filename, sanitizer.Limits{})
	if err != nil {
		if errors.Is(err, sanitizer.ErrTooLarge) {
			return 0, 0, ErrTooLarge
		}
		logger.Warn("bannerkit: upload %q rejected by sanitizer: %v", filename, err)
		return 0, 0, ErrBadImage
	}
	if res.Kind != filesig.JPEG && res.Kind != filesig.PNG && res.Kind != filesig.WebP {
		return 0, 0, ErrBadImage
	}
	id, err := s.Repo.Insert(clean)
	if err != nil {
		return 0, 0, fmt.Errorf("insert banner: %w", err)
	}
	if err := s.Blobs.Put(id, res.Data); err != nil {
		if derr := s.Repo.Delete(id); derr != nil {
			logger.Error("bannerkit: rolling back banner row %d after image write failed: %v", id, derr)
		}
		return 0, 0, fmt.Errorf("store banner %d image: %w", id, err)
	}
	return id, len(res.Data), nil
}

func (s *Service) Delete(id int64) error {
	if id <= 0 {
		return ErrBadID
	}
	if err := s.Repo.Delete(id); err != nil {
		return fmt.Errorf("delete banner %d row: %w", id, err)
	}
	if err := s.Blobs.Remove(id); err != nil {
		return fmt.Errorf("remove banner %d image: %w", id, err)
	}
	return nil
}

// ImageHandler serves GET .../{id} using the "id" path value.
func (s *Service) ImageHandler(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	data, err := s.Blobs.Read(id)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			logger.Error("bannerkit: reading banner %d: %v", id, err)
		}
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(data))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=300")
	if _, err := w.Write(data); err != nil && !logger.IsClientGone(err) {
		logger.Warn("bannerkit: write banner %d: %v", id, err)
	}
}

type SQLRepo struct{ DB *sql.DB }

func (r SQLRepo) Insert(link string) (int64, error) {
	res, err := r.DB.Exec(`INSERT INTO storefront_banners(link_url,created_at) VALUES(?,?)`, link, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r SQLRepo) Delete(id int64) error {
	_, err := r.DB.Exec(`DELETE FROM storefront_banners WHERE id=?`, id)
	return err
}

func (r SQLRepo) List() ([]Banner, error) {
	rows, err := r.DB.Query(`SELECT id,link_url FROM storefront_banners ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list storefront banners: %w", err)
	}
	defer rows.Close()
	var out []Banner
	for rows.Next() {
		var b Banner
		if err := rows.Scan(&b.ID, &b.Link); err != nil {
			return nil, fmt.Errorf("scan storefront banner: %w", err)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

type DiskBlobs struct{ Dir string }

func (d DiskBlobs) path(id int64) string { return filepath.Join(d.Dir, strconv.FormatInt(id, 10)) }

func (d DiskBlobs) Put(id int64, data []byte) error {
	if err := os.MkdirAll(d.Dir, 0o770); err != nil {
		return err
	}
	return os.WriteFile(d.path(id), data, 0o660)
}

func (d DiskBlobs) Remove(id int64) error {
	if err := os.Remove(d.path(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (d DiskBlobs) Read(id int64) ([]byte, error) { return os.ReadFile(d.path(id)) }

func (d DiskBlobs) ModTime(id int64) (time.Time, error) {
	st, err := os.Stat(d.path(id))
	if err != nil {
		return time.Time{}, err
	}
	return st.ModTime(), nil
}
