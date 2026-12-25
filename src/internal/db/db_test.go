package db

import (
	"context"
	"path/filepath"
	"testing"
)

func TestOpenPragmasAndJSON1(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer func() { _ = d.Close() }()

	ver, err := d.Version(ctx)
	if err != nil || ver == "" {
		t.Fatalf("Version failed: v=%q err=%v", ver, err)
	}

	var fk, bt int
	var jm string
	if err := d.Write.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("write foreign_keys=%d err=%v", fk, err)
	}
	if err := d.Read.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("read foreign_keys=%d err=%v", fk, err)
	}
	if err := d.Read.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&bt); err != nil || bt != 5000 {
		t.Fatalf("busy_timeout=%d err=%v", bt, err)
	}
	if err := d.Read.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&jm); err != nil || jm != "wal" {
		t.Fatalf("journal_mode=%q err=%v", jm, err)
	}

	var td string
	if err := d.Read.QueryRowContext(ctx, `SELECT json_extract('{"trade_date":"2026-12-24"}', '$.trade_date')`).Scan(&td); err != nil || td != "2026-12-24" {
		t.Fatalf("json_extract=%q err=%v", td, err)
	}
}
