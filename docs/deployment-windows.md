# Windows 构建与部署指南（凭证助手 v1）

> 适用对象：在 Windows 电脑上构建、部署和维护「凭证助手」客户端的人员。
> 相关文件：[`scripts/build-windows.ps1`](../scripts/build-windows.ps1)（构建脚本）、
> [`docs/acceptance-checklist.md`](./acceptance-checklist.md)（验收清单）。
>
> 产品形态：单文件 exe（Wails v3 + Vue 3，界面与业务由本机 HTTP 服务提供），
> 数据只存本机，不出单位内网。

## 1. 目标机要求

| 项目 | 要求 |
|---|---|
| 操作系统 | Windows 10 1809+ 或 Windows 11，64 位 |
| WebView2 运行时 | 必需（Windows 11 与较新的 Windows 10 通常已自带；缺失时见 §4） |
| 网络 | 手机扫码填单要求电脑与手机在同一局域网；纯桌面使用可离线 |
| PDF 阅读器 | 建议安装并在系统中设为 `.pdf` 默认程序（打印走系统默认 PDF 程序，见 §6） |
| 磁盘 | exe 约几十 MB；数据目录随粘贴单数量增长（每张记录在数据库里仅占几 KB） |

> 程序无需管理员权限运行，数据写入当前用户目录（`%LOCALAPPDATA%`），
> 因此不建议放到 `C:\Program Files`（升级替换 exe 时需要管理员权限）。

## 2. 在 Windows 上构建 exe

> Windows 目标必须在 Windows 本机构建（需要 Windows 工具链），不支持在 macOS/Linux 交叉编译。

### 2.1 一次性准备

| 依赖 | 版本 | 安装方式 |
|---|---|---|
| Go | 1.26+（go.mod 声明 1.26.1） | <https://go.dev/dl/> |
| Node.js | 20.19+ 或 22.12+（含 npm，Vite 8 要求） | <https://nodejs.org/> |
| gcc | 任意可用版本 | MSYS2（<https://www.msys2.org/>）或 w64devkit；把 `gcc` 加入 PATH |
| wails3 CLI | 与 go.mod 中 wails 版本一致（v3.0.0） | 构建脚本会在缺失时自动 `go install`；也可手动执行 `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0` |
| WebView2 运行时 | Evergreen | 仅运行需要，构建不需要；见 §4 |

`gcc` 是必需的：`build/windows/Taskfile.yml` 以 `CGO_ENABLED=1` 编译。

### 2.2 一条命令构建

在仓库根目录执行（PowerShell）：

```powershell
powershell -ExecutionPolicy Bypass -File scripts/build-windows.ps1
```

脚本依次完成：

1. 逐项检查 Go / Node / gcc / wails3（缺 wails3 时按 go.mod 版本自动 `go install`）；
2. 运行 `wails3 task build`（Windows 上即 `windows:build`）：
   `go mod tidy` → `npm ci`（首次）→ `npm run build`（前端产物经 go:embed 打进二进制）→
   `go build -tags production -trimpath -ldflags "-w -s -H windowsgui"`；
3. 输出产物的路径、大小与 SHA256；
4. 可选冒烟测试（`-SmokeTest`）：以 `-headless` 启动产物并请求手机入口 `/m/`，
   验证 exe 可运行后自动退出。

产物：`bin/zhan-tie-dan.exe`（单文件，绿色免安装）。

常用参数：

```powershell
# 构建后做冒烟测试（推荐在构建机上执行一次）
powershell -ExecutionPolicy Bypass -File scripts/build-windows.ps1 -SmokeTest

# 开发版（不带 production 优化，便于排查）
powershell -ExecutionPolicy Bypass -File scripts/build-windows.ps1 -Dev

# 自定义产物路径（不含 .exe）
powershell -ExecutionPolicy Bypass -File scripts/build-windows.ps1 -Output bin/zhan-tie-dan-dev
```

说明：

