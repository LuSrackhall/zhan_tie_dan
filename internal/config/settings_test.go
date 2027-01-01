package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/cloudredir"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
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

// printDoc 取出配置文件里的 print 对象。
func printDoc(t *testing.T, path string) map[string]any {
	t.Helper()
	doc := readConfigDoc(t, path)
	print, _ := doc["print"].(map[string]any)
	if print == nil {
		t.Fatalf("配置文件缺少 print：%v", doc)
	}
	return print
}

// TestSettingsSetTemplatePersists 覆盖设置写回：保留文件中的注释与端口，
// 原子替换后重新 Load 能读到新模板，文件权限保持 0600。
func TestSettingsSetTemplatePersists(t *testing.T) {
	path := newSettingsFile(t, `{"//":"注释","http":{"port":9000}}`)
	s := NewSettings(Config{
		HTTP:     HTTP{Port: 9000},
		Print:    Print{Template: TemplateSimpleHW},
		FilePath: path,
	})
	if got := s.Template(); got != TemplateSimpleHW {
		t.Fatalf("initial template = %q, want %q", got, TemplateSimpleHW)
	}

	if err := s.SetTemplate(TemplateStandardRB); err != nil {
		t.Fatalf("SetTemplate: %v", err)
	}
	if got := s.Template(); got != TemplateStandardRB {
		t.Fatalf("template after set = %q, want %q", got, TemplateStandardRB)
	}

	doc := readConfigDoc(t, path)
	if doc["//"] != "注释" {
		t.Fatalf("配置文件注释丢失：%v", doc["//"])
	}
	httpDoc, _ := doc["http"].(map[string]any)
	if httpDoc == nil || httpDoc["port"] != float64(9000) {
		t.Fatalf("配置文件端口丢失：%v", doc["http"])
	}
	if printDoc(t, path)["template"] != TemplateStandardRB {
		t.Fatalf("配置文件 print.template 未写入：%v", printDoc(t, path))
	}

	// 重新 Load（模拟重启）能读到新模板。
	t.Setenv("ZTD_DATA_DIR", filepath.Dir(path))
	t.Setenv("ZTD_HTTP_PORT", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Print.Template != TemplateStandardRB || cfg.HTTP.Port != 9000 {
		t.Fatalf("reload = template %q port %d, want %q/9000", cfg.Print.Template, cfg.HTTP.Port, TemplateStandardRB)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config permissions = %o, want 600", info.Mode().Perm())
	}
}

// TestSettingsRejectsInvalidTemplate 覆盖非法模板：报错且内存值保持不变。
func TestSettingsRejectsInvalidTemplate(t *testing.T) {
	path := newSettingsFile(t, `{"print":{"template":"standard-a4-rb"}}`)
	s := NewSettings(Config{Print: Print{Template: TemplateStandardRB}, FilePath: path})
	for _, id := range []string{"fancy", "green-a4", "classic-a4", ""} {
		err := s.SetTemplate(id)
		if !errors.Is(err, ErrInvalidTemplate) {
			t.Fatalf("SetTemplate(%q) = %v，期望 ErrInvalidTemplate", id, err)
		}
	}
	if got := s.Template(); got != TemplateStandardRB {
		t.Fatalf("template changed on rejected set: %q", got)
	}
}

// TestSettingsRecreatesMissingFile 覆盖配置文件被删除后的写回：按当前端口
// 重建最小配置，下次启动仍能读到模板与端口。
func TestSettingsRecreatesMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	s := NewSettings(Config{
		HTTP:     HTTP{Port: 9123},
		Print:    Print{Template: TemplateSimpleHW},
		FilePath: path,
	})
	if err := s.SetTemplate(TemplateStandardRB); err != nil {
		t.Fatalf("SetTemplate: %v", err)
	}
	doc := readConfigDoc(t, path)
	httpDoc, _ := doc["http"].(map[string]any)
	if httpDoc == nil || httpDoc["port"] != float64(9123) {
		t.Fatalf("重建配置的 http.port 应为 9123：%v", doc["http"])
	}
	if printDoc(t, path)["template"] != TemplateStandardRB {
		t.Fatalf("重建配置的 print.template 未写入：%v", printDoc(t, path))
	}
}

// TestSettingsSetTemplateWithoutPathFails 覆盖未配置路径（如手工构造的
// Config）：写回失败必须报错而不是静默切换内存值。
func TestSettingsSetTemplateWithoutPathFails(t *testing.T) {
	s := NewSettings(Config{Print: Print{Template: TemplateSimpleHW}})
	err := s.SetTemplate(TemplateStandardRB)
	if !errors.Is(err, ErrNoConfigPath) {
		t.Fatalf("SetTemplate without path = %v，期望 ErrNoConfigPath", err)
	}
	if got := s.Template(); got != TemplateSimpleHW {
		t.Fatalf("template changed despite persist failure: %q", got)
	}
}

