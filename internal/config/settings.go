// Settings 承载可在运行时修改并持久化到 config.json 的应用设置：
// 当前模板、预印颜色与按模板保存的标签覆盖。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/LuSrackhall/zhan_tie_dan/internal/cloudredir"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// 设置写入的校验错误。调用方用 errors.Is 判别并映射为 400。
var (
	// ErrInvalidTemplate 表示模板 ID 未注册。
	ErrInvalidTemplate = template.ErrInvalidTemplate
	// ErrUnknownLabelField 表示标签覆盖的 key 不是该模板已声明的字段。
	ErrUnknownLabelField = errors.New("标签覆盖包含未声明的字段")
	// ErrInvalidLabel 表示标签值不合法（为空、超长或含换行/控制字符）。
	ErrInvalidLabel = template.ErrInvalidLabel
	// ErrInvalidMargins 表示四边边距不合法（非有限数、越界或版心过小）。
	ErrInvalidMargins = template.ErrInvalidMargins
	// ErrInvalidPort 表示 HTTP 端口不在允许范围（1024–65535）。
	ErrInvalidPort = errors.New("端口不合法")
	// ErrCloudRedirectBaseURLRequired 表示开启云端跳转前未填写云端跳转服务地址。
	ErrCloudRedirectBaseURLRequired = errors.New("未配置云端跳转服务地址")
	// ErrNoConfigPath 表示未配置 config.json 路径，无法持久化。
	ErrNoConfigPath = errors.New("未配置 config.json 路径")
)

// Settings 是并发安全的运行时设置存储。互斥锁串行化「读文件-改字段-原子
// 替换」的写回流程：并发请求不会写出半截文件，也不会互相覆盖对方的修改。
type Settings struct {
	mu                   sync.Mutex
	port                 int                          // 配置文件缺失时重建用的 HTTP 端口
	cloudRedirect        bool                         // 是否使用云端跳转二维码
	cloudToken           string                       // 云端跳转二维码的随机 token
	cloudRedirectBaseURL string                       // 云端跳转 Worker 的基地址（用户自建域名）
	template             string                       // 当前模板
	color                string                       // 预印墨色（#RRGGBB）
	labels               map[string]map[string]string // 模板 ID → 字段 key → 标签覆盖
	margins              map[string]template.Margins  // 模板 ID → 四边边距覆盖（mm）
	path                 string                       // config.json 路径（Config.FilePath）
}

// NewSettings 从加载好的 Config 构建设置存储；模板非法时回退默认模板，
// 颜色非法时回退默认色（Load 已做严格校验，这里只防御手工构造的 Config）。
func NewSettings(cfg Config) *Settings {
	current := cfg.Print.Template
	if !template.Valid(current) {
		current = DefaultTemplate
	}
	color, err := ParseColor(cfg.Print.Color)
	if err != nil {
		color = DefaultPrintColor
	}
	labels := make(map[string]map[string]string, len(cfg.Print.Labels))
	for id, overrides := range cfg.Print.Labels {
		if len(overrides) == 0 {
			continue
		}
		copied := make(map[string]string, len(overrides))
		for key, label := range overrides {
			copied[key] = label
		}
		labels[id] = copied
	}
	margins := make(map[string]template.Margins, len(cfg.Print.Margins))
	for id, m := range cfg.Print.Margins {
		if m.IsZero() {
			continue
		}
		margins[id] = m
	}
	return &Settings{port: cfg.HTTP.Port, cloudRedirect: cfg.HTTP.CloudRedirect, cloudToken: cfg.HTTP.CloudToken, cloudRedirectBaseURL: cfg.HTTP.CloudRedirectBaseURL, template: current, color: color, labels: labels, margins: margins, path: cfg.FilePath}
}

// Template 返回当前模板 ID。
func (s *Settings) Template() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.template
}

// Color 返回当前预印墨色（#RRGGBB）。
func (s *Settings) Color() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.color
}

// Port 返回当前配置的 HTTP 端口。
func (s *Settings) Port() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.port
}

// CloudRedirect 返回是否使用云端跳转二维码。
func (s *Settings) CloudRedirect() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cloudRedirect
}

// CloudToken 返回云端跳转二维码的 token（未生成时为空串）。
func (s *Settings) CloudToken() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cloudToken
}

// CloudRedirectBaseURL 返回云端跳转 Worker 的基地址（未配置时为空串）。
func (s *Settings) CloudRedirectBaseURL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cloudRedirectBaseURL
}