- 首次构建需要联网（`go mod tidy` 拉 Go 依赖、`npm ci` 拉前端依赖）；之后可离线重复构建。
- 前端已构建且源码未变化时，Taskfile 的 `sources/generates` 缓存会跳过重复 `npm run build`。

### 2.3 构建常见问题

| 现象 | 处理 |
|---|---|
| 提示未找到 gcc | 安装 MSYS2/w64devkit，并把 `gcc.exe` 所在目录加入 PATH 后重开终端 |
| `go install ...wails3` 失败 | 检查网络与 GOPROXY；或手动安装后把 `%GOPATH%\bin` 加入 PATH 再运行脚本 |
| `npm ci` 失败 | 检查 Node 版本（20.19+ 或 22.12+）与网络；必要时删掉 `frontend\node_modules` 重试 |
| 构建成功但运行报缺 WebView2 | 见 §4 安装运行时 |

## 3. 安装与首次启动

### 3.1 从 GitHub Releases 下载绿色版（免构建）

维护者向仓库推送 `v*` tag 后，GitHub Actions（[`.github/workflows/release.yml`](../.github/workflows/release.yml)）
会自动在 Windows/macOS 构建并把产物发布到 Releases 页面；目标机用户无需自己构建。

1. 打开 Releases 页面：<https://github.com/LuSrackhall/zhan_tie_dan/releases/latest>，
   下载 `zhan-tie-dan-<版本>-windows-amd64.zip`。
2. 解压得到 `zhan-tie-dan.exe`（单文件绿色版）。建议放到当前用户目录，例如
   `%LOCALAPPDATA%\Programs\ZhanTieDan\zhan-tie-dan.exe`。
3. 双击运行即可；首次启动的防火墙、数据目录与排查说明同 3.2 的步骤 2–4。

说明：

- 目标机仍需 WebView2 运行时（§4）。
- Release 版 exe 未做代码签名，首次运行会出现 SmartScreen 提示，走法见 §11。
- 维护者需要手动验证构建时，可在 GitHub Actions 的 Release workflow 页面用
  `workflow_dispatch` 触发（版本号默认 `dev`，不创建 Release），从该次运行的
  artifacts 下载 zip。

### 3.2 手动部署与首次启动

1. 把 `zhan-tie-dan.exe` 复制到目标电脑，建议放在当前用户目录，例如
   `%LOCALAPPDATA%\Programs\ZhanTieDan\zhan-tie-dan.exe`（双击即可运行，无需安装）。
2. 首次启动时 Windows 防火墙会弹窗询问网络访问：**勾选「专用网络」并允许**，
   否则手机无法通过局域网打开页面（见 §5）。仅在桌面打印使用可不放开。
