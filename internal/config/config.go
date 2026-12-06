// Package config 汇总应用运行配置（HTTP 端口、数据目录、当前模板与标签覆盖）。
//
// 配置优先级：环境变量 > 数据目录下的 config.json > 平台默认值。
// 首次运行会在数据目录写入带默认值的 config.json，方便在目标机（Windows
// 财务电脑）上调整端口而无需设置环境变量。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

const (
	// DefaultHTTPPort 是本机 HTTP 服务默认端口（桌面与手机共用）。
	DefaultHTTPPort = 6680
	// FileName 是数据目录下的配置文件名。
	FileName = "config.json"
)

// 模板标识（config.json 的 print.template 字段，取值来自 internal/template
// 的注册表）。
const (
	// TemplatePhoto 是绿印粘贴单（照片版），默认模板。
	TemplatePhoto = template.PhotoA4
	// TemplateScan1601 是 1601 版粘贴单（扫描版）。
	TemplateScan1601 = template.Scan1601A4
	// DefaultTemplate 是未配置当前模板时使用的模板。
	DefaultTemplate = template.DefaultID
)

// 旧版打印样式标识（config.json 的 print.style 字段）。只用于把旧配置
// 平滑迁移为 print.template，不再是对外 API。
const (
	legacyStyleGreen   = "green-a4"
	legacyStyleClassic = "classic-a4"
)

// legacyStyleTemplates 是旧打印样式 → 模板的迁移映射。
var legacyStyleTemplates = map[string]string{
	legacyStyleGreen:   TemplatePhoto,
	legacyStyleClassic: TemplateScan1601,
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
	// FilePath 是本次解析使用的配置文件路径（便于日志与排查）。
	FilePath string
}

// HTTP 描述本机 HTTP 服务配置。
type HTTP struct {
	Port int
}

// Print 描述打印相关设置。
type Print struct {
	// Template 是当前模板：photo-a4 或 scan1601-a4。新建粘贴单默认用它。
	Template string
	// Labels 是按模板保存的标签覆盖表：模板 ID → 字段 key → 标签。
	Labels map[string]map[string]string
}

// fileConfig 是 config.json 的磁盘格式；指针字段用于区分「未配置」与零值。
type fileConfig struct {
	HTTP struct {
		Port *int `json:"port"`
	} `json:"http"`
	Print struct {
		Template *string                      `json:"template"`
		Labels   map[string]map[string]string `json:"labels"`
		Style    *string                      `json:"style"`
	} `json:"print"`
}

// defaultFile 是首次运行时写入的默认配置。
const defaultFile = `{
  "//": "http.port：本机 HTTP 服务端口（桌面界面、API 与手机入口共用），修改后重启应用生效；print.template：当前模板（photo-a4 绿印粘贴单（照片版） | scan1601-a4 1601 版粘贴单（扫描版）），桌面端切换后自动写回；print.labels：按模板保存的字段标签覆盖。",
  "http": {
    "port": 6680
  },
  "print": {
    "template": "photo-a4"
  }
}
`

// Load 读取运行配置：环境变量优先，其次数据目录下 config.json，
// 最后平台默认值。
//
//	ZTD_HTTP_PORT  覆盖 HTTP 端口（默认 6680）
//	ZTD_DATA_DIR   覆盖数据目录
//
// 旧配置里的 print.style 会被映射为 print.template（文件本身在下次
// 写回设置时才改写）；未知的 print.style 仍然报错。
func Load() (Config, error) {
	dir, err := defaultDataDir()
	if err != nil {
		return Config{}, err
	}

	path := filepath.Join(dir, FileName)
	port := DefaultHTTPPort
	current := DefaultTemplate
	var labels map[string]map[string]string
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		var fc fileConfig
		if err := json.Unmarshal(data, &fc); err != nil {
			return Config{}, fmt.Errorf("解析配置文件 %s：%w", path, err)
		}
		if fc.HTTP.Port != nil {
			if p := *fc.HTTP.Port; p <= 0 || p > 65535 {
				return Config{}, fmt.Errorf("配置文件 %s 中 http.port 不是有效端口：%d", path, p)
			}
			port = *fc.HTTP.Port
		}
		switch {
		case fc.Print.Template != nil:
			if id := *fc.Print.Template; !template.Valid(id) {
				return Config{}, fmt.Errorf(
					"配置文件 %s 中 print.template 不是有效模板：%q（可选 %s / %s）",
					path, id, TemplatePhoto, TemplateScan1601)
			} else {
				current = id
			}
		case fc.Print.Style != nil:
			// 平滑迁移：旧版只写了 print.style。
			migrated, err := templateFromLegacyStyle(*fc.Print.Style)
			if err != nil {
				return Config{}, fmt.Errorf("配置文件 %s 中 print.style %w", path, err)
			}
			current = migrated
		}
		var labelErr error
		labels, labelErr = normalizeLabels(fc.Print.Labels)
		if labelErr != nil {
			return Config{}, fmt.Errorf("配置文件 %s 中 print.labels %w", path, labelErr)
		}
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
		HTTP:     HTTP{Port: port},
		Print:    Print{Template: current, Labels: labels},
		DataDir:  dir,
		FilePath: path,
	}, nil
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

// defaultDataDir 按平台给出数据目录：Windows 用 %LOCALAPPDATA%\ZhanTieDan，
// 其余平台（开发模式）落到工作目录下的 ./data。ZTD_DATA_DIR 优先。
func defaultDataDir() (string, error) {
	if v := os.Getenv("ZTD_DATA_DIR"); v != "" {
		return v, nil
	}
	if runtime.GOOS == "windows" {
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			return "", errors.New("Windows 下未找到 LOCALAPPDATA，无法确定数据目录")
		}
		return filepath.Join(base, "ZhanTieDan"), nil
	}
	return "data", nil
}
