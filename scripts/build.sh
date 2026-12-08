#!/usr/bin/env bash
# 构建当前平台的可执行文件到 bin/（含前端产物，单二进制）。
# 版本号必须用环境变量传入，如 `VERSION=v0.1.0 bash scripts/build.sh`；
# 不传时用 git describe 生成，失败回退 dev。注意 `wails3 task build VERSION=...`
# 的命令行参数形式不生效（go-task 顶层 vars 在 CLI 变量注入前求值）。
set -euo pipefail
cd "$(dirname "$0")/.."
version="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
VERSION="$version" exec wails3 task build
