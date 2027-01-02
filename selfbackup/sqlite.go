package selfbackup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/redis"
)

const (
	firstCheck = time.Minute
	checkEvery = time.Hour
	dueAfter   = 23 * time.Hour
)

var ErrBusy = errors.New("a backup is already running")

// SettingKeys are the settings rows the backup page owns.
var SettingKeys = []string{KeyMode, KeyRepoURL, KeyBranch, KeyToken, KeyPassphrase}

// SealedKey reports whether a settings row of the backup page is a secret.
func SealedKey(key string) bool { return key == KeyToken || key == KeyPassphrase }

// LoadFrom is Load for a store whose reads can fail.
func LoadFrom(get func(key string) (string, error)) (Settings, error) {
	vals := map[string]string{}
	for _, k := range SettingKeys {
		v, err := get(k)
		if err != nil {
			return Settings{}, fmt.Errorf("read backup setting %s: %w", k, err)
		}
		vals[k] = v
	}
	return Load(func(k string) string { return vals[k] }), nil
}

// SQLiteRuns records runs in the app's own backup_runs table.
type SQLiteRuns struct{ DB *sql.DB }

func (r SQLiteRuns) Start(destination string) (int64, error) {
	res, err := r.DB.Exec(`INSERT INTO backup_runs(started_at, status, destination) VALUES(CURRENT_TIMESTAMP, 'running', ?)`, destination)
	if err != nil {
		return 0, fmt.Errorf("insert backup run destination=%s: %w", destination, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read backup run id destination=%s: %w", destination, err)
	}
	return id, nil
}

func (r SQLiteRuns) Finish(id int64, status, errMsg string) error {
	res, err := r.DB.Exec(`UPDATE backup_runs SET finished_at=CURRENT_TIMESTAMP, status=?, error=? WHERE id=?`, status, errMsg, id)
	if err != nil {
		return fmt.Errorf("update backup run id=%d status=%s: %w", id, status, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("backup run id=%d rows affected: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("backup run id=%d not found", id)
	}
	return nil
}

// Last returns the newest run, or nil when there is none.
func (r SQLiteRuns) Last() (*LastRun, error) {
	var last LastRun
	var finished sql.NullInt64
	err := r.DB.QueryRow(`SELECT status, error, CAST(strftime('%s', finished_at) AS INTEGER) FROM backup_runs ORDER BY id DESC LIMIT 1`).Scan(&last.Status, &last.Error, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read latest backup run: %w", err)
	}
	if finished.Valid {
		last.FinishedAt = time.Unix(finished.Int64, 0).UTC()
	}
	return &last, nil
}

func (r SQLiteRuns) StartedWithin(d time.Duration) (bool, error) {
	var n int
	since := fmt.Sprintf("-%d seconds", int(d.Seconds()))
	if err := r.DB.QueryRow(`SELECT COUNT(*) FROM backup_runs WHERE datetime(started_at) > datetime('now', ?)`, since).Scan(&n); err != nil {
		return false, fmt.Errorf("check recent backup runs: %w", err)
	}
	return n > 0, nil
}

// SQLiteSnapshot copies db to a scratch file under tmpRoot (empty for the
// system one) and returns its bytes.
func SQLiteSnapshot(db *sql.DB, tmpRoot string) ([]byte, error) {
	dir, err := os.MkdirTemp(tmpRoot, "selfbackup-")
	if err != nil {
		return nil, fmt.Errorf("create snapshot dir: %w", err)
	}
	defer func() {
		if rerr := os.RemoveAll(dir); rerr != nil {
			logger.Error("Backup: removing snapshot dir %s failed: %v", dir, rerr)
		}
	}()
	path := filepath.Join(dir, "snapshot.db")
	if _, err := db.Exec(`VACUUM INTO ?`, path); err != nil {
		return nil, fmt.Errorf("vacuum into %s: %w", path, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read snapshot %s: %w", path, err)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("snapshot %s is empty", path)
	}
	return data, nil
}

// Runner runs an engine one backup at a time: daily from Loop and on demand
// from Enqueue.
type Runner struct {
	Engine *Engine
	Recent func(within time.Duration) (bool, error)

	busy atomic.Bool
}

func (r *Runner) Run(why string) (bool, string) {
	if !r.busy.CompareAndSwap(false, true) {
		logger.Warn("Backup: %s run skipped, another one is in progress", why)
		return false, ErrBusy.Error()
	}
	defer r.busy.Store(false)
	return r.run(why)
}

func (r *Runner) run(why string) (bool, string) {
	ok, msg := r.Engine.Run()
	if !ok {
		logger.Error("Backup: %s run failed: %s", why, msg)
	}
	return ok, msg
}

// Enqueue starts a run in the background, or reports ErrBusy.
func (r *Runner) Enqueue() error {
	if !r.busy.CompareAndSwap(false, true) {
		return ErrBusy
	}
	go func() {
		defer r.busy.Store(false)
		r.run("manual")
	}()
	return nil
}

func (r *Runner) runIfDue() {
	if !r.Engine.Settings().SelfHosted() {
		return
	}
	recent, err := r.Recent(dueAfter)
	if err != nil {
		logger.Error("Backup: schedule check failed: %v", err)
		return
	}
	if !recent {
		redis.RunOncePer("self_backup", dueAfter, func() { r.Run("scheduled") })
	}
}

// Loop runs a backup whenever the last one is a day old. The age comes from
// the recorded runs, so restarts neither skip nor repeat one.
func (r *Runner) Loop(ctx context.Context) {
	first := time.NewTimer(firstCheck)
	defer first.Stop()
	tick := time.NewTicker(checkEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-first.C:
		case <-tick.C:
		}
		r.runIfDue()
	}
}
