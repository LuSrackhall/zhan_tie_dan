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

## 文档

- [Windows 构建与部署指南](docs/deployment-windows.md)
- [macOS 部署指南](docs/deployment-macos.md)
- [验收清单](docs/acceptance-checklist.md)

## 发布

推送 `v*` tag 后，GitHub Actions（[`.github/workflows/release.yml`](.github/workflows/release.yml)）
自动在 Windows/macOS 构建并创建 GitHub Release；手动触发（workflow_dispatch）只产出
Actions artifacts，用于验证构建。
