package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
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

// TestLoadAcceptsLegacyV0712MDNSConfig 锁定向后兼容：v0.7.12 写过
// 「使用 mDNS 主机名」开关的 config.json（http.mdns: true）在 v0.7.14
// 移除 mDNS 后仍能正常加载、校验并保存设置，未知的 mdns 字段被忽略。
func TestLoadAcceptsLegacyV0712MDNSConfig(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{
  "//": "http.port：本机 HTTP 服务端口（桌面界面、API 与手机入口共用），修改后重启应用生效；http.mdns：是否用 mDNS 主机名（zhan-tie-dan.local）生成手机入口地址，默认 false，每个工作目录独立；print.template：当前模板；print.color：预印墨色（#RRGGBB，默认 #3F7F6E）。",
  "http": {"port": 9123, "mdns": true},
  "print": {"template": "simple-a4-hw", "color": "#3F7F6E"}
}`)
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatalf("v0.7.12 风格 config.json（含 http.mdns:true）应能正常加载：%v", err)
	}
	if cfg.HTTP.Port != 9123 {
		t.Fatalf("port = %d, want 9123", cfg.HTTP.Port)
	}
	if cfg.Print.Template != TemplateSimpleHW {
		t.Fatalf("template = %q, want %q", cfg.Print.Template, TemplateSimpleHW)
	}
	if err := ValidateFile(cfg.FilePath); err != nil {
		t.Fatalf("ValidateFile 应接受含 mdns 字段的旧配置：%v", err)
	}

	s := NewSettings(cfg)
	if s.Port() != 9123 {
		t.Fatalf("settings port = %d, want 9123", s.Port())
	}
	if err := s.SetColor("#112233"); err != nil {
		t.Fatalf("旧配置上 SetColor：%v", err)
	}
	if err := s.SetPort(9200); err != nil {
		t.Fatalf("旧配置上 SetPort：%v", err)
	}
	reloaded, err := loadIn(t, dir)
	if err != nil {
		t.Fatalf("保存设置后重新加载失败：%v", err)
	}
	if reloaded.HTTP.Port != 9200 || reloaded.Print.Color != "#112233" {
		t.Fatalf("重新加载 = port %d color %q, want 9200/#112233", reloaded.HTTP.Port, reloaded.Print.Color)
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

// withUserConfigDir 把 userConfigDir 指向临时目录（模拟用户配置目录）。
func withUserConfigDir(t *testing.T) string {
	t.Helper()
	cfgDir := t.TempDir()
	orig := userConfigDir
	userConfigDir = func() (string, error) { return cfgDir, nil }
	t.Cleanup(func() { userConfigDir = orig })
	return cfgDir
}

// userPointerFilePath 返回用户配置目录下的数据目录指针路径。
func userPointerFilePath(cfgDir string) string {
	return filepath.Join(cfgDir, "ZhanTieDan", PointerFileName)
}

// writePointerFile 在 path 写入指针文件（自动创建父目录）。
func writePointerFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestDataDirUserPointerPriority 验证优先级：用户级指针优先于旧版 exe
// 同目录指针；ZTD_DATA_DIR 仍然最高。
func TestDataDirUserPointerPriority(t *testing.T) {
	cfgDir := withUserConfigDir(t)
	exeDir := t.TempDir()
	legacyDir := t.TempDir()
	userDir := t.TempDir()
	writePointerFile(t, filepath.Join(exeDir, PointerFileName), legacyDir+"\n")
	writePointerFile(t, userPointerFilePath(cfgDir), userDir+"\n")
	withExecutable(t, exeDir)

	t.Setenv("ZTD_DATA_DIR", "")
	got, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if got != userDir {
		t.Fatalf("DataDir = %q, want 用户级指针目录 %q", got, userDir)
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

// TestDataDirLegacyPointerMigrates 验证仅有旧版 exe 同目录指针时：目录仍
// 生效，且首次解析会把指针内容迁移到用户级位置（内容一致）。
func TestDataDirLegacyPointerMigrates(t *testing.T) {
	cfgDir := withUserConfigDir(t)
	exeDir := t.TempDir()
	legacyDir := t.TempDir()
	writePointerFile(t, filepath.Join(exeDir, PointerFileName), legacyDir+"\n")
	withExecutable(t, exeDir)
	t.Setenv("ZTD_DATA_DIR", "")

	got, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if got != legacyDir {
		t.Fatalf("DataDir = %q, want 旧指针目录 %q", got, legacyDir)
	}
	if _, source, err := resolveDataDir(); err != nil || source != DataDirSourcePointer {
		t.Fatalf("来源 = %q, err = %v, want %q", source, err, DataDirSourcePointer)
	}
	data, err := os.ReadFile(userPointerFilePath(cfgDir))
	if err != nil {
		t.Fatalf("用户级指针未迁移写入: %v", err)
	}
	if gotContent := strings.TrimSpace(string(data)); gotContent != legacyDir {
		t.Fatalf("迁移后的用户级指针 = %q, want %q", gotContent, legacyDir)
	}
}

// TestDataDirLegacyPointerRelative 验证旧指针的相对路径按可执行文件目录
// 解析；迁移到用户级指针时写解析后的绝对路径，避免改变相对路径语义。
func TestDataDirLegacyPointerRelative(t *testing.T) {
	cfgDir := withUserConfigDir(t)
	exeDir := t.TempDir()
	writePointerFile(t, filepath.Join(exeDir, PointerFileName), "relative-data\n")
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
	data, err := os.ReadFile(userPointerFilePath(cfgDir))
	if err != nil {
		t.Fatalf("用户级指针未迁移写入: %v", err)
	}
	if gotContent := strings.TrimSpace(string(data)); gotContent != want {
		t.Fatalf("迁移后的用户级指针 = %q, want 绝对路径 %q", gotContent, want)
	}
}

// TestDataDirUserPointerEmptyFallsBackToLegacy 验证用户级指针为空时回退
// 旧版 exe 同目录指针。
func TestDataDirUserPointerEmptyFallsBackToLegacy(t *testing.T) {
	cfgDir := withUserConfigDir(t)
	exeDir := t.TempDir()
	legacyDir := t.TempDir()
	writePointerFile(t, filepath.Join(exeDir, PointerFileName), legacyDir+"\n")
	writePointerFile(t, userPointerFilePath(cfgDir), " \n\t")
	withExecutable(t, exeDir)
	t.Setenv("ZTD_DATA_DIR", "")

	got, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if got != legacyDir {
		t.Fatalf("DataDir = %q, want 旧指针目录 %q", got, legacyDir)
	}
}

// TestDataDirUserPointerBrokenFallsBackToLegacy 验证用户级指针不可读
// （路径被目录占用，模拟损坏）时回退旧版 exe 同目录指针。
func TestDataDirUserPointerBrokenFallsBackToLegacy(t *testing.T) {
	cfgDir := withUserConfigDir(t)
	exeDir := t.TempDir()
	legacyDir := t.TempDir()
	writePointerFile(t, filepath.Join(exeDir, PointerFileName), legacyDir+"\n")
	if err := os.MkdirAll(userPointerFilePath(cfgDir), 0o700); err != nil {
		t.Fatal(err)
	}
	withExecutable(t, exeDir)
	t.Setenv("ZTD_DATA_DIR", "")

	got, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if got != legacyDir {
		t.Fatalf("DataDir = %q, want 旧指针目录 %q", got, legacyDir)
	}
}

// TestDataDirUserConfigDirErrorSkipsUserPointer 验证 os.UserConfigDir 失败
// 时跳过用户级指针、不阻断启动，直接回退旧指针或平台默认。
func TestDataDirUserConfigDirErrorSkipsUserPointer(t *testing.T) {
	orig := userConfigDir
	userConfigDir = func() (string, error) { return "", errors.New("无用户配置目录") }
	t.Cleanup(func() { userConfigDir = orig })
	exeDir := t.TempDir()
	legacyDir := t.TempDir()
	writePointerFile(t, filepath.Join(exeDir, PointerFileName), legacyDir+"\n")
	withExecutable(t, exeDir)
	t.Setenv("ZTD_DATA_DIR", "")

	got, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if got != legacyDir {
		t.Fatalf("DataDir = %q, want 旧指针目录 %q", got, legacyDir)
	}
}

// TestDataDirPointerMissingFallsBack 验证没有指针文件时回退平台默认。
func TestDataDirPointerMissingFallsBack(t *testing.T) {
	withUserConfigDir(t)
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

// TestDataDirAppBundleDefault 验证 macOS .app 包内的默认数据目录为
// ~/Library/Application Support/ZhanTieDan/data，来源仍是 default。
func TestDataDirAppBundleDefault(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("仅 darwin 有 .app 包默认数据目录")
	}
	cfgDir := withUserConfigDir(t)
	withExecutable(t, filepath.Join(t.TempDir(), "zhan-tie-dan.app", "Contents", "MacOS"))
	t.Setenv("ZTD_DATA_DIR", "")

	got, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(cfgDir, "ZhanTieDan", "data")
	if got != want {
		t.Fatalf("DataDir = %q, want %q", got, want)
	}
	if _, source, err := resolveDataDir(); err != nil || source != DataDirSourceDefault {
		t.Fatalf("来源 = %q, err = %v, want %q", source, err, DataDirSourceDefault)
	}
}

// TestDataDirAppBundleUserConfigDirError 验证 .app 包内 userConfigDir 失败时退回 data。
func TestDataDirAppBundleUserConfigDirError(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("仅 darwin 有 .app 包默认数据目录")
	}
	orig := userConfigDir
	userConfigDir = func() (string, error) { return "", errors.New("无用户配置目录") }
	t.Cleanup(func() { userConfigDir = orig })
	withExecutable(t, filepath.Join(t.TempDir(), "zhan-tie-dan.app", "Contents", "MacOS"))
	t.Setenv("ZTD_DATA_DIR", "")

	got, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if got != "data" {
		t.Fatalf("DataDir = %q, want data", got)
	}
	if _, source, err := resolveDataDir(); err != nil || source != DataDirSourceDefault {
		t.Fatalf("来源 = %q, err = %v, want %q", source, err, DataDirSourceDefault)
	}
}

// TestWriteDataDirPointer 验证指针写入用户级路径、自动创建目录、0600
// 权限，并且不再写可执行文件同目录；绝对路径要求保持不变。
func TestWriteDataDirPointer(t *testing.T) {
	cfgDir := withUserConfigDir(t)
	exeDir := t.TempDir()
	withExecutable(t, exeDir)
	target := t.TempDir()
	if err := WriteDataDirPointer(target); err != nil {
		t.Fatalf("WriteDataDirPointer: %v", err)
	}
	userPath := userPointerFilePath(cfgDir)
	data, err := os.ReadFile(userPath)
	if err != nil {
		t.Fatalf("读取用户级指针: %v", err)
	}
	if got := strings.TrimSpace(string(data)); got != target {
		t.Fatalf("pointer = %q, want %q", got, target)
	}
	info, err := os.Stat(userPath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("指针权限 = %o, want 600", info.Mode().Perm())
	}
	if info, err := os.Stat(filepath.Dir(userPath)); err != nil {
		t.Fatalf("用户级指针目录未创建: %v", err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Fatalf("指针目录权限 = %o, want 700", info.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(exeDir, PointerFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("不应再写可执行文件同目录指针，Stat err = %v", err)
	}
	if err := WriteDataDirPointer("relative/path"); err == nil {
		t.Fatal("WriteDataDirPointer should reject relative dir")
	}
}

// TestWriteDataDirPointerNoUserConfigDir 验证无法定位用户配置目录时
// WriteDataDirPointer 返回错误而不是写到错误位置。
func TestWriteDataDirPointerNoUserConfigDir(t *testing.T) {
	orig := userConfigDir
	userConfigDir = func() (string, error) { return "", errors.New("无用户配置目录") }
	t.Cleanup(func() { userConfigDir = orig })
	if err := WriteDataDirPointer(t.TempDir()); err == nil {
		t.Fatal("WriteDataDirPointer 应在无用户配置目录时报错")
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

// TestDataDirState 覆盖 env / pointer / default 三态下 Bound 的取值：
// env 与 pointer 算已绑定，default 算未绑定。
func TestDataDirState(t *testing.T) {
	t.Setenv("ZTD_DATA_DIR", t.TempDir())
	st, err := GetDataDirState()
	if err != nil {
		t.Fatal(err)
	}
	if !st.Bound || st.Source != DataDirSourceEnv {
		t.Fatalf("env state = %+v, want bound/env", st)
	}

	cfgDir := withUserConfigDir(t)
	withExecutable(t, t.TempDir())
	t.Setenv("ZTD_DATA_DIR", "")
	st, err = GetDataDirState()
	if err != nil {
		t.Fatal(err)
	}
	if st.Bound || st.Source != DataDirSourceDefault {
		t.Fatalf("default state = %+v, want unbound/default", st)
	}

	target := t.TempDir()
	writePointerFile(t, userPointerFilePath(cfgDir), target+"\n")
	st, err = GetDataDirState()
	if err != nil {
		t.Fatal(err)
	}
	if !st.Bound || st.Source != DataDirSourcePointer || st.Dir != target {
		t.Fatalf("pointer state = %+v, want bound/pointer/%q", st, target)
	}
}

// TestDataDirFingerprint 验证指纹的确定性、symlink 一致与 Windows 小写规范化。
func TestDataDirFingerprint(t *testing.T) {
	dir := t.TempDir()
	want := func(path string) string {
		sum := sha256.Sum256([]byte(path))
		return hex.EncodeToString(sum[:])[:16]
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := DataDirFingerprint(dir); got != want(resolved) {
		t.Fatalf("fingerprint = %q, want %q", got, want(resolved))
	}
	if DataDirFingerprint(dir) != DataDirFingerprint(dir) {
		t.Fatal("fingerprint not deterministic")
	}
	link := filepath.Join(t.TempDir(), "link")
	if runtime.GOOS != "windows" {
		if err := os.Symlink(dir, link); err != nil {
			t.Skipf("symlink: %v", err)
		}
		if DataDirFingerprint(dir) != DataDirFingerprint(link) {
			t.Fatal("symlink fingerprint differs")
		}
	}
	if dataDirFingerprint("/tmp/AbC", "windows") != dataDirFingerprint("/tmp/abc", "windows") {
		t.Fatal("windows fingerprint should be case-insensitive")
	}
	if dataDirFingerprint("/tmp/AbC", "linux") == dataDirFingerprint("/tmp/abc", "linux") {
		t.Fatal("non-windows fingerprint should be case-sensitive")
	}
}

// TestDefaultDataDirHasData 验证旧默认数据判断：默认目录有 zhan-tie-dan.db 才是老用户。
func TestDefaultDataDirHasData(t *testing.T) {
	t.Chdir(t.TempDir())
	if DefaultDataDirHasData() {
		t.Fatal("empty cwd should not report default data")
	}
	if err := os.MkdirAll(DefaultDataDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(DefaultDataDir(), "zhan-tie-dan.db"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !DefaultDataDirHasData() {
		t.Fatal("default data should be detected after writing zhan-tie-dan.db")
	}
}

// TestLoadWithoutMarginsLeavesNil 旧 config.json 无 print.margins 时零迁移：
// cfg.Print.Margins 为 nil，默认边距由 template.DefaultMargins 提供。
func TestLoadWithoutMarginsLeavesNil(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"print":{"template":"simple-a4-hw"}}`)
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Print.Margins != nil {
		t.Fatalf("print.margins = %v，期望 nil", cfg.Print.Margins)
	}
}

