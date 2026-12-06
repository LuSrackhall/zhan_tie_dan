package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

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
		Print:    Print{Template: TemplatePhoto},
		FilePath: path,
	})
	if got := s.Template(); got != TemplatePhoto {
		t.Fatalf("initial template = %q, want %q", got, TemplatePhoto)
	}

	if err := s.SetTemplate(TemplateScan1601); err != nil {
		t.Fatalf("SetTemplate: %v", err)
	}
	if got := s.Template(); got != TemplateScan1601 {
		t.Fatalf("template after set = %q, want %q", got, TemplateScan1601)
	}

	doc := readConfigDoc(t, path)
	if doc["//"] != "注释" {
		t.Fatalf("配置文件注释丢失：%v", doc["//"])
	}
	httpDoc, _ := doc["http"].(map[string]any)
	if httpDoc == nil || httpDoc["port"] != float64(9000) {
		t.Fatalf("配置文件端口丢失：%v", doc["http"])
	}
	if printDoc(t, path)["template"] != TemplateScan1601 {
		t.Fatalf("配置文件 print.template 未写入：%v", printDoc(t, path))
	}

	// 重新 Load（模拟重启）能读到新模板。
	t.Setenv("ZTD_DATA_DIR", filepath.Dir(path))
	t.Setenv("ZTD_HTTP_PORT", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Print.Template != TemplateScan1601 || cfg.HTTP.Port != 9000 {
		t.Fatalf("reload = template %q port %d, want %q/9000", cfg.Print.Template, cfg.HTTP.Port, TemplateScan1601)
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
	path := newSettingsFile(t, `{"print":{"template":"scan1601-a4"}}`)
	s := NewSettings(Config{Print: Print{Template: TemplateScan1601}, FilePath: path})
	for _, id := range []string{"fancy", "green-a4", "classic-a4", ""} {
		err := s.SetTemplate(id)
		if !errors.Is(err, ErrInvalidTemplate) {
			t.Fatalf("SetTemplate(%q) = %v，期望 ErrInvalidTemplate", id, err)
		}
	}
	if got := s.Template(); got != TemplateScan1601 {
		t.Fatalf("template changed on rejected set: %q", got)
	}
}

// TestSettingsRecreatesMissingFile 覆盖配置文件被删除后的写回：按当前端口
// 重建最小配置，下次启动仍能读到模板与端口。
func TestSettingsRecreatesMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	s := NewSettings(Config{
		HTTP:     HTTP{Port: 9123},
		Print:    Print{Template: TemplatePhoto},
		FilePath: path,
	})
	if err := s.SetTemplate(TemplateScan1601); err != nil {
		t.Fatalf("SetTemplate: %v", err)
	}
	doc := readConfigDoc(t, path)
	httpDoc, _ := doc["http"].(map[string]any)
	if httpDoc == nil || httpDoc["port"] != float64(9123) {
		t.Fatalf("重建配置的 http.port 应为 9123：%v", doc["http"])
	}
	if printDoc(t, path)["template"] != TemplateScan1601 {
		t.Fatalf("重建配置的 print.template 未写入：%v", printDoc(t, path))
	}
}

// TestSettingsSetTemplateWithoutPathFails 覆盖未配置路径（如手工构造的
// Config）：写回失败必须报错而不是静默切换内存值。
func TestSettingsSetTemplateWithoutPathFails(t *testing.T) {
	s := NewSettings(Config{Print: Print{Template: TemplatePhoto}})
	err := s.SetTemplate(TemplateScan1601)
	if !errors.Is(err, ErrNoConfigPath) {
		t.Fatalf("SetTemplate without path = %v，期望 ErrNoConfigPath", err)
	}
	if got := s.Template(); got != TemplatePhoto {
		t.Fatalf("template changed despite persist failure: %q", got)
	}
}

// TestSettingsDropsLegacyStyleOnWrite 写回时删除 print.style 键：迁移完成
// 后不再保留旧键，避免新版本读回时与 print.template 冲突。
func TestSettingsDropsLegacyStyleOnWrite(t *testing.T) {
	path := newSettingsFile(t, `{"http":{"port":6680},"print":{"style":"classic-a4"}}`)
	s := NewSettings(Config{
		HTTP:     HTTP{Port: 6680},
		Print:    Print{Template: TemplateScan1601}, // Load 已把 classic-a4 迁移为 scan1601-a4
		FilePath: path,
	})
	if err := s.SetTemplate(TemplatePhoto); err != nil {
		t.Fatalf("SetTemplate: %v", err)
	}
	print := printDoc(t, path)
	if _, ok := print["style"]; ok {
		t.Fatalf("写回后仍残留 print.style：%v", print)
	}
	if print["template"] != TemplatePhoto {
		t.Fatalf("print.template = %v，期望 %q", print["template"], TemplatePhoto)
	}
}

