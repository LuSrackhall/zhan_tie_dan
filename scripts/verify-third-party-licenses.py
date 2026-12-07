#!/usr/bin/env python3
"""核验 THIRD_PARTY_LICENSES.md 的每个 ```text 正文块：嵌入文本的 sha256 是否等于声明值。

用法：
    python3 -I scripts/verify-third-party-licenses.py                  # 逐块重算 sha256 并与声明值比对
    python3 -I scripts/verify-third-party-licenses.py --check-sources  # 另外把声明值与本机源文件比对
    python3 -I scripts/verify-third-party-licenses.py --fix            # 从本机源文件按字节重写不一致的块，然后重新核验

依赖升级后按 THIRD_PARTY_LICENSES.md 顶部的「生成方式」重新生成许可文件时，以及每次改动
该文件后，运行本脚本。退出码 0 表示全部一致；1 表示存在不一致（或 --fix 未能全部修复）；
2 表示文件无法解析、读不到或参数错误。

只依赖 Python 3 标准库。默认核验只重算文件自身每个正文块的摘要，不读本机源文件，也不采信
任何生成脚本的输出。

「嵌入文本」指开栏行（```text）之后、闭栏行（```）之前的全部字节，含闭栏行前的换行；
声明值取正文块上方最近一个非空行里第一个 `sha256 `<64 位十六进制>``。

--fix 与 --check-sources 按以下顺序确定每个正文块的源文件：
1. 正文块上方「来源：」行里以 `$(go env GOMODCACHE)/`、`$(go env GOROOT)/` 或
   `node_modules/` 开头的反引号路径；
2. 所在小节标题（`### <编号> <模块> <版本>`）对应的 Go 模块缓存目录或
   `frontend/node_modules/<包名>`，再按正文块标题里的文件名在该目录内查找。

源文件按字节原样嵌入（行尾、非 UTF-8 字节都不改），只在源文件末尾没有换行时补一个换行，
因为闭栏行必须独占一行。--fix 只改写正文块的内容，从不改写声明的 sha256：源文件与声明值
对不上、或源文件里有以 ``` 开头的行时，这一块保持原样并报告原因。

已知且被允许的差异（ALLOWED_DIFFERENCES）：FreeType 的 `ftl.txt` 用 latin-1 编码的版权符号
（单个字节 0xA9）写成 UTF-8 的 U+00A9（「©」，字节 C2 A9），使 THIRD_PARTY_LICENSES.md 整体
是合法 UTF-8。表里按「模块 + 版本 + 文件名」逐条写明允许的差异（源文件 sha256 与 0xA9 的
个数）；只有源文件与表中记录完全一致、且改写后的文本正好等于声明值时，这一条才生效。
--check-sources 对这两块按改写后的文本核对，对其余正文块仍按字节严格比对；--fix 对这两块
写入改写后的文本，不会把它们改回非 UTF-8。
"""

from __future__ import annotations

import argparse
import hashlib
import os
import re
import stat
import subprocess
import sys
import tempfile
from dataclasses import dataclass
from pathlib import Path

LICENSE_FILE = "THIRD_PARTY_LICENSES.md"
GOMODCACHE_PREFIX = b"$(go env GOMODCACHE)/"
GOROOT_PREFIX = b"$(go env GOROOT)/"
NODE_MODULES_PREFIX = b"node_modules/"
SKIP_DIRS = {"testdata"}

FENCE_OPEN_RE = re.compile(rb"^ {0,3}(`{3,})([^\n]*)\n")
FENCE_CLOSE_RE = re.compile(rb"^ {0,3}`{3,}[ \t]*\r?\n")
SHA_RE = re.compile(rb"sha256 `([0-9a-f]{64})`")
HEADING_RE = re.compile(rb"^#{1,6}[ \t]")
NAME_RE = re.compile(rb"^####[ \t]+`([^`\n]+)`")
SOURCE_PREFIX = "来源：".encode("utf-8")
SOURCE_LINE_RE = re.compile(rb"^[ \t]*(?:-[ \t]*)?" + SOURCE_PREFIX)
BACKTICK_RE = re.compile(rb"`([^`\n]+)`")
UNEMBEDDABLE_RE = re.compile(rb"(?m)^ {0,3}`{3,}")
# 小节标题的编号形如 1.1 / 3.30；「### 3.0 随 wails v3 …」这类无版本号的小节不算模块小节。
SECTION_RE = re.compile(rb"^###[ \t]+(\d+\.\d+)[ \t]+(\S.*?)[ \t]*$")
NUMBERED_RE = re.compile(rb"^\d+\.\d+$")
PARENTHESIS = "（".encode("utf-8")
COPYRIGHT_SIGN = "©".encode("utf-8")
# 解码后代表源文件里孤立的 latin-1 字节 0xA9（surrogateescape）；合法 UTF-8 序列里的 0xA9 不会落在这一项。
ESCAPED_LATIN1_COPYRIGHT = b"\xa9".decode("utf-8", "surrogateescape")