// TestLoadReadsMargins 合法的 print.margins 条目按模板 ID 读入。
func TestLoadReadsMargins(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"print":{"margins":{
		"simple-a4-hw":{"left":20,"right":16,"top":34,"bottom":30},
		"standard-a4-rb":{"left":8,"right":20,"top":40,"bottom":36}
	}}}`)
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := map[string]template.Margins{
		"simple-a4-hw":   {Left: 20, Right: 16, Top: 34, Bottom: 30},
		"standard-a4-rb": {Left: 8, Right: 20, Top: 40, Bottom: 36},
	}
	if !reflect.DeepEqual(cfg.Print.Margins, want) {
		t.Fatalf("print.margins = %v，期望 %v", cfg.Print.Margins, want)
	}
}

// TestLoadDropsInvalidMargins 任一边缺省、越界或组合过小的条目被忽略并回落
// 默认；其它合法条目保留；全部不合法则为 nil。
func TestLoadDropsInvalidMargins(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"print":{"margins":{
		"simple-a4-hw":{"left":20,"right":16,"top":34,"bottom":30},
		"simple-a4-rb":{"left":10,"right":10,"top":30},
		"simple-a4-hw-payee":{"left":60,"right":60,"top":30,"bottom":26},
		"standard-a4-hw":{"left":12,"right":12,"top":10,"bottom":26},
		"standard-a4-rb":{"left":8,"right":20,"top":40,"bottom":36}
	}}}`)
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := map[string]template.Margins{
		"simple-a4-hw":   {Left: 20, Right: 16, Top: 34, Bottom: 30},
		"standard-a4-rb": {Left: 8, Right: 20, Top: 40, Bottom: 36},
	}
	if !reflect.DeepEqual(cfg.Print.Margins, want) {
		t.Fatalf("print.margins = %v，期望 %v", cfg.Print.Margins, want)
	}

	dir2 := t.TempDir()
	writeConfig(t, dir2, `{"print":{"margins":{"simple-a4-hw":{"left":12,"right":12,"top":10,"bottom":26}}}}`)
	cfg2, err := loadIn(t, dir2)
	if err != nil {
		t.Fatalf("Load(all invalid): %v", err)
	}
	if cfg2.Print.Margins != nil {
		t.Fatalf("全部非法时 print.margins = %v，期望 nil", cfg2.Print.Margins)
	}
}