// TestSettingsLabelsRoundTrip 覆盖标签覆盖的保存与读取：写回 print.labels、
// 重启后仍在、其他模板的覆盖不受影响。
func TestSettingsLabelsRoundTrip(t *testing.T) {
	path := newSettingsFile(t, `{"//":"注释","http":{"port":6680},"print":{"template":"photo-a4"}}`)
	s := NewSettings(Config{
		HTTP:     HTTP{Port: 6680},
		Print:    Print{Template: TemplatePhoto},
		FilePath: path,
	})

	if got := s.Labels(TemplatePhoto); len(got) != 0 {
		t.Fatalf("初始覆盖应为空：%v", got)
	}
	if err := s.SetLabels(TemplatePhoto, map[string]string{template.FieldHandler: "  报销人  "}); err != nil {
		t.Fatalf("SetLabels: %v", err)
	}
	if got := s.Labels(TemplatePhoto); !reflect.DeepEqual(got, map[string]string{template.FieldHandler: "报销人"}) {
		t.Fatalf("Labels() = %v，期望 handler=报销人（已修剪）", got)
	}
	if got := s.Labels(TemplateScan1601); len(got) != 0 {
		t.Fatalf("其他模板的覆盖应为空：%v", got)
	}

	// 另一模板的覆盖互不影响。
	if err := s.SetLabels(TemplateScan1601, map[string]string{template.FieldSummary: "事项"}); err != nil {
		t.Fatalf("SetLabels(scan1601-a4): %v", err)
	}
	// 返回的是副本：调用方修改不影响设置。
	s.Labels(TemplatePhoto)["handler"] = "被篡改"
	if got := s.Labels(TemplatePhoto); got["handler"] != "报销人" {
		t.Fatalf("Labels() 返回的不是副本：%v", got)
	}

	// 写回后的文件结构。
	print := printDoc(t, path)
	labels, _ := print["labels"].(map[string]any)
	photo, _ := labels[TemplatePhoto].(map[string]any)
	scan, _ := labels[TemplateScan1601].(map[string]any)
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
		TemplatePhoto:    {template.FieldHandler: "报销人"},
		TemplateScan1601: {template.FieldSummary: "事项"},
	}
	if !reflect.DeepEqual(cfg.Print.Labels, want) {
		t.Fatalf("重启后 print.labels = %v，期望 %v", cfg.Print.Labels, want)
	}
	reloaded := NewSettings(cfg)
	tmpl, _ := template.Get(TemplatePhoto)
	if got := template.Label(tmpl, reloaded.Labels(TemplatePhoto), template.FieldHandler); got != "报销人" {
		t.Fatalf("重启后解析标签 = %q，期望 报销人", got)
	}
	if got := template.Label(tmpl, reloaded.Labels(TemplatePhoto), template.FieldWitness); got != "证明人" {
		t.Fatalf("未覆盖字段应回退默认标签：%q", got)
	}
}

// TestSettingsSetLabelsReplacesWholeTable SetLabels 整体替换该模板的覆盖表：
// 新表里没有的旧 key 被清除；空 map 清除全部覆盖。
func TestSettingsSetLabelsReplacesWholeTable(t *testing.T) {
	path := newSettingsFile(t, `{"print":{"template":"photo-a4","labels":{"photo-a4":{"handler":"报销人","witness":"核证人"}},"scan1601-a4":{"summary":"事项"}}}`)
	cfg := Config{
		Print: Print{Template: TemplatePhoto, Labels: map[string]map[string]string{
			TemplatePhoto:    {template.FieldHandler: "报销人", template.FieldWitness: "核证人"},
			TemplateScan1601: {template.FieldSummary: "事项"},
		}},
		FilePath: path,
	}
	s := NewSettings(cfg)

	if err := s.SetLabels(TemplatePhoto, map[string]string{template.FieldWitness: "证明人"}); err != nil {
		t.Fatalf("SetLabels: %v", err)
	}
	if got := s.Labels(TemplatePhoto); !reflect.DeepEqual(got, map[string]string{template.FieldWitness: "证明人"}) {
		t.Fatalf("替换后 Labels() = %v，期望仅 witness=证明人", got)
	}
	if got := s.Labels(TemplateScan1601); !reflect.DeepEqual(got, map[string]string{template.FieldSummary: "事项"}) {
		t.Fatalf("其他模板的覆盖被改动：%v", got)
	}

	if err := s.SetLabels(TemplatePhoto, map[string]string{}); err != nil {
		t.Fatalf("SetLabels(空): %v", err)
	}
	if got := s.Labels(TemplatePhoto); len(got) != 0 {
		t.Fatalf("空 map 应清除覆盖：%v", got)
	}
	if got := s.Labels(TemplateScan1601); len(got) != 1 {
		t.Fatalf("其他模板的覆盖应保留：%v", got)
	}
	labels, _ := printDoc(t, path)["labels"].(map[string]any)
	if _, ok := labels[TemplatePhoto]; ok {
		t.Fatalf("清除后文件里不应再有 photo-a4 的覆盖：%v", labels)
	}
	if _, ok := labels[TemplateScan1601]; !ok {
		t.Fatalf("scan1601-a4 的覆盖应仍在文件里：%v", labels)
	}
}