// TestSettingsDropsLegacyStyleOnWrite 写回时删除 print.style 键：迁移完成
// 后不再保留旧键，避免新版本读回时与 print.template 冲突。
func TestSettingsDropsLegacyStyleOnWrite(t *testing.T) {
	path := newSettingsFile(t, `{"http":{"port":6680},"print":{"style":"classic-a4"}}`)
	s := NewSettings(Config{
		HTTP:     HTTP{Port: 6680},
		Print:    Print{Template: TemplateStandardRB}, // Load 已把 classic-a4 迁移为 standard-a4-rb
		FilePath: path,
	})
	if err := s.SetTemplate(TemplateSimpleHW); err != nil {
		t.Fatalf("SetTemplate: %v", err)
	}
	print := printDoc(t, path)
	if _, ok := print["style"]; ok {
		t.Fatalf("写回后仍残留 print.style：%v", print)
	}
	if print["template"] != TemplateSimpleHW {
		t.Fatalf("print.template = %v，期望 %q", print["template"], TemplateSimpleHW)
	}
}

// TestSettingsLabelsRoundTrip 覆盖标签覆盖的保存与读取：写回 print.labels、
// 重启后仍在、其他模板的覆盖不受影响。
func TestSettingsLabelsRoundTrip(t *testing.T) {
	path := newSettingsFile(t, `{"//":"注释","http":{"port":6680},"print":{"template":"simple-a4-hw"}}`)
	s := NewSettings(Config{
		HTTP:     HTTP{Port: 6680},
		Print:    Print{Template: TemplateSimpleHW},
		FilePath: path,
	})

	if got := s.Labels(TemplateSimpleHW); len(got) != 0 {
		t.Fatalf("初始覆盖应为空：%v", got)
	}
	if err := s.SetLabels(TemplateSimpleHW, map[string]string{template.FieldHandler: "  报销人  "}); err != nil {
		t.Fatalf("SetLabels: %v", err)
	}
	if got := s.Labels(TemplateSimpleHW); !reflect.DeepEqual(got, map[string]string{template.FieldHandler: "报销人"}) {
		t.Fatalf("Labels() = %v，期望 handler=报销人（已修剪）", got)
	}
	if got := s.Labels(TemplateStandardRB); len(got) != 0 {
		t.Fatalf("其他模板的覆盖应为空：%v", got)
	}

	// 另一模板的覆盖互不影响。
	if err := s.SetLabels(TemplateStandardRB, map[string]string{template.FieldSummary: "事项"}); err != nil {
		t.Fatalf("SetLabels(standard-a4-rb): %v", err)
	}
	// 返回的是副本：调用方修改不影响设置。
	s.Labels(TemplateSimpleHW)["handler"] = "被篡改"
	if got := s.Labels(TemplateSimpleHW); got["handler"] != "报销人" {
		t.Fatalf("Labels() 返回的不是副本：%v", got)
	}

	// 写回后的文件结构。
	print := printDoc(t, path)
	labels, _ := print["labels"].(map[string]any)
	photo, _ := labels[TemplateSimpleHW].(map[string]any)
	scan, _ := labels[TemplateStandardRB].(map[string]any)
	if photo == nil || photo["handler"] != "报销人" || scan == nil || scan["summary"] != "事项" {
		t.Fatalf("print.labels 写回不正确：%v", print["labels"])
	}
	if readConfigDoc(t, path)["//"] != "注释" {
		t.Fatal("配置文件注释丢失")
	}

	// 重启后仍在，且最终标签能解析出来。
	t.Setenv("ZTD_DATA_DIR", filepath.Dir(path))
	t.Setenv("ZTD_HTTP_PORT", "")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	want := map[string]map[string]string{
		TemplateSimpleHW:   {template.FieldHandler: "报销人"},
		TemplateStandardRB: {template.FieldSummary: "事项"},
	}
	if !reflect.DeepEqual(cfg.Print.Labels, want) {
		t.Fatalf("重启后 print.labels = %v，期望 %v", cfg.Print.Labels, want)
	}
	reloaded := NewSettings(cfg)
	tmpl, _ := template.Get(TemplateSimpleHW)
	if got := template.Label(tmpl, reloaded.Labels(TemplateSimpleHW), template.FieldHandler); got != "报销人" {
		t.Fatalf("重启后解析标签 = %q，期望 报销人", got)
	}
	if got := template.Label(tmpl, reloaded.Labels(TemplateSimpleHW), template.FieldWitness); got != "证明人" {
		t.Fatalf("未覆盖字段应回退默认标签：%q", got)
	}
}

