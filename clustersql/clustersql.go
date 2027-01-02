// Package clustersql opens MariaDB so that the same code is correct on one
// server and on a cluster whose servers all accept writes.
//
// In such a cluster two servers can change the same row at the same moment. The
// database settles it by cancelling one of the transactions with error 1213,
// often only at COMMIT. Three things follow, and this package covers each:
//
//   - A cancelled transaction is already rolled back on the server, and the
//     statements after it would run and be saved one by one. Here the whole
//     transaction stays failed: every later statement and the commit return the
//     conflict, so a swallowed error cannot save half of the work.
//   - A single statement outside a transaction had no effect when it is
//     cancelled, so it is simply run again. Retry does that for a transaction.
//   - SELECT ... FOR UPDATE and GET_LOCK hold on their own server only, and an
//     update that changes nothing is not sent to the others. Guard takes a lock
//     that counts on every server.
package clustersql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/go-sql-driver/mysql"
)

const (
	codeConflict = 1213
	// codeNotReady is what a server answers while the cluster decides who is
	// still there after another server disappeared.
	codeNotReady = 1047

	conflictTries = 6
)

var (
	// readyWait covers the time a cluster needs to carry on without a lost
	// server.
	readyWait = 20 * time.Second
	readyStep = 250 * time.Millisecond
)

func hasCode(err error, code uint16) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == code
}

// IsConflict reports that the database cancelled the work because of another
// transaction. Nothing of it was saved and it can be run again.
func IsConflict(err error) bool { return hasCode(err, codeConflict) }

// IsNotReady reports that the server refuses statements for the moment.
func IsNotReady(err error) bool { return hasCode(err, codeNotReady) }

// Retry runs fn again when it lost against another transaction. fn must do its
// whole transaction, from begin to commit, and nothing outside the database:
// it can run several times.
func Retry(ctx context.Context, what string, fn func() error) error {
	return retry(ctx, what, IsConflict, fn)
}

func retry(ctx context.Context, what string, again func(error) bool, fn func() error) error {
	start := time.Now()
	for try, conflicts := 1, 0; ; try++ {
		err := fn()
		if err == nil || !again(err) {
			return err
		}
		wait := readyStep
		if IsConflict(err) {
			if conflicts++; conflicts >= conflictTries {
				logger.Error("database: %s lost against another transaction %d times, giving up: %v", what, conflicts, err)
				return err
			}
			wait = time.Duration(conflicts)*15*time.Millisecond + rand.N(20*time.Millisecond)
			logger.Info("database: %s lost against another transaction, running it again (attempt %d)", what, try+1)
		} else {
			if time.Since(start) >= readyWait {
				logger.Error("database: %s: the server was still not ready after %s: %v", what, readyWait, err)
				return err
			}
			if try == 1 {
				logger.Warn("database: %s: the server is not ready, waiting for it: %v", what, err)
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w (stopped waiting: %v)", err, ctx.Err())
		case <-time.After(wait):
		}
	}
}

// GuardTable holds the rows Guard locks. Every database that uses Guard creates
// it in its own migrations.
const GuardTable = `CREATE TABLE IF NOT EXISTS write_guards (
  slot INT NOT NULL PRIMARY KEY,
  uses BIGINT UNSIGNED NOT NULL DEFAULT 1
) ENGINE=InnoDB`

const guardSlots = 1024

func guardSlot(name string) int {
	h := fnv.New32a()
	h.Write([]byte(name))
	return int(h.Sum32() % guardSlots)
}

// Execer is a transaction, or a connection inside one.
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Guard lets one transaction at a time past it for a name, on all servers
// together: on the same server the second waits, and on another one the later
// commit is cancelled as a conflict. Take it before the first read, and run the
// transaction through Retry. Two names can share a row, which only makes them
// wait for each other.
func Guard(ctx context.Context, tx Execer, name string) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO write_guards (slot, uses) VALUES (?, 1) ON DUPLICATE KEY UPDATE uses = uses + 1`, guardSlot(name)); err != nil {
		return fmt.Errorf("guard %s: %w", name, err)
	}
	return nil
}

// Open is sql.Open("mysql", dsn) with the behaviour described above.
func Open(dsn string) (*sql.DB, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, fmt.Errorf("read database address: %w", err)
	}
	inner, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	return sql.OpenDB(connector{inner}), nil
}

type connector struct{ driver.Connector }

func (c connector) Connect(ctx context.Context) (driver.Conn, error) {
	inner, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return wrap(inner)
}

const codeUnknownVariable = 1193

// CatchUp returns once this server has applied everything the other servers had
// committed before the call. Code that took a lock outside the database needs
// it before it reads: the last holder may have written on another server a
// moment ago.
func CatchUp(ctx context.Context, db *sql.DB) error {
	var one int
	err := db.QueryRowContext(ctx, `SET STATEMENT wsrep_sync_wait=1 FOR SELECT 1`).Scan(&one)
	if hasCode(err, codeUnknownVariable) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("catch up with the other servers: %w", err)
	}
	return nil
}
