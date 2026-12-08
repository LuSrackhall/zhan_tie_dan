#!/usr/bin/env bash
# 构建当前平台的可执行文件到 bin/（含前端产物，单二进制）。
set -euo pipefail
cd "$(dirname "$0")/.."
exec wails3 task build VERSION="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
