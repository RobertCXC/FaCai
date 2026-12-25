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
type DB struct {
	Write *sql.DB
	Read  *sql.DB
	Path  string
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

// Open initializes SQLite with WAL, busy_timeout, foreign_keys, and JSON1 enabled on every connection.
func Open(ctx context.Context, dbPath string) (*DB, error) {
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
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

	readDB, err := sql.Open("sqlite", dsn)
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

	return &DB{Write: writeDB, Read: readDB, Path: dbPath}, nil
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
	if d.Read != nil {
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
