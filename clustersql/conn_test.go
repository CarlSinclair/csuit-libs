package clustersql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

var (
	conflict = &mysql.MySQLError{Number: codeConflict, Message: "deadlock"}
	notReady = &mysql.MySQLError{Number: codeNotReady, Message: "not prepared"}
)

// fake answers each statement with the next planned error and records what ran.
type fake struct {
	plan map[string][]error
	ran  []string
}

func (f *fake) do(q string) error {
	f.ran = append(f.ran, q)
	if errs := f.plan[q]; len(errs) > 0 {
		f.plan[q] = errs[1:]
		return errs[0]
	}
	return nil
}

func (f *fake) Connect(context.Context) (driver.Conn, error)                 { return f, nil }
func (f *fake) Driver() driver.Driver                                        { return nil }
func (f *fake) Close() error                                                 { return nil }
func (f *fake) Ping(context.Context) error                                   { return nil }
func (f *fake) ResetSession(context.Context) error                           { return nil }
func (f *fake) IsValid() bool                                                { return true }
func (f *fake) CheckNamedValue(*driver.NamedValue) error                     { return nil }
func (f *fake) Begin() (driver.Tx, error)                                    { return f, f.do("begin") }
func (f *fake) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) { return f, f.do("begin") }
func (f *fake) Commit() error                                                { return f.do("commit") }
func (f *fake) Rollback() error                                              { return f.do("rollback") }
func (f *fake) Prepare(q string) (driver.Stmt, error)                        { return &fakeStmt{f, q}, nil }
func (f *fake) PrepareContext(_ context.Context, q string) (driver.Stmt, error) {
	return &fakeStmt{f, q}, nil
}

func (f *fake) ExecContext(_ context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	if len(args) > 0 {
		return nil, driver.ErrSkip
	}
	return driver.ResultNoRows, f.do(q)
}

func (f *fake) QueryContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Rows, error) {
	return &fakeRows{f: f, q: q}, f.do(q)
}

type fakeStmt struct {
	f *fake
	q string
}

func (s *fakeStmt) Close() error                               { return nil }
func (s *fakeStmt) NumInput() int                              { return -1 }
func (s *fakeStmt) CheckNamedValue(*driver.NamedValue) error   { return nil }
func (s *fakeStmt) Exec([]driver.Value) (driver.Result, error) { return nil, s.f.do(s.q) }
func (s *fakeStmt) Query([]driver.Value) (driver.Rows, error)  { return nil, s.f.do(s.q) }
func (s *fakeStmt) ExecContext(context.Context, []driver.NamedValue) (driver.Result, error) {
	return driver.ResultNoRows, s.f.do(s.q)
}
func (s *fakeStmt) QueryContext(context.Context, []driver.NamedValue) (driver.Rows, error) {
	return &fakeRows{f: s.f, q: s.q}, s.f.do(s.q)
}

type fakeRows struct {
	f *fake
	q string
}

func (r *fakeRows) Columns() []string { return []string{"a"} }
func (r *fakeRows) Close() error      { return nil }
func (r *fakeRows) Next([]driver.Value) error {
	if err := r.f.do(r.q + "/read"); err != nil {
		return err
	}
	return io.EOF
}
func (r *fakeRows) HasNextResultSet() bool                            { return false }
func (r *fakeRows) NextResultSet() error                              { return io.EOF }
func (r *fakeRows) ColumnTypeDatabaseTypeName(int) string             { return "" }
func (r *fakeRows) ColumnTypeNullable(int) (bool, bool)               { return false, false }
func (r *fakeRows) ColumnTypePrecisionScale(int) (int64, int64, bool) { return 0, 0, false }
func (r *fakeRows) ColumnTypeScanType(int) reflect.Type               { return reflect.TypeFor[string]() }

func open(t *testing.T, plan map[string][]error) (*sql.DB, *fake) {
	t.Helper()
	f := &fake{plan: plan}
	db := sql.OpenDB(connector{f})
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db, f
}

func TestSwallowedConflictCannotBeCommitted(t *testing.T) {
	for name, step := range map[string]func(tx *sql.Tx) error{
		"exec":     func(tx *sql.Tx) error { _, err := tx.Exec("one"); return err },
		"prepared": func(tx *sql.Tx) error { _, err := tx.Exec("one", 1); return err },
		"query":    func(tx *sql.Tx) error { var a string; return tx.QueryRow("one").Scan(&a) },
	} {
		t.Run(name, func(t *testing.T) {
			db, f := open(t, map[string][]error{"one": {conflict}})
			tx, err := db.Begin()
			if err != nil {
				t.Fatal(err)
			}
			if err := step(tx); !IsConflict(err) {
				t.Fatalf("first statement: %v", err)
			}
			if _, err := tx.Exec("two"); !IsConflict(err) {
				t.Fatalf("a statement after the conflict ran: %v", err)
			}
			if err := tx.Commit(); !IsConflict(err) {
				t.Fatalf("commit: %v", err)
			}
			if slices.Contains(f.ran, "two") || slices.Contains(f.ran, "commit") {
				t.Fatalf("ran %v", f.ran)
			}
			if _, err := db.Exec("three"); err != nil {
				t.Fatalf("the connection stayed failed: %v", err)
			}
		})
	}
}

func TestConflictWhileReadingRows(t *testing.T) {
	db, f := open(t, map[string][]error{"sel/read": {conflict}})
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	var a string
	if err := tx.QueryRow("sel").Scan(&a); !IsConflict(err) {
		t.Fatalf("read: %v", err)
	}
	if err := tx.Commit(); !IsConflict(err) || slices.Contains(f.ran, "commit") {
		t.Fatalf("commit: %v, ran %v", err, f.ran)
	}
}

func TestTransactionStartedAsText(t *testing.T) {
	db, f := open(t, map[string][]error{"one": {conflict}})
	ctx := context.Background()
	c, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, step := range []struct {
		q    string
		lost bool
	}{{"START TRANSACTION", false}, {"one", true}, {"two", true}, {"COMMIT", true}, {"three", false}} {
		if _, err := c.ExecContext(ctx, step.q); IsConflict(err) != step.lost {
			t.Fatalf("%s: %v", step.q, err)
		}
	}
	if want := []string{"START TRANSACTION", "one", "ROLLBACK", "three"}; !slices.Equal(f.ran, want) {
		t.Fatalf("ran %v, want %v", f.ran, want)
	}
}

func TestSingleStatementRunsAgain(t *testing.T) {
	readyStep = time.Millisecond
	db, f := open(t, map[string][]error{"one": {conflict, notReady, conflict}, "a; b": {conflict}, "begin": {notReady}})
	if _, err := db.Exec("one"); err != nil {
		t.Fatal(err)
	}
	if len(f.ran) != 4 {
		t.Fatalf("ran %v", f.ran)
	}
	if _, err := db.Exec("a; b"); !IsConflict(err) {
		t.Fatalf("several statements at once must not run again: %v", err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin while the cluster settles: %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
}

func TestRetryGivesUpAndKeepsOtherErrors(t *testing.T) {
	n := 0
	if err := Retry(t.Context(), "test", func() error { n++; return conflict }); !IsConflict(err) || n != conflictTries {
		t.Fatalf("n=%d err=%v", n, err)
	}
	other := errors.New("no stock")
	n = 0
	if err := Retry(t.Context(), "test", func() error { n++; return other }); err != other || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}
