// Package app 负责应用生命周期与各组件装配（配置、日志、store、pdfgen）。
// 桌面入口（cmd/zhan-tie-dan）通过 Open 拿到装配好的 App。
package app

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/datafs"
	"github.com/LuSrackhall/zhan_tie_dan/internal/pdfgen"
	"github.com/LuSrackhall/zhan_tie_dan/internal/store"
)

// App 汇总应用级依赖。
type App struct {
	Config config.Config
	Logger *slog.Logger
	Store  *store.Store
	PDF    *pdfgen.Generator
	// Settings 是运行时可修改并持久化的设置（当前模板与标签覆盖）。
	Settings *config.Settings
}

// Open 加载配置，打开数据目录下的 SQLite 库并解析中文字体。
// 启动时先结算待应用的导入暂存（含导入前自动备份），再加载配置与数据库。
func Open() (*App, error) {
	dataDir, err := config.DataDir()
	if err != nil {
		return nil, err
	}
	applied, err := datafs.ApplyPendingImport(dataDir, time.Now())
	if err != nil {
		return nil, fmt.Errorf("应用导入备份：%w", err)
	}
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	logger.Info("配置已加载",
		"data_dir", cfg.DataDir, "config_file", cfg.FilePath,
		"http_port", cfg.HTTP.Port, "template", cfg.Print.Template)
	if applied {
		logger.Info("已应用导入的数据备份", "data_dir", cfg.DataDir)
	}

	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	gen, err := pdfgen.New(pdfgen.Options{
		DataFontsDir: filepath.Join(cfg.DataDir, "fonts"),
		Ink:          cfg.Print.Color,
	})
	if err != nil {
		st.Close()
		return nil, err
	}
	logger.Info("中文字体已解析", "font", gen.FontSpec().Path)

	return &App{Config: cfg, Logger: logger, Store: st, PDF: gen, Settings: config.NewSettings(cfg)}, nil
}

// Close 释放应用级资源（SQLite 连接）。
func (a *App) Close() error {
	return a.Store.Close()
}
