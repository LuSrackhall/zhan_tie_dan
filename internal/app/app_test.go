package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/datafs"
	"github.com/LuSrackhall/zhan_tie_dan/internal/pdfgen"
	"github.com/LuSrackhall/zhan_tie_dan/internal/slip"
	"github.com/LuSrackhall/zhan_tie_dan/internal/store"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// TestOpenAssemblySmoke 冒烟 internal/app 的装配：配置加载（数据目录创建、
// 默认 config.json 写入）、SQLite 打开、中文字体解析与关闭。
func TestOpenAssemblySmoke(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "ZhanTieDan")
	t.Setenv("ZTD_DATA_DIR", dataDir)

	a, err := Open()
	if err != nil {
		// 以哨兵错误判定「本机无可用中文字体」；不匹配错误文案，
		// 文案调整不能让本测试从 Skip 退化为 Fatal。
		if errors.Is(err, pdfgen.ErrNoUsableFont) {
			t.Skipf("跳过：本机无可用中文字体，PDF 生成器无法装配（%v）；安装中文字体或设置 ZTD_PDF_FONT 后重跑", err)
		}
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = a.Close() })

	if a.Config.DataDir != dataDir {
		t.Fatalf("DataDir = %q，期望 %q", a.Config.DataDir, dataDir)
	}
	if a.Logger == nil || a.Store == nil || a.PDF == nil {
		t.Fatalf("装配不完整：%+v", a)
	}
	if _, err := os.Stat(filepath.Join(dataDir, config.FileName)); err != nil {
		t.Fatalf("首次运行应写入默认 config.json：%v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, store.DBFileName)); err != nil {
		t.Fatalf("应创建数据库文件：%v", err)
	}
	if spec := a.PDF.FontSpec(); spec.Path == "" || spec.Name == "" {
		t.Fatalf("PDF 生成器未解析到可用字体：%+v", spec)
	}

	// Close 释放 SQLite；再打开同一目录验证装配可重复（迁移幂等）。
	if err := a.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	again, err := Open()
	if err != nil {
		t.Fatalf("二次 Open: %v", err)
	}
	if err := again.Close(); err != nil {
		t.Fatalf("二次 Close: %v", err)
	}
}

// TestOpenAppliesPendingImport 验证启动时先结算导入暂存：替换数据库并保留
// 导入前自动备份，然后再正常装配应用。
func TestOpenAppliesPendingImport(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "ZhanTieDan")
	oldStore, err := store.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	amount := int64(123456)
	attachments := 1
	if _, err := oldStore.CreateSlip(t.Context(), slip.Draft{
		TemplateID:  template.SimpleA4HW,
		Summary:     "旧数据粘贴单",
		Handler:     "张三",
		Source:      slip.SourceDesktop,
		AmountCents: &amount,
		Attachments: &attachments,
		Extra:       map[string]string{template.FieldWitness: "李四"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := oldStore.Close(); err != nil {
		t.Fatal(err)
	}

	// 构造待导入备份：另一目录中的新单。
	srcDir := filepath.Join(t.TempDir(), "src")
	srcStore, err := store.Open(srcDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srcStore.CreateSlip(t.Context(), slip.Draft{
		TemplateID:  template.SimpleA4HW,
		Summary:     "新数据粘贴单",
		Handler:     "李四",
		Source:      slip.SourceDesktop,
		AmountCents: &amount,
		Attachments: &attachments,
		Extra:       map[string]string{template.FieldWitness: "王五"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := srcStore.Close(); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(t.TempDir(), "backup.zip")
	if err := datafs.WriteBackupFile(datafs.BackupOptions{DataDir: srcDir, Now: time.Now()}, zipPath); err != nil {
		t.Fatal(err)
	}
	if err := datafs.StageImport(dataDir, zipPath); err != nil {
		t.Fatal(err)
	}

	t.Setenv("ZTD_DATA_DIR", dataDir)
	a, err := Open()
	if err != nil {
		if errors.Is(err, pdfgen.ErrNoUsableFont) {
			t.Skipf("跳过：本机无可用中文字体（%v）", err)
		}
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = a.Close() }()

	if datafs.PendingImport(dataDir) {
		t.Fatal("启动后不应残留导入暂存")
	}
	list, err := a.Store.ListSlips(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Summary != "新数据粘贴单" {
		t.Fatalf("启动后数据 = %+v", list)
	}
	entries, err := os.ReadDir(datafs.BackupDir(dataDir))
	if err != nil {
		t.Fatal(err)
	}
	var backups int
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".zip") {
			backups++
		}
	}
	if backups != 1 {
		t.Fatalf("导入前备份数量 = %d, want 1", backups)
	}
}
