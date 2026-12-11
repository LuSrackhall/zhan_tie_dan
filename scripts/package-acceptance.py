#!/usr/bin/env python3
"""汇总三端业务验收工件为发布用验收包与教程包。

输入：从 main 上同一 commit 的 CI run 下载的三端 acceptance 工件目录
（<evidence-dir>/<platform>/，每端含业务验收报告.html、验收过程录像.webm、
手机侧录像.webm、示例粘贴单.pdf 与粘贴单使用教程.html）。

输出（<out-dir> 下）：
- zhan-tie-dan-acceptance-<tag>-<platform>.zip（每端一个，共 3 个）：
  业务验收报告.html、验收过程录像.webm、手机侧录像.webm、示例粘贴单.pdf、
  SHA256SUMS；
- zhan-tie-dan-tutorial-<tag>.zip（1 个）：粘贴单使用教程.html、
  验收过程录像.webm、示例粘贴单.pdf、SHA256SUMS。教程包取 Windows 端工件
  ——用户多数在 Windows，教程 HTML 与录像相对引用、跨平台通用。

用 zipfile 而不是 zip(1)：中文文件名会写入 UTF-8 标志位，Windows 解压不会
乱码。每个包写完后立即自校验（CRC、清单、SHA256SUMS 与包内文件一致），
任何一步失败都以非零退出码结束。

本地演练（三端工件目录可用占位文件）：

    python3 -I scripts/package-acceptance.py --tag v0.1.0 \
      --evidence-dir /tmp/evidence --out-dir /tmp/acceptance
"""

import argparse
import hashlib
import json
import os
import sys
import zipfile

PLATFORMS = ("linux-chromium", "macos-webkit", "windows-chromium")

# 交付文件名单源：与 frontend/scripts/lib/acceptance-html.mjs 共用同一份 JSON。
with open(
    os.path.join(os.path.dirname(os.path.abspath(__file__)), "acceptance-files.json"),
    encoding="utf-8",
) as handle:
    DELIVERY_FILES = json.load(handle)

ACCEPTANCE_FILES = tuple(DELIVERY_FILES["acceptanceFiles"])
TUTORIAL_FILES = tuple(DELIVERY_FILES["tutorialFiles"])
TUTORIAL_SOURCE_PLATFORM = "windows-chromium"
SUMS_NAME = "SHA256SUMS"


def file_digest(path):
    digest = hashlib.sha256()
    with open(path, "rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def require_files(src_dir, files, label):
    if not os.path.isdir(src_dir):
        sys.exit(f"错误：缺少 {label} 工件目录：{src_dir}")
    for name in files:
        if not os.path.isfile(os.path.join(src_dir, name)):
            sys.exit(f"错误：{label} 工件缺少 {name}")


def write_package(zip_path, src_dir, files):
    sums = "".join(f"{file_digest(os.path.join(src_dir, name))}  {name}\n" for name in files)
    with zipfile.ZipFile(zip_path, "w", zipfile.ZIP_DEFLATED) as archive:
        for name in files:
            archive.write(os.path.join(src_dir, name), arcname=name)
        archive.writestr(SUMS_NAME, sums)
    verify_package(zip_path, files, sums)


def verify_package(zip_path, files, expected_sums):
    with zipfile.ZipFile(zip_path) as archive:
        bad = archive.testzip()
        if bad is not None:
            sys.exit(f"错误：{zip_path} 内 {bad} CRC 校验失败")
        names = sorted(archive.namelist())
        expected = sorted(list(files) + [SUMS_NAME])
        if names != expected:
            sys.exit(f"错误：{zip_path} 内容不符：{names} != {expected}")
        if archive.read(SUMS_NAME).decode("utf-8") != expected_sums:
            sys.exit(f"错误：{zip_path} 内 SHA256SUMS 与包内文件不一致")
        # 独立重算包内文件的 SHA256，防止清单与文件同时错位。
        recorded = {}
        for line in expected_sums.splitlines():
            digest, name = line.split("  ", 1)
            recorded[name] = digest
        for name in files:
            actual = hashlib.sha256(archive.read(name)).hexdigest()
            if recorded.get(name) != actual:
                sys.exit(f"错误：{zip_path} 内 {name} 的 SHA256 与清单不一致")


def main():
    parser = argparse.ArgumentParser(description="汇总三端业务验收工件为发布用验收包与教程包")
    parser.add_argument("--tag", required=True, help="版本 tag（与 Release 版本一致）")
    parser.add_argument("--evidence-dir", required=True, help="含三端平台子目录的工件根目录")
    parser.add_argument("--out-dir", required=True, help="验收包输出目录")
    args = parser.parse_args()

    os.makedirs(args.out_dir, exist_ok=True)
    for platform in PLATFORMS:
        src_dir = os.path.join(args.evidence_dir, platform)
        require_files(src_dir, ACCEPTANCE_FILES, platform)
        zip_path = os.path.join(args.out_dir, f"zhan-tie-dan-acceptance-{args.tag}-{platform}.zip")
        write_package(zip_path, src_dir, ACCEPTANCE_FILES)
        print(f"已生成 {zip_path}")

    tutorial_dir = os.path.join(args.evidence_dir, TUTORIAL_SOURCE_PLATFORM)
    require_files(tutorial_dir, TUTORIAL_FILES, TUTORIAL_SOURCE_PLATFORM)
    tutorial_path = os.path.join(args.out_dir, f"zhan-tie-dan-tutorial-{args.tag}.zip")
    write_package(tutorial_path, tutorial_dir, TUTORIAL_FILES)
    print(f"已生成 {tutorial_path}")


if __name__ == "__main__":
    main()
