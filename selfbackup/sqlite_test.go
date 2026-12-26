package selfbackup

import (
	"bytes"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func runsDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE backup_runs(id INTEGER PRIMARY KEY AUTOINCREMENT, started_at TEXT NOT NULL, finished_at TEXT, status TEXT NOT NULL, destination TEXT NOT NULL, error TEXT NOT NULL DEFAULT '')`); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestSQLiteRunsRecordAndReportTheNewest(t *testing.T) {
	r := SQLiteRuns{DB: runsDB(t)}
	if last, err := r.Last(); err != nil || last != nil {
		t.Fatalf("empty table: %+v, %v", last, err)
	}
	if _, err := r.DB.Exec(`INSERT INTO backup_runs(started_at, finished_at, status, destination) VALUES('2026-01-02T03:04:05Z','2026-01-02T03:04:09Z','succeeded','x')`); err != nil {
		t.Fatal(err)
	}
	last, err := r.Last()
	if err != nil || !last.FinishedAt.Equal(time.Date(2026, 1, 2, 3, 4, 9, 0, time.UTC)) {
		t.Fatalf("RFC 3339 row: %+v, %v", last, err)
	}
	if recent, err := r.StartedWithin(dueAfter); err != nil || recent {
		t.Fatalf("old run counted as recent: %v, %v", recent, err)
	}
	id, err := r.Start(Destination)
	if err != nil {
		t.Fatal(err)
	}
	if recent, err := r.StartedWithin(dueAfter); err != nil || !recent {
		t.Fatalf("new run not recent: %v, %v", recent, err)
	}
	if err := r.Finish(id, "failed", "boom"); err != nil {
		t.Fatal(err)
	}
	if last, err = r.Last(); err != nil || last.Status != "failed" || last.Error != "boom" || time.Since(last.FinishedAt) > time.Minute {
		t.Fatalf("last = %+v, %v", last, err)
	}
	if err := r.Finish(id+9, "failed", ""); err == nil {
		t.Fatal("finishing an unknown run must fail")
	}
}

func TestSQLiteSnapshotIsADatabase(t *testing.T) {
	b, err := SQLiteSnapshot(runsDB(t), "")
	if err != nil || !bytes.HasPrefix(b, []byte("SQLite format 3\x00")) {
		t.Fatalf("snapshot: %d bytes, %v", len(b), err)
	}
}

func TestRunnerRunsOnlyWhenDueAndOneAtATime(t *testing.T) {
	mode, dumps := ModeHosted, 0
	runs := SQLiteRuns{DB: runsDB(t)}
	r := &Runner{Recent: runs.StartedWithin, Engine: &Engine{
		Settings: func() Settings {
			return Settings{Mode: mode, RepoURL: "https://example.test/r.git", Token: "t", Passphrase: "p"}
		},
		Runs:   runs,
		Prefix: func() string { return "x" },
		Dump:   func() ([]byte, error) { dumps++; return nil, errors.New("no dump") },
		OnFail: func(error) {},
	}}
	r.runIfDue()
	if dumps != 0 {
		t.Fatal("hosted mode must not run here")
	}
	mode = ModeSelfHosted
	r.runIfDue()
	r.runIfDue()
	if dumps != 1 {
		t.Fatalf("dumps = %d, want 1: the second check is not due", dumps)
	}
	r.busy.Store(true)
	if err := r.Enqueue(); !errors.Is(err, ErrBusy) {
		t.Fatalf("Enqueue while busy = %v", err)
	}
	if ok, _ := r.Run("manual"); ok || dumps != 1 {
		t.Fatal("a second run started while one was busy")
	}
}
