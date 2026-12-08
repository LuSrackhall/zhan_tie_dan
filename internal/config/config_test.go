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

// TestLoadDefaultTemplate 覆盖当前模板与预印颜色的缺省：默认 simple-a4-hw、
// #3F7F6E，且首次运行写入的默认配置文件包含 print.template 与 print.color
// （不再写 print.style）。
func TestLoadDefaultTemplate(t *testing.T) {
	dir := t.TempDir()
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Print.Template; got != TemplateSimpleHW {
		t.Fatalf("print template = %q, want %q", got, TemplateSimpleHW)
	}
	if got := cfg.Print.Color; got != DefaultPrintColor {
		t.Fatalf("print color = %q, want %q", got, DefaultPrintColor)
	}
	data, err := os.ReadFile(cfg.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"template": "simple-a4-hw"`) {
		t.Fatalf("默认配置文件缺少 print.template：%s", data)
	}
	if !strings.Contains(string(data), `"color": "#3F7F6E"`) {
		t.Fatalf("默认配置文件缺少 print.color：%s", data)
	}
	if strings.Contains(string(data), `"style"`) {
		t.Fatalf("默认配置文件不应再写 print.style：%s", data)
	}
}

func TestLoadUsesFileTemplate(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"print":{"template":"standard-a4-rb"}}`)
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Print.Template; got != TemplateStandardRB {
		t.Fatalf("print template = %q, want %q", got, TemplateStandardRB)
	}
}

// TestLoadMigratesLegacyTemplateIDs 旧模板 ID（v0.5.0）在 Load 时按签名人
// 语义映射为新 ID：photo-a4 → simple-a4-hw、scan1601-a4 → standard-a4-rb。
func TestLoadMigratesLegacyTemplateIDs(t *testing.T) {
	cases := map[string]string{
		"photo-a4":    TemplateSimpleHW,
		"scan1601-a4": TemplateStandardRB,
	}
	for oldID, want := range cases {
		t.Run(oldID, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, `{"print":{"template":"`+oldID+`"}}`)
			cfg, err := loadIn(t, dir)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.Print.Template != want {
				t.Fatalf("旧模板 %q 迁移为 %q，期望 %q", oldID, cfg.Print.Template, want)
			}
		})
	}
}

// TestLoadRejectsInvalidTemplate 拒绝未知模板，避免按错误版式静默出单。
func TestLoadRejectsInvalidTemplate(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"print":{"template":"fancy"}}`)
	if _, err := loadIn(t, dir); err == nil {
		t.Fatal("expected error for invalid print template")
	}
}

// TestLoadMigratesLegacyStyle 覆盖 print.style → print.template 的平滑迁移：
// green-a4 → simple-a4-hw、classic-a4 → standard-a4-rb。迁移只改内存中的配置，
// 文件本身在下次写回设置时才改写。
func TestLoadMigratesLegacyStyle(t *testing.T) {
	cases := map[string]string{
		"green-a4":   TemplateSimpleHW,
		"classic-a4": TemplateStandardRB,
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
// 为准（迁移后的配置可能残留旧键）；旧模板 ID 也会迁移。
func TestLoadTemplateWinsOverLegacyStyle(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"print":{"template":"scan1601-a4","style":"green-a4"}}`)
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Print.Template != TemplateStandardRB {
		t.Fatalf("print template = %q, want %q", cfg.Print.Template, TemplateStandardRB)
	}
}

// TestLoadReadsColor 读取 print.color 并规范化为大写；缺省用默认色。
func TestLoadReadsColor(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"print":{"color":"#8a5a2b"}}`)
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.Print.Color; got != "#8A5A2B" {
		t.Fatalf("print color = %q，期望大写规范化 #8A5A2B", got)
	}
}

// TestLoadRejectsInvalidColor 非法颜色必须报错（与 print.template 同风格），
// 不静默回退默认色。
func TestLoadRejectsInvalidColor(t *testing.T) {
	for _, bad := range []string{"", "#12345", "red", "#GGGGGG", "3F7F6E"} {
		t.Run(bad, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, `{"print":{"color":"`+bad+`"}}`)
			if _, err := loadIn(t, dir); err == nil {
				t.Fatalf("颜色 %q 应报错", bad)
			}
		})
	}
}

func TestParseColor(t *testing.T) {
	cases := map[string]string{
		"#3F7F6E": "#3F7F6E",
		"#3f7f6e": "#3F7F6E",
		"#a1b2c3": "#A1B2C3",
	}
	for in, want := range cases {
		got, err := ParseColor(in)
		if err != nil || got != want {
			t.Errorf("ParseColor(%q) = %q, %v；期望 %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "#12345", "#1234567", "red", "3F7F6E", "#GGGGGG"} {
		if _, err := ParseColor(bad); err == nil {
			t.Errorf("ParseColor(%q) 应报错", bad)
		}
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
		TemplateSimpleHW:   {"handler": "报销人"},
		TemplateStandardRB: {"summary": "事项"},
	}
	if !reflect.DeepEqual(cfg.Print.Labels, want) {
		t.Fatalf("print labels = %v, want %v", cfg.Print.Labels, want)
	}
}

// TestLoadMergesLegacyAndNewLabelKeys 旧模板键与新模板键同时存在时合并，
// 新键优先——迁移后的配置里可能残留旧键，不能覆盖用户在新键上的设置。
func TestLoadMergesLegacyAndNewLabelKeys(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"print":{"labels":{
		"photo-a4":{"handler":"旧经办人","summary":"旧摘要"},
		"simple-a4-hw":{"handler":"新经办人"}
	}}}`)
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := map[string]map[string]string{
		TemplateSimpleHW: {"handler": "新经办人", "summary": "旧摘要"},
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
	want := map[string]map[string]string{TemplateSimpleHW: {"attachments": "张数", "date": "日  期"}}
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
	for _, style := range []string{"", "fancy", TemplateSimpleHW, TemplateSimpleRB, TemplateStandardHW, TemplateStandardRB} {
		if ValidPrintStyle(style) {
			t.Errorf("ValidPrintStyle(%q) = true，期望 false", style)
		}
	}
}