// TestSettingsSetLabelsReplacesWholeTable SetLabels 整体替换该模板的覆盖表：
// 新表里没有的旧 key 被清除；空 map 清除全部覆盖。
func TestSettingsSetLabelsReplacesWholeTable(t *testing.T) {
	path := newSettingsFile(t, `{"print":{"template":"simple-a4-hw","labels":{"simple-a4-hw":{"handler":"报销人","witness":"核证人"}},"standard-a4-rb":{"summary":"事项"}}}`)
	cfg := Config{
		Print: Print{Template: TemplateSimpleHW, Labels: map[string]map[string]string{
			TemplateSimpleHW:   {template.FieldHandler: "报销人", template.FieldWitness: "核证人"},
			TemplateStandardRB: {template.FieldSummary: "事项"},
		}},
		FilePath: path,
	}
	s := NewSettings(cfg)

	if err := s.SetLabels(TemplateSimpleHW, map[string]string{template.FieldWitness: "证明人"}); err != nil {
		t.Fatalf("SetLabels: %v", err)
	}
	if got := s.Labels(TemplateSimpleHW); !reflect.DeepEqual(got, map[string]string{template.FieldWitness: "证明人"}) {
		t.Fatalf("替换后 Labels() = %v，期望仅 witness=证明人", got)
	}
	if got := s.Labels(TemplateStandardRB); !reflect.DeepEqual(got, map[string]string{template.FieldSummary: "事项"}) {
		t.Fatalf("其他模板的覆盖被改动：%v", got)
	}

	if err := s.SetLabels(TemplateSimpleHW, map[string]string{}); err != nil {
		t.Fatalf("SetLabels(空): %v", err)
	}
	if got := s.Labels(TemplateSimpleHW); len(got) != 0 {
		t.Fatalf("空 map 应清除覆盖：%v", got)
	}
	if got := s.Labels(TemplateStandardRB); len(got) != 1 {
		t.Fatalf("其他模板的覆盖应保留：%v", got)
	}
	labels, _ := printDoc(t, path)["labels"].(map[string]any)
	if _, ok := labels[TemplateSimpleHW]; ok {
		t.Fatalf("清除后文件里不应再有 simple-a4-hw 的覆盖：%v", labels)
	}
	if _, ok := labels[TemplateStandardRB]; !ok {
		t.Fatalf("standard-a4-rb 的覆盖应仍在文件里：%v", labels)
	}
}

// TestSettingsSetLabelsValidation 覆盖标签校验：未知模板、未声明字段、
// 空标签、超长标签、含换行/控制字符的标签都被拒绝，且内存与文件不变。
func TestSettingsSetLabelsValidation(t *testing.T) {
	path := newSettingsFile(t, `{"print":{"template":"simple-a4-hw","labels":{"simple-a4-hw":{"handler":"报销人"}}}}`)
	s := NewSettings(Config{
		Print:    Print{Template: TemplateSimpleHW, Labels: map[string]map[string]string{TemplateSimpleHW: {template.FieldHandler: "报销人"}}},
		FilePath: path,
	})
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		template string
		labels   map[string]string
		want     error
	}{
		{"未知模板", "green-a4", map[string]string{template.FieldHandler: "经办人"}, ErrInvalidTemplate},
		{"空模板", "", map[string]string{template.FieldHandler: "经办人"}, ErrInvalidTemplate},
		{"模板未声明的字段", TemplateSimpleHW, map[string]string{"reviewer": "复核"}, ErrUnknownLabelField},
		{"另一模板的专有字段", TemplateStandardRB, map[string]string{template.FieldWitness: "证明人"}, ErrUnknownLabelField},
		{"空标签", TemplateSimpleHW, map[string]string{template.FieldHandler: ""}, ErrInvalidLabel},
		{"纯空白标签", TemplateSimpleHW, map[string]string{template.FieldHandler: "   "}, ErrInvalidLabel},
		{"超长标签", TemplateSimpleHW, map[string]string{template.FieldHandler: "一二三四五六七八九"}, ErrInvalidLabel},
		{"含换行", TemplateSimpleHW, map[string]string{template.FieldHandler: "经\n办人"}, ErrInvalidLabel},
		{"含控制字符", TemplateSimpleHW, map[string]string{template.FieldHandler: "经办\x1b人"}, ErrInvalidLabel},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := s.SetLabels(tc.template, tc.labels); !errors.Is(err, tc.want) {
				t.Fatalf("SetLabels = %v，期望 errors.Is %v", err, tc.want)
			}
		})
	}

	if got := s.Labels(TemplateSimpleHW); !reflect.DeepEqual(got, map[string]string{template.FieldHandler: "报销人"}) {
		t.Fatalf("被拒绝的写入改动了内存设置：%v", got)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("被拒绝的写入改动了配置文件：\n%s", after)
	}
}

