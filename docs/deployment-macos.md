# macOS 部署指南（粘贴单 v1）

> 适用对象：在 Apple Silicon Mac 上使用「粘贴单」的用户。
> 相关文件：[`docs/deployment-windows.md`](./deployment-windows.md)（Windows 指南，通用概念互通）、
> [`.github/workflows/release.yml`](../.github/workflows/release.yml)（发布流水线）。
>
> 产品形态：单个可执行文件（Wails v3 + Vue 3，界面由本机 HTTP 服务提供），
> 数据只存本机，不出单位内网。

## 1. 目标机要求

| 项目 | 要求 |
|---|---|
| 芯片 | Apple Silicon（arm64；发布产物为原生 arm64，Intel Mac 请从源码构建，见 §5） |
| 系统版本 | macOS 12 及以上（构建目标 `MACOSX_DEPLOYMENT_TARGET=12.0`） |
| 网络 | 手机扫码填单要求 Mac 与手机在同一局域网；纯桌面使用可离线 |
| PDF 阅读器 | 建议把「预览」等 PDF 应用设为 `.pdf` 默认程序（打印走系统默认 PDF 程序） |

> macOS 使用系统自带的 WKWebView，无需安装额外运行时（Windows 上的 WebView2 在 macOS 不存在此依赖）。

## 2. 下载与首次打开

1. 打开 Releases 页面：<https://github.com/LuSrackhall/zhan_tie_dan/releases/latest>，
   下载 `zhan-tie-dan-<版本>-macos-arm64.zip`。
2. 解压得到 `zhan-tie-dan`（裸可执行文件，非 `.app` 包），建议放到固定目录，例如
   `~/Applications/ZhanTieDan/`。
3. 发布产物未签名、未公证，从网络下载后带有隔离标记。在「终端」中执行：

   ```bash
   cd ~/Applications/ZhanTieDan
   xattr -dr com.apple.quarantine zhan-tie-dan
   chmod +x zhan-tie-dan
   ./zhan-tie-dan
   ```

   若不走终端而直接双击，Gatekeeper 会拦截未签名程序；在「系统设置 → 隐私与安全性」
   中仍可选择「仍要打开」，但推荐上面的终端方式（可同时控制数据目录位置）。

4. 首次运行 macOS 会询问是否允许程序接受传入网络连接（防火墙）：**选择「允许」**，
   否则手机无法通过局域网打开页面（同 Windows 指南 §5 的扫码说明）。

## 3. 数据目录、备份与恢复

- 与 Windows 不同，macOS 上没有专门的数据目录约定：程序把数据写到**启动时工作目录**
  下的 `data/`（见 `internal/config/config.go`）。因此请固定在同一个目录启动，例如：

  ```bash
  cd ~/Applications/ZhanTieDan && ./zhan-tie-dan
  ```

  数据即为 `~/Applications/ZhanTieDan/data/`：`config.json`（默认端口 6680）、
  `zhan-tie-dan.db`（SQLite，WAL 模式）及 `.db-wal` / `.db-shm` 伴随文件，
  `fonts/`（可选：放入中文字体文件可覆盖系统字体）。
- 可用环境变量 `ZTD_DATA_DIR` 指定任意数据目录，`ZTD_HTTP_PORT` 覆盖端口
  （默认 6680；被占用时自动顺延尝试 10 个端口，6680–6689，实际端口见启动日志）。
- **备份**：退出应用后，复制整个 `data/` 目录即可；**恢复**：退出应用，用备份覆盖
  `data/` 后重新启动。数据库迁移在启动时自动执行，旧数据继续可用。
- 升级 = 退出应用后用新版本替换 `zhan-tie-dan` 可执行文件（数据目录不动）。

## 4. 已知边界

- 未签名、未公证：首次打开需要清除隔离标记或经「隐私与安全性」放行（见 §2）。
- 发布产物仅 arm64；Intel Mac 需按 §5 从源码构建。
- 不提供自动更新与安装包；升级 = 替换可执行文件。
- 手机端打印能力取决于手机系统与打印机环境；桌面端「打印」用系统默认 PDF 程序打开。

## 5. 从源码构建（可选，Intel Mac 亦适用）

一次性准备：

| 依赖 | 版本 | 说明 |
|---|---|---|
| Go | 1.26+（go.mod 声明 1.26.1） | <https://go.dev/dl/> |
| Node.js | 20.19+ 或 22.12+（含 npm，Vite 8 要求） | <https://nodejs.org/> |
| Xcode Command Line Tools | 任意较新版本 | `xcode-select --install`（提供 clang，CGO 编译需要） |
| wails3 CLI | 与 go.mod 中 wails 模块版本一致（当前 v3.0.0） | `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0` |

构建（在仓库根目录执行，产物为 `bin/zhan-tie-dan`）：

```bash
wails3 task build
# 或：scripts/build.sh
```

首次构建会 `npm ci` 拉取前端依赖并构建前端产物（经 go:embed 打进二进制）。
