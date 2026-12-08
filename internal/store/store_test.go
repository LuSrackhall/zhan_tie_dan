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
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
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
	created, err := s1.CreateSlip(ctx, mustDraft(t, "幂等性检查单"))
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
	if got.Summary != "幂等性检查单" {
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

// TestMigrateV1ToCurrentKeepsOldRows 手工构造一个 v1 库（v1 schema + 一行旧数据，
// user_version=1），再经 OpenFile 升级到当前版本：旧行必须可读、v2 的新字段
// 为 NULL、v3 的旧行归 photo-a4 且附件数为 NULL、extra 为空，v4 再重映射为
// simple-a4-hw；user_version 记录为当前迁移数，且新数据可以携带全部字段。
func TestMigrateV1ToCurrentKeepsOldRows(t *testing.T) {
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
	if got, want := schemaVersion(t, s), len(migrations); got != want || got != 4 {
		t.Fatalf("升级后 user_version = %d，期望 %d（v4）", got, want)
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
	if old.TemplateID != template.SimpleA4HW {
		t.Fatalf("旧行应归 photo-a4，实际 %q", old.TemplateID)
	}
	if old.Attachments != nil {
		t.Fatalf("旧行附件数应为 NULL，实际 %d", *old.Attachments)
	}
	if old.Extra == nil || len(old.Extra) != 0 {
		t.Fatalf("旧行 extra 应为空 map，实际 %v", old.Extra)
	}
	// 旧行不满足新校验（摘要不足 6 字、缺金额/附件数/证明人）也必须原样保留。
	if old.Summary != "旧数据" {
		t.Fatalf("旧行摘要被改写：%q", old.Summary)
	}

	// 升级后的库对新数据完整支持全部字段。
	setClock(s, testClock)
	amount := int64(999)
	attachments := 5
	newSlip, err := s.CreateSlip(ctx, slip.Draft{
		TemplateID:  template.SimpleA4HW,
		Summary:     "新数据粘贴单",
		Handler:     "李四",
		Source:      slip.SourceMobile,
		AmountCents: &amount,
		Attachments: &attachments,
		Extra:       map[string]string{template.FieldWitness: "王五"},
	})
	if err != nil {
		t.Fatalf("升级后 CreateSlip: %v", err)
	}
	if newSlip.AmountCents == nil || *newSlip.AmountCents != amount || newSlip.SlipDate == nil ||
		newSlip.Attachments == nil || *newSlip.Attachments != attachments ||
		newSlip.TemplateID != template.SimpleA4HW || newSlip.Extra[template.FieldWitness] != "王五" {
		t.Fatalf("升级后新单字段异常：%+v", newSlip)
	}
}

// TestMigrateV2ToV4KeepsOldRows 构造一个真实的 v2 库（v1 + v2 迁移、一行
// 带金额与日期的旧单、user_version=2），升级到当前版本：v3 先归 photo-a4，
// v4 再重映射为 simple-a4-hw；附件数 NULL、extra "{}"、金额与日期不变、
// 摘要不被改写，仍可作废。
func TestMigrateV2ToV4KeepsOldRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), DBFileName)
	ctx := context.Background()

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("打开 v2 库: %v", err)
	}
	for _, v := range []int{0, 1} {
		for _, stmt := range migrations[v] {
			if _, err := db.Exec(stmt); err != nil {
				db.Close()
				t.Fatalf("建立 v%d schema: %v", v+1, err)
			}
		}
	}
	const oldID = "PS-20260202-0001"
	const shortID = "PS-20260202-0002"
	createdMs := time.Date(2026, 2, 2, 9, 0, 0, 0, time.UTC).UnixMilli()
	if _, err := db.Exec(
		`INSERT INTO slips(id, summary, handler, source, status, created_at, updated_at, voided_at, amount_cents, slip_date)
		 VALUES(?, '购买办公用品', '张三', 'desktop', 'active', ?, ?, NULL, 123456, '2026-02-01'),
		        (?, '买纸', '李四', 'mobile', 'active', ?, ?, NULL, NULL, NULL)`,
		oldID, createdMs, createdMs, shortID, createdMs, createdMs); err != nil {
		db.Close()
		t.Fatalf("写入 v2 旧数据: %v", err)
	}
	if _, err := db.Exec("PRAGMA user_version = 2"); err != nil {
		db.Close()
		t.Fatalf("标记 v2 版本: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("关闭 v2 库: %v", err)
	}

	s, err := OpenFile(path)
	if err != nil {
		t.Fatalf("升级打开: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	if got := schemaVersion(t, s); got != 4 {
		t.Fatalf("升级后 user_version = %d，期望 4", got)
	}

	// v3 的列与索引都在。
	for _, col := range []string{"template_id", "attachments", "extra"} {
		if !columnExists(t, s, "slips", col) {
			t.Fatalf("slips 缺少列 %s", col)
		}
	}
	var idx int
	if err := s.db.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_slips_template_id'`).Scan(&idx); err != nil {
		t.Fatalf("查询索引: %v", err)
	}
	if idx != 1 {
		t.Fatalf("idx_slips_template_id 数量 = %d，期望 1", idx)
	}

	old, err := s.GetSlip(ctx, oldID)
	if err != nil {
		t.Fatalf("读取旧行: %v", err)
	}
	if old.TemplateID != template.SimpleA4HW {
		t.Fatalf("旧行模板 = %q，期望 %q", old.TemplateID, template.SimpleA4HW)
	}
	if old.Attachments != nil {
		t.Fatalf("旧行附件数应为 NULL，实际 %d", *old.Attachments)
	}
	if old.Extra == nil || len(old.Extra) != 0 {
		t.Fatalf("旧行 extra 应为空 map，实际 %v", old.Extra)
	}
	if old.AmountCents == nil || *old.AmountCents != 123456 || old.SlipDate == nil ||
		old.SlipDate.Format("2006-01-02") != "2026-02-01" {
		t.Fatalf("旧行金额/日期被破坏：%+v", old)
	}
	if old.Summary != "购买办公用品" || old.Handler != "张三" || old.Source != slip.SourceDesktop {
		t.Fatalf("旧行内容被破坏：%+v", old)
	}
	var extraText string
	if err := s.db.QueryRow(`SELECT extra FROM slips WHERE id = ?`, oldID).Scan(&extraText); err != nil {
		t.Fatalf("读取旧行 extra 列: %v", err)
	}
	if extraText != "{}" {
		t.Fatalf("旧行 extra 列 = %q，期望 {}", extraText)
	}

	// 摘要不足 6 字的旧单不被回删、不被改写，仍可作废。
	short, err := s.GetSlip(ctx, shortID)
	if err != nil {
		t.Fatalf("读取摘要过短的旧行: %v", err)
	}
	if short.Summary != "买纸" || short.TemplateID != template.SimpleA4HW || short.AmountCents != nil {
		t.Fatalf("摘要过短的旧行被改动：%+v", short)
	}
	if _, err := s.VoidSlip(ctx, shortID); err != nil {
		t.Fatalf("旧单作废: %v", err)
	}
	if _, err := s.ListSlips(ctx, slip.StatusVoided); err != nil {
		t.Fatalf("ListSlips(voided): %v", err)
	}

	// 再次打开不重放迁移。
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	again, err := OpenFile(path)
	if err != nil {
		t.Fatalf("再次打开: %v", err)
	}
	t.Cleanup(func() { again.Close() })
	if got := schemaVersion(t, again); got != 4 {
		t.Fatalf("再次打开后 user_version = %d，期望 4", got)
	}
	if got, err := again.GetSlip(ctx, oldID); err != nil || got.TemplateID != template.SimpleA4HW {
		t.Fatalf("再次打开后读取旧行 = %+v, %v", got, err)
	}
}