// TestSettingsSetLabelsValidation 覆盖标签校验：未知模板、未声明字段、
// 空标签、超长标签、含换行/控制字符的标签都被拒绝，且内存与文件不变。
func TestSettingsSetLabelsValidation(t *testing.T) {
	path := newSettingsFile(t, `{"print":{"template":"photo-a4","labels":{"photo-a4":{"handler":"报销人"}}}}`)
	s := NewSettings(Config{
		Print:    Print{Template: TemplatePhoto, Labels: map[string]map[string]string{TemplatePhoto: {template.FieldHandler: "报销人"}}},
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
		{"模板未声明的字段", TemplatePhoto, map[string]string{"reviewer": "复核"}, ErrUnknownLabelField},
		{"另一模板的专有字段", TemplateScan1601, map[string]string{template.FieldWitness: "证明人"}, ErrUnknownLabelField},
		{"空标签", TemplatePhoto, map[string]string{template.FieldHandler: ""}, ErrInvalidLabel},
		{"纯空白标签", TemplatePhoto, map[string]string{template.FieldHandler: "   "}, ErrInvalidLabel},
		{"超长标签", TemplatePhoto, map[string]string{template.FieldHandler: "一二三四五六七八九"}, ErrInvalidLabel},
		{"含换行", TemplatePhoto, map[string]string{template.FieldHandler: "经\n办人"}, ErrInvalidLabel},
		{"含控制字符", TemplatePhoto, map[string]string{template.FieldHandler: "经办\x1b人"}, ErrInvalidLabel},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := s.SetLabels(tc.template, tc.labels); !errors.Is(err, tc.want) {
				t.Fatalf("SetLabels = %v，期望 errors.Is %v", err, tc.want)
			}
		})
	}

	if got := s.Labels(TemplatePhoto); !reflect.DeepEqual(got, map[string]string{template.FieldHandler: "报销人"}) {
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
	path := newSettingsFile(t, `{"print":{"template":"photo-a4"}}`)
	s := NewSettings(Config{Print: Print{Template: TemplatePhoto}, FilePath: path})
	label := "一二三四五六七八"
	if err := s.SetLabels(TemplatePhoto, map[string]string{template.FieldHandler: label}); err != nil {
		t.Fatalf("SetLabels(8 字) = %v，期望通过", err)
	}
	if got := s.Labels(TemplatePhoto)[template.FieldHandler]; got != label {
		t.Fatalf("Labels() = %q，期望 %q", got, label)
	}
	if template.MaxLabelRunes != 8 {
		t.Fatalf("MaxLabelRunes = %d，测试前提是 8", template.MaxLabelRunes)
	}
}

// TestSettingsSetLabelsWithoutPathFails 未配置路径时写回失败，内存设置不变。
func TestSettingsSetLabelsWithoutPathFails(t *testing.T) {
	s := NewSettings(Config{Print: Print{Template: TemplatePhoto}})
	err := s.SetLabels(TemplatePhoto, map[string]string{template.FieldHandler: "报销人"})
	if !errors.Is(err, ErrNoConfigPath) {
		t.Fatalf("SetLabels without path = %v，期望 ErrNoConfigPath", err)
	}
	if got := s.Labels(TemplatePhoto); len(got) != 0 {
		t.Fatalf("写回失败却改动了内存设置：%v", got)
	}
}

// TestSettingsConcurrentWrites 覆盖并发写回：锁串行化读-改-写，配置文件
// 始终是合法 JSON，最终模板是最后一次成功写入的取值之一，标签覆盖不丢。
func TestSettingsConcurrentWrites(t *testing.T) {
	path := newSettingsFile(t, `{"//":"注释","http":{"port":6680},"print":{"template":"photo-a4"}}`)
	s := NewSettings(Config{
		HTTP:     HTTP{Port: 6680},
		Print:    Print{Template: TemplatePhoto},
		FilePath: path,
	})

	templates := []string{TemplatePhoto, TemplateScan1601}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := s.SetTemplate(templates[i%2]); err != nil {
				t.Errorf("concurrent SetTemplate: %v", err)
			}
			if err := s.SetLabels(TemplatePhoto, map[string]string{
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
	if got := s.Labels(TemplatePhoto); len(got) != 2 {
		t.Fatalf("并发写回后标签覆盖丢失：%v", got)
	}
	labels, _ := print["labels"].(map[string]any)
	photo, _ := labels[TemplatePhoto].(map[string]any)
	if photo == nil || photo["handler"] != "报销人" || photo["witness"] != "证明人" {
		t.Fatalf("并发写回后文件里的标签覆盖不正确：%v", print["labels"])
	}
}
