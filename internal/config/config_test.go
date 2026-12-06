package config

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// loadIn 在临时数据目录下执行 Load；返回配置与错误。
func loadIn(t *testing.T, dir string) (Config, error) {
	t.Helper()
	t.Setenv("ZTD_DATA_DIR", dir)
	t.Setenv("ZTD_HTTP_PORT", "")
	return Load()
}

// writeConfig 在数据目录下写入一份 config.json。
func writeConfig(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadCreatesDefaultFileAndUsesDefaults(t *testing.T) {
	dir := t.TempDir()
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Port != DefaultHTTPPort {
		t.Fatalf("port = %d, want %d", cfg.HTTP.Port, DefaultHTTPPort)
	}
	if cfg.DataDir != dir {
		t.Fatalf("data dir = %q, want %q", cfg.DataDir, dir)
	}
	if want := filepath.Join(dir, FileName); cfg.FilePath != want {
		t.Fatalf("config file = %q, want %q", cfg.FilePath, want)
	}
	info, err := os.Stat(cfg.FilePath)
	if err != nil {
		t.Fatalf("default config file not created: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("config permissions = %o, want 600", info.Mode().Perm())
	}
}

func TestLoadUsesFilePort(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"http":{"port":9000}}`)
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Port != 9000 {
		t.Fatalf("port = %d, want 9000", cfg.HTTP.Port)
	}
}

func TestEnvOverridesFile(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"http":{"port":9000}}`)
	t.Setenv("ZTD_DATA_DIR", dir)
	t.Setenv("ZTD_HTTP_PORT", "9100")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Port != 9100 {
		t.Fatalf("port = %d, want 9100", cfg.HTTP.Port)
	}
}

func TestLoadRejectsInvalidFilePort(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"http":{"port":70000}}`)
	if _, err := loadIn(t, dir); err == nil {
		t.Fatal("expected error for invalid file port")
	}
}

func TestLoadRejectsBrokenFile(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{`)
	if _, err := loadIn(t, dir); err == nil {
		t.Fatal("expected error for malformed config file")
	}
}

func TestLoadRejectsInvalidEnvPort(t *testing.T) {
	t.Setenv("ZTD_DATA_DIR", t.TempDir())
	t.Setenv("ZTD_HTTP_PORT", "abc")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for invalid env port")
	}
}

// TestLoadDefaultTemplate 覆盖当前模板的缺省：默认 photo-a4，且首次运行
// 写入的默认配置文件包含 print.template（不再写 print.style）。
func TestLoadDefaultTemplate(t *testing.T) {
	dir := t.TempDir()
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Print.Template; got != TemplatePhoto {
		t.Fatalf("print template = %q, want %q", got, TemplatePhoto)
	}
	data, err := os.ReadFile(cfg.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"template": "photo-a4"`) {
		t.Fatalf("默认配置文件缺少 print.template：%s", data)
	}
	if strings.Contains(string(data), `"style"`) {
		t.Fatalf("默认配置文件不应再写 print.style：%s", data)
	}
}

func TestLoadUsesFileTemplate(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"print":{"template":"scan1601-a4"}}`)
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Print.Template; got != TemplateScan1601 {
		t.Fatalf("print template = %q, want %q", got, TemplateScan1601)
	}
}

// TestLoadRejectsInvalidTemplate 拒绝未知模板，避免按错误版式静默出单。
func TestLoadRejectsInvalidTemplate(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"print":{"template":"green-a4"}}`)
	if _, err := loadIn(t, dir); err == nil {
		t.Fatal("expected error for invalid print template")
	}
}

// TestLoadMigratesLegacyStyle 覆盖 print.style → print.template 的平滑迁移：
// green-a4 → photo-a4、classic-a4 → scan1601-a4。迁移只改内存中的配置，
// 文件本身在下次写回设置时才改写。
func TestLoadMigratesLegacyStyle(t *testing.T) {
	cases := map[string]string{
		"green-a4":   TemplatePhoto,
		"classic-a4": TemplateScan1601,
	}
	for style, want := range cases {
		t.Run(style, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, `{"print":{"style":"`+style+`"}}`)
			cfg, err := loadIn(t, dir)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.Print.Template != want {
				t.Fatalf("style %q 迁移为 %q，期望 %q", style, cfg.Print.Template, want)
			}
			data, err := os.ReadFile(cfg.FilePath)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), `"style":"`+style+`"`) {
				t.Fatalf("Load 不应改写配置文件：%s", data)
			}
		})
	}
}

// TestLoadRejectsInvalidLegacyStyle 未知 print.style 仍然报错，不静默按
// 错误版式出单。
func TestLoadRejectsInvalidLegacyStyle(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"print":{"style":"fancy"}}`)
	if _, err := loadIn(t, dir); err == nil {
		t.Fatal("expected error for invalid print style")
	}
}

