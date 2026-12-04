// Package config 汇总应用运行配置（HTTP 端口、数据目录）。
//
// 当前阶段只支持环境变量与平台默认值；配置文件加载与管理面可视化在后续
// bead（ps-httpapi 等）补齐。
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
)

// DefaultHTTPPort 是本机 HTTP 服务默认端口（桌面与手机共用）。
const DefaultHTTPPort = 6680

// Config 是应用运行配置。
type Config struct {
	HTTP    HTTP
	DataDir string
}

// HTTP 描述本机 HTTP 服务配置。
type HTTP struct {
	Port int
}

// Load 读取运行配置：环境变量优先，其次平台默认值。
//
//	ZTD_HTTP_PORT  覆盖 HTTP 端口（默认 6680）
//	ZTD_DATA_DIR   覆盖数据目录
func Load() (Config, error) {
	port := DefaultHTTPPort
	if raw := os.Getenv("ZTD_HTTP_PORT"); raw != "" {
		p, err := strconv.Atoi(raw)
		if err != nil || p <= 0 || p > 65535 {
			return Config{}, fmt.Errorf("环境变量 ZTD_HTTP_PORT 不是有效端口：%q", raw)
		}
		port = p
	}

	dir, err := defaultDataDir()
	if err != nil {
		return Config{}, err
	}

	return Config{
		HTTP:    HTTP{Port: port},
		DataDir: dir,
	}, nil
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