// TestMigrateV3ToV4RemapsTemplateIDs 构造一个 v3 库（v1+v2+v3 迁移、两张
// 旧模板 ID 的单据、user_version=3），升级到 v4：photo-a4 → simple-a4-hw、
// scan1601-a4 → standard-a4-rb，其余列不变；v3 的列定义与默认值保持历史原样。
func TestMigrateV3ToV4RemapsTemplateIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), DBFileName)
	ctx := context.Background()

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("打开 v3 库: %v", err)
	}
	for _, v := range []int{0, 1, 2} {
		for _, stmt := range migrations[v] {
			if _, err := db.Exec(stmt); err != nil {
				db.Close()
				t.Fatalf("建立 v%d schema: %v", v+1, err)
			}
		}
	}
	createdMs := time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC).UnixMilli()
	if _, err := db.Exec(
		`INSERT INTO slips(id, template_id, summary, handler, source, status, created_at, updated_at, voided_at, amount_cents, slip_date, attachments, extra)
		 VALUES(?, 'photo-a4', '照片版旧单', '张三', 'desktop', 'active', ?, ?, NULL, 123456, '2026-03-01', 2, '{"witness":"李四"}'),
		        (?, 'scan1601-a4', '1601版旧单', '王五', 'mobile', 'active', ?, ?, NULL, 654321, '2026-03-02', 5, '{}')`,
		"PS-20260303-0001", createdMs, createdMs,
		"PS-20260303-0002", createdMs, createdMs); err != nil {
		db.Close()
		t.Fatalf("写入 v3 旧数据: %v", err)
	}
	if _, err := db.Exec("PRAGMA user_version = 3"); err != nil {
		db.Close()
		t.Fatalf("标记 v3 版本: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("关闭 v3 库: %v", err)
	}

	s, err := OpenFile(path)
	if err != nil {
		t.Fatalf("升级打开: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	if got := schemaVersion(t, s); got != 4 {
		t.Fatalf("升级后 user_version = %d，期望 4", got)
	}

	photo, err := s.GetSlip(ctx, "PS-20260303-0001")
	if err != nil {
		t.Fatalf("读取照片版旧单: %v", err)
	}
	if photo.TemplateID != template.SimpleA4HW {
		t.Fatalf("照片版旧单模板 = %q，期望 %q", photo.TemplateID, template.SimpleA4HW)
	}
	if photo.Summary != "照片版旧单" || photo.Handler != "张三" || photo.Attachments == nil || *photo.Attachments != 2 ||
		photo.AmountCents == nil || *photo.AmountCents != 123456 || photo.Extra[template.FieldWitness] != "李四" {
		t.Fatalf("照片版旧单其余列被改动：%+v", photo)
	}

	scan, err := s.GetSlip(ctx, "PS-20260303-0002")
	if err != nil {
		t.Fatalf("读取 1601 版旧单: %v", err)
	}
	if scan.TemplateID != template.StandardA4RB {
		t.Fatalf("1601 版旧单模板 = %q，期望 %q", scan.TemplateID, template.StandardA4RB)
	}
	if scan.Summary != "1601版旧单" || scan.Handler != "王五" || scan.Attachments == nil || *scan.Attachments != 5 ||
		scan.AmountCents == nil || *scan.AmountCents != 654321 || len(scan.Extra) != 0 {
		t.Fatalf("1601 版旧单其余列被改动：%+v", scan)
	}

	// v3 的列定义保持历史原样：template_id 的 DEFAULT 仍是 photo-a4。
	var dflt sql.NullString
	if err := s.db.QueryRow(`SELECT dflt_value FROM pragma_table_info('slips') WHERE name = 'template_id'`).Scan(&dflt); err != nil {
		t.Fatalf("读取 template_id 默认值: %v", err)
	}
	if !dflt.Valid || !strings.Contains(dflt.String, "photo-a4") {
		t.Fatalf("v3 的 template_id 默认值被改动：%q", dflt.String)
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

func columnExists(t *testing.T, s *Store, table, column string) bool {
	t.Helper()
	var n int
	if err := s.db.QueryRow(
		`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, column).Scan(&n); err != nil {
		t.Fatalf("查询 pragma_table_info(%s): %v", table, err)
	}
	return n == 1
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
