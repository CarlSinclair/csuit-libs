package clustersql

import (
	"context"
	"database/sql/driver"
	"fmt"
	"strings"
)

// fullConn is what the MySQL driver's connections implement.
type fullConn interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.QueryerContext
	driver.NamedValueChecker
	driver.Pinger
	driver.SessionResetter
	driver.Validator
}

type fullStmt interface {
	driver.Stmt
	driver.StmtExecContext
	driver.StmtQueryContext
	driver.NamedValueChecker
}

type fullRows interface {
	driver.Rows
	driver.RowsNextResultSet
	driver.RowsColumnTypeDatabaseTypeName
	driver.RowsColumnTypeNullable
	driver.RowsColumnTypePrecisionScale
	driver.RowsColumnTypeScanType
}

func wrap(inner driver.Conn) (driver.Conn, error) {
	full, ok := inner.(fullConn)
	if !ok {
		inner.Close()
		return nil, fmt.Errorf("the MySQL driver's connection %T lacks a method this package needs", inner)
	}
	return &conn{fullConn: full}, nil
}

type conn struct {
	fullConn
	inTx bool
	// lost is the error that cancelled the running transaction.
	lost error
}

func (c *conn) begun() { c.inTx, c.lost = true, nil }
func (c *conn) ended() { c.inTx, c.lost = false, nil }

func (c *conn) note(err error) error {
	if c.inTx && c.lost == nil && (IsConflict(err) || IsNotReady(err)) {
		c.lost = err
	}
	return err
}

func (c *conn) gone() error {
	return fmt.Errorf("this transaction was already cancelled: %w", c.lost)
}

func again(err error) bool { return IsConflict(err) || IsNotReady(err) }

func (c *conn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

func (c *conn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	var inner driver.Tx
	err := retry(ctx, "begin", again, func() (err error) {
		inner, err = c.fullConn.BeginTx(ctx, opts)
		return err
	})
	if err != nil {
		return nil, err
	}
	c.begun()
	return &tx{inner: inner, c: c}, nil
}

type tx struct {
	inner driver.Tx
	c     *conn
}

func (t *tx) Commit() error {
	if t.c.lost != nil {
		err := t.c.gone()
		if rbErr := t.Rollback(); rbErr != nil {
			return fmt.Errorf("%w (rollback also failed: %v)", err, rbErr)
		}
		return err
	}
	defer t.c.ended()
	return t.inner.Commit()
}

func (t *tx) Rollback() error {
	defer t.c.ended()
	return t.inner.Rollback()
}

// Code that needs one connection for a lock starts its transaction as text.
func keyword(query string) string {
	q := strings.TrimRight(strings.TrimSpace(query), "; \n\t")
	if len(q) > len("START TRANSACTION") {
		return ""
	}
	return strings.ToUpper(q)
}

// severalStatements reports that a part of the query can have been saved before
// another part was cancelled, so it must not run again.
func severalStatements(query string) bool {
	return strings.Contains(strings.TrimRight(strings.TrimSpace(query), "; \n\t"), ";")
}

func (c *conn) run(ctx context.Context, query string, fn func() error) error {
	if c.inTx {
		if c.lost != nil {
			return c.gone()
		}
		return c.note(fn())
	}
	if severalStatements(query) {
		return fn()
	}
	return retry(ctx, "statement", again, fn)
}

func (c *conn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	var res driver.Result
	exec := func() (err error) {
		res, err = c.fullConn.ExecContext(ctx, query, args)
		return err
	}
	switch keyword(query) {
	case "BEGIN", "START TRANSACTION":
		err := retry(ctx, "begin", again, exec)
		if err == nil {
			c.begun()
		}
		return res, err
	case "ROLLBACK":
		defer c.ended()
		err := exec()
		return res, err
	case "COMMIT":
		if c.lost != nil {
			err := c.gone()
			if _, rbErr := c.fullConn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK", nil); rbErr != nil {
				return nil, fmt.Errorf("%w (rollback also failed: %v)", err, rbErr)
			}
			c.ended()
			return nil, err
		}
		err := exec()
		if err == nil {
			c.ended()
		}
		return res, err
	}
	err := c.run(ctx, query, exec)
	return res, err
}

func (c *conn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	var out driver.Rows
	err := c.run(ctx, query, func() (err error) {
		out, err = c.fullConn.QueryContext(ctx, query, args)
		return err
	})
	if err != nil {
		return nil, err
	}
	return c.rows(out), nil
}

func (c *conn) Prepare(query string) (driver.Stmt, error) {
	return c.PrepareContext(context.Background(), query)
}

func (c *conn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	var inner driver.Stmt
	err := c.run(ctx, query, func() (err error) {
		inner, err = c.fullConn.PrepareContext(ctx, query)
		return err
	})
	if err != nil {
		return nil, err
	}
	full, ok := inner.(fullStmt)
	if !ok {
		inner.Close()
		return nil, fmt.Errorf("the MySQL driver's statement %T lacks a method this package needs", inner)
	}
	return &stmt{fullStmt: full, c: c, query: query}, nil
}

func (c *conn) ResetSession(ctx context.Context) error {
	c.ended()
	return c.fullConn.ResetSession(ctx)
}

type stmt struct {
	fullStmt
	c     *conn
	query string
}

func (s *stmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	var res driver.Result
	err := s.c.run(ctx, s.query, func() (err error) {
		res, err = s.fullStmt.ExecContext(ctx, args)
		return err
	})
	return res, err
}

func (s *stmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	var out driver.Rows
	err := s.c.run(ctx, s.query, func() (err error) {
		out, err = s.fullStmt.QueryContext(ctx, args)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.c.rows(out), nil
}

// rows notices a conflict that only shows while the result is read.
func (c *conn) rows(inner driver.Rows) driver.Rows {
	full, ok := inner.(fullRows)
	if !ok || !c.inTx {
		return inner
	}
	return &rows{fullRows: full, c: c}
}

type rows struct {
	fullRows
	c *conn
}

func (r *rows) Next(dest []driver.Value) error { return r.c.note(r.fullRows.Next(dest)) }

func (r *rows) NextResultSet() error { return r.c.note(r.fullRows.NextResultSet()) }
