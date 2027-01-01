// Package config 汇总应用运行配置（HTTP 端口、数据目录、当前模板、预印颜色与标签覆盖）。
//
// 配置优先级：环境变量 > 数据目录下的 config.json > 平台默认值。
// 首次运行会在数据目录写入带默认值的 config.json，方便在目标机（Windows
// 财务电脑）上调整端口而无需设置环境变量。
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/LuSrackhall/zhan_tie_dan/internal/cloudredir"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

const (
	// DefaultHTTPPort 是本机 HTTP 服务默认端口（桌面与手机共用）。
	DefaultHTTPPort = 6680
	// MinHTTPPort 是界面可设置的最小端口（低位端口需要管理员权限）。
	MinHTTPPort = 1024
	// MaxHTTPPort 是界面可设置的最大端口。
	MaxHTTPPort = 65535
	// FileName 是数据目录下的配置文件名。
	FileName = "config.json"
	// PointerFileName 是数据目录指针文件名（用户配置目录与旧版可执行文件
	// 同目录共用同名文件）。
	PointerFileName = "zhan-tie-dan.data-dir"
	// DefaultPrintColor 是预印墨色的默认值（现绿）。
	DefaultPrintColor = "#3F7F6E"
)

// HTTP 端口来源标识（GET /api/app/info 与 GET /api/settings/network 的
// port_source）。
const (
	// PortSourceConfig 表示端口来自 config.json。
	PortSourceConfig = "config"
	// PortSourceEnv 表示端口由 ZTD_HTTP_PORT 环境变量指定。
	PortSourceEnv = "env"
)

// PortSource 报告 HTTP 端口的来源：ZTD_HTTP_PORT 非空为 env，否则 config。
func PortSource() string {
	if os.Getenv("ZTD_HTTP_PORT") != "" {
		return PortSourceEnv
	}
	return PortSourceConfig
}

// 数据目录来源标识（GET /api/data/info 的 data_dir_source）。
const (
	// DataDirSourceEnv 表示由 ZTD_DATA_DIR 环境变量指定。
	DataDirSourceEnv = "env"
	// DataDirSourcePointer 表示由数据目录指针文件指定（用户级指针优先，
	// 旧版可执行文件同目录指针次之）。
	DataDirSourcePointer = "pointer"
	// DataDirSourceDefault 表示使用平台默认目录。
	DataDirSourceDefault = "default"
)

// 模板标识（config.json 的 print.template 字段，取值来自 internal/template
// 的注册表）。
const (
	// TemplateSimpleHW 是简明粘贴单（经办人+证明人），默认模板。
	TemplateSimpleHW = template.SimpleA4HW
	// TemplateSimpleRB 是简明粘贴单（报销人）。
	TemplateSimpleRB = template.SimpleA4RB
	// TemplateStandardHW 是标准粘贴单（经办人+证明人）。
	TemplateStandardHW = template.StandardA4HW
	// TemplateStandardRB 是标准粘贴单（报销人）。
	TemplateStandardRB = template.StandardA4RB
	// DefaultTemplate 是未配置当前模板时使用的模板。
	DefaultTemplate = template.DefaultID
)

// templateChoices 是错误文案里可选模板 ID 的列举。
const templateChoices = TemplateSimpleHW + " / " + TemplateSimpleRB + " / " + TemplateStandardHW + " / " + TemplateStandardRB

// 旧模板 ID（v0.5.0 及更早版本）只用于配置迁移，不再是对外模板。
const (
	legacyTemplatePhoto = "photo-a4"
	legacyTemplateScan  = "scan1601-a4"
)

// legacyTemplateIDs 是旧模板 ID → 新模板 ID 的迁移映射。映射保留旧单的
// 签名人语义：旧照片版本来就是经办人+证明人，旧 1601 版本来就是报销人。
var legacyTemplateIDs = map[string]string{
	legacyTemplatePhoto: TemplateSimpleHW,
	legacyTemplateScan:  TemplateStandardRB,
}

// 旧版打印样式标识（config.json 的 print.style 字段）。只用于把旧配置
// 平滑迁移为 print.template，不再是对外 API。
const (
	legacyStyleGreen   = "green-a4"
	legacyStyleClassic = "classic-a4"
)