// TestSettingsSetLabelsAcceptsBoundary 恰好 template.MaxLabelRunes 个字符
// 的标签可以通过，标签值去除首尾空白后保存。
func TestSettingsSetLabelsAcceptsBoundary(t *testing.T) {
	path := newSettingsFile(t, `{"print":{"template":"simple-a4-hw"}}`)
	s := NewSettings(Config{Print: Print{Template: TemplateSimpleHW}, FilePath: path})
	label := "一二三四五六七八"
	if err := s.SetLabels(TemplateSimpleHW, map[string]string{template.FieldHandler: label}); err != nil {
		t.Fatalf("SetLabels(8 字) = %v，期望通过", err)
	}
	if got := s.Labels(TemplateSimpleHW)[template.FieldHandler]; got != label {
		t.Fatalf("Labels() = %q，期望 %q", got, label)
	}
	if template.MaxLabelRunes != 8 {
		t.Fatalf("MaxLabelRunes = %d，测试前提是 8", template.MaxLabelRunes)
	}
}

// TestSettingsSetLabelsWithoutPathFails 未配置路径时写回失败，内存设置不变。
func TestSettingsSetLabelsWithoutPathFails(t *testing.T) {
	s := NewSettings(Config{Print: Print{Template: TemplateSimpleHW}})
	err := s.SetLabels(TemplateSimpleHW, map[string]string{template.FieldHandler: "报销人"})
	if !errors.Is(err, ErrNoConfigPath) {
		t.Fatalf("SetLabels without path = %v，期望 ErrNoConfigPath", err)
	}
	if got := s.Labels(TemplateSimpleHW); len(got) != 0 {
		t.Fatalf("写回失败却改动了内存设置：%v", got)
	}
}

// TestSettingsConcurrentWrites 覆盖并发写回：锁串行化读-改-写，配置文件
// 始终是合法 JSON，最终模板是最后一次成功写入的取值之一，标签覆盖不丢。
func TestSettingsConcurrentWrites(t *testing.T) {
	path := newSettingsFile(t, `{"//":"注释","http":{"port":6680},"print":{"template":"simple-a4-hw"}}`)
	s := NewSettings(Config{
		HTTP:     HTTP{Port: 6680},
		Print:    Print{Template: TemplateSimpleHW},
		FilePath: path,
	})

	templates := []string{TemplateSimpleHW, TemplateStandardRB}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := s.SetTemplate(templates[i%2]); err != nil {
				t.Errorf("concurrent SetTemplate: %v", err)
			}
			if err := s.SetLabels(TemplateSimpleHW, map[string]string{
				template.FieldHandler: "报销人",
				template.FieldWitness: "证明人",
			}); err != nil {
				t.Errorf("concurrent SetLabels: %v", err)
			}
		}(i)
	}
	wg.Wait()

	print := printDoc(t, path)
	current, _ := print["template"].(string)
	if !template.Valid(current) {
		t.Fatalf("final template = %q, want a registered template", current)
	}
	if got := s.Template(); got != current {
		t.Fatalf("memory template %q != file template %q", got, current)
	}
	if got := s.Labels(TemplateSimpleHW); len(got) != 2 {
		t.Fatalf("并发写回后标签覆盖丢失：%v", got)
	}
	labels, _ := print["labels"].(map[string]any)
	photo, _ := labels[TemplateSimpleHW].(map[string]any)
	if photo == nil || photo["handler"] != "报销人" || photo["witness"] != "证明人" {
		t.Fatalf("并发写回后文件里的标签覆盖不正确：%v", print["labels"])
	}
}

// TestSettingsColorRoundTrip 覆盖预印颜色的保存与读取：SetColor 规范化大写、
// 写回 print.color、重启后仍在；其他设置不受影响。
func TestSettingsColorRoundTrip(t *testing.T) {
	path := newSettingsFile(t, `{"//":"注释","http":{"port":6680},"print":{"template":"simple-a4-hw","color":"#3F7F6E"}}`)
	s := NewSettings(Config{
		HTTP:     HTTP{Port: 6680},
		Print:    Print{Template: TemplateSimpleHW, Color: "#3f7f6e"},
		FilePath: path,
	})
	if got := s.Color(); got != "#3F7F6E" {
		t.Fatalf("initial color = %q，期望 #3F7F6E", got)
	}
	if err := s.SetColor("#8a5a2b"); err != nil {
		t.Fatalf("SetColor: %v", err)
	}
	if got := s.Color(); got != "#8A5A2B" {
		t.Fatalf("color after set = %q，期望 #8A5A2B", got)
	}
	if printDoc(t, path)["color"] != "#8A5A2B" {
		t.Fatalf("配置文件 print.color 未写入：%v", printDoc(t, path))
	}
	if readConfigDoc(t, path)["//"] != "注释" {
		t.Fatal("配置文件注释丢失")
	}

	t.Setenv("ZTD_DATA_DIR", filepath.Dir(path))
	t.Setenv("ZTD_HTTP_PORT", "")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if cfg.Print.Color != "#8A5A2B" {
		t.Fatalf("重启后颜色 = %q，期望 #8A5A2B", cfg.Print.Color)
	}
}

