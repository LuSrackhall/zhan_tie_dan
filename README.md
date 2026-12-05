# 粘贴单（ZhanTieDan）

单位内部使用的原始凭证粘贴单工具：桌面端生成、预览、打印 A4 横版粘贴单，
手机扫码即可填单/下载 PDF，所有数据只存本机、不出内网，单文件绿色免安装。

- 桌面端（Windows 为主，macOS 可用）：新建粘贴单、生成 PDF、打印或另存；
- 手机端：与电脑同一局域网时扫码打开网页填单，无需安装 App；
- 存储：SQLite 本地数据库，PDF 按记录实时重新生成。

## 下载

从 [GitHub Releases](https://github.com/LuSrackhall/zhan_tie_dan/releases/latest) 下载对应平台的 zip，
解压即用（未做代码签名，首次打开的提示与走法见部署文档）：

- Windows 10/11（x64）：`zhan-tie-dan-<版本>-windows-amd64.zip`
- macOS（Apple Silicon）：`zhan-tie-dan-<版本>-macos-arm64.zip`

## 构建

```bash
wails3 task build        # 产物在 bin/；Windows 也可用 scripts/build-windows.ps1
```

依赖：Go 1.26+、Node.js 20.19+（Vite 8 要求）、gcc（Windows，CGO）或 Xcode Command
Line Tools（macOS）、wails3 CLI（与 go.mod 中 wails 版本一致，当前 v3.0.0）。

发布前冒烟：`cd frontend && npm run smoke:headless`（无头 Chromium 回归预览渲染、
窗口 resize 复渲染与旧 WebKit 缺失 API 模拟；运行依赖见
[验收清单](docs/acceptance-checklist.md) 的 H 节）。

## 前端第三方库

- PDF 渲染使用 [pdf.js](https://mozilla.github.io/pdf.js/)（npm 包 `pdfjs-dist`
  6.5.438，Apache License 2.0）：桌面预览（/app）与手机预览（/m）共用同一
  依赖版本，由 Vite 打包进单二进制，不引入 CDN、保持离线可用。升级时改
  `frontend/package.json` 并跑一遍两端 PDF 预览回归。

## 文档

- [Windows 构建与部署指南](docs/deployment-windows.md)
- [macOS 部署指南](docs/deployment-macos.md)
- [验收清单](docs/acceptance-checklist.md)

## 发布

推送 `v*` tag 后，GitHub Actions（[`.github/workflows/release.yml`](.github/workflows/release.yml)）
自动在 Windows/macOS 构建并创建 GitHub Release；手动触发（workflow_dispatch）只产出
Actions artifacts，用于验证构建。

Release 创建后，在 macOS 开发机执行发版核验（下载双平台资产 → zip 结构与
二进制大小校验 → macOS 包内二进制 `codesign --verify --strict`），输出可
直接粘贴进验收记录的结论：

```bash
scripts/verify-release.sh v0.3.1   # 换成当前发版 tag
```

PR 与 main 的持续集成由 [`.github/workflows/ci.yml`](.github/workflows/ci.yml) 负责：
PR 与合入 main 时自动跑五个 job——Linux 上的 `go vet` / `go test`、前端构建
（`vue-tsc` + Vite）、两个 headless 冒烟（Linux 与 Windows 各一，与本地
`npm run smoke:headless` 同一脚本：真实启动 `-headless` 服务并在无头 Chromium
里回归两端口预览），以及 Windows 构建（`wails3 task build`，产物留作 Actions
artifact 排障，不创建 Release）。仅改文档（`docs/**`、根目录 `*.md`）不触发；
发版构建仍由 `v*` tag 单独触发 release.yml，两者互不影响。
