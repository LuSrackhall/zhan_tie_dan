#!/usr/bin/env bash
# 发版后核验：下载 GitHub Release 的全部 6 个资产（双平台程序包、3 个验收包、
# 1 个教程包），校验 zip 结构（Windows 程序包根目录 = zhan-tie-dan.exe +
# THIRD_PARTY_LICENSES.md，不多不少；macOS 程序包顶层 = zhan-tie-dan.app/ +
# THIRD_PARTY_LICENSES.md，.app 内含 Info.plist / icons.icns / 主可执行文件且
# ad-hoc 签名有效；许可汇总非空）、二进制大小，以及 4 个验收/教程包内的
# SHA256SUMS，输出可粘贴进验收记录的结论（见 docs/acceptance-checklist.md 的 I 节）。
# 只在开发机（macOS）执行；不会运行下载的二进制。
#
# 用法：scripts/verify-release.sh <tag>（示例：scripts/verify-release.sh v0.7.3）
set -euo pipefail

usage() {
  echo "用法：$0 <tag>（示例：$0 v0.7.3）" >&2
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
tutorial_asset="zhan-tie-dan-tutorial-${tag}.zip"
acceptance_assets=(
  "zhan-tie-dan-acceptance-${tag}-linux-chromium.zip"
  "zhan-tie-dan-acceptance-${tag}-windows-chromium.zip"
  "zhan-tie-dan-acceptance-${tag}-macos-webkit.zip"
)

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
# 验收包与教程包的名字里没有 ${tag} 片段（acceptance-<tag>-<平台> / tutorial-<tag>），
# 因此按「zhan-tie-dan-*.zip」通配下载全部 6 个资产。
if ! gh release download "$tag" --dir "$tmp" --pattern "zhan-tie-dan-*.zip"; then
  echo "资产下载失败（gh release download）" >&2
  exit 1
fi

for asset in "$win_asset" "$mac_asset" "$tutorial_asset" "${acceptance_assets[@]}"; do
  if [ -f "$tmp/$asset" ]; then
    pass "下载 ${asset}（$(human_size "$(file_size "$tmp/$asset")")）"
  else
    fail "缺少资产 ${asset}（Release 里没有，或命名与 release.yml 不一致）"
  fi
done

# 核验单个平台资产：zip 完整性与结构（根目录只应有平台二进制 + 第三方许可
# 汇总，不多不少）、许可汇总非空、二进制大小；返回二进制路径（写入全局变量
# verified_bin），失败时置空。
verified_bin=""
asset_status=""
licenses_file="THIRD_PARTY_LICENSES.md"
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
  local expected_entries
  expected_entries="$(printf '%s\n%s\n' "$expected_bin" "$licenses_file" | LC_ALL=C sort)"
  if [ "$(printf '%s\n' "$entries" | LC_ALL=C sort)" = "$expected_entries" ]; then
    pass "${platform}：结构正确（根目录含 ${expected_bin} + ${licenses_file}，不多不少）"
  else
    fail "${platform}：结构不符，期望仅含 ${expected_bin} 与 ${licenses_file}，实际：$(echo "$entries" | tr '\n' ' ')"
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

  # 第三方许可汇总必须非空（防止打包进空文件或占位文件）。
  if [ ! -s "$out/$licenses_file" ]; then
    fail "${platform}：${licenses_file} 为空或不存在"
    return 0
  fi
  pass "${platform}：${licenses_file} 非空（$(human_size "$(file_size "$out/$licenses_file")")）"

  local size
  size="$(file_size "$bin")"
  if [ "$size" -ge "$min_bin_size" ] && [ "$size" -le "$max_bin_size" ]; then
    pass "${platform}：二进制大小合理（$(human_size "$size")）"
    verified_bin="$bin"
    asset_status="通过（unzip -t + 结构 + 许可汇总非空 + 大小）"
  else
    fail "${platform}：二进制大小异常（$(human_size "$size")，期望 5~200 MiB）"
  fi
}

