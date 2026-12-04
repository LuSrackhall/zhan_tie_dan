// Settings 承载可在运行时修改并持久化到 config.json 的应用设置。
// 目前只有打印样式；后续设置项沿用同一把锁与同一次原子写回。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Settings 是并发安全的运行时设置存储。互斥锁串行化「读文件-改字段-原子
// 替换」的写回流程：并发请求不会写出半截文件，也不会互相覆盖对方的修改。
type Settings struct {
	mu    sync.Mutex
	port  int    // 配置文件缺失时重建用的 HTTP 端口
	style string // 当前打印样式
	path  string // config.json 路径（Config.FilePath）
}

// NewSettings 从加载好的 Config 构建设置存储；样式非法时回退默认绿印
// （Load 已做严格校验，这里只防御手工构造的 Config）。
func NewSettings(cfg Config) *Settings {
	style := cfg.Print.Style
	if !ValidPrintStyle(style) {
		style = PrintStyleGreen
	}
	return &Settings{port: cfg.HTTP.Port, style: style, path: cfg.FilePath}
}

// PrintStyle 返回当前打印样式。
func (s *Settings) PrintStyle() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.style
}

// SetPrintStyle 校验并持久化打印样式：先原子写回 config.json，成功后才
// 更新内存值；写回失败时设置保持不变，调用方可以放心重试。
func (s *Settings) SetPrintStyle(style string) error {
	if !ValidPrintStyle(style) {
		return fmt.Errorf("未知的打印样式 %q（可选 %s / %s）", style, PrintStyleGreen, PrintStyleClassic)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.persistLocked(style); err != nil {
		return err
	}
	s.style = style
	return nil
}

// persistLocked 把打印样式写回 config.json：保留文件中的其他字段（含
// 「//」注释与手工调整的端口），写入同目录临时文件后 rename 原子替换。
// 文件不存在时按默认结构重建（http.port 取当前配置端口）。
func (s *Settings) persistLocked(style string) error {
	if s.path == "" {
		return errors.New("未配置 config.json 路径，无法持久化打印样式")
	}
	doc := map[string]any{}
	if data, err := os.ReadFile(s.path); err == nil {
		if err := json.Unmarshal(data, &doc); err != nil {
			return fmt.Errorf("解析配置文件 %s：%w", s.path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("读取配置文件 %s：%w", s.path, err)
	}
	if doc == nil {
		doc = map[string]any{}
	}
	if _, ok := doc["http"]; !ok {
		doc["http"] = map[string]any{"port": s.port}
	}
	print, ok := doc["print"].(map[string]any)
	if !ok {
		print = map[string]any{}
	}
	print["style"] = style
	doc["print"] = print

	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化配置失败：%w", err)
	}
	out = append(out, '\n')

	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".config-*.json")
	if err != nil {
		return fmt.Errorf("创建临时配置文件失败：%w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpPath)
	}
	if _, err := tmp.Write(out); err != nil {
		cleanup()
		return fmt.Errorf("写入临时配置文件失败：%w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("关闭临时配置文件失败：%w", err)
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("设置临时配置文件权限失败：%w", err)
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("替换配置文件 %s 失败：%w", s.path, err)
	}
	return nil
}
