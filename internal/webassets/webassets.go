// Package webassets 持有 go:embed 的前端构建产物。
//
// dist/ 由前端构建生成（frontend 的 npm run build，产物含 desktop/ 与 mobile/
// 两个入口）；仓库仅保留 dist/.keep，保证干净 clone 也能通过 go build
// （go:embed 要求目录在编译期存在）。
package webassets

import "embed"

// Dist 是前端产物根目录：dist/desktop 对应 /app 桌面端，dist/mobile 对应 /m 手机端。
//
//go:embed all:dist
var Dist embed.FS