// TestSettingsRejectsInvalidColor 非法颜色报错且内存值不变、文件不改写。
func TestSettingsRejectsInvalidColor(t *testing.T) {
	path := newSettingsFile(t, `{"print":{"template":"simple-a4-hw","color":"#3F7F6E"}}`)
	s := NewSettings(Config{Print: Print{Template: TemplateSimpleHW, Color: DefaultPrintColor}, FilePath: path})
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "#12345", "red", "#GGGGGG"} {
		if err := s.SetColor(bad); !errors.Is(err, ErrInvalidColor) {
			t.Fatalf("SetColor(%q) = %v，期望 ErrInvalidColor", bad, err)
		}
	}
	if got := s.Color(); got != DefaultPrintColor {
		t.Fatalf("被拒绝的写入改动了内存颜色：%q", got)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("被拒绝的写入改动了配置文件：\n%s", after)
	}
}

// TestSettingsColorWithoutPathFails 未配置路径时写回失败，内存颜色不变。
func TestSettingsColorWithoutPathFails(t *testing.T) {
	s := NewSettings(Config{Print: Print{Template: TemplateSimpleHW, Color: DefaultPrintColor}})
	if err := s.SetColor("#8A5A2B"); !errors.Is(err, ErrNoConfigPath) {
		t.Fatalf("SetColor without path = %v，期望 ErrNoConfigPath", err)
	}
	if got := s.Color(); got != DefaultPrintColor {
		t.Fatalf("写回失败却改动了内存颜色：%q", got)
	}
}