// TestLoadTemplateWinsOverLegacyStyle 两个键同时存在时以 print.template
// 为准（迁移后的配置可能残留旧键）。
func TestLoadTemplateWinsOverLegacyStyle(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"print":{"template":"scan1601-a4","style":"green-a4"}}`)
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Print.Template != TemplateScan1601 {
		t.Fatalf("print template = %q, want %q", cfg.Print.Template, TemplateScan1601)
	}
}

func TestLoadReadsLabels(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"print":{"template":"photo-a4","labels":{"photo-a4":{"handler":" 报销人 "},"scan1601-a4":{"summary":"事项"}}}}`)
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := map[string]map[string]string{
		TemplatePhoto:    {"handler": "报销人"},
		TemplateScan1601: {"summary": "事项"},
	}
	if !reflect.DeepEqual(cfg.Print.Labels, want) {
		t.Fatalf("print labels = %v, want %v", cfg.Print.Labels, want)
	}
}

// TestLoadDropsInvalidLabelValues 单个标签值不合法（空、超长、含换行）时
// 只丢弃该条覆盖，不让整个程序起不来。
func TestLoadDropsInvalidLabelValues(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"print":{"labels":{"photo-a4":{"handler":"","summary":"一二三四五六七八九","witness":"证\n明人","attachments":"张数","date":" 日  期 "}}}}`)
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := map[string]map[string]string{TemplatePhoto: {"attachments": "张数", "date": "日  期"}}
	if !reflect.DeepEqual(cfg.Print.Labels, want) {
		t.Fatalf("print labels = %v, want %v", cfg.Print.Labels, want)
	}
}

// TestLoadRejectsLabelsForUnknownTemplateOrField 未知模板或未声明字段的
// 覆盖是配置错误，必须报错而不是悄悄忽略。
func TestLoadRejectsLabelsForUnknownTemplateOrField(t *testing.T) {
	cases := map[string]string{
		"未知模板": `{"print":{"labels":{"green-a4":{"handler":"经办人"}}}}`,
		"未知字段": `{"print":{"labels":{"photo-a4":{"reviewer":"复核"}}}}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, content)
			if _, err := loadIn(t, dir); err == nil {
				t.Fatal("expected error for invalid labels")
			}
		})
	}
}

// TestValidPrintStyleLegacyEntry 旧名 ValidPrintStyle 只认两种可迁移的
// 旧样式；模板 ID 不是打印样式。
func TestValidPrintStyleLegacyEntry(t *testing.T) {
	for _, style := range []string{"green-a4", "classic-a4"} {
		if !ValidPrintStyle(style) {
			t.Errorf("ValidPrintStyle(%q) = false，期望 true", style)
		}
	}
	for _, style := range []string{"", "fancy", TemplatePhoto, TemplateScan1601} {
		if ValidPrintStyle(style) {
			t.Errorf("ValidPrintStyle(%q) = true，期望 false", style)
		}
	}
}

// TestTemplateConstantsMatchRegistry 锁定 config 的模板常量与注册表一致，
// 防止两处取值漂移。
func TestTemplateConstantsMatchRegistry(t *testing.T) {
	if TemplatePhoto != template.PhotoA4 {
		t.Fatalf("TemplatePhoto = %q，期望 %q", TemplatePhoto, template.PhotoA4)
	}
	if TemplateScan1601 != template.Scan1601A4 {
		t.Fatalf("TemplateScan1601 = %q，期望 %q", TemplateScan1601, template.Scan1601A4)
	}
	if DefaultTemplate != template.DefaultID {
		t.Fatalf("DefaultTemplate = %q，期望 %q", DefaultTemplate, template.DefaultID)
	}
	if DefaultTemplate != TemplatePhoto {
		t.Fatalf("DefaultTemplate = %q，期望 %q", DefaultTemplate, TemplatePhoto)
	}
}
