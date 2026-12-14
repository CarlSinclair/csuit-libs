package account

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync/atomic"
	"testing/fstest"

	"github.com/CarlSinclair/csuit-libs/goosedb"
	"github.com/CarlSinclair/csuit-libs/sqlretry"
)

var memSeq atomic.Int64

//go:embed baseline.sql
var coreBaseline string

const gooseUp = "-- +goose Up\n"

// Baseline returns the account schema every service shares (users, settings,
// login tokens, refresh tokens, passkeys, 2FA prefs, recovery codes). The
// service's extra users columns, if any, are spliced into the users table.
func Baseline(userColumns string) string {
	if userColumns != "" && !strings.HasSuffix(userColumns, "\n") {
		userColumns += "\n"
	}
	return strings.Replace(coreBaseline, "{{USER_COLUMNS}}", userColumns, 1)
}

func composeMigrations(product fs.FS, userColumns string) (fs.FS, error) {
	out := fstest.MapFS{}
	entries, err := fs.ReadDir(product, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read service migrations: %w", err)
	}
	for _, e := range entries {
		raw, err := fs.ReadFile(product, "migrations/"+e.Name())
		if err != nil {
			return nil, fmt.Errorf("read service migration %s: %w", e.Name(), err)
		}
		if e.Name() == "001_baseline.sql" {
			raw = []byte(gooseUp + Baseline(userColumns) + strings.TrimPrefix(string(raw), gooseUp))
		}
		out["migrations/"+e.Name()] = &fstest.MapFile{Data: raw}
	}
	if _, ok := out["migrations/001_baseline.sql"]; !ok {
		return nil, errors.New("service migrations have no 001_baseline.sql")
	}
	return out, nil
}

// OpenOwn opens (creating it) the service's own SQLite file beside the
// platform database and applies the shared account schema plus the service's
// own migrations, whose 001_baseline.sql holds only the service's own tables.
func OpenOwn(plat *sql.DB, name string, product fs.FS, userColumns string) (*sql.DB, error) {
	var file string
	if plat != nil {
		var err error
		if file, err = FileBeside(plat, name+".db"); err != nil {
			return nil, err
		}
	}
	return OpenFile(file, name, product, userColumns)
}

// OpenFile is OpenOwn for a service that has no platform database: it opens
// (creating it) the SQLite file at path, or an in-memory database when file is
// empty, and applies the shared account schema plus the service's migrations.
func OpenFile(file, name string, product fs.FS, userColumns string) (*sql.DB, error) {
	migrations, err := composeMigrations(product, userColumns)
	if err != nil {
		return nil, err
	}
	var db *sql.DB
	if file == "" {
		dsn := fmt.Sprintf("file:%s%dmem?mode=memory&cache=shared&_pragma=foreign_keys(1)", strings.ToLower(name), memSeq.Add(1))
		if db, err = sql.Open("sqlite", dsn); err != nil {
			return nil, fmt.Errorf("open %s memory database: %w", name, err)
		}
		db.SetMaxOpenConns(1)
	} else {
		dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)", file)
		if db, err = sqlretry.Open(dsn); err != nil {
			return nil, fmt.Errorf("open %s database %s: %w", name, file, err)
		}
	}
	if err := goosedb.Up(context.Background(), goosedb.Config{Name: name + " " + file, DB: db, Dialect: goosedb.SQLite, FS: migrations, Dir: "migrations"}); err != nil {
		db.Close()
		return nil, err
	}
	if file != "" {
		for _, f := range []string{file, file + "-wal", file + "-shm"} {
			if err := os.Chmod(f, 0o660); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("make %s group-writable: %w", f, err)
			}
		}
	}
	return db, nil
}
