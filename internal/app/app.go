// Package app 负责应用生命周期与各组件装配（配置、日志，后续接入 store、
// pdfgen 等）。桌面入口（cmd/zhan-tie-dan）通过 Open 拿到装配好的 App。
package app

import (
	"log/slog"
	"os"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
)

// App 汇总应用级依赖。
type App struct {
	Config config.Config
	Logger *slog.Logger
}

// Open 加载配置并初始化日志等基础组件。
func Open() (*App, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	return &App{Config: cfg, Logger: logger}, nil
}

// Close 释放应用级资源；脚手架阶段无持久资源，后续接入 store 时在此关闭。
func (a *App) Close() error {
	return nil
}