// legacyStyleTemplates 是旧打印样式 → 模板的迁移映射。
var legacyStyleTemplates = map[string]string{
	legacyStyleGreen:   TemplateSimpleHW,
	legacyStyleClassic: TemplateStandardRB,
}

// ErrInvalidColor 表示预印颜色不合法（应为 #RRGGBB）。
var ErrInvalidColor = errors.New("颜色不合法")

var colorPattern = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// ParseColor 校验 #RRGGBB 形式的预印颜色并规范化为大写。
func ParseColor(s string) (string, error) {
	if !colorPattern.MatchString(s) {
		return "", fmt.Errorf("%w：%q（应为 #RRGGBB）", ErrInvalidColor, s)
	}
	return strings.ToUpper(s), nil
}

// ValidPrintStyle 报告 style 是否为可迁移的旧版打印样式。旧名只为配置迁移
// 保留；对外 API 一律使用模板术语（template.Valid）。
func ValidPrintStyle(style string) bool {
	_, ok := legacyStyleTemplates[style]
	return ok
}

// templateFromLegacyStyle 把旧打印样式映射为模板；未知样式返回错误，
// 不静默按错误版式出单。
func templateFromLegacyStyle(style string) (string, error) {
	if id, ok := legacyStyleTemplates[style]; ok {
		return id, nil
	}
	return "", fmt.Errorf("不是有效样式：%q（可选 %s / %s）", style, legacyStyleGreen, legacyStyleClassic)
}

// Config 是应用运行配置。
type Config struct {
	HTTP    HTTP
	Print   Print
	DataDir string
	// DataDirSource 是数据目录来源：env、pointer 或 default。
	DataDirSource string
	// FilePath 是本次解析使用的配置文件路径（便于日志与排查）。
	FilePath string
}

// HTTP 描述本机 HTTP 服务配置。
type HTTP struct {
	Port int
	// CloudRedirect 表示是否使用云端跳转二维码（每工作目录独立，默认 false）。
	CloudRedirect bool
	// CloudToken 是云端跳转二维码的随机 token（首次开启时生成，26 位小写 base32）。
	CloudToken string
	// CloudRedirectBaseURL 是云端跳转 Worker 的基地址（用户自建 Worker 的域名，
	// 如 https://ztd.example.com；默认空，未配置时不能开启云端跳转）。
	CloudRedirectBaseURL string
}

// Print 描述打印相关设置。
type Print struct {
	// Template 是当前模板：simple-a4-hw、simple-a4-rb、standard-a4-hw、
	// standard-a4-rb、simple-a4-hw-payee、simple-a4-rb-payee、standard-a4-hw-payee
	// 或 standard-a4-rb-payee。新建粘贴单默认用它。
	Template string
	// Color 是预印墨色（#RRGGBB，大写）。
	Color string
	// Labels 是按模板保存的标签覆盖表：模板 ID → 字段 key → 标签。
	Labels map[string]map[string]string
	// Margins 是按模板保存的四边边距覆盖（mm）：模板 ID → 四边边距；
	// 未出现的模板由 template.DefaultMargins 提供现状默认值。
	Margins map[string]template.Margins
}

// fileMargins 是 config.json 中 print.margins 的单条磁盘格式；指针字段
// 用于区分「缺省」与 0。任一边缺省视为该条不完整，加载时跳过回落默认。
type fileMargins struct {
	Left   *float64 `json:"left"`
	Right  *float64 `json:"right"`
	Top    *float64 `json:"top"`
	Bottom *float64 `json:"bottom"`
}

// fileConfig 是 config.json 的磁盘格式；指针字段用于区分「未配置」与零值。
type fileConfig struct {
	HTTP struct {
		Port                 *int    `json:"port"`
		CloudRedirect        *bool   `json:"cloud_redirect"`
		CloudToken           *string `json:"cloud_token"`
		CloudRedirectBaseURL *string `json:"cloud_redirect_base_url"`
	} `json:"http"`
	Print struct {
		Template *string                      `json:"template"`
		Color    *string                      `json:"color"`
		Labels   map[string]map[string]string `json:"labels"`
		Margins  map[string]fileMargins       `json:"margins"`
		Style    *string                      `json:"style"`
	} `json:"print"`
}