3. v0.7.6 起全新安装首次启动先显示「绑定数据目录」引导，选定目录后才创建数据；绑定后（或老用户自动认领）数据目录的默认位置为 `%LOCALAPPDATA%\ZhanTieDan\`：

   | 文件 | 说明 |
   |---|---|
   | `config.json` | 运行配置（目前只有 `http.port`），首次启动自动写入默认值 |
   | `zhan-tie-dan.db` | SQLite 数据库：粘贴单记录的唯一事实来源（WAL 模式） |
   | `zhan-tie-dan.db-wal` / `.db-shm` | SQLite 运行期伴随文件，**不要单独删除或拷贝** |
   | `fonts\` | 可选：目录不存在时手动创建，放入中文字体文件（.ttf/.ttc/.otf）可覆盖系统字体（见 §11） |

   PDF 文件不落盘：每次查看/打印都按数据库记录实时重新生成，数据库在数据就在。

4. 排查启动问题时，可用无窗口模式运行并查看日志（配置路径、端口、字体、
   服务地址都会打印；Windows 图形界面程序的控制台输出建议重定向到文件）：

   ```powershell
   .\zhan-tie-dan.exe -headless 2> ztd.log
   ```

5. 程序为托盘常驻：关闭主窗口只是隐藏到通知区域的托盘图标，本机 HTTP 服务与手机
   扫码保持可用；单击托盘图标可切换窗口显隐，托盘菜单有「打开主窗口」与「退出」，
   要完全退出请用托盘菜单「退出」。

## 4. WebView2 运行时

程序窗口基于 WebView2。Windows 11 与较新的 Windows 10 已预装 Evergreen 运行时；
若缺失，启动时窗口打不开或提示缺少 WebView2。

检测（构建脚本也会自动检查并告警）：注册表以下任一位置存在且 `pv` 有版本号即已安装：

- `HKLM:\SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
- `HKLM:\SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
- `HKCU:\SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`

安装方式（任选一）：

```powershell
# 方式一：winget（需要联网）
winget install --id Microsoft.EdgeWebView2Runtime
```

- 方式二：微软官方 Evergreen Bootstrapper（在线安装器）：
  <https://go.microsoft.com/fwlink/p/?LinkId=2124703>
- 方式三：离线部署时，到微软 WebView2 下载页获取 **Evergreen Standalone Installer（x64）**
  拷贝到目标机安装。

## 5. 局域网与手机扫码

- 桌面端页面提供「手机扫码」入口，二维码指向 `http://<本机局域网IP>:<端口>/m`。
  手机与电脑连同一个局域网（同一路由器/Wi-Fi）后扫码即可打开，无需安装 App。
- **防火墙**：首次运行选择「允许访问」即可。错过弹窗时，以管理员身份执行：

  ```powershell
  New-NetFirewallRule -DisplayName "凭证助手（ZhanTieDan）" -Direction Inbound `
    -Protocol TCP -LocalPort 6680 -Action Allow -Profile Private
  ```

  若改过端口（§10 配置），把 `6680` 换成实际端口。
- **端口**：桌面模式固定监听 `0.0.0.0:6680`（范围 1024–65535）；端口被占用时
  不再静默顺延，而是仅监听 `127.0.0.1` 临时回环端口并在界面显示「端口被占用」
  或「程序已在运行」横幅，此时手机扫码/二维码不可用（`GET /api/qrcode.png`
  返回 503 `port_conflict`）。可在「数据安全 → 网络设置」或手机填单海报页修改
  端口（需重启生效）。headless 测试模式保留 10 个端口顺延，实际端口看启动日志。
- **多网卡/多地址**：电脑有多个局域网地址（有线 + Wi-Fi + VPN）时，桌面端会提示多个候选地址，
  请确认手机所在网段与首选地址一致；扫码打不开时先试列表中的其他地址。
- **IP 变化**：重启应用，或在二维码卡片上点「刷新二维码」，即按当前 IP 重新生成。
- **云端跳转二维码（v0.7.15）**：先在「数据安全 → 网络设置 → 云端跳转服务地址」填你自己部署的
  Cloudflare Worker 域名（`http.cloud_redirect_base_url`，默认空；不填不能开启），再打开「使用云端跳转二维码」
  开关（每工作目录独立，默认关）：二维码为固定链接 `https://<worker>/r/<token>`
  （Cloudflare Worker 302 到当前 `http://<ip>:<port>/m`）；App 在启动 / LAN IP 变化 / 端口变化时
  上报当前 LAN 地址（30 分钟心跳）。电脑需联网；上报失败界面有状态提示。Worker 部署见
  `cloud/redirect-worker/README.md`（`*.workers.dev` 在中国大陆常被 DNS 污染，请绑自定义域）。
- **找不到局域网 IP**（未联网/只有回环地址）时，二维码接口返回 503 `lan_unavailable`，
  桌面端显示明确提示；连接局域网后刷新即可。

## 6. 打印

- 桌面端预览页的「打印」会把当前 PDF 写入临时目录，并用**系统默认 .pdf 程序**打开，
  在阅读器里选择打印机、份数与纸张即可。请先把常用 PDF 阅读器设为默认程序。