# 核验 macOS .app 程序包：zip 完整性、顶层结构（只允许 THIRD_PARTY_LICENSES.md
# 与 zhan-tie-dan.app/）、必需文件、Info.plist 字段、可执行文件大小与 ad-hoc
# 代码签名。结果写入全局变量 mac_status 与 mac_signature。
mac_status="失败（见上方 FAIL 行）"
mac_signature="—"
verify_macos_asset() {
  local asset="$1"
  local zip="$tmp/$asset"
  [ -f "$zip" ] || return 0

  if unzip -tq "$zip" >/dev/null 2>&1; then
    pass "macos-arm64：zip 完整性（unzip -t）"
  else
    fail "macos-arm64：zip 已损坏（unzip -t 失败）"
    return 0
  fi

  local entries tops
  entries="$(unzip -Z1 "$zip")"
  tops="$(printf '%s\n' "$entries" | cut -d/ -f1 | LC_ALL=C sort -u | tr '\n' ' ')"
  if [ "$tops" != "THIRD_PARTY_LICENSES.md zhan-tie-dan.app " ]; then
    fail "macos-arm64：zip 顶层结构不符，只应包含 THIRD_PARTY_LICENSES.md 与 zhan-tie-dan.app/，实际：$(echo "$entries" | tr '\n' ' ')"
    return 0
  fi
  pass "macos-arm64：zip 顶层结构正确（THIRD_PARTY_LICENSES.md + zhan-tie-dan.app/，不多不少）"

  local required
  for required in \
    zhan-tie-dan.app/Contents/MacOS/zhan-tie-dan \
    zhan-tie-dan.app/Contents/Info.plist \
    zhan-tie-dan.app/Contents/Resources/icons.icns \
    zhan-tie-dan.app/Contents/_CodeSignature/CodeResources; do
    if ! printf '%s\n' "$entries" | grep -qxF "$required"; then
      fail "macos-arm64：zip 缺少必需文件 ${required}"
      return 0
    fi
  done
  pass "macos-arm64：必需文件齐全（Contents/MacOS/zhan-tie-dan、Info.plist、icons.icns、_CodeSignature/CodeResources）"

  local out="$tmp/extract-macos-arm64"
  mkdir -p "$out"
  unzip -q "$zip" -d "$out"

  local app="$out/zhan-tie-dan.app"
  local bin="$app/Contents/MacOS/zhan-tie-dan"
  local plist="$app/Contents/Info.plist"

  if [ ! -f "$bin" ]; then
    fail "macos-arm64：解压后未找到 zhan-tie-dan.app/Contents/MacOS/zhan-tie-dan"
    return 0
  fi
  if [ ! -x "$bin" ]; then
    fail "macos-arm64：zhan-tie-dan.app/Contents/MacOS/zhan-tie-dan 不可执行"
    return 0
  fi
  pass "macos-arm64：主可执行文件存在且可执行"

  if [ ! -s "$out/$licenses_file" ]; then
    fail "macos-arm64：${licenses_file} 为空或不存在"
    return 0
  fi
  pass "macos-arm64：${licenses_file} 非空（$(human_size "$(file_size "$out/$licenses_file")")）"

  local size
  size="$(file_size "$bin")"
  if [ "$size" -lt "$min_bin_size" ] || [ "$size" -gt "$max_bin_size" ]; then
    fail "macos-arm64：主二进制大小异常（$(human_size "$size")，期望 5~200 MiB）"
    return 0
  fi
  pass "macos-arm64：主二进制大小合理（$(human_size "$size")）"

  if ! command -v plutil >/dev/null 2>&1; then
    fail "macos-arm64：当前系统无 plutil，无法校验 Info.plist"
    return 0
  fi
  local pair field want got
  for pair in \
    "CFBundleIconFile|icons" \
    "CFBundleExecutable|zhan-tie-dan" \
    "CFBundleIdentifier|com.lusrackhall.zhantiedan" \
    "CFBundleName|凭证助手"; do
    field="${pair%%|*}"
    want="${pair#*|}"
    got="$(plutil -extract "$field" raw "$plist" 2>/dev/null || true)"
    if [ "$got" != "$want" ]; then
      fail "macos-arm64：Info.plist ${field} = ${got}，期望 ${want}"
      return 0
    fi
  done
  pass "macos-arm64：Info.plist 字段正确（CFBundleIconFile=icons、CFBundleExecutable=zhan-tie-dan、CFBundleIdentifier=com.lusrackhall.zhantiedan、CFBundleName=凭证助手）"

  if ! command -v codesign >/dev/null 2>&1; then
    echo "SKIP  macos-arm64：当前系统无 codesign（仅 macOS 可校验签名）"
    mac_signature="跳过（非 macOS 环境）"
  elif codesign --verify --strict "$app" 2>"$tmp/codesign.err"; then
    local csout
    csout="$(codesign -d --verbose=2 "$app" 2>&1 || true)"
    case "$csout" in
      *"Signature=adhoc"*) mac_signature="ad-hoc codesign 校验通过" ;;
      *) mac_signature="codesign 校验通过（非 ad-hoc）" ;;
    esac
    pass "macos-arm64：codesign --verify --strict 通过（${mac_signature}）"
  else
    fail "macos-arm64：codesign --verify --strict 失败：$(cat "$tmp/codesign.err")"
    mac_signature="codesign 校验失败"
    return 0
  fi

  mac_status="通过（unzip -t + .app 结构 + Info.plist + 许可汇总非空 + 大小）"
}

