package db

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

const pragmaQuery = "_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"

// DB separates a single writer connection from a pooled reader to avoid SQLITE_BUSY.
// For in-memory databases, Write and Read share the same single-connection pool.
type DB struct {
	Write *sql.DB
	Read  *sql.DB
	Path  string
}

func isMemoryPath(dbPath string) bool {
	return dbPath == ":memory:" ||
		strings.HasPrefix(dbPath, "file::memory:") ||
		strings.Contains(dbPath, "mode=memory")
}

func buildDSN(dbPath string) string {
	slashPath := filepath.ToSlash(dbPath)
	// Avoid double prefix if caller passes ":memory:" or an explicit file: URI.
	if dbPath == ":memory:" || strings.HasPrefix(dbPath, "file:") {
		sep := "?"
		if strings.Contains(dbPath, "?") {
			sep = "&"
		}
		return dbPath + sep + pragmaQuery
	}
	return "file:" + slashPath + "?" + pragmaQuery
}

// Open initializes SQLite with WAL, busy_timeout, foreign_keys, and JSON1 enabled on every
// connection, and automatically runs pending schema migrations.
func Open(ctx context.Context, dbPath string) (*DB, error) {
	inMemory := isMemoryPath(dbPath)
	if !inMemory && !strings.HasPrefix(dbPath, "file:") {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}
	dsn := buildDSN(dbPath)

	writeDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open write sqlite: %w", err)
	}
	writeDB.SetMaxOpenConns(1)
	writeDB.SetMaxIdleConns(1)

	if err := writeDB.PingContext(ctx); err != nil {
		_ = writeDB.Close()
		return nil, fmt.Errorf("ping write sqlite: %w", err)
	}

	readDB := writeDB
	if !inMemory {
		readDB, err = sql.Open("sqlite", dsn)
		if err != nil {
			_ = writeDB.Close()
			return nil, fmt.Errorf("open read sqlite: %w", err)
		}
		readDB.SetMaxOpenConns(4)
		readDB.SetMaxIdleConns(4)

		if err := readDB.PingContext(ctx); err != nil {
			_ = readDB.Close()
			_ = writeDB.Close()
			return nil, fmt.Errorf("ping read sqlite: %w", err)
		}
	}

	d := &DB{Write: writeDB, Read: readDB, Path: dbPath}
	if err := d.migrate(ctx); err != nil {
		_ = d.Close()
		return nil, err
	}
	return d, nil
}

// withTx executes fn inside a single SQLite write transaction, rolling back automatically on error or panic.
func (d *DB) withTx(ctx context.Context, op string, fn func(tx *sql.Tx) error) error {
	tx, err := d.Write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin %s: %w", op, err)
	}
	defer func() {
		_ = tx.Rollback()
	}()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit %s: %w", op, err)
	}
	return nil
}

// Version returns the active SQLite engine version.
func (d *DB) Version(ctx context.Context) (string, error) {
	var v string
	if err := d.Read.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&v); err != nil {
		return "", err
	}
	return v, nil
}

// Close flushes and closes both connection pools.
func (d *DB) Close() error {
	var firstErr error
	if d.Read != nil && d.Read != d.Write {
		if err := d.Read.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if d.Write != nil {
		if err := d.Write.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