- 打印设置选择 **A4 横向、实际大小（100%，不要选「适合页面」缩放）**，否则版式会偏移。
- 「另存 PDF」走保存对话框，可把 PDF 存到任意位置。
- 手机端：预览页可下载 PDF、导出 A4 图片（PNG），或在手机系统支持时直接打印；
  手机打印依赖手机与打印机的连接方式（如无线打印）。

## 7. 数据、备份与恢复

数据全部在数据目录 `%LOCALAPPDATA%\ZhanTieDan\`（可用环境变量 `ZTD_DATA_DIR` 覆盖）。

> v0.7.6 补充 3 最终模型：全局唯一客户端（单进程单窗口，固定 SingleInstance
> `com.lusrackhall.zhantiedan.client`）+ 每工作目录一套业务服务（每个已绑定工作目录各有自己的
> 数据目录、config、HTTP 服务与端口）。顶栏 `.workdir-switcher` 同窗口切换工作目录
> （`GET /api/workdirs` / `POST /api/workdirs/switch` 的 `desktop_url`），不新窗口、不新进程、
> 不重启。端口冲突/不一致持续显示 `.port-error-banner[role=alert]`（`port_in_use` /
> `port_conflict_workdir` / `restart_required` / `error`）并带 `.port-error-retry` /
> `.port-error-change-port` / `.port-error-restart-service`；数据安全页网络设置
> `.network-restart-service`「重启此工作目录业务服务」。启动第一入口为主窗口内
> 「选择工作目录」页（`.workdir-chooser`：`.chooser-head` 页头、`.workdir-default-card` 默认
> 工作目录主卡片、`.workdir-section`「全部工作目录」卡片列表、`.workdir-empty` 空状态、
> `.data-dir-setup` 新建面板）；无绑定走 `.data-dir-setup` 绑定页；顶栏 `.workdir-switcher`
> 菜单底部「返回工作目录选择页」`.workdir-switcher-chooser` 可回选择页；
> 数据安全页 `.workdir-manager` 保留新建/重命名/设默认/移除；注册表
> `os.UserConfigDir()\ZhanTieDan\data-dirs.json` v2（旧 `zhan-tie-dan.data-dir` 指针为默认项）。
> `-headless` 保持单目录单服务；桌面 `--data-dir` 不再开新进程。

**v0.7.8 新建工作目录自动分配端口**：新建/添加工作目录时先看该目录 config 的 `http.port` 是否被
其它工作目录占用且可试绑；否则从 6680 起向上找第一个不在 used、可 `netbind.ListenExact` 试绑的
端口，只改该目录 `config.json` 的 `http.port` 并启动（原运行中目录不受影响）；全范围无可用端口 →
该目录 `error_code=no_free_port`。`port_conflict_workdir` 横幅的 `.port-error-auto-port`
「自动分配端口」按钮（`POST /api/workdirs/auto-port`）与数据安全页 `.workdir-auto-port` 可一键修复。

**备份（建议每周/每月一次）**：

1. 退出应用（确保窗口关闭、进程结束，让 WAL 正常落盘）；
2. 复制整个数据目录到 U 盘/移动硬盘/网盘；
3. 完成。建议保留多个日期版本。

也可以在应用运行中复制，但必须先同时复制 `.db`、`.db-wal`、`.db-shm` 三个文件
（或用备份工具做目录快照）；为简单稳妥，推荐退出应用后整体复制。

**恢复 / 迁移到新电脑**：

1. 退出应用；
2. 用备份目录覆盖 `%LOCALAPPDATA%\ZhanTieDan\`（新电脑首次运行后可先退出再覆盖）；
3. 重新启动应用，列表应与备份时一致。

**断电/崩溃**：SQLite WAL 会在下次启动自动恢复，已提交的记录不丢失。

## 8. 开机自启（可选）

财务室常开电脑可设置登录后自动启动：

1. `Win + R` 打开运行框，输入 `shell:startup` 回车，打开当前用户的启动文件夹；
2. 右键 → 新建 → 快捷方式，目标选择 `zhan-tie-dan.exe` 的完整路径；
3. 完成后可注销/重启验证一次。

> 如需延迟启动或以服务方式运行，可改用「任务计划程序」创建登录时触发的任务。

## 9. 升级

1. 先备份数据目录（§7）；
2. 退出应用；
3. 用新版本的 `zhan-tie-dan.exe` 覆盖旧文件（数据目录不动）；
4. 启动应用。数据库迁移在启动时自动执行，旧数据继续可用。

回滚：换回旧 exe。若新版已写入过数据，旧版可能读不了新库，回滚时请一并恢复升级前的备份。

## 10. 配置

- 配置文件：`%LOCALAPPDATA%\ZhanTieDan\config.json`，目前只有一项：

  ```json
  {
    "http": { "port": 6680 }
  }
  ```

  修改后需「重启此工作目录业务服务」生效；也可在应用「数据安全 → 网络设置」或手机填单海报页修改
  （保存前会提示已打印的二维码海报将失效，保存后点「重启此工作目录业务服务」）。
  开启「使用云端跳转二维码」后 http 段还会保存 `cloud_redirect`（bool）、`cloud_token`（string，
  首次开启时自动生成，26 位小写 base32）与 `cloud_redirect_base_url`（string，自建 Worker 域名；
  默认空，不填不能开启；每工作目录独立）。
- 环境变量（优先级高于配置文件）：`ZTD_HTTP_PORT`（端口）、`ZTD_DATA_DIR`（数据目录）。
  `ZTD_HTTP_PORT` 生效时界面显示来源为环境变量，端口只读、不可在界面修改。
- 管理类接口只接受本机回环访问；手机端只能使用填单/预览相关接口。

## 11. 故障排查

| 现象 | 可能原因 | 处理 |
|---|---|---|
| 双击无窗口 / 提示缺少 WebView2 | 未安装运行时 | 按 §4 安装后重启应用 |
| 手机扫码打不开页面 | 防火墙未放行 / 不在同一网段 / 选错候选 IP | 按 §5 放行端口；确认同一 Wi-Fi；试二维码卡片列出的其他地址 |
| 手机扫码后提示服务 503 `lan_unavailable` | 电脑没有局域网 IP | 连接局域网后点「刷新二维码」 |
| 端口被占用 | 其他程序占用 6680 | 该工作目录业务服务不启动（state=port_in_use，不回落），主窗口 `.port-error-banner` 显示错误与处理指引（关程序/换端口/重试）；其它工作目录照常；`/api/qrcode.png` 503 `port_conflict`。改端口后点「重启此工作目录业务服务」 |
| 打印没反应 | 未设置默认 PDF 程序 / 无打印机 | 设置默认阅读器；在阅读器打印对话框里选择打印机 |
| 打印版式偏移 | 阅读器做了页面缩放 | 打印时选「实际大小 / 100%」、A4 横向 |
| PDF 中文乱码或缺字 | 系统缺中文字体 | 把中文字体文件放进 `%LOCALAPPDATA%\ZhanTieDan\fonts\`（优先于系统字体，目录需手动创建）后重启；或用 `ZTD_PDF_FONT` 环境变量直接指向字体文件 |
| 首次运行被 SmartScreen 拦截 | exe 未做代码签名 | 点「更多信息 → 仍要运行」；这是 v1 的已知限制 |

## 12. 已知边界（v1）

- exe 未签名，首次运行会被 SmartScreen 提示（见 §11）。
- 单机应用：无账号/权限体系，无外网访问，数据不出内网；同一时间建议只运行一个实例。
- 不提供自动更新与安装包；升级 = 替换 exe（§9）。
- 手机端打印能力取决于手机系统与打印机环境。
