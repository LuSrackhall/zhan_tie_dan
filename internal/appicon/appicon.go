// Package appicon 提供内嵌的应用图标（PNG），供 Wails 窗口/Dock 使用。
package appicon

import _ "embed"

//go:embed appicon.png
var PNG []byte