// SetCloudRedirectBaseURL 规范化并持久化云端跳转 Worker 的基地址：先原子
// 写回 config.json 的 http.cloud_redirect_base_url，成功后才更新内存值。
// 空串表示清除该配置；若此时云端跳转开关处于开启状态，同时把开关置为
// false，避免留下「已开启但无地址」的不一致状态。
func (s *Settings) SetCloudRedirectBaseURL(raw string) error {
	normalized := ""
	if strings.TrimSpace(raw) != "" {
		var err error
		normalized, err = cloudredir.NormalizeBaseURL(raw)
		if err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var disable *bool
	if normalized == "" && s.cloudRedirect {
		off := false
		disable = &off
	}
	if err := s.persistLockedWithCloud(s.template, s.labels, s.margins, s.color, nil, disable, nil, &normalized); err != nil {
		return err
	}
	s.cloudRedirectBaseURL = normalized
	if disable != nil {
		s.cloudRedirect = false
	}
	return nil
}

// SetCloudRedirect 持久化「云端跳转二维码」开关：开启时若还没有 token，则
// 先生成 26 位小写 base32 随机 token 并一起写回。先原子写回 config.json，
// 成功后才更新内存值；写回失败时设置保持不变。开启前必须已配置云端跳转
// 服务地址（cloud_redirect_base_url）。
func (s *Settings) SetCloudRedirect(enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if enabled && strings.TrimSpace(s.cloudRedirectBaseURL) == "" {
		return fmt.Errorf("%w：请先填写云端跳转服务地址（你的 Cloudflare Worker 域名）", ErrCloudRedirectBaseURLRequired)
	}
	token := s.cloudToken
	if enabled && token == "" {
		generated, err := cloudredir.NewToken()
		if err != nil {
			return err
		}
		token = generated
	}
	if err := s.persistLockedWithCloud(s.template, s.labels, s.margins, s.color, nil, &enabled, &token, nil); err != nil {
		return err
	}
	s.cloudRedirect = enabled
	s.cloudToken = token
	return nil
}

// EnsureCloudToken 返回当前云端跳转 token；没有时生成并持久化一个。
func (s *Settings) EnsureCloudToken() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cloudToken != "" {
		return s.cloudToken, nil
	}
	token, err := cloudredir.NewToken()
	if err != nil {
		return "", err
	}
	if err := s.persistLockedWithCloud(s.template, s.labels, s.margins, s.color, nil, nil, &token, nil); err != nil {
		return "", err
	}
	s.cloudToken = token
	return token, nil
}

// SetPort 校验并持久化 HTTP 端口（1024–65535）：先原子写回 config.json，
// 成功后才更新内存值；写回失败时设置保持不变。端口写回只改
// doc["http"]["port"]，文件里的其它字段与注释键原样保留。
func (s *Settings) SetPort(port int) error {
	if port < MinHTTPPort || port > MaxHTTPPort {
		return fmt.Errorf("%w：%d（应为 %d–%d）", ErrInvalidPort, port, MinHTTPPort, MaxHTTPPort)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.persistLockedWithPort(s.template, s.labels, s.margins, s.color, &port); err != nil {
		return err
	}
	s.port = port
	return nil
}

// SetTemplate 校验并持久化当前模板：先原子写回 config.json，成功后才更新
// 内存值；写回失败时设置保持不变，调用方可以放心重试。
func (s *Settings) SetTemplate(id string) error {
	if !template.Valid(id) {
		return fmt.Errorf("%w：%q（可选 %s）", ErrInvalidTemplate, id, templateChoices)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.persistLocked(id, s.labels, s.margins, s.color); err != nil {
		return err
	}
	s.template = id
	return nil
}

// SetColor 校验并持久化预印颜色：先原子写回 config.json，成功后才更新
// 内存值；写回失败时设置保持不变。
func (s *Settings) SetColor(color string) error {
	normalized, err := ParseColor(color)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.persistLocked(s.template, s.labels, s.margins, normalized); err != nil {
		return err
	}
	s.color = normalized
	return nil
}

// Labels 返回某模板的标签覆盖表的副本；没有覆盖或模板未注册时返回空 map。
// 返回副本，调用方修改不会影响设置。
func (s *Settings) Labels(templateID string) map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneLabels(s.labels[templateID])
}

// SetLabels 整体替换某模板的标签覆盖表并持久化：空 map 表示清除该模板的
// 全部覆盖。校验规则：模板必须已注册；key 必须是该模板已声明的字段；
// 标签非空、去除首尾空白后不超过 template.MaxLabelRunes 个字符、不含
// 换行与控制字符。写回失败时内存设置保持不变。
func (s *Settings) SetLabels(templateID string, labels map[string]string) error {
	tmpl, ok := template.Get(templateID)
	if !ok {
		return fmt.Errorf("%w：%q（可选 %s）", ErrInvalidTemplate, templateID, templateChoices)
	}
	clean := make(map[string]string, len(labels))
	for key, label := range labels {
		if _, ok := template.Field(tmpl, key); !ok {
			return fmt.Errorf("%w：模板 %s 没有字段 %q", ErrUnknownLabelField, templateID, key)
		}
		if err := template.ValidateLabel(label); err != nil {
			return fmt.Errorf("字段 %s：%w", key, err)
		}
		clean[key] = strings.TrimSpace(label)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[string]map[string]string, len(s.labels)+1)
	for id, overrides := range s.labels {
		if id == templateID {
			continue
		}
		next[id] = overrides
	}
	if len(clean) > 0 {
		next[templateID] = clean
	}
	if err := s.persistLocked(s.template, next, s.margins, s.color); err != nil {
		return err
	}
	s.labels = next
	return nil
}

// Margins 返回某模板当前生效的四边边距：有保存的覆盖用覆盖，否则回落到
// 该模板的默认边距（template.DefaultMargins）。
func (s *Settings) Margins(templateID string) template.Margins {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, ok := s.margins[templateID]; ok {
		return m
	}
	return template.DefaultMargins(templateID)
}

// SetMargins 校验并持久化某模板的四边边距：模板必须已注册；边距须通过
// template.ValidateMargins（非有限数、逐边越界或版心过小都拒绝）。等于默认
// 边距时从 config.json 的 print.margins 删除该条（回落默认），否则写入该条。
// 写回失败时内存设置保持不变。
func (s *Settings) SetMargins(templateID string, m template.Margins) error {
	if !template.Valid(templateID) {
		return fmt.Errorf("%w：%q（可选 %s）", ErrInvalidTemplate, templateID, templateChoices)
	}
	if err := template.ValidateMargins(templateID, m); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[string]template.Margins, len(s.margins)+1)
	for id, existing := range s.margins {
		next[id] = existing
	}
	if m == template.DefaultMargins(templateID) {
		delete(next, templateID)
	} else {
		next[templateID] = m
	}
	if err := s.persistLocked(s.template, s.labels, next, s.color); err != nil {
		return err
	}
	s.margins = next
	return nil
}