@dataclass(frozen=True)
class AllowedDifference:
    """某个正文块与源文件之间已知且被允许的差异。"""

    source_sha256: str
    latin1_copyright_count: int

    def apply(self, source: bytes) -> bytes | None:
        """返回把允许的差异施加到源文件之后的文本；源文件与登记的不一致时返回 None。"""
        if sha256(source) != self.source_sha256:
            return None
        text = source.decode("utf-8", "surrogateescape")
        if text.count(ESCAPED_LATIN1_COPYRIGHT) != self.latin1_copyright_count:
            return None
        rewritten = text.replace(ESCAPED_LATIN1_COPYRIGHT, COPYRIGHT_SIGN.decode("utf-8")).encode("utf-8")
        try:
            rewritten.decode("utf-8")
        except UnicodeDecodeError:
            return None
        return rewritten


# 键为 (模块, 版本, 文件名)，取自正文块所在小节标题（`### <编号> <模块> <版本>`）与块标题里的文件名。
# 只对表里有记录、且源文件与记录完全一致的正文块生效；其余正文块一律按字节严格比对。
ALLOWED_DIFFERENCES: dict[tuple[bytes, bytes, bytes], AllowedDifference] = {
    (
        b"github.com/BurntSushi/freetype-go",
        b"v0.0.0-20160129220410-b763ddbfe298",
        b"ftl.txt",
    ): AllowedDifference(
        source_sha256="f4b133e25df1f86ad3ffea453aa0e613f0474f34778dbbb3e437e7b2724937d8",
        latin1_copyright_count=1,
    ),
    (
        b"github.com/golang/freetype",
        b"v0.0.0-20170609003504-e2365dfdc4a0",
        b"ftl.txt",
    ): AllowedDifference(
        source_sha256="f4b133e25df1f86ad3ffea453aa0e613f0474f34778dbbb3e437e7b2724937d8",
        latin1_copyright_count=1,
    ),
}


VERSION_RE = re.compile(rb"^v?\d[0-9A-Za-z.+-]*$")


def split_module(heading: bytes) -> tuple[bytes, bytes | None]:
    """把「模块 版本」拆成 (模块, 版本)；末项不是版本号时版本为 None。"""
    tokens = heading.split()
    if len(tokens) >= 2 and VERSION_RE.match(tokens[-1]):
        return b" ".join(tokens[:-1]), tokens[-1]
    return heading, None


class ParseError(Exception):
    """许可文件的围栏或声明结构不符合约定。"""


class SourceError(Exception):
    """某个正文块的源文件无法确定，或与声明值对不上。"""


@dataclass
class Block:
    index: int
    line: int
    declared: str
    label: bytes
    name: bytes | None
    section: tuple[bytes, bytes] | None
    preamble: list[bytes]
    start: int
    end: int
    embedded: bytes