echo "-- Windows 资产核验"
verify_asset "$win_asset" "zhan-tie-dan.exe" "windows-amd64"
win_status="$asset_status"

echo "-- macOS 资产核验"
verify_macos_asset "$mac_asset"

# 核验单个验收/教程包：zip 完整性、包内文件清单与 scripts/package-acceptance.py
# 的约定一致、SHA256SUMS 与包内文件逐个重算一致、PDF/HTML/录像非空。
# 结果写入全局变量 evidence_status（失败时为「失败（见上方 FAIL 行）」）。
evidence_status=""
verify_evidence_asset() {
  local asset="$1" label="$2"
  shift 2
  local expected_files=("$@")
  evidence_status="失败（见上方 FAIL 行）"
  local zip="$tmp/$asset"
  [ -f "$zip" ] || return 0

  if unzip -tq "$zip" >/dev/null 2>&1; then
    pass "${label}：zip 完整性（unzip -t）"
  else
    fail "${label}：zip 已损坏（unzip -t 失败）"
    return 0
  fi

  local out="$tmp/extract-${label}"
  mkdir -p "$out"
  if ! unzip -q "$zip" -d "$out"; then
    fail "${label}：解压失败"
    return 0
  fi

  # 包内清单：约定的文件 + SHA256SUMS，不多不少。
  local expected_sorted actual_sorted
  expected_sorted="$(printf '%s\n' "${expected_files[@]}" SHA256SUMS | LC_ALL=C sort)"
  actual_sorted="$(cd "$out" && find . -mindepth 1 -maxdepth 1 -print | sed 's|^\./||' | LC_ALL=C sort)"
  if [ "$actual_sorted" = "$expected_sorted" ]; then
    pass "${label}：文件清单正确（${#expected_files[@]} 个交付件 + SHA256SUMS）"
  else
    fail "${label}：文件清单不符，期望：$(echo "$expected_sorted" | tr '\n' ' ')，实际：$(echo "$actual_sorted" | tr '\n' ' ')"
    return 0
  fi

  # SHA256SUMS：清单里的文件名集合与约定一致，且每个文件的摘要与重算结果相同。
  local sums="$out/SHA256SUMS"
  local listed_sorted
  listed_sorted="$(awk 'NF { print substr($0, index($0, "  ") + 2) }' "$sums" | LC_ALL=C sort)"
  if [ "$listed_sorted" != "$(printf '%s\n' "${expected_files[@]}" | LC_ALL=C sort)" ]; then
    fail "${label}：SHA256SUMS 记录的文件与约定不符：$(echo "$listed_sorted" | tr '\n' ' ')"
    return 0
  fi
  local mismatches=0 name recorded actual
  while read -r recorded name; do
    [ -n "$name" ] || continue
    actual="$(sha256_of "$out/$name")"
    if [ "$actual" != "$recorded" ]; then
      fail "${label}：${name} 的 SHA256 与 SHA256SUMS 不一致（清单 ${recorded}，重算 ${actual}）"
      mismatches=$((mismatches + 1))
    fi
  done <"$sums"
  if [ "$mismatches" -ne 0 ]; then
    return 0
  fi
  pass "${label}：SHA256SUMS 与包内 ${#expected_files[@]} 个文件逐个重算一致"

  # 交付件内容的基本形态：PDF 以 %PDF- 开头，HTML 是完整文档，录像非空。
  local f
  for f in "${expected_files[@]}"; do
    case "$f" in
      *.pdf)
        if [ "$(head -c 5 "$out/$f")" = "%PDF-" ]; then
          pass "${label}：${f} 是 PDF（%PDF- 魔数，$(human_size "$(file_size "$out/$f")")）"
        else
          fail "${label}：${f} 不是 PDF（缺少 %PDF- 魔数）"
          return 0
        fi
        ;;
      *.html)
        if head -c 15 "$out/$f" | tr '[:upper:]' '[:lower:]' | grep -q '<!doctype html'; then
          pass "${label}：${f} 是完整 HTML 文档（$(human_size "$(file_size "$out/$f")")）"
        else
          fail "${label}：${f} 不是完整 HTML 文档"
          return 0
        fi
        ;;
      *.webm)
        if [ "$(file_size "$out/$f")" -gt 0 ]; then
          pass "${label}：${f} 非空（$(human_size "$(file_size "$out/$f")")）"
        else
          fail "${label}：${f} 为空"
          return 0
        fi
        ;;
    esac
  done
  evidence_status="通过（unzip -t + 清单 + SHA256SUMS 重算 + 内容形态）"
}