// defaultFile 是首次运行时写入的默认配置。
const defaultFile = `{
  "//": "http.port：本机 HTTP 服务端口（桌面界面、API 与手机入口共用），修改后重启应用生效；http.cloud_redirect：是否使用云端跳转二维码（默认 false，每个工作目录独立）；http.cloud_token：云端跳转二维码的随机 token（首次开启时自动生成）；http.cloud_redirect_base_url：云端跳转 Worker 的基地址（用户自建 Worker 的域名，如 https://ztd.example.com，留空则不能开启云端跳转）；print.template：当前模板（simple-a4-hw 简明粘贴单（经办人+证明人） | simple-a4-rb 简明粘贴单（报销人） | standard-a4-hw 标准粘贴单（经办人+证明人） | standard-a4-rb 标准粘贴单（报销人） | simple-a4-hw-payee 简明粘贴单（经办人+证明人+收款方） | simple-a4-rb-payee 简明粘贴单（报销人+收款方） | standard-a4-hw-payee 标准粘贴单（经办人+证明人+收款方） | standard-a4-rb-payee 标准粘贴单（报销人+收款方）），桌面端切换后自动写回；print.color：预印墨色（#RRGGBB，默认 #3F7F6E）；print.labels：按模板保存的字段标签覆盖；print.margins：按模板保存的四边边距（mm，left/right/top/bottom，表格外框距纸张四边；缺省用现状默认值，恢复默认即删除该条）。",
  "http": {
    "port": 6680,
    "cloud_redirect": false
  },
  "print": {
    "template": "simple-a4-hw",
    "color": "#3F7F6E"
  }
}
`

// Load 读取运行配置：环境变量优先，其次数据目录下 config.json，
// 最后平台默认值。
//
//	ZTD_HTTP_PORT  覆盖 HTTP 端口（默认 6680）
//	ZTD_DATA_DIR   覆盖数据目录
//
// 旧配置里的 print.style 会被映射为 print.template，旧模板 ID（photo-a4 /
// scan1601-a4）与旧标签键会被映射为新模板 ID（文件本身在下次写回设置时才
// 改写）；未知的 print.style 仍然报错。
func Load() (Config, error) {
	dir, source, err := resolveDataDir()
	if err != nil {
		return Config{}, err
	}
	return loadConfigFrom(dir, source)
}

// LoadDir 读取指定数据目录的 config.json，不经过全局数据目录解析（不读
// 环境变量、指针与 override）。每个工作目录业务服务用 LoadDir 读自己的
// 配置，不能用全局 SetDataDirOverride 互相串。
func LoadDir(dir string) (Config, error) {
	if strings.TrimSpace(dir) == "" {
		return Config{}, errors.New("数据目录不能为空")
	}
	return loadConfigFrom(dir, DataDirSourcePointer)
}

func loadConfigFrom(dir, source string) (Config, error) {
	path := filepath.Join(dir, FileName)
	port := DefaultHTTPPort
	current := DefaultTemplate
	color := DefaultPrintColor
	cloudRedirect := false
	cloudToken := ""
	cloudRedirectBaseURL := ""
	var labels map[string]map[string]string
	var margins map[string]template.Margins
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		values, err := parseFile(data, path)
		if err != nil {
			return Config{}, err
		}
		if values.port != nil {
			port = *values.port
		}
		if values.cloudRedirect != nil {
			cloudRedirect = *values.cloudRedirect
		}
		cloudToken = values.cloudToken
		cloudRedirectBaseURL = values.cloudRedirectBaseURL
		if values.template != "" {
			current = values.template
		}
		if values.color != "" {
			color = values.color
		}
		labels = values.labels
		margins = values.margins
	case errors.Is(err, os.ErrNotExist):
		if err := writeDefaultFile(dir, path); err != nil {
			return Config{}, err
		}
	default:
		return Config{}, fmt.Errorf("读取配置文件 %s：%w", path, err)
	}

	if raw := os.Getenv("ZTD_HTTP_PORT"); raw != "" {
		p, err := strconv.Atoi(raw)
		if err != nil || p <= 0 || p > 65535 {
			return Config{}, fmt.Errorf("环境变量 ZTD_HTTP_PORT 不是有效端口：%q", raw)
		}
		port = p
	}

	return Config{
		HTTP:          HTTP{Port: port, CloudRedirect: cloudRedirect, CloudToken: cloudToken, CloudRedirectBaseURL: cloudRedirectBaseURL},
		Print:         Print{Template: current, Color: color, Labels: labels, Margins: margins},
		DataDir:       dir,
		DataDirSource: source,
		FilePath:      path,
	}, nil
}

