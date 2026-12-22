# macOS 部署指南（凭证助手 v1）

> 适用对象：在 Apple Silicon Mac 上使用「凭证助手」的用户。
> 相关文件：[`docs/deployment-windows.md`](./deployment-windows.md)（Windows 指南，通用概念互通）、
> [`.github/workflows/release.yml`](../.github/workflows/release.yml)（发布流水线）。
>
> 产品形态：标准 macOS 应用包（`.app`，Wails v3 + Vue 3，界面由本机 HTTP 服务提供），
> 数据只存本机，不出单位内网。

## 1. 目标机要求

| 项目 | 要求 |
|---|---|
| 芯片 | Apple Silicon（arm64；发布产物为原生 arm64，Intel Mac 请从源码构建，见 §6） |
| 系统版本 | macOS 12 及以上（构建目标 `MACOSX_DEPLOYMENT_TARGET=12.0`） |
| 网络 | 手机扫码填单要求 Mac 与手机在同一局域网；纯桌面使用可离线 |
| PDF 阅读器 | 建议把「预览」等 PDF 应用设为 `.pdf` 默认程序（打印走系统默认 PDF 程序） |

> macOS 使用系统自带的 WKWebView，无需安装额外运行时（Windows 上的 WebView2 在 macOS 不存在此依赖）。

## 2. 下载与首次打开

1. 打开 Releases 页面：<https://github.com/LuSrackhall/zhan_tie_dan/releases/latest>，
   下载 `zhan-tie-dan-<版本>-macos-arm64.zip`。
2. 解压得到 `zhan-tie-dan.app`（macOS 应用包），建议拖入「应用程序」文件夹或放到
   `~/Applications/`。
3. 发布产物仅做 ad-hoc 签名（codesign）、未做开发者签名与公证，从网络下载后带有
   隔离标记。首次打开可在「终端」中执行：

   ```bash
   xattr -dr com.apple.quarantine zhan-tie-dan.app
   open zhan-tie-dan.app
   ```

   也可以双击 `zhan-tie-dan.app`，在 Gatekeeper 提示中按「系统设置 → 隐私与安全性」
   的「仍要打开」放行。

4. 首次运行 macOS 会询问是否允许程序接受传入网络连接（防火墙）：**选择「允许」**，
   否则手机无法通过局域网打开页面（同 Windows 指南 §5 的扫码说明）。若曾误点
   「拒绝」，按 §3 的步骤恢复。
5. 程序为托盘常驻：关闭主窗口只是隐藏到菜单栏的托盘图标，本机 HTTP 服务与手机扫码
   保持可用；单击托盘图标可切换窗口显隐，托盘菜单有「打开主窗口」与「退出」，要
   完全退出请用托盘菜单「退出」。

## 3. 让手机连得上这台 Mac（扫码排障）

手机扫码打不开（或「手机扫码」页提示二维码地址不可达）时，按以下顺序排查：

1. **首次启动的防火墙询问必须点「允许」**：macOS 应用防火墙在程序第一次监听
   端口时弹窗询问是否允许接受传入网络连接；选择「拒绝」后，手机将无法访问
   `http://<Mac 局域网 IP>:<端口>/m`。
2. **曾拒绝过时的恢复方式**：打开「系统设置 → 网络 → 防火墙 → 选项」，在列表中
   找到 `zhan-tie-dan` 并改为「允许传入连接」；若找不到条目，先删除旧条目，再
   重启应用并在弹窗中选择「允许」。若应用是经「终端」启动的，防火墙规则可能
   归属终端程序（Terminal / iTerm），需允许相应终端接受传入连接。
3. **确认手机与 Mac 在同一局域网**：都连接同一个 Wi-Fi；访客网络、开启了
   「AP 隔离 / 客户端隔离」的路由器会阻断设备互访，需改用普通 Wi-Fi 或关闭隔离。
4. **刷新二维码，依次尝试备选地址**：本机存在多块网卡（虚拟机网桥、VPN 等）时，
   「手机扫码」页会列出全部候选地址；二维码默认使用物理网卡（默认路由出口）
   地址，若手机仍打不开，可把下方备选地址逐个粘贴到手机浏览器尝试。

> v0.1.1 起二维码只使用物理网卡地址，虚拟机/Docker 网桥（如 `bridge100`、
> `bridge101`）与 VPN 接口（`utun*` 等）的地址不会再出现在候选列表里。
> 仍无法访问时，可在手机浏览器直接访问 `http://<Mac 局域网 IP>:<端口>/m`，
> 并核对启动日志中的端口（默认 6680；桌面模式为固定端口，被占用时只监听本机
> 回环临时端口并在界面显示「端口被占用」横幅）。

## 4. 数据目录、备份与恢复

- macOS 的默认数据目录为 `~/Library/Application Support/ZhanTieDan/data`
  （`os.UserConfigDir()/ZhanTieDan/data`，见 `internal/config/config.go`）：`config.json`
  （默认端口 6680）、`zhan-tie-dan.db`（SQLite，WAL 模式）及 `.db-wal` / `.db-shm`
  伴随文件、`fonts/`（可选：放入中文字体文件可覆盖系统字体）。