echo "-- 验收包与教程包核验"
verify_evidence_asset "${acceptance_assets[0]}" "acceptance-linux-chromium" \
  "业务验收报告.html" "验收过程录像.webm" "手机侧录像.webm" "示例粘贴单.pdf"
acc_linux_status="$evidence_status"
verify_evidence_asset "${acceptance_assets[1]}" "acceptance-windows-chromium" \
  "业务验收报告.html" "验收过程录像.webm" "手机侧录像.webm" "示例粘贴单.pdf"
acc_windows_status="$evidence_status"
verify_evidence_asset "${acceptance_assets[2]}" "acceptance-macos-webkit" \
  "业务验收报告.html" "验收过程录像.webm" "手机侧录像.webm" "示例粘贴单.pdf"
acc_macos_status="$evidence_status"
verify_evidence_asset "$tutorial_asset" "tutorial" \
  "粘贴单使用教程.html" "验收过程录像.webm" "示例粘贴单.pdf"
tutorial_status="$evidence_status"

# 汇总结论（可整段粘贴进验收记录的「实测结果」列）。
# 汇总表：每行「类别|资产|结构与完整性|签名」；资产名与状态里不含「|」。
echo
echo "== 核验结论（可粘贴进验收记录） =="
echo
echo "### 发版核验 \`${tag}\`"
echo
echo "| 类别 | 资产 | 大小 | SHA256 | 结构与完整性 | 签名 |"
echo "| --- | --- | --- | --- | --- | --- |"
for row in "程序包|${win_asset}|${win_status}|—（未签名，首次运行按发布说明绕过 SmartScreen）" \
  "程序包|${mac_asset}|${mac_status}|${mac_signature}" \
  "验收包|${acceptance_assets[0]}|${acc_linux_status}|—" \
  "验收包|${acceptance_assets[1]}|${acc_windows_status}|—" \
  "验收包|${acceptance_assets[2]}|${acc_macos_status}|—" \
  "教程包|${tutorial_asset}|${tutorial_status}|—"; do
  IFS='|' read -r kind asset structure signature <<<"$row"
  zip="$tmp/$asset"
  if [ -f "$zip" ]; then
    echo "| ${kind} | ${asset} | $(human_size "$(file_size "$zip")") | $(sha256_of "$zip") | ${structure} | ${signature} |"
  else
    echo "| ${kind} | ${asset} | 缺少资产 | — | 失败 | — |"
  fi
done
echo
if [ "$failures" -eq 0 ]; then
  echo "结论：通过（${tag} 全部 6 个资产核验完成：双平台程序包 + 3 个验收包 + 1 个教程包）"
else
  echo "结论：不通过（${failures} 项失败，见上方 FAIL 行）"
  exit 1
fi
