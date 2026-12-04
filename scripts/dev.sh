#!/usr/bin/env bash
# 开发模式入口：wails3 dev（Go 变更热重建 + Vite HMR）。
# 首次运行会自动 npm ci 并构建前端产物（go:embed 需要 dist 存在）。
set -euo pipefail
cd "$(dirname "$0")/.."
exec wails3 task dev