// TestLoadRejectsUnknownMarginTemplate print.margins 的未知模板键是配置
// 错误，必须报错（同 print.labels 口径）。
func TestLoadRejectsUnknownMarginTemplate(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"print":{"margins":{"no-such-template":{"left":12,"right":12,"top":30,"bottom":26}}}}`)
	if _, err := loadIn(t, dir); err == nil {
		t.Fatal("未知模板的 print.margins 应报错")
	}
}

// TestValidateFileMargins ValidateFile 与 Load 同口径：未知模板键报错，
// 非法数值条目被忽略（仍通过）。
func TestValidateFileMargins(t *testing.T) {
	dir := t.TempDir()
	valid := filepath.Join(dir, "valid.json")
	if err := os.WriteFile(valid, []byte(`{"print":{"margins":{"simple-a4-hw":{"left":999,"right":12,"top":30,"bottom":26}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ValidateFile(valid); err != nil {
		t.Fatalf("非法数值条目应被忽略，ValidateFile: %v", err)
	}
	invalid := filepath.Join(dir, "invalid.json")
	if err := os.WriteFile(invalid, []byte(`{"print":{"margins":{"no-such-template":{"left":12,"right":12,"top":30,"bottom":26}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ValidateFile(invalid); err == nil {
		t.Fatal("ValidateFile should reject unknown template in print.margins")
	}
}

// TestLoadCloudRedirectFields 覆盖 http.cloud_redirect / http.cloud_token 的
// 读取：缺省默认 false/空；合法 token 正常加载。
func TestLoadCloudRedirectFields(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"http":{"port":6680,"cloud_redirect":true,"cloud_token":"abcdefghijklmnopqrstuvwxyz"}}`)
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.HTTP.CloudRedirect || cfg.HTTP.CloudToken != "abcdefghijklmnopqrstuvwxyz" {
		t.Fatalf("cloud fields = %v/%q", cfg.HTTP.CloudRedirect, cfg.HTTP.CloudToken)
	}

	dir2 := t.TempDir()
	cfg2, err := loadIn(t, dir2)
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.HTTP.CloudRedirect || cfg2.HTTP.CloudToken != "" {
		t.Fatalf("默认 cloud fields = %v/%q", cfg2.HTTP.CloudRedirect, cfg2.HTTP.CloudToken)
	}
}

// TestLoadCloudRedirectBaseURLFields 覆盖 http.cloud_redirect_base_url 的读取：
// 缺省为空；裸域名自动补 https 并规范化；非法地址加载报错。
func TestLoadCloudRedirectBaseURLFields(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"http":{"port":6680,"cloud_redirect_base_url":"ztd.example.com/"}}`)
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTP.CloudRedirectBaseURL != "https://ztd.example.com" {
		t.Fatalf("cloud_redirect_base_url = %q", cfg.HTTP.CloudRedirectBaseURL)
	}
	dir2 := t.TempDir()
	cfg2, err := loadIn(t, dir2)
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.HTTP.CloudRedirectBaseURL != "" {
		t.Fatalf("默认 cloud_redirect_base_url = %q, want empty", cfg2.HTTP.CloudRedirectBaseURL)
	}
	dir3 := t.TempDir()
	writeConfig(t, dir3, `{"http":{"port":6680,"cloud_redirect_base_url":"http://ztd.example.com"}}`)
	if _, err := loadIn(t, dir3); err == nil {
		t.Fatal("非法 http.cloud_redirect_base_url 应报错")
	}
}

// TestLoadCloudTokenInvalid 覆盖非法 http.cloud_token：加载报错。
func TestLoadCloudTokenInvalid(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"http":{"port":6680,"cloud_token":"NOT-A-TOKEN"}}`)
	if _, err := loadIn(t, dir); err == nil {
		t.Fatal("非法 http.cloud_token 应报错")
	}
}
