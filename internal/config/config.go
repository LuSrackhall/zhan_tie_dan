// Package config 汇总应用运行配置（HTTP 端口、数据目录）。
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
)

const (
	// DefaultHTTPPort 是本机 HTTP 服务默认端口（桌面与手机共用）。
	DefaultHTTPPort = 6680
	// FileName 是数据目录下的配置文件名。
	FileName = "config.json"
)

// 打印样式标识（config.json 的 print.style 字段，与 internal/pdfgen 的
// Style 取值一一对应）。
const (
	// PrintStyleGreen 是现行绿印 A4 横版样式（默认）。
	PrintStyleGreen = "green-a4"
	// PrintStyleClassic 是白底黑框 A4 横版「原始凭证粘贴单」样式。
	PrintStyleClassic = "classic-a4"
)

// ValidPrintStyle 报告 style 是否为已知打印样式。
func ValidPrintStyle(style string) bool {
	return style == PrintStyleGreen || style == PrintStyleClassic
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
	// Style 是打印样式：green-a4 或 classic-a4。
	Style string
}

// fileConfig 是 config.json 的磁盘格式；指针字段用于区分「未配置」与零值。
type fileConfig struct {
	HTTP struct {
		Port *int `json:"port"`
	} `json:"http"`
	Print struct {
		Style *string `json:"style"`
	} `json:"print"`
}

// defaultFile 是首次运行时写入的默认配置。
const defaultFile = `{
  "//": "http.port：本机 HTTP 服务端口（桌面界面、API 与手机入口共用），修改后重启应用生效；print.style：打印样式（green-a4 绿印横版 | classic-a4 白底黑框横版），桌面端切换后自动写回。",
  "http": {
    "port": 6680
  },
  "print": {
    "style": "green-a4"
  }
}
`

// Load 读取运行配置：环境变量优先，其次数据目录下 config.json，
// 最后平台默认值。
//
//	ZTD_HTTP_PORT  覆盖 HTTP 端口（默认 6680）
//	ZTD_DATA_DIR   覆盖数据目录
func Load() (Config, error) {
	dir, err := defaultDataDir()
	if err != nil {
		return Config{}, err
	}

	path := filepath.Join(dir, FileName)
	port := DefaultHTTPPort
	printStyle := PrintStyleGreen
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
		if fc.Print.Style != nil {
			if s := *fc.Print.Style; !ValidPrintStyle(s) {
				return Config{}, fmt.Errorf(
					"配置文件 %s 中 print.style 不是有效样式：%q（可选 %s / %s）",
					path, s, PrintStyleGreen, PrintStyleClassic)
			}
			printStyle = *fc.Print.Style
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
		Print:    Print{Style: printStyle},
		DataDir:  dir,
		FilePath: path,
	}, nil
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
