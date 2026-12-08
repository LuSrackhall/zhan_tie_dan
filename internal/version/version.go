// Package version 提供构建时注入的程序版本信息。
package version

import "strings"

// Version 由构建时注入（-ldflags -X .../internal/version.Version=<tag>），
// 开发构建保持默认值 dev。
var Version = "dev"

// Display 返回用于展示的版本串：去掉首尾空白，空值回退 dev。
func Display() string {
	if v := strings.TrimSpace(Version); v != "" {
		return v
	}
	return "dev"
}
