package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// newSettingsFile 在临时目录写入一份带注释与端口的配置文件并返回路径。
func newSettingsFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// readConfigDoc 读取并解析配置文件为通用 map，便于断言字段保留情况。
func readConfigDoc(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("config file is not valid JSON: %v\n%s", err, data)
	}
	return doc
}

// TestSettingsSetPrintStylePersists 覆盖设置写回：保留文件中的注释与端口，
// 原子替换后重新 Load 能读到新样式，文件权限保持 0600。
func TestSettingsSetPrintStylePersists(t *testing.T) {
	path := newSettingsFile(t, `{"//":"注释","http":{"port":9000}}`)
	s := NewSettings(Config{
		HTTP:     HTTP{Port: 9000},
		Print:    Print{Style: PrintStyleGreen},
		FilePath: path,
	})
	if got := s.PrintStyle(); got != PrintStyleGreen {
		t.Fatalf("initial style = %q, want %q", got, PrintStyleGreen)
	}

	if err := s.SetPrintStyle(PrintStyleClassic); err != nil {
		t.Fatalf("SetPrintStyle: %v", err)
	}
	if got := s.PrintStyle(); got != PrintStyleClassic {
		t.Fatalf("style after set = %q, want %q", got, PrintStyleClassic)
	}

	doc := readConfigDoc(t, path)
	if doc["//"] != "注释" {
		t.Fatalf("配置文件注释丢失：%v", doc["//"])
	}
	httpDoc, _ := doc["http"].(map[string]any)
	if httpDoc == nil || httpDoc["port"] != float64(9000) {
		t.Fatalf("配置文件端口丢失：%v", doc["http"])
	}
	printDoc, _ := doc["print"].(map[string]any)
	if printDoc == nil || printDoc["style"] != PrintStyleClassic {
		t.Fatalf("配置文件 print.style 未写入：%v", doc["print"])
	}

	// 重新 Load（模拟重启）能读到新样式。
	t.Setenv("ZTD_DATA_DIR", filepath.Dir(path))
	t.Setenv("ZTD_HTTP_PORT", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Print.Style != PrintStyleClassic || cfg.HTTP.Port != 9000 {
		t.Fatalf("reload = style %q port %d, want %q/9000", cfg.Print.Style, cfg.HTTP.Port, PrintStyleClassic)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config permissions = %o, want 600", info.Mode().Perm())
	}
}

// TestSettingsRejectsInvalidStyle 覆盖非法样式：报错且内存值保持不变。
func TestSettingsRejectsInvalidStyle(t *testing.T) {
	path := newSettingsFile(t, `{"print":{"style":"classic-a4"}}`)
	s := NewSettings(Config{Print: Print{Style: PrintStyleClassic}, FilePath: path})
	if err := s.SetPrintStyle("fancy"); err == nil {
		t.Fatal("expected error for invalid style")
	}
	if got := s.PrintStyle(); got != PrintStyleClassic {
		t.Fatalf("style changed on rejected set: %q", got)
	}
}

// TestSettingsRecreatesMissingFile 覆盖配置文件被删除后的写回：按当前端口
// 重建最小配置，下次启动仍能读到样式与端口。
func TestSettingsRecreatesMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	s := NewSettings(Config{
		HTTP:     HTTP{Port: 9123},
		Print:    Print{Style: PrintStyleGreen},
		FilePath: path,
	})
	if err := s.SetPrintStyle(PrintStyleClassic); err != nil {
		t.Fatalf("SetPrintStyle: %v", err)
	}
	doc := readConfigDoc(t, path)
	httpDoc, _ := doc["http"].(map[string]any)
	if httpDoc == nil || httpDoc["port"] != float64(9123) {
		t.Fatalf("重建配置的 http.port 应为 9123：%v", doc["http"])
	}
	printDoc, _ := doc["print"].(map[string]any)
	if printDoc == nil || printDoc["style"] != PrintStyleClassic {
		t.Fatalf("重建配置的 print.style 未写入：%v", doc["print"])
	}
}

// TestSettingsSetPrintStyleWithoutPathFails 覆盖未配置路径（如手工构造的
// Config）：写回失败必须报错而不是静默切换内存值。
func TestSettingsSetPrintStyleWithoutPathFails(t *testing.T) {
	s := NewSettings(Config{Print: Print{Style: PrintStyleGreen}})
	if err := s.SetPrintStyle(PrintStyleClassic); err == nil {
		t.Fatal("expected error without config path")
	}
	if got := s.PrintStyle(); got != PrintStyleGreen {
		t.Fatalf("style changed despite persist failure: %q", got)
	}
}

// TestSettingsConcurrentSetPrintStyle 覆盖并发写回：锁串行化读-改-写，
// 配置文件始终是合法 JSON，最终样式为最后一次成功写入的取值之一。
func TestSettingsConcurrentSetPrintStyle(t *testing.T) {
	path := newSettingsFile(t, `{"//":"注释","http":{"port":6680},"print":{"style":"green-a4"}}`)
	s := NewSettings(Config{
		HTTP:     HTTP{Port: 6680},
		Print:    Print{Style: PrintStyleGreen},
		FilePath: path,
	})

	styles := []string{PrintStyleGreen, PrintStyleClassic}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := s.SetPrintStyle(styles[i%2]); err != nil {
				t.Errorf("concurrent SetPrintStyle: %v", err)
			}
		}(i)
	}
	wg.Wait()

	doc := readConfigDoc(t, path)
	printDoc, _ := doc["print"].(map[string]any)
	style, _ := printDoc["style"].(string)
	if !ValidPrintStyle(style) {
		t.Fatalf("final style = %q, want one of known styles", style)
	}
	if got := s.PrintStyle(); got != style {
		t.Fatalf("memory style %q != file style %q", got, style)
	}
}
