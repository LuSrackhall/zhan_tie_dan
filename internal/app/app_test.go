package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/pdfgen"
	"github.com/LuSrackhall/zhan_tie_dan/internal/store"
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