// TestSettingsSetPortPersists 覆盖端口写回：只更新 http.port，文件里的注释键、
// 其它 http 字段、print 段与顶层自定义字段原样保留，重新 Load 能读到新端口。
func TestSettingsSetPortPersists(t *testing.T) {
	path := newSettingsFile(t, `{"//":"注释","http":{"port":9000,"//":"端口说明"},"print":{"template":"simple-a4-hw","color":"#3F7F6E"},"custom":{"keep":true}}`)
	s := NewSettings(Config{
		HTTP:     HTTP{Port: 9000},
		Print:    Print{Template: TemplateSimpleHW, Color: DefaultPrintColor},
		FilePath: path,
	})
	if err := s.SetPort(6700); err != nil {
		t.Fatalf("SetPort: %v", err)
	}
	if got := s.Port(); got != 6700 {
		t.Fatalf("port after set = %d, want 6700", got)
	}

	doc := readConfigDoc(t, path)
	if doc["//"] != "注释" {
		t.Fatalf("配置文件注释丢失：%v", doc["//"])
	}
	if custom, _ := doc["custom"].(map[string]any); custom == nil || custom["keep"] != true {
		t.Fatalf("顶层自定义字段丢失：%v", doc["custom"])
	}
	httpDoc, _ := doc["http"].(map[string]any)
	if httpDoc == nil || httpDoc["port"] != float64(6700) {
		t.Fatalf("http.port 未更新：%v", doc["http"])
	}
	if httpDoc["//"] != "端口说明" {
		t.Fatalf("http 段注释键丢失：%v", httpDoc)
	}
	if printDoc(t, path)["template"] != TemplateSimpleHW {
		t.Fatalf("print 段被意外改动：%v", printDoc(t, path))
	}

	t.Setenv("ZTD_DATA_DIR", filepath.Dir(path))
	t.Setenv("ZTD_HTTP_PORT", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Port != 6700 {
		t.Fatalf("reload port = %d, want 6700", cfg.HTTP.Port)
	}
}

// TestSettingsSetPortValidation 覆盖端口范围校验：1024–65535 之外报
// ErrInvalidPort，且内存与文件不变；边界值可以通过。
func TestSettingsSetPortValidation(t *testing.T) {
	path := newSettingsFile(t, `{"http":{"port":6680}}`)
	s := NewSettings(Config{HTTP: HTTP{Port: 6680}, FilePath: path})
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, port := range []int{0, -1, 1023, 65536, 70000} {
		if err := s.SetPort(port); !errors.Is(err, ErrInvalidPort) {
			t.Fatalf("SetPort(%d) = %v，期望 ErrInvalidPort", port, err)
		}
	}
	if got := s.Port(); got != 6680 {
		t.Fatalf("port changed on rejected set: %d", got)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("被拒绝的写入改动了配置文件：\n%s", after)
	}

	for _, port := range []int{MinHTTPPort, MaxHTTPPort} {
		boundaryPath := newSettingsFile(t, `{"http":{"port":6680}}`)
		boundary := NewSettings(Config{HTTP: HTTP{Port: 6680}, FilePath: boundaryPath})
		if err := boundary.SetPort(port); err != nil {
			t.Fatalf("SetPort(%d) = %v，期望通过", port, err)
		}
		if got := boundary.Port(); got != port {
			t.Fatalf("boundary port = %d, want %d", got, port)
		}
	}
}

// TestSettingsSetPortEnvOverrideUnaffected 覆盖 ZTD_HTTP_PORT 优先级：SetPort
// 仍写文件，但环境变量存在时 Load 始终读 env；去掉 env 后读到写入的端口。
func TestSettingsSetPortEnvOverrideUnaffected(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	if err := os.WriteFile(path, []byte(`{"http":{"port":6680}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZTD_DATA_DIR", dir)
	t.Setenv("ZTD_HTTP_PORT", "9100")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Port != 9100 {
		t.Fatalf("env port = %d, want 9100", cfg.HTTP.Port)
	}

	s := NewSettings(cfg)
	if got := s.Port(); got != 9100 {
		t.Fatalf("settings port = %d, want env 9100", got)
	}
	if err := s.SetPort(6700); err != nil {
		t.Fatalf("SetPort: %v", err)
	}
	if doc := readConfigDoc(t, path); doc["http"].(map[string]any)["port"] != float64(6700) {
		t.Fatalf("SetPort 未写入文件：%v", doc["http"])
	}

	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Port != 9100 {
		t.Fatalf("env 优先级被破坏：port = %d, want 9100", cfg.HTTP.Port)
	}
	t.Setenv("ZTD_HTTP_PORT", "")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Port != 6700 {
		t.Fatalf("去掉 env 后 port = %d, want 6700", cfg.HTTP.Port)
	}
}

// TestSettingsSetPortWithoutPathFails 未配置路径时写回失败，内存端口不变。
func TestSettingsSetPortWithoutPathFails(t *testing.T) {
	s := NewSettings(Config{HTTP: HTTP{Port: 6680}})
	err := s.SetPort(6700)
	if !errors.Is(err, ErrNoConfigPath) {
		t.Fatalf("SetPort without path = %v，期望 ErrNoConfigPath", err)
	}
	if got := s.Port(); got != 6680 {
		t.Fatalf("写回失败却改动了内存端口：%d", got)
	}
}

// TestPortSource 覆盖端口来源判定：ZTD_HTTP_PORT 非空为 env。
func TestPortSource(t *testing.T) {
	t.Setenv("ZTD_HTTP_PORT", "")
	if got := PortSource(); got != PortSourceConfig {
		t.Fatalf("PortSource() = %q, want %q", got, PortSourceConfig)
	}
	t.Setenv("ZTD_HTTP_PORT", "9100")
	if got := PortSource(); got != PortSourceEnv {
		t.Fatalf("PortSource() = %q, want %q", got, PortSourceEnv)
	}
}

// TestSettingsMarginsDefaults 未保存边距时按模板回落到默认边距。
func TestSettingsMarginsDefaults(t *testing.T) {
	s := NewSettings(Config{Print: Print{Template: TemplateSimpleHW}})
	if got, want := s.Margins(TemplateSimpleHW), template.DefaultMargins(TemplateSimpleHW); got != want {
		t.Fatalf("Margins(simple) = %+v，期望默认 %+v", got, want)
	}
	if got, want := s.Margins(TemplateStandardHW), template.DefaultMargins(TemplateStandardHW); got != want {
		t.Fatalf("Margins(standard) = %+v，期望默认 %+v", got, want)
	}
	if got := s.Margins("no-such-template"); !got.IsZero() {
		t.Fatalf("Margins(未注册) = %+v，期望零值", got)
	}
}

// TestSettingsSetMarginsPersists 保存边距写回 config.json 的 print.margins，
// 保留注释、其它 print 字段与标签；reload 命中；等于默认时删除该条；
// 每模板独立。
func TestSettingsSetMarginsPersists(t *testing.T) {
	path := newSettingsFile(t, `{"//":"注释","http":{"port":9000},"print":{"template":"simple-a4-hw","labels":{"simple-a4-rb":{"handler":"报销人"}}}}`)
	s := NewSettings(Config{
		HTTP:     HTTP{Port: 9000},
		Print:    Print{Template: TemplateSimpleHW, Labels: map[string]map[string]string{TemplateSimpleRB: {"handler": "报销人"}}},
		FilePath: path,
	})

	custom := template.Margins{Left: 20, Right: 16, Top: 34, Bottom: 30}
	if err := s.SetMargins(TemplateSimpleHW, custom); err != nil {
		t.Fatalf("SetMargins: %v", err)
	}
	if got := s.Margins(TemplateSimpleHW); got != custom {
		t.Fatalf("内存边距 = %+v，期望 %+v", got, custom)
	}
	print := printDoc(t, path)
	margins, _ := print["margins"].(map[string]any)
	entry, _ := margins[TemplateSimpleHW].(map[string]any)
	want := map[string]any{"left": float64(20), "right": float64(16), "top": float64(34), "bottom": float64(30)}
	if !reflect.DeepEqual(entry, want) {
		t.Fatalf("print.margins.%s = %v，期望 %v", TemplateSimpleHW, entry, want)
	}
	if doc := readConfigDoc(t, path); doc["//"] != "注释" {
		t.Fatalf("注释丢失：%v", doc["//"])
	}
	if print["template"] != TemplateSimpleHW || print["labels"] == nil {
		t.Fatalf("其它 print 字段被破坏：%v", print)
	}

	// 另一模板独立保存，不影响已保存的 simple-a4-hw。
	other := template.Margins{Left: 8, Right: 20, Top: 40, Bottom: 36}
	if err := s.SetMargins(TemplateStandardHW, other); err != nil {
		t.Fatalf("SetMargins(standard): %v", err)
	}
	if got := s.Margins(TemplateSimpleHW); got != custom {
		t.Fatalf("改标准版影响了简明版：%+v", got)
	}
	if got := s.Margins(TemplateStandardHW); got != other {
		t.Fatalf("标准版边距 = %+v", got)
	}

	// reload 后命中 config.json 的值。
	cfg, err := LoadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	if got := cfg.Print.Margins[TemplateSimpleHW]; got != custom {
		t.Fatalf("reload simple-a4-hw = %+v，期望 %+v", got, custom)
	}
	if got := cfg.Print.Margins[TemplateStandardHW]; got != other {
		t.Fatalf("reload standard-a4-hw = %+v，期望 %+v", got, other)
	}

	// 保存默认值：该条被删除（另一个仍是自定义）。
	if err := s.SetMargins(TemplateSimpleHW, template.DefaultMargins(TemplateSimpleHW)); err != nil {
		t.Fatalf("SetMargins(default): %v", err)
	}
	if got := s.Margins(TemplateSimpleHW); got != template.DefaultMargins(TemplateSimpleHW) {
		t.Fatalf("恢复默认后内存边距 = %+v", got)
	}
	margins, _ = printDoc(t, path)["margins"].(map[string]any)
	if _, exists := margins[TemplateSimpleHW]; exists {
		t.Fatalf("恢复默认后 print.margins.%s 应删除：%v", TemplateSimpleHW, margins)
	}
	if _, exists := margins[TemplateStandardHW]; !exists {
		t.Fatalf("另一模板的边距不应被删除：%v", margins)
	}

	// 全部恢复默认后 print.margins 键整体删除。
	if err := s.SetMargins(TemplateStandardHW, template.DefaultMargins(TemplateStandardHW)); err != nil {
		t.Fatalf("SetMargins(standard default): %v", err)
	}
	if _, exists := printDoc(t, path)["margins"]; exists {
		t.Fatalf("全部默认时 print.margins 应删除：%v", printDoc(t, path))
	}
}

// TestSettingsSetMarginsRejectsInvalid 非法边距返回 ErrInvalidMargins 且
// 文件与内存不变；未知模板返回 ErrInvalidTemplate。
func TestSettingsSetMarginsRejectsInvalid(t *testing.T) {
	path := newSettingsFile(t, `{"print":{"template":"simple-a4-hw"}}`)
	s := NewSettings(Config{Print: Print{Template: TemplateSimpleHW}, FilePath: path})
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	bad := []template.Margins{
		{Left: 60, Right: 60, Top: 30, Bottom: 26}, // 左右组合超限
		{Left: 12, Right: 12, Top: 10, Bottom: 26}, // 上边距小于下限
		{Left: 12, Right: 12, Top: 80, Bottom: 80}, // 上下组合超限
	}
	for _, m := range bad {
		err := s.SetMargins(TemplateSimpleHW, m)
		if !errors.Is(err, ErrInvalidMargins) {
			t.Errorf("SetMargins(%+v) = %v，期望 ErrInvalidMargins", m, err)
		}
		if got := s.Margins(TemplateSimpleHW); got != template.DefaultMargins(TemplateSimpleHW) {
			t.Errorf("非法保存改动了内存边距：%+v", got)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("非法保存改动了配置文件：\n%s", after)
	}
	if err := s.SetMargins("no-such-template", template.Margins{}); !errors.Is(err, ErrInvalidTemplate) {
		t.Errorf("未知模板错误 = %v，期望 ErrInvalidTemplate", err)
	}
}

// TestNewSettingsCopiesMargins NewSettings 深拷贝 cfg.Print.Margins，
// 调用方后续修改原 map 不影响设置。
func TestNewSettingsCopiesMargins(t *testing.T) {
	cfg := Config{Print: Print{Template: TemplateSimpleHW, Margins: map[string]template.Margins{
		TemplateSimpleHW: {Left: 20, Right: 16, Top: 34, Bottom: 30},
	}}}
	s := NewSettings(cfg)
	cfg.Print.Margins[TemplateSimpleHW] = template.Margins{Left: 1, Right: 1, Top: 22, Bottom: 12}
	if got := s.Margins(TemplateSimpleHW); got.Left != 20 {
		t.Fatalf("NewSettings 未深拷贝 margins：%+v", got)
	}
}

// TestSettingsSetCloudRedirect 覆盖云端跳转二维码开关：开启时生成 26 位小写
// base32 token 并写回 config.json；关闭保留 token；重新加载一致。
func TestSettingsSetCloudRedirect(t *testing.T) {
	path := newSettingsFile(t, `{"http":{"port":6680}}`)
	s := NewSettings(Config{HTTP: HTTP{Port: 6680}, FilePath: path})
	if s.CloudRedirect() || s.CloudToken() != "" {
		t.Fatal("默认 cloud_redirect 应为 false 且无 token")
	}
	if err := s.SetCloudRedirect(true); !errors.Is(err, ErrCloudRedirectBaseURLRequired) {
		t.Fatalf("未配置服务地址时 SetCloudRedirect(true) = %v，期望 ErrCloudRedirectBaseURLRequired", err)
	}
	if err := s.SetCloudRedirectBaseURL("https://ztd.example.com"); err != nil {
		t.Fatalf("SetCloudRedirectBaseURL: %v", err)
	}
	if err := s.SetCloudRedirect(true); err != nil {
		t.Fatalf("SetCloudRedirect(true): %v", err)
	}
	if !s.CloudRedirect() {
		t.Fatal("SetCloudRedirect(true) 后 CloudRedirect() 应为 true")
	}
	token := s.CloudToken()
	if !cloudredir.ValidToken(token) {
		t.Fatalf("token = %q 不是合法 26 位小写 base32", token)
	}
	httpDoc, _ := readConfigDoc(t, path)["http"].(map[string]any)
	if httpDoc["cloud_redirect"] != true || httpDoc["cloud_token"] != token {
		t.Fatalf("config http 段 = %v", httpDoc)
	}
	cfg, err := LoadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	if !cfg.HTTP.CloudRedirect || cfg.HTTP.CloudToken != token {
		t.Fatalf("重新加载 cloud = %v/%q", cfg.HTTP.CloudRedirect, cfg.HTTP.CloudToken)
	}
	if err := s.SetCloudRedirect(false); err != nil {
		t.Fatalf("SetCloudRedirect(false): %v", err)
	}
	if s.CloudRedirect() || s.CloudToken() != token {
		t.Fatal("关闭后应保留 token")
	}
}

// TestSettingsEnsureCloudToken 覆盖 EnsureCloudToken：首次生成并持久化，之后幂等。
func TestSettingsEnsureCloudToken(t *testing.T) {
	path := newSettingsFile(t, `{"http":{"port":6680}}`)
	s := NewSettings(Config{HTTP: HTTP{Port: 6680}, FilePath: path})
	token, err := s.EnsureCloudToken()
	if err != nil || !cloudredir.ValidToken(token) {
		t.Fatalf("EnsureCloudToken = %q, %v", token, err)
	}
	again, err := s.EnsureCloudToken()
	if err != nil || again != token {
		t.Fatalf("EnsureCloudToken 第二次 = %q, %v, want %q", again, err, token)
	}
	httpDoc, _ := readConfigDoc(t, path)["http"].(map[string]any)
	if httpDoc["cloud_token"] != token {
		t.Fatalf("config cloud_token = %v, want %q", httpDoc["cloud_token"], token)
	}
}