def sha256(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def show(data: bytes) -> str:
    return data.decode("utf-8", "replace")


def describe(block: Block) -> str:
    return f"第 {block.line} 行 {show(block.label).strip()}"


def with_newline(line: bytes) -> bytes:
    return line if line.endswith(b"\n") else line + b"\n"


def read_lines(data: bytes) -> list[tuple[int, int]]:
    """返回每行的 (起点, 终点)；最后一行没有换行时终点为数据末尾。"""
    spans: list[tuple[int, int]] = []
    pos = 0
    size = len(data)
    while pos < size:
        newline = data.find(b"\n", pos)
        end = size if newline < 0 else newline + 1
        spans.append((pos, end))
        pos = end
    return spans


def parse_blocks(data: bytes) -> list[Block]:
    """按行扫描围栏，返回全部 ```text 正文块及其声明值。"""
    blocks: list[Block] = []
    spans = read_lines(data)
    size = len(data)
    line_no = 0
    last_section: tuple[bytes, bytes] | None = None
    last_nonblank: bytes | None = None
    preamble: list[bytes] = []

    while line_no < len(spans):
        start, line_end = spans[line_no]
        line = data[start:line_end]
        line_no += 1

        opening = FENCE_OPEN_RE.match(with_newline(line))
        if opening:
            info = opening.group(2).split()
            close_off = None
            close_end = line_end
            close_no = line_no
            while close_end < size:
                next_start, next_end = spans[close_no]
                close_no += 1
                if FENCE_CLOSE_RE.match(with_newline(data[next_start:next_end])):
                    close_off = next_start
                    close_end = next_end
                    break
                close_end = next_end
            if close_off is None:
                raise ParseError(f"第 {line_no} 行的代码围栏没有闭合")

            if info == [b"text"]:
                if last_nonblank is None or SHA_RE.search(last_nonblank) is None:
                    raise ParseError(f"第 {line_no} 行的 ```text 正文块上方没有声明 sha256")
                declared = SHA_RE.search(last_nonblank).group(1).decode("ascii")
                name_match = NAME_RE.match(last_nonblank)
                blocks.append(
                    Block(
                        index=len(blocks) + 1,
                        line=line_no,
                        declared=declared,
                        label=last_nonblank,
                        name=name_match.group(1) if name_match else None,
                        section=last_section,
                        preamble=list(preamble),
                        start=line_end,
                        end=close_off,
                        embedded=data[line_end:close_off],
                    )
                )

            line_no = close_no
            preamble = []
            last_nonblank = data[close_off:close_end]
            continue

        if line.startswith(b"##") and not line.startswith(b"###"):
            preamble = [line]
            last_section = None
        elif HEADING_RE.match(line):
            preamble.append(line)
            if line.startswith(b"###") and not line.startswith(b"####"):
                section_match = SECTION_RE.match(line.rstrip(b"\r\n"))
                last_section = None
                if section_match and NUMBERED_RE.match(section_match.group(1)):
                    module, version = split_module(section_match.group(2))
                    if version is not None:
                        last_section = (module, version)
        else:
            preamble.append(line)
        if line.strip():
            last_nonblank = line

    return blocks


def find_mismatches(blocks: list[Block]) -> list[tuple[Block, str]]:
    return [(block, sha256(block.embedded)) for block in blocks if sha256(block.embedded) != block.declared]


def report_mismatches(mismatches: list[tuple[Block, str]]) -> None:
    for block, actual in mismatches:
        print(f"不一致：{describe(block)}")
        print(f"  声明 sha256 {block.declared}")
        print(f"  重算 sha256 {actual}（嵌入文本 {len(block.embedded)} 字节）")


def allowed_difference(block: Block) -> AllowedDifference | None:
    if block.section is None or block.name is None:
        return None
    module, version = block.section
    return ALLOWED_DIFFERENCES.get((module, version, block.name))


def embeddable(text: bytes) -> bool:
    return UNEMBEDDABLE_RE.search(text) is None


def embed(source: bytes) -> bytes:
    return source if source.endswith(b"\n") else source + b"\n"


def escape_module(module: bytes) -> str:
    """Go 模块缓存目录名：大写字母写成「!小写」。"""
    return "".join("!" + chr(byte).lower() if 65 <= byte <= 90 else chr(byte) for byte in module)


class SourceEnv:
    def __init__(self, repo_root: Path, node_modules: Path) -> None:
        self.repo_root = repo_root
        self.node_modules = node_modules
        self._go: dict[str, Path] = {}
        self._files: dict[Path, dict[bytes, list[Path]]] = {}

    def go(self, key: str) -> Path:
        if key not in self._go:
            try:
                result = subprocess.run(
                    ["go", "env", key], capture_output=True, text=True, check=True
                )
            except (OSError, subprocess.CalledProcessError) as exc:
                raise SourceError(f"无法执行 go env {key}：{exc}") from exc
            value = result.stdout.strip()
            if not value:
                raise SourceError(f"go env {key} 没有输出")
            self._go[key] = Path(value)
        return self._go[key]

    def expand(self, span: bytes) -> Path | None:
        if span.startswith(GOMODCACHE_PREFIX):
            return self.go("GOMODCACHE") / show(span[len(GOMODCACHE_PREFIX) :])
        if span.startswith(GOROOT_PREFIX):
            return self.go("GOROOT") / show(span[len(GOROOT_PREFIX) :])
        if span.startswith(NODE_MODULES_PREFIX):
            return self.node_modules.parent / show(span)
        return None

    def module_files(self, module_dir: Path) -> dict[bytes, list[Path]]:
        if module_dir not in self._files:
            index: dict[bytes, list[Path]] = {}
            for root, dirs, files in os.walk(module_dir):
                dirs[:] = sorted(d for d in dirs if not d.startswith(".") and d not in SKIP_DIRS)
                for name in sorted(files):
                    index.setdefault(name.encode("utf-8", "surrogateescape"), []).append(
                        Path(root) / name
                    )
            self._files[module_dir] = index
        return self._files[module_dir]

    def candidates(self, block: Block) -> list[Path]:
        # 正文块自己的来源行离它最近，从后往前找。
        for line in reversed(block.preamble):
            if not SOURCE_LINE_RE.match(line):
                continue
            for span in BACKTICK_RE.findall(line):
                path = self.expand(span)
                if path is not None:
                    return [path]

        if block.section is None or block.name is None:
            return []
        module, version = block.section
        # Go 模块路径必含「/」；npm 包名只在开头带「/」的 scope 形式（如 @vue/x）里含「/」。
        if b"/" in module.split(None, 1)[0]:
            module_dir = self.go("GOMODCACHE") / (escape_module(module) + "@" + show(version))
            return list(self.module_files(module_dir).get(block.name, []))
        package = re.split(rb"[ \t(" + PARENTHESIS + rb"]", module)[0]
        return [self.node_modules / show(package) / show(block.name)]


def resolve_source(block: Block, env: SourceEnv) -> tuple[Path, bytes]:
    """返回要嵌入的文本及其来源：按字节相等的源文件，或施加已知且被允许的差异之后的源文件。

    允许的差异只在「源文件与 ALLOWED_DIFFERENCES 里登记的摘要、字节数完全一致，且改写后的
    文本正好等于声明值」时生效；否则与没有登记一样，按字节严格比对并抛 SourceError。
    """
    candidates = env.candidates(block)
    if not candidates:
        raise SourceError("无法确定源文件路径（正文块上方没有来源路径，小节标题或文件名也推不出来）")

    allowed = allowed_difference(block)
    matches: list[tuple[Path, bytes]] = []
    details: list[str] = []
    for path in candidates:
        try:
            content = path.read_bytes()
        except OSError as exc:
            details.append(f"  {path}：读不到（{exc.strerror or exc}）")
            continue
        details.append(f"  {path}：源文件 sha256 {sha256(content)}，可嵌入文本 sha256 {sha256(embed(content))}")
        if sha256(embed(content)) == block.declared:
            matches.append((path, embed(content)))
            continue
        if allowed is not None:
            rewritten = allowed.apply(content)
            if rewritten is not None:
                details.append(
                    f"  {path}：已登记的允许差异（latin-1 0xA9 ×{allowed.latin1_copyright_count} → U+00A9），"
                    f"改写后可嵌入文本 sha256 {sha256(embed(rewritten))}"
                )
                if sha256(embed(rewritten)) == block.declared:
                    matches.append((path, embed(rewritten)))

    if len(matches) == 1:
        return matches[0]
    if len(matches) > 1:
        # 摘要相同即内容相同，取最靠前的那个。
        return matches[0]

    message = "本机源文件与声明的 sha256 对不上：\n" + "\n".join(details)
    for path in candidates:
        try:
            content = path.read_bytes()
        except OSError:
            continue
        if not content.endswith(b"\n") and sha256(content) == block.declared:
            message += (
                f"\n  {path} 末尾没有换行，无法逐字节嵌入。声明值等于源文件 sha256；"
                f"嵌入文本（源文件末尾补一个换行）的 sha256 是 {sha256(embed(content))}。"
                "请在块标题旁注明差异并把声明值改为该值，或按文件顶部的说明处理。"
            )
    raise SourceError(message)


def write_atomic(path: Path, data: bytes) -> None:
    mode = stat.S_IMODE(path.stat().st_mode)
    fd, tmp_name = tempfile.mkstemp(dir=path.parent, prefix=f".{path.name}.", suffix=".tmp")
    tmp = Path(tmp_name)
    try:
        with os.fdopen(fd, "wb") as handle:
            handle.write(data)
        os.chmod(tmp, mode)
        os.replace(tmp, path)
    except BaseException:
        tmp.unlink(missing_ok=True)
        raise


def apply_fixes(path: Path, data: bytes, blocks: list[Block], env: SourceEnv) -> int:
    """重写不一致的正文块并落盘，返回实际改写的块数。"""
    edits: list[tuple[int, int, bytes]] = []
    for block, _actual in find_mismatches(blocks):
        try:
            source_path, text = resolve_source(block, env)
        except SourceError as exc:
            print(f"未修复：{describe(block)}\n  {exc}")
            continue
        if not embeddable(text):
            print(f"未修复：{describe(block)}\n  {source_path} 里有以 ``` 开头的行，嵌入后会提前闭合围栏")
            continue
        edits.append((block.start, block.end, text))
        print(f"已重写：{describe(block)}\n  来源 {source_path}（{len(text)} 字节）")

    if not edits:
        return 0
    parts: list[bytes] = []
    cursor = 0
    for start, end, text in edits:
        parts.append(data[cursor:start])
        parts.append(text)
        cursor = end
    parts.append(data[cursor:])
    write_atomic(path, b"".join(parts))
    return len(edits)


def check_sources(blocks: list[Block], env: SourceEnv) -> int:
    failures = 0
    for block in blocks:
        try:
            source_path, text = resolve_source(block, env)
        except SourceError as exc:
            failures += 1
            print(f"源文件对不上：{describe(block)}\n  {exc}")
            continue
        if not embeddable(text):
            failures += 1
            print(f"源文件对不上：{describe(block)}\n  {source_path} 里有以 ``` 开头的行，无法嵌入")
    return failures


def parse_args(argv: list[str] | None) -> argparse.Namespace:
    repo_root = Path(__file__).resolve().parent.parent
    parser = argparse.ArgumentParser(
        description="核验 THIRD_PARTY_LICENSES.md 每个 ```text 正文块的嵌入文本与声明的 sha256 是否一致。"
    )
    parser.add_argument(
        "--file",
        type=Path,
        default=repo_root / LICENSE_FILE,
        help=f"许可文件路径（默认：仓库根目录的 {LICENSE_FILE}）",
    )
    parser.add_argument(
        "--node-modules",
        type=Path,
        default=repo_root / "frontend" / "node_modules",
        help="前端 node_modules 目录（默认：frontend/node_modules）",
    )
    parser.add_argument(
        "--check-sources",
        action="store_true",
        help="另外把每个正文块的声明值与本机源文件比对",
    )
    parser.add_argument(
        "--fix",
        action="store_true",
        help="从本机源文件按字节重写不一致的正文块，然后重新核验",
    )
    return parser.parse_args(argv)


def load(path: Path) -> tuple[bytes, list[Block]]:
    try:
        data = path.read_bytes()
    except OSError as exc:
        raise ParseError(f"无法读取 {path}：{exc.strerror or exc}") from exc
    blocks = parse_blocks(data)
    if not blocks:
        raise ParseError("没有找到任何 ```text 正文块")
    return data, blocks


def main(argv: list[str] | None = None) -> int:
    args = parse_args(argv)
    try:
        data, blocks = load(args.file)
    except ParseError as exc:
        print(f"{args.file}：{exc}", file=sys.stderr)
        return 2

    if args.fix:
        env = SourceEnv(args.file.resolve().parent, args.node_modules)
        rewritten = apply_fixes(args.file, data, blocks, env)
        print(f"--fix：重写了 {rewritten} 个正文块，重新核验 {args.file}")
        try:
            _data, blocks = load(args.file)
        except ParseError as exc:
            print(f"{args.file}：{exc}", file=sys.stderr)
            return 2

    mismatches = find_mismatches(blocks)
    report_mismatches(mismatches)
    print(
        f"{args.file}：{len(blocks)} 个 ```text 正文块，"
        f"{len(blocks) - len(mismatches)} 个与声明的 sha256 一致，{len(mismatches)} 个不一致"
    )

    failed = bool(mismatches)
    if args.check_sources:
        failures = check_sources(blocks, SourceEnv(args.file.resolve().parent, args.node_modules))
        print(f"{args.file}：{len(blocks) - failures} 个正文块的声明值与本机源文件一致，{failures} 个对不上")
        failed = failed or failures > 0
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