// fileValues 是 config.json 解析后的覆盖值；零值表示该字段未配置。
type fileValues struct {
	port                 *int
	cloudRedirect        *bool
	cloudToken           string
	cloudRedirectBaseURL string
	template             string
	color                string
	labels               map[string]map[string]string
	margins              map[string]template.Margins
}

// parseFile 解析 config.json 内容并按 Load 的规则校验与迁移。
// path 只用于错误信息。
func parseFile(data []byte, path string) (fileValues, error) {
	var fc fileConfig
	if err := json.Unmarshal(data, &fc); err != nil {
		return fileValues{}, fmt.Errorf("解析配置文件 %s：%w", path, err)
	}
	var out fileValues
	if fc.HTTP.Port != nil {
		if p := *fc.HTTP.Port; p <= 0 || p > 65535 {
			return fileValues{}, fmt.Errorf("配置文件 %s 中 http.port 不是有效端口：%d", path, p)
		}
		out.port = fc.HTTP.Port
	}
	if fc.HTTP.CloudRedirect != nil {
		out.cloudRedirect = fc.HTTP.CloudRedirect
	}
	if fc.HTTP.CloudToken != nil {
		token := strings.TrimSpace(*fc.HTTP.CloudToken)
		if token != "" && !cloudredir.ValidToken(token) {
			return fileValues{}, fmt.Errorf("配置文件 %s 中 http.cloud_token 不是有效 token：%q", path, *fc.HTTP.CloudToken)
		}
		out.cloudToken = token
	}
	if fc.HTTP.CloudRedirectBaseURL != nil {
		raw := strings.TrimSpace(*fc.HTTP.CloudRedirectBaseURL)
		if raw != "" {
			normalized, err := cloudredir.NormalizeBaseURL(raw)
			if err != nil {
				return fileValues{}, fmt.Errorf("配置文件 %s 中 http.cloud_redirect_base_url %w", path, err)
			}
			raw = normalized
		}
		out.cloudRedirectBaseURL = raw
	}
	switch {
	case fc.Print.Template != nil:
		if id := migrateTemplateID(*fc.Print.Template); !template.Valid(id) {
			return fileValues{}, fmt.Errorf(
				"配置文件 %s 中 print.template 不是有效模板：%q（可选 %s）",
				path, *fc.Print.Template, templateChoices)
		} else {
			out.template = id
		}
	case fc.Print.Style != nil:
		// 平滑迁移：旧版只写了 print.style。
		migrated, err := templateFromLegacyStyle(*fc.Print.Style)
		if err != nil {
			return fileValues{}, fmt.Errorf("配置文件 %s 中 print.style %w", path, err)
		}
		out.template = migrated
	}
	if fc.Print.Color != nil {
		c, err := ParseColor(*fc.Print.Color)
		if err != nil {
			return fileValues{}, fmt.Errorf("配置文件 %s 中 print.color %w", path, err)
		}
		out.color = c
	}
	labels, labelErr := normalizeLabels(migrateLabelKeys(fc.Print.Labels))
	if labelErr != nil {
		return fileValues{}, fmt.Errorf("配置文件 %s 中 print.labels %w", path, labelErr)
	}
	out.labels = labels
	margins, marginErr := normalizeMargins(fc.Print.Margins)
	if marginErr != nil {
		return fileValues{}, fmt.Errorf("配置文件 %s 中 print.margins %w", path, marginErr)
	}
	out.margins = margins
	return out, nil
}

