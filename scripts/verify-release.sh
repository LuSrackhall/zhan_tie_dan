#!/usr/bin/env bash
# 发版后核验：下载 GitHub Release 的双平台资产，校验 zip 结构、二进制大小
# 与 macOS 代码签名，输出可粘贴进验收记录的结论（见 docs/acceptance-checklist.md
# 的 I 节）。只在开发机（macOS）执行；不会运行下载的二进制。
#
# 用法：scripts/verify-release.sh <tag>（示例：scripts/verify-release.sh v0.3.1）
set -euo pipefail

usage() {
  echo "用法：$0 <tag>（示例：$0 v0.3.1）" >&2
  exit 2
}

[ $# -eq 1 ] || usage
tag="$1"
case "$tag" in
  v*) ;;
  *)
    echo "tag 应形如 v1.2.3（带 v 前缀）：$tag" >&2
    exit 2
    ;;
esac

command -v gh >/dev/null 2>&1 || {
  echo "缺少 gh（GitHub CLI）：https://cli.github.com/" >&2
  exit 2
}
command -v unzip >/dev/null 2>&1 || {
  echo "缺少 unzip" >&2
  exit 2
}

cd "$(dirname "$0")/.."

# 资产名与 .github/workflows/release.yml 的打包步骤保持一致。
win_asset="zhan-tie-dan-${tag}-windows-amd64.zip"
mac_asset="zhan-tie-dan-${tag}-macos-arm64.zip"

tmp="$(mktemp -d "${TMPDIR:-/tmp}/ztd-verify-release.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT

failures=0
pass() { echo "PASS  $*"; }
fail() {
  failures=$((failures + 1))
  echo "FAIL  $*"
}

file_size() {
  if stat -f%z "$1" >/dev/null 2>&1; then
    stat -f%z "$1"
  else
    stat -c%s "$1"
  fi
}

human_size() {
  awk -v bytes="$1" 'BEGIN { printf "%.1f MiB", bytes / 1048576 }'
}

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

# 二进制大小的合理区间：小于下限多半是占位/构建残缺，大于上限多半是资产
# 传错（当前双平台产物约 10~20 MiB，留足增长余量）。
min_bin_size=$((5 * 1024 * 1024))
max_bin_size=$((200 * 1024 * 1024))

echo "== 发版核验 ${tag} =="

if ! gh release view "$tag" >/dev/null 2>&1; then
  echo "未找到 Release ${tag}（gh release view 失败）" >&2
  exit 1
fi

echo "-- 下载资产（gh release download）"
if ! gh release download "$tag" --dir "$tmp" --pattern "zhan-tie-dan-${tag}-*.zip"; then
  echo "资产下载失败（gh release download）" >&2
  exit 1
fi

for asset in "$win_asset" "$mac_asset"; do
  if [ -f "$tmp/$asset" ]; then
    pass "下载 ${asset}（$(human_size "$(file_size "$tmp/$asset")")）"
  else
    fail "缺少资产 ${asset}（Release 里没有，或命名与 release.yml 不一致）"
  fi
done

# 核验单个平台资产：zip 完整性与结构（根目录只应有一个平台二进制）、
# 二进制大小；返回二进制路径（写入全局变量 verified_bin），失败时置空。
verified_bin=""
asset_status=""
verify_asset() {
  local asset="$1" expected_bin="$2" platform="$3"
  verified_bin=""
  asset_status="失败（见上方 FAIL 行）"
  local zip="$tmp/$asset"
  [ -f "$zip" ] || return 0

  if unzip -tq "$zip" >/dev/null 2>&1; then
    pass "${platform}：zip 完整性（unzip -t）"
  else
    fail "${platform}：zip 已损坏（unzip -t 失败）"
    return 0
  fi

  local entries
  entries="$(unzip -Z1 "$zip")"
  if [ "$entries" = "$expected_bin" ]; then
    pass "${platform}：结构正确（根目录仅含 ${expected_bin}）"
  else
    fail "${platform}：结构不符，期望仅含 ${expected_bin}，实际：$(echo "$entries" | tr '\n' ' ')"
    return 0
  fi

  local out="$tmp/extract-${platform}"
  mkdir -p "$out"
  unzip -q "$zip" -d "$out"
  local bin="$out/$expected_bin"
  if [ ! -f "$bin" ]; then
    fail "${platform}：解压后未找到 ${expected_bin}"
    return 0
  fi

  local size
  size="$(file_size "$bin")"
  if [ "$size" -ge "$min_bin_size" ] && [ "$size" -le "$max_bin_size" ]; then
    pass "${platform}：二进制大小合理（$(human_size "$size")）"
    verified_bin="$bin"
    asset_status="通过（unzip -t + 结构 + 大小）"
  else
    fail "${platform}：二进制大小异常（$(human_size "$size")，期望 5~200 MiB）"
  fi
}

echo "-- Windows 资产核验"
verify_asset "$win_asset" "zhan-tie-dan.exe" "windows-amd64"
win_status="$asset_status"

echo "-- macOS 资产核验"
verify_asset "$mac_asset" "zhan-tie-dan" "macos-arm64"
mac_status="$asset_status"
mac_bin="$verified_bin"
mac_signature="—"

if [ -n "$mac_bin" ]; then
  if command -v codesign >/dev/null 2>&1; then
    if codesign --verify --strict "$mac_bin" 2>"$tmp/codesign.err"; then
      if codesign -d --verbose=2 "$mac_bin" 2>&1 | grep -q "Signature=adhoc"; then
        mac_signature="ad-hoc codesign 校验通过"
      else
        mac_signature="codesign 校验通过（非 ad-hoc）"
      fi
      pass "macos-arm64：codesign --verify --strict 通过（${mac_signature}）"
    else
      fail "macos-arm64：codesign --verify --strict 失败：$(cat "$tmp/codesign.err")"
      mac_signature="codesign 校验失败"
    fi
  else
    echo "SKIP  macos-arm64：当前系统无 codesign（仅 macOS 可校验签名）"
    mac_signature="跳过（非 macOS 环境）"
  fi
fi

# 汇总结论（可整段粘贴进验收记录的「实测结果」列）。
echo
echo "== 核验结论（可粘贴进验收记录） =="
echo
echo "### 发版核验 \`${tag}\`"
echo
echo "| 平台 | 资产 | 大小 | SHA256 | 结构与完整性 | 签名 |"
echo "| --- | --- | --- | --- | --- | --- |"
for pair in "windows-amd64:$win_asset:$win_status:—（未签名，首次运行按发布说明绕过 SmartScreen）" \
  "macos-arm64:$mac_asset:$mac_status:$mac_signature"; do
  platform="${pair%%:*}"
  rest="${pair#*:}"
  asset="${rest%%:*}"
  rest="${rest#*:}"
  structure="${rest%%:*}"
  signature="${rest#*:}"
  zip="$tmp/$asset"
  if [ -f "$zip" ]; then
    echo "| ${platform} | ${asset} | $(human_size "$(file_size "$zip")") | $(sha256_of "$zip") | ${structure} | ${signature} |"
  else
    echo "| ${platform} | ${asset} | 缺少资产 | — | 失败 | — |"
  fi
done
echo
if [ "$failures" -eq 0 ]; then
  echo "结论：通过（${tag} 双平台资产核验完成）"
else
  echo "结论：不通过（${failures} 项失败，见上方 FAIL 行）"
  exit 1
fi
