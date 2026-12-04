package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/slip"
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

// TestMigrateV1ToV2KeepsOldRows 手工构造一个 v1 库（v1 schema + 一行旧数据，
// user_version=1），再经 OpenFile 升级到 v2：旧行必须可读、新字段为 NULL，
// user_version 记录为当前迁移数，且新数据可以携带金额与日期。
func TestMigrateV1ToV2KeepsOldRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), DBFileName)
	ctx := context.Background()

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("打开 v1 库: %v", err)
	}
	for _, stmt := range migrations[0] {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			t.Fatalf("建立 v1 schema: %v", err)
		}
	}
	const oldID = "PS-20260101-0001"
	createdMs := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC).UnixMilli()
	if _, err := db.Exec(
		`INSERT INTO slips(id, summary, handler, source, status, created_at, updated_at, voided_at)
		 VALUES(?, '旧数据', '张三', 'desktop', 'active', ?, ?, NULL)`,
		oldID, createdMs, createdMs); err != nil {
		db.Close()
		t.Fatalf("写入 v1 旧数据: %v", err)
	}
	if _, err := db.Exec("PRAGMA user_version = 1"); err != nil {
		db.Close()
		t.Fatalf("标记 v1 版本: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("关闭 v1 库: %v", err)
	}

	s, err := OpenFile(path)
	if err != nil {
		t.Fatalf("升级打开: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	if got, want := schemaVersion(t, s), len(migrations); got != want || got != 2 {
		t.Fatalf("升级后 user_version = %d，期望 %d（v2）", got, want)
	}

	old, err := s.GetSlip(ctx, oldID)
	if err != nil {
		t.Fatalf("读取旧行: %v", err)
	}
	if old.Summary != "旧数据" || old.Handler != "张三" {
		t.Fatalf("旧行内容被破坏：%+v", old)
	}
	if old.AmountCents != nil || old.SlipDate != nil {
		t.Fatalf("旧行新字段应为 NULL，实际 AmountCents=%v SlipDate=%v", old.AmountCents, old.SlipDate)
	}

	// 升级后的库对新数据完整支持金额与日期。
	setClock(s, testClock)
	amount := int64(999)
	newSlip, err := s.CreateSlip(ctx, slip.Draft{
		Summary: "新数据", Handler: "李四", Source: slip.SourceMobile, AmountCents: &amount,
	})
	if err != nil {
		t.Fatalf("升级后 CreateSlip: %v", err)
	}
	if newSlip.AmountCents == nil || *newSlip.AmountCents != amount || newSlip.SlipDate == nil {
		t.Fatalf("升级后新单字段异常：%+v", newSlip)
	}
}

// TestOpenRejectsNewerSchema 覆盖迁移守卫：库的 schema 版本高于本程序支持
// 的迁移数时必须报错，而不是带着未知的表结构继续读写。
func TestOpenRejectsNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), DBFileName)

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("打开库: %v", err)
	}
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(migrations)+1)); err != nil {
		db.Close()
		t.Fatalf("写入更高版本号: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("关闭库: %v", err)
	}

	s, err := OpenFile(path)
	if err == nil {
		s.Close()
		t.Fatal("OpenFile 期望在 schema 版本过高时报错")
	}
	if !strings.Contains(err.Error(), "高于本程序支持") {
		t.Fatalf("err = %v，期望包含「高于本程序支持」", err)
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