// ValidateFile 按 Load 的同一套规则校验指定 config.json（迁移链生效），
// 不读取环境变量、不写任何文件。供导入备份前校验包内配置。
func ValidateFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取配置文件 %s：%w", path, err)
	}
	_, err = parseFile(data, path)
	return err
}

// migrateTemplateID 把旧模板 ID 映射为新 ID；新 ID 原样返回。
func migrateTemplateID(id string) string {
	if newID, ok := legacyTemplateIDs[id]; ok {
		return newID
	}
	return id
}

// migrateLabelKeys 把 print.labels 里的旧模板键映射为新键。新旧键同时存在
// 时合并两份覆盖，新键优先——迁移后的配置里可能残留旧键，不能让它覆盖
// 用户在新键上的设置。
func migrateLabelKeys(raw map[string]map[string]string) map[string]map[string]string {
	if len(raw) == 0 {
		return raw
	}
	out := make(map[string]map[string]string, len(raw))
	merge := func(id string, overrides map[string]string) {
		if len(overrides) == 0 {
			return
		}
		entry := out[id]
		if entry == nil {
			entry = make(map[string]string, len(overrides))
			out[id] = entry
		}
		for key, label := range overrides {
			entry[key] = label
		}
	}
	// 先合并旧键，再合并新键：新键优先。
	for id, overrides := range raw {
		if newID, ok := legacyTemplateIDs[id]; ok {
			merge(newID, overrides)
		}
	}
	for id, overrides := range raw {
		if _, old := legacyTemplateIDs[id]; old {
			continue
		}
		merge(id, overrides)
	}
	return out
}