- 旧版（v0.7.4 及更早）从启动目录的 `data/` 读数据。升级为 `.app` 后如列表为空，
  在「数据安全 → 更换数据目录」选择原来的 `data/` 目录并重启即可继续使用旧数据。
- **v0.7.6 补充 3 最终模型：全局唯一客户端 + 每工作目录业务服务**：同一用户同一时刻只有
  1 个客户端进程、1 个主窗口（固定 SingleInstance `com.lusrackhall.zhantiedan.client`）；再次启动
  只恢复并置前已有窗口。每个已绑定工作目录 = 自己一套独立业务服务（自己的数据目录、DB、
  config、HTTP 服务），各自监听该目录 `config.json` 的 `http.port`。顶栏 `.workdir-switcher`
  同窗口切换工作目录（`GET /api/workdirs` / `POST /api/workdirs/switch` 的 `desktop_url`），
  不新窗口、不新进程、不重启。端口冲突/不一致持续显示 `.port-error-banner[role=alert]`
  （`port_in_use` / `port_conflict_workdir` / `restart_required` / `error`），提供
  `.port-error-retry`、`.port-error-change-port`、`.port-error-restart-service`；数据安全页
  网络设置「重启此工作目录业务服务」`.network-restart-service`。启动第一入口是主窗口内
  「选择工作目录」页（`.workdir-chooser`：`.chooser-head` 页头、`.workdir-default-card` 默认
  工作目录主卡片（`#enter-default`「进入默认工作目录」）、`.workdir-section` 的「全部工作目录」
  卡片列表（`.workdir-item`、`.workdir-open`「进入」、`.workdir-state` 中文 pill、`.workdir-current`
  徽标）、`.workdir-empty` 空状态、`.data-dir-setup` 新建面板（`#setup-cancel` 取消））；无绑定走
  `.data-dir-setup` 绑定页；顶栏 `.workdir-switcher` 菜单底部「返回工作目录选择页」
  `.workdir-switcher-chooser` 可回选择页；数据安全页 `.workdir-manager` 保留新建/重命名/设默认/移除；
  注册表 `os.UserConfigDir()/ZhanTieDan/data-dirs.json` v2。
- **v0.7.8 新建工作目录自动分配端口**：新建/添加工作目录时先看该目录 config 的 `http.port`
  是否被其它工作目录占用且可试绑；否则从 6680 起向上找第一个不在 used、可 `netbind.ListenExact`
  试绑的端口，只改该目录 `config.json` 的 `http.port` 并启动（原运行中目录不受影响）；全范围
  无可用端口 → 该目录 `error_code=no_free_port`。`port_conflict_workdir` 横幅的
  `.port-error-auto-port`「自动分配端口」按钮（`POST /api/workdirs/auto-port`）与数据安全页
  `.workdir-auto-port` 可一键修复。
- 可用环境变量 `ZTD_DATA_DIR` 指定任意数据目录，`ZTD_HTTP_PORT` 覆盖端口
  （默认 6680；每个工作目录业务服务固定用该目录配置端口，被占用时不回落、显示
  `port_in_use` 错误并可在「数据安全 → 网络设置」改；headless 模式保留 10 个端口顺延，
  实际端口见启动日志）。
- **备份**：退出应用后，复制整个数据目录即可；**恢复**：退出应用，用备份覆盖
  数据目录后重新启动。数据库迁移在启动时自动执行，旧数据继续可用。
- 升级 = 退出应用后用新版本替换 `zhan-tie-dan.app`（数据目录不动）。

## 5. 已知边界

- 仅 ad-hoc 签名、未公证：首次打开需要清除隔离标记或经「隐私与安全性」放行
  （见 §2）。
- 发布产物仅 arm64；Intel Mac 需按 §6 从源码构建。
- 不提供自动更新与安装包；升级 = 替换 `zhan-tie-dan.app` 应用包。
- 手机端打印能力取决于手机系统与打印机环境；桌面端「打印」用系统默认 PDF 程序打开。

## 6. 从源码构建（可选，Intel Mac 亦适用）

一次性准备：

| 依赖 | 版本 | 说明 |
|---|---|---|
| Go | 1.26+（go.mod 声明 1.26.1） | <https://go.dev/dl/> |
| Node.js | 20.19+ 或 22.12+（含 npm，Vite 8 要求） | <https://nodejs.org/> |
| Xcode Command Line Tools | 任意较新版本 | `xcode-select --install`（提供 clang，CGO 编译需要） |
| wails3 CLI | 与 go.mod 中 wails 模块版本一致（当前 v3.0.0） | `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0` |

构建（在仓库根目录执行）：

```bash
wails3 task build            # 开发用可执行文件：bin/zhan-tie-dan
wails3 task darwin:package   # macOS 应用包：bin/zhan-tie-dan.app
# 或：scripts/build.sh
```

首次构建会 `npm ci` 拉取前端依赖并构建前端产物（经 go:embed 打进二进制）。