// persistLocked 把当前模板、标签覆盖、边距覆盖、预印颜色写回 config.json：保留文件中的其他
// 字段（含「//」注释与手工调整的端口），写入同目录临时文件后 rename 原子
// 替换。旧版的 print.style 键在写回时删除——迁移完成后不再保留旧键，
// 避免新版本读回时与 print.template 冲突。文件不存在时按默认结构重建
// （http.port 取当前配置端口）。
func (s *Settings) persistLocked(current string, labels map[string]map[string]string, margins map[string]template.Margins, color string) error {
	return s.persistLockedWithPort(current, labels, margins, color, nil)
}

// persistLockedWithPort 与 persistLocked 相同；port 非空时强制更新
// doc["http"]["port"]（SetPort 专用），否则保留文件中的端口。
func (s *Settings) persistLockedWithPort(current string, labels map[string]map[string]string, margins map[string]template.Margins, color string, port *int) error {
	return s.persistLockedWithCloud(current, labels, margins, color, port, nil, nil, nil)
}

// persistLockedWithCloud 与 persistLockedWithPort 相同；cloudRedirect 非空时
// 强制更新 doc["http"]["cloud_redirect"]，cloudToken 非空时强制更新
// doc["http"]["cloud_token"]（SetCloudRedirect / EnsureCloudToken 专用），
// cloudBaseURL 非空时强制更新 doc["http"]["cloud_redirect_base_url"]
// （SetCloudRedirectBaseURL 专用；空串表示删除该字段）。
func (s *Settings) persistLockedWithCloud(current string, labels map[string]map[string]string, margins map[string]template.Margins, color string, port *int, cloudRedirect *bool, cloudToken *string, cloudRedirectBaseURL *string) error {
	if s.path == "" {
		return fmt.Errorf("%w，无法保存设置", ErrNoConfigPath)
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
	http, ok := doc["http"].(map[string]any)
	if !ok {
		http = map[string]any{}
	}
	if port != nil {
		http["port"] = *port
	} else if _, exists := http["port"]; !exists && s.port > 0 {
		http["port"] = s.port
	}
	if cloudRedirect != nil {
		http["cloud_redirect"] = *cloudRedirect
	}
	if cloudToken != nil {
		http["cloud_token"] = *cloudToken
	}
	if cloudRedirectBaseURL != nil {
		if *cloudRedirectBaseURL == "" {
			delete(http, "cloud_redirect_base_url")
		} else {
			http["cloud_redirect_base_url"] = *cloudRedirectBaseURL
		}
	}
	doc["http"] = http
	print, ok := doc["print"].(map[string]any)
	if !ok {
		print = map[string]any{}
	}
	print["template"] = current
	print["color"] = color
	delete(print, "style")
	if len(labels) > 0 {
		out := make(map[string]any, len(labels))
		for id, overrides := range labels {
			entry := make(map[string]any, len(overrides))
			for key, label := range overrides {
				entry[key] = label
			}
			out[id] = entry
		}
		print["labels"] = out
	} else {
		delete(print, "labels")
	}
	if len(margins) > 0 {
		out := make(map[string]any, len(margins))
		for id, m := range margins {
			out[id] = map[string]any{"left": m.Left, "right": m.Right, "top": m.Top, "bottom": m.Bottom}
		}
		print["margins"] = out
	} else {
		delete(print, "margins")
	}
	doc["print"] = print

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化配置失败：%w", err)
	}
	data = append(data, '\n')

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
	if _, err := tmp.Write(data); err != nil {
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

// cloneLabels 复制一份覆盖表；nil 返回空 map。
func cloneLabels(overrides map[string]string) map[string]string {
	out := make(map[string]string, len(overrides))
	for key, label := range overrides {
		out[key] = label
	}
	return out
}