// normalizeLabels 校验并复制磁盘上的标签覆盖表。未知模板或未声明的字段
// 直接报错：配置文件写错了要让用户知道，而不是悄悄按默认标签出单。
// 单个标签值不合法（空、超长、含换行或控制字符）时只丢弃该条覆盖并回退
// 默认标签，避免一处笔误让整个程序起不来。
func normalizeLabels(raw map[string]map[string]string) (map[string]map[string]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make(map[string]map[string]string, len(raw))
	for id, overrides := range raw {
		tmpl, ok := template.Get(id)
		if !ok {
			return nil, fmt.Errorf("包含未知模板 %q 的标签覆盖", id)
		}
		clean := make(map[string]string, len(overrides))
		for key, label := range overrides {
			if _, ok := template.Field(tmpl, key); !ok {
				return nil, fmt.Errorf("模板 %s 的标签覆盖包含未声明的字段 %q", id, key)
			}
			if template.ValidateLabel(label) != nil {
				continue
			}
			clean[key] = strings.TrimSpace(label)
		}
		if len(clean) > 0 {
			out[id] = clean
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// normalizeMargins 校验并复制磁盘上的边距表。未知模板键直接报错（同
// normalizeLabels 口径）；任一边缺省或值不合法（越界/非有限数/版心过小）
// 时只跳过该条并回退默认边距，避免一处笔误让整个程序起不来。
func normalizeMargins(raw map[string]fileMargins) (map[string]template.Margins, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make(map[string]template.Margins, len(raw))
	for id, fm := range raw {
		if !template.Valid(id) {
			return nil, fmt.Errorf("包含未知模板 %q 的边距设置", id)
		}
		if fm.Left == nil || fm.Right == nil || fm.Top == nil || fm.Bottom == nil {
			continue
		}
		m := template.Margins{Left: *fm.Left, Right: *fm.Right, Top: *fm.Top, Bottom: *fm.Bottom}
		if template.ValidateMargins(id, m) != nil {
			continue
		}
		out[id] = m
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// writeDefaultFile 在首次运行时写入默认配置，供目标机按需修改。
func writeDefaultFile(dir, path string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建数据目录 %s：%w", dir, err)
	}
	if err := os.WriteFile(path, []byte(defaultFile), 0o600); err != nil {
		return fmt.Errorf("写入默认配置文件 %s：%w", path, err)
	}
	return nil
}

// executablePath 允许测试替换 os.Executable。
var executablePath = os.Executable

// userConfigDir 允许测试替换 os.UserConfigDir。
var userConfigDir = os.UserConfigDir

// DataDir 解析当前数据目录（优先级：ZTD_DATA_DIR > 用户级指针文件 >
// 旧版可执行文件同目录的指针文件 > 平台默认），不读取 config.json。
func DataDir() (string, error) {
	dir, _, err := resolveDataDir()
	return dir, err
}

// DataDirFromEnv 报告数据目录是否由 ZTD_DATA_DIR 环境变量指定（优先级最高）。
func DataDirFromEnv() bool {
	return os.Getenv("ZTD_DATA_DIR") != ""
}

// dataDirOverride 是 --data-dir flag 传入的显式数据目录：最高优先级，高于
// ZTD_DATA_DIR。空串表示未设置。
var dataDirOverride string

// SetDataDirOverride 设置进程级 --data-dir 显式数据目录（空串清除）。
func SetDataDirOverride(dir string) {
	dataDirOverride = dir
}

// DataDirState 是数据目录绑定状态的快照。
type DataDirState struct {
	// Dir 是解析后的数据目录（不保证存在）。
	Dir string
	// Source 是数据目录来源：env、pointer 或 default。
	Source string
	// Bound 报告数据目录是否已绑定：env、pointer 算已绑定，default 算未绑定。
	Bound bool
}

// GetDataDirState 返回当前数据目录及其绑定状态。
func GetDataDirState() (DataDirState, error) {
	dir, source, err := resolveDataDir()
	if err != nil {
		return DataDirState{}, err
	}
	return DataDirState{Dir: dir, Source: source, Bound: source != DataDirSourceDefault}, nil
}

// DefaultDataDir 返回平台默认数据目录（未绑定时的回退位置）。
func DefaultDataDir() string {
	return defaultDataDir()
}

// DefaultDataDirHasData 报告平台默认数据目录下是否已有旧数据库文件：
// 是则说明是从旧版本升级来的老用户，应自动认领而不弹引导。
func DefaultDataDirHasData() bool {
	info, err := os.Stat(filepath.Join(defaultDataDir(), "zhan-tie-dan.db"))
	return err == nil && !info.IsDir()
}

// DataDirFingerprint 返回数据目录的稳定指纹：canonical 化（Abs →
// EvalSymlinks，失败用 Abs 结果）后 sha256，取前 16 个 hex 字符。
// Windows 上先转小写，保证同一路径的大小写不同写法得到同一指纹。
func DataDirFingerprint(dir string) string {
	return dataDirFingerprint(dir, runtime.GOOS)
}

func dataDirFingerprint(dir, goos string) string {
	canonical := canonicalDataDirPath(dir, goos)
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])[:16]
}

// canonicalDataDirPath 是数据目录的规范化路径：Abs → EvalSymlinks（失败用
// Abs 结果）→ Windows 转小写。DataDirFingerprint 与注册表去重共用此口径。
func canonicalDataDirPath(dir, goos string) string {
	canonical := dir
	if abs, err := filepath.Abs(canonical); err == nil {
		canonical = abs
	}
	if resolved, err := filepath.EvalSymlinks(canonical); err == nil {
		canonical = resolved
	}
	if goos == "windows" {
		canonical = strings.ToLower(canonical)
	}
	return canonical
}

// resolveDataDir 按优先级给出数据目录及其来源：--data-dir 显式指定 > ZTD_DATA_DIR >
// data-dirs.json 的 default > 用户级指针文件 > 旧版可执行文件同目录的指针文件 >
// Windows %LOCALAPPDATA%\ZhanTieDan / 其余平台（开发模式）./data。
//
// 读到旧版 exe 同目录指针时尽力迁移到用户级指针：迁移失败只忽略，不阻断
// 启动，仍返回旧指针指向的目录。
func resolveDataDir() (string, string, error) {
	if dataDirOverride != "" {
		return dataDirOverride, DataDirSourcePointer, nil
	}
	if v := os.Getenv("ZTD_DATA_DIR"); v != "" {
		return v, DataDirSourceEnv, nil
	}
	if dir, ok := dataDirsDefault(); ok {
		return dir, DataDirSourcePointer, nil
	}
	if path, ok := userPointerPath(); ok {
		if dir, ok := dataDirFromPointerFile(path); ok {
			return dir, DataDirSourcePointer, nil
		}
	}
	if path, ok := legacyPointerPath(); ok {
		if dir, ok := dataDirFromPointerFile(path); ok {
			// 尽力迁移旧指针到用户级位置；失败不阻断启动。
			if userPath, ok := userPointerPath(); ok {
				_ = writeDataDirPointer(userPath, dir)
			}
			return dir, DataDirSourcePointer, nil
		}
	}
	if runtime.GOOS == "windows" {
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			return "", "", errors.New("Windows 下未找到 LOCALAPPDATA，无法确定数据目录")
		}
		return filepath.Join(base, "ZhanTieDan"), DataDirSourceDefault, nil
	}
	return defaultDataDir(), DataDirSourceDefault, nil
}

// inAppBundle 报告可执行文件是否位于 macOS .app 包内
// （…/zhan-tie-dan.app/Contents/MacOS/zhan-tie-dan）。
func inAppBundle() bool {
	exe, err := executablePath()
	if err != nil {
		return false
	}
	return strings.Contains(filepath.ToSlash(exe), ".app/Contents/MacOS/")
}

// defaultDataDir 返回平台默认数据目录。macOS .app 经 Finder 启动时 cwd 是
// 只读的 /，相对目录 data 建不出来，改落到
// ~/Library/Application Support/ZhanTieDan/data；userConfigDir 失败则退回 data。
func defaultDataDir() string {
	if runtime.GOOS == "darwin" && inAppBundle() {
		if dir, err := userConfigDir(); err == nil && dir != "" {
			return filepath.Join(dir, "ZhanTieDan", "data")
		}
	}
	return "data"
}

// userPointerPath 返回用户配置目录下的数据目录指针路径
// （os.UserConfigDir()/ZhanTieDan/zhan-tie-dan.data-dir）。无法定位用户
// 配置目录时 ok=false：跳过用户级指针，不阻断启动。
func userPointerPath() (string, bool) {
	cfgDir, err := userConfigDir()
	if err != nil || cfgDir == "" {
		return "", false
	}
	return filepath.Join(cfgDir, "ZhanTieDan", PointerFileName), true
}

// legacyPointerPath 返回旧版可执行文件同目录的数据目录指针路径。
func legacyPointerPath() (string, bool) {
	exe, err := executablePath()
	if err != nil {
		return "", false
	}
	return filepath.Join(filepath.Dir(exe), PointerFileName), true
}

// dataDirFromPointerFile 解析指针文件内容：纯文本一行绝对路径；相对路径
// 按指针文件所在目录解析。文件不存在、不可读或为空时返回 ok=false，
// 调用方回退下一优先级。
func dataDirFromPointerFile(path string) (string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	target := strings.TrimSpace(string(data))
	if i := strings.IndexAny(target, "\r\n"); i >= 0 {
		target = strings.TrimSpace(target[:i])
	}
	if target == "" {
		return "", false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	return target, true
}

// WriteDataDirPointer 把目标数据目录写成用户级指针文件，下次启动生效。
// dir 必须是绝对路径。
func WriteDataDirPointer(dir string) error {
	path, ok := userPointerPath()
	if !ok {
		return errors.New("无法定位用户配置目录，不能写入数据目录指针")
	}
	return writeDataDirPointer(path, dir)
}

// writeDataDirPointer 在 path 位置原子写入指针文件；写入前按 0o700 创建
// 父目录。
func writeDataDirPointer(path, dir string) error {
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("数据目录必须是绝对路径：%q", dir)
	}
	parent := filepath.Dir(path)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return fmt.Errorf("创建数据目录指针目录 %s：%w", parent, err)
	}
	tmp, err := os.CreateTemp(parent, ".zhan-tie-dan.data-dir-*")
	if err != nil {
		return fmt.Errorf("创建数据目录指针临时文件失败：%w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpPath)
	}
	if _, err := tmp.WriteString(dir + "\n"); err != nil {
		cleanup()
		return fmt.Errorf("写入数据目录指针失败：%w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return fmt.Errorf("设置数据目录指针权限失败：%w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("关闭数据目录指针失败：%w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("替换数据目录指针 %s 失败：%w", path, err)
	}
	return nil
}
