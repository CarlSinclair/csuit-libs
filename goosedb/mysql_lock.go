package goosedb

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const mysqlLockSeconds = 120

// MySQL limits lock names to 64 characters, and a database name alone can be that long.
const mysqlLockName = `CONCAT('goosedb:', MD5(DATABASE()))`

// lockMySQL makes processes that start together on one database (stock and
// store) migrate one after the other. MySQL commits every ALTER on its own, so
// without it the second process fails on a column the first one just added.
// goose's own session locker does not cover creating its version table.
func lockMySQL(ctx context.Context, c Config) (func(), error) {
	if c.DB.Stats().MaxOpenConnections == 1 {
		return nil, fmt.Errorf("migrate %s: the pool needs at least 2 connections, one holds the migration lock", c.Name)
	}
	conn, err := c.DB.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("migrate %s: connect for the migration lock: %w", c.Name, err)
	}
	closeConn := func() {
		if err := conn.Close(); err != nil {
			logger.Warn("migrate %s: close the migration lock connection: %v", c.Name, err)
		}
	}
	var got sql.NullInt64
	if err := conn.QueryRowContext(ctx, `SELECT GET_LOCK(`+mysqlLockName+`, ?)`, mysqlLockSeconds).Scan(&got); err != nil {
		closeConn()
		return nil, fmt.Errorf("migrate %s: take the migration lock: %w", c.Name, err)
	}
	if got.Int64 != 1 {
		closeConn()
		return nil, fmt.Errorf("migrate %s: another process held the migration lock for %d seconds", c.Name, mysqlLockSeconds)
	}
	return func() {
		var released sql.NullInt64
		if err := conn.QueryRowContext(context.WithoutCancel(ctx), `SELECT RELEASE_LOCK(`+mysqlLockName+`)`).Scan(&released); err != nil {
			logger.Error("migrate %s: release the migration lock: %v", c.Name, err)
		} else if released.Int64 != 1 {
			logger.Error("migrate %s: the migration lock was lost while migrating", c.Name)
		}
		closeConn()
	}, nil
}
