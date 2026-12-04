package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestOpenCreatesDirMigratesAndIsIdempotent(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "nested", "data") // 目录不存在，Open 应创建
	ctx := context.Background()

	s1, err := Open(dataDir)
	if err != nil {
		t.Fatalf("首次 Open: %v", err)
	}
	if got, want := schemaVersion(t, s1), len(migrations); got != want {
		t.Fatalf("user_version = %d，期望 %d", got, want)
	}
	for _, table := range []string{"slips", "slip_sequences"} {
		if !tableExists(t, s1, table) {
			t.Fatalf("缺少表 %s", table)
		}
	}
	setClock(s1, testClock)
	created, err := s1.CreateSlip(ctx, mustDraft(t, "幂等性检查"))
	if err != nil {
		t.Fatalf("CreateSlip: %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// 第二次打开：迁移不重放、数据仍在。
	s2, err := Open(dataDir)
	if err != nil {
		t.Fatalf("再次 Open: %v", err)
	}
	t.Cleanup(func() { s2.Close() })
	if got, want := schemaVersion(t, s2), len(migrations); got != want {
		t.Fatalf("再次打开后 user_version = %d，期望 %d", got, want)
	}
	got, err := s2.GetSlip(ctx, created.ID)
	if err != nil {
		t.Fatalf("再次打开后 GetSlip: %v", err)
	}
	if got.Summary != "幂等性检查" {
		t.Fatalf("再次打开后摘要 = %q", got.Summary)
	}
}

func TestWALEnabled(t *testing.T) {
	s := newTestStore(t)
	var mode string
	if err := s.db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatalf("读取 journal_mode: %v", err)
	}
	if mode != "wal" {
		t.Fatalf("journal_mode = %q，期望 wal", mode)
	}
}

func schemaVersion(t *testing.T, s *Store) int {
	t.Helper()
	var v int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatalf("读取 user_version: %v", err)
	}
	return v
}

func tableExists(t *testing.T, s *Store, name string) bool {
	t.Helper()
	var n int
	if err := s.db.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n); err != nil {
		t.Fatalf("查询 sqlite_master(%s): %v", name, err)
	}
	return n == 1
}