// TestTemplateConstantsMatchRegistry 锁定 config 的模板常量与注册表一致，
// 防止两处取值漂移。
func TestTemplateConstantsMatchRegistry(t *testing.T) {
	cases := map[string]string{
		TemplateSimpleHW:   template.SimpleA4HW,
		TemplateSimpleRB:   template.SimpleA4RB,
		TemplateStandardHW: template.StandardA4HW,
		TemplateStandardRB: template.StandardA4RB,
	}
	for got, want := range cases {
		if got != want {
			t.Fatalf("模板常量 = %q，期望 %q", got, want)
		}
	}
	if DefaultTemplate != template.DefaultID {
		t.Fatalf("DefaultTemplate = %q，期望 %q", DefaultTemplate, template.DefaultID)
	}
	if DefaultTemplate != TemplateSimpleHW {
		t.Fatalf("DefaultTemplate = %q，期望 %q", DefaultTemplate, TemplateSimpleHW)
	}
}

// withExecutable 把 executablePath 指向临时目录下的伪可执行文件。
func withExecutable(t *testing.T, exeDir string) {
	t.Helper()
	orig := executablePath
	executablePath = func() (string, error) {
		return filepath.Join(exeDir, "zhan-tie-dan"), nil
	}
	t.Cleanup(func() { executablePath = orig })
}

// TestDataDirPointerPriority 验证优先级：ZTD_DATA_DIR > 指针文件 > 平台默认。
func TestDataDirPointerPriority(t *testing.T) {
	exeDir := t.TempDir()
	pointerDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(exeDir, PointerFileName), []byte(pointerDir+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	withExecutable(t, exeDir)

	t.Setenv("ZTD_DATA_DIR", "")
	got, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if got != pointerDir {
		t.Fatalf("DataDir = %q, want pointer dir %q", got, pointerDir)
	}
	if _, source, err := resolveDataDir(); err != nil || source != DataDirSourcePointer {
		t.Fatalf("来源 = %q, err = %v, want %q", source, err, DataDirSourcePointer)
	}

	envDir := t.TempDir()
	t.Setenv("ZTD_DATA_DIR", envDir)
	got, err = DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if got != envDir {
		t.Fatalf("DataDir = %q, want env dir %q", got, envDir)
	}
	if _, source, err := resolveDataDir(); err != nil || source != DataDirSourceEnv {
		t.Fatalf("来源 = %q, err = %v, want %q", source, err, DataDirSourceEnv)
	}
}

// TestDataDirPointerRelative 验证相对路径按可执行文件目录解析。
func TestDataDirPointerRelative(t *testing.T) {
	exeDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(exeDir, PointerFileName), []byte("relative-data\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	withExecutable(t, exeDir)
	t.Setenv("ZTD_DATA_DIR", "")

	got, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(exeDir, "relative-data")
	if got != want {
		t.Fatalf("DataDir = %q, want %q", got, want)
	}
}

// TestDataDirPointerMissingFallsBack 验证没有指针文件时回退平台默认。
func TestDataDirPointerMissingFallsBack(t *testing.T) {
	withExecutable(t, t.TempDir())
	t.Setenv("ZTD_DATA_DIR", "")
	got, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, source, err := resolveDataDir(); err != nil || source != DataDirSourceDefault {
		t.Fatalf("来源 = %q, err = %v, want %q", source, err, DataDirSourceDefault)
	}
	if runtime.GOOS == "windows" {
		if !strings.HasSuffix(got, filepath.Join("ZhanTieDan")) {
			t.Fatalf("DataDir = %q, want ...ZhanTieDan", got)
		}
		return
	}
	if got != "data" {
		t.Fatalf("DataDir = %q, want data", got)
	}
}

// TestWriteDataDirPointer 验证指针文件写入与绝对路径要求。
func TestWriteDataDirPointer(t *testing.T) {
	exeDir := t.TempDir()
	target := t.TempDir()
	if err := writeDataDirPointer(exeDir, target); err != nil {
		t.Fatalf("writeDataDirPointer: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(exeDir, PointerFileName))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(data)); got != target {
		t.Fatalf("pointer = %q, want %q", got, target)
	}
	if err := writeDataDirPointer(exeDir, "relative/path"); err == nil {
		t.Fatal("writeDataDirPointer should reject relative dir")
	}
}

// TestValidateFile 验证导入包的 config.json 校验复用 Load 规则。
func TestValidateFile(t *testing.T) {
	dir := t.TempDir()
	valid := filepath.Join(dir, "valid.json")
	if err := os.WriteFile(valid, []byte(`{"print":{"template":"standard-a4-rb"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ValidateFile(valid); err != nil {
		t.Fatalf("ValidateFile(valid): %v", err)
	}
	invalid := filepath.Join(dir, "invalid.json")
	if err := os.WriteFile(invalid, []byte(`{"print":{"template":"nope"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ValidateFile(invalid); err == nil {
		t.Fatal("ValidateFile should reject unknown template")
	}
}
