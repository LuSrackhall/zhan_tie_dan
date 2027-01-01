# 凭证助手（ZhanTieDan）

单位内部使用的原始凭证粘贴单工具：桌面端按模板生成、预览、打印 A4 横版粘贴单，
手机扫码即可填单/下载 PDF，所有数据只存本机、不出内网，单文件绿色免安装。

- 模板：内置 8 个模板——简明粘贴单与标准粘贴单，各有「经办人+证明人」与「报销人」
  两种签名变体（默认「简明粘贴单（经办人+证明人）」），另有 4 个带「收款方」填写项
  字段的对应模板（收款方印在顶部日期行，不是签字栏）；顶栏切换「当前模板」只影响之后
  新建的粘贴单，已建的单子永远按自己的模板打印；字段印在纸上的名称可在「模板设置」里
  按模板修改，预印颜色可全局调整（默认 `#3F7F6E`，只作用于框线、栏名等预印元素，
  录入内容保持黑色）；模板设置页每个模板卡片有「预览」按钮，可看无数据空白版式大图；
  有效单行有「换样式」按钮，可在字段集合完全相同的模板间切换版式（如简明 ↔ 标准，
  字段值原样保留，二次确认）；模板设置页可按模板调整四边边距（mm，默认=现状）；
- 桌面端（Windows 为主，macOS 可用）：新建粘贴单、生成 PDF、打印或另存；
- 桌面端窗口默认最大化，各页面在宽屏下铺满窗口（左右 24px 边距）；顶栏仅「粘贴单列表 /
  模板设置 / 数据安全」三个页签，「新建粘贴单」「手机填单」位于列表页工具栏；
- 托盘常驻：关闭主窗口只隐藏到系统托盘（macOS 菜单栏 / Windows 通知区域），本机 HTTP
  服务继续运行，手机扫码不受影响；托盘菜单有「打开主窗口」与「退出」，单击托盘图标切换
  窗口显隐；退出请使用托盘菜单的「退出」；
- 版本号：构建时从 git tag 注入（开发构建显示 `dev`），在顶栏小字、窗口标题、数据安全页
  「数据概况」与导出备份 `manifest.json` 的 `app_version` 中可见；
- 手机端：与电脑同一局域网时扫码打开网页填单，无需安装 App；手机页不能选模板，
  建单跟随电脑端设定的当前模板；
- 网络与端口：桌面端固定监听配置端口（默认 6680，范围 1024–65535），端口被占用时
  不再静默顺延，而是仅监听本机回环临时端口并在界面明确提示（扫码入口不可用）；
  端口可在「数据安全 → 网络设置」或手机填单海报页修改，修改需确认且重启后生效；
- 云端跳转二维码（v0.7.15）：手机扫码页与「数据安全 → 网络设置」的「使用云端跳转二维码」
  开关（每工作目录独立，默认关）开启后，二维码为固定链接 `https://<worker>/r/<token>`，
  App 在启动 / LAN IP 变化 / 端口变化时上报当前 LAN 地址并心跳保活，Worker 302 到
  `http://<ip>:<port>/m`；电脑需联网，上报失败有状态提示；关闭时与原 IP URL 完全一致；
  **使用时需先在「云端跳转服务地址」填你自己部署的 Cloudflare Worker 域名**
  （`http.cloud_redirect_base_url`，默认空；不填不能开启，见 `cloud/redirect-worker/README.md`）；
- 数据安全：桌面端可查看数据目录占用与单据数，导出/导入明文备份包，并更换数据
  目录（多套数据各用各的，导入与更换均重启后生效）；
- 存储：SQLite 本地数据库，PDF 按记录实时重新生成。

## 模板

| 模板 ID | 显示名 | 版式 | 签字区（自左至右） |
|---|---|---|---|
| `simple-a4-hw` | 简明粘贴单（经办人+证明人） | 简明（默认） | 经办人、证明人（右侧「附单据 N 张」） |
| `simple-a4-rb` | 简明粘贴单（报销人） | 简明 | 报销人（右侧「附单据 N 张」） |
| `standard-a4-hw` | 标准粘贴单（经办人+证明人） | 标准 | 经办人、证明人、复核、批准 |
| `standard-a4-rb` | 标准粘贴单（报销人） | 标准 | 报销人、复核、批准 |
| `simple-a4-hw-payee` | 简明粘贴单（经办人+证明人+收款方） | 简明 | 经办人、证明人（右侧「附单据 N 张」） |
| `simple-a4-rb-payee` | 简明粘贴单（报销人+收款方） | 简明 | 报销人（右侧「附单据 N 张」） |
| `standard-a4-hw-payee` | 标准粘贴单（经办人+证明人+收款方） | 标准 | 经办人、证明人、复核、批准 |
| `standard-a4-rb-payee` | 标准粘贴单（报销人+收款方） | 标准 | 报销人、复核、批准 |

带「收款方」字段的 4 个模板在顶部日期行印「收款方：<值>」（与日期同基线，不是签字栏）。

模板设置页每个模板卡片有「预览」按钮，可看无数据空白版式大图。

「换样式」：列表行操作区的「换样式」按钮只对有效单显示，点击后弹二次确认（单号、
当前模板 → 目标模板、字段内容不变），确认后只改 TemplateID 换版式，摘要/经办人/
金额/日期/附件数/证明人/收款方等字段值原样保留；只有字段 key 集合完全相同的模板
才可互切（`simple-a4-hw ↔ standard-a4-hw`、`simple-a4-rb ↔ standard-a4-rb`、
`simple-a4-hw-payee ↔ standard-a4-hw-payee`、`simple-a4-rb-payee ↔ standard-a4-rb-payee`），
已作废单不可切换（界面无入口，API 拒绝）。

「四边边距」：每个模板可独立设置左/右/上/下边距（mm，表格外框距纸张四边的距离），
默认值等于原版式（简明 `{12,12,30,26}`、标准 `{12,12,36,26}`）；在「模板设置」选中模板后
调整并保存（持久化到 `config.json` 的 `print.margins`，等于默认时删除该条），PDF 与
前端示意（模板卡缩略图 / 空白预览 / 新建表单右侧示意）随即按新边距渲染；「恢复默认」
回到原版式；越界或会压坏版式的值会被拒绝（中文提示具体原因）。

标准粘贴单的「金额（大写）」按财务规范填写：最高位单位之前的空位印带圈叉 ⊗，
金额范围内该写零的位印「零」不留空；大写数字与单位同字号。金额行 11 个单位共用两端分隔线（「亿」左边与「分」右边），中间不画竖线；带收款方模板的收款方位于日期行中部，不紧贴日期。

`standard-a4-hw` 是四栏签字区（每栏约 68.25mm）：在「模板设置」里自定义签字标签
建议不超过 6 字；8 字标签会把该栏姓名可用宽度压到不足以显示，机器姓名不印
（接受现状：窄栏优先保证标签与签字线，默认 3 字标签不受影响）。

### 从 v0.5.x 升级

- 数据库 schema v4 **不可降级**：升级前请备份整个 `data/` 目录。
- 旧单模板自动重映射：`photo-a4` → `simple-a4-hw`、`scan1601-a4` → `standard-a4-rb`
  （版式与签名人语义不变），旧单仍按各自模板渲染。
- 旧配置里的 `print.style` / `print.template` / `print.labels` 旧模板键同样自动迁移；
  新增 `print.color`（默认 `#3F7F6E`）。

### 从 v0.6.x 升级

- 数据库 schema 仍为 v4，可直接覆盖升级；升级前建议先在「数据安全」页导出一份备份。
- 数据目录默认位置不变（`ZTD_DATA_DIR` > 指针文件 > 平台默认）；无旧指针时，新指针
  文件只在主动「更换数据目录」后才会生成；旧版 exe 同目录的指针会在 v0.7.3 首次启动
  时自动迁移到用户级位置，见下节。

### 从 v0.7.x 升级（v0.7.3）

- 数据库 schema 仍为 v4，可直接覆盖升级；升级前建议先在「数据安全」页导出一份备份。
- **数据目录指针迁移到用户级配置目录**：v0.7.3 起 `zhan-tie-dan.data-dir` 指针保存在
  `os.UserConfigDir()/ZhanTieDan/`（Windows `%AppData%\ZhanTieDan`、macOS
  `~/Library/Application Support/ZhanTieDan`、Linux `~/.config/ZhanTieDan`），不再随
  可执行文件所在文件夹变化。启动时若只找到旧版 exe 同目录的指针，会自动把它复制到
  用户级位置并继续使用原数据目录。
- **升级后列表为空怎么办**：若旧指针不在新 exe 同目录（例如先删除了旧版本文件夹），
  程序会回落到平台默认目录。此时在「数据安全 → 更换数据目录」重新选择旧的数据目录，
  重启应用即可恢复，数据本身没有丢失。
- **桌面窗口实时刷新修复**：桌面窗口改为直接加载本机 TCP 服务
  `http://127.0.0.1:<端口>/app/`，不再经 Wails 进程内资产通道（Windows 上该通道会
  整体缓冲响应，EventSource 无法流式收到事件）。手机端提交后，桌面列表约 1 秒内自动
  更新，无需切换页面或手动刷新。

## 粘贴单列表

- 表头列出「日期 / 事由 / 金额 / 经办人 / 模板 / 状态 / 操作」，宽屏下右侧显示选中
  单据的纸张预览；
- 点击「日期」「金额」「创建时间」表头可排序，再次点击切换升/降序，默认按创建时间
  倒序；金额列右对齐、等宽数字，便于核对；
- 工具栏搜索框支持按单号、事由、经办人或金额（含大写）包含匹配，输入后列表只保留
  匹配行，无结果时可一键清除搜索；
- 单击行选中并在右侧预览，双击行（或点「打开」）进入全屏预览；窄屏（≤1199px）下
  表头隐藏、列表回退为卡片布局，点击行直接打开全屏预览。

## 数据安全

桌面端「数据安全」页（顶栏三个页签之一）提供：

- **占用查看**：数据目录路径（可复制）与来源（环境变量/指针文件/平台默认）、数据库/配置/
  字体大小与合计占用、有效/已作废单据数、schema 版本、上次自动备份时间与自动备份目录；
- **导出备份**：生成 `zhan-tie-dan-backup-YYYYMMDD-HHmmss.zip` 明文备份包，内含
  `manifest.json`（`format: zhan-tie-dan-backup-v1`，附 schema 版本、导出时间、单据数、
  当前模板与自定义字体数）、`zhan-tie-dan.db`（`VACUUM INTO` 一致性快照）、
  `config.json` 与 `fonts/`（自定义字体，如有）。备份包**不加密**，包含全部单据、
  设置与自定义字体，请妥善保管；
- **导入备份**：选择本应用导出的备份 zip，校验（条目、manifest、数据库完整性、版本
  不高于当前程序）通过后暂存，**重启应用后生效**（备份内 `fonts/` 与当前字体合并，
  同名覆盖）；重启时会先把当前数据自动备份到数据目录的
  `backups/pre-import-<时间>.zip`（自动备份只保留最近 5 个）；
- **更换数据目录**：可选择空文件夹（新建一套空数据，适合另一个单位）或已有数据的
  文件夹（接管使用），**重启应用后生效**；会校验目标目录可写、`config.json` 合法且
  已有数据库完整可用，不通过时拒绝并提示原因；当前数据不会自动迁移，更换前建议先导出
  备份；若数据目录由 `ZTD_DATA_DIR` 环境变量指定，更换会被拒绝（环境变量优先）；
- **多套数据**：每个数据目录各有一套数据库与配置，互不影响；导出包可在不同数据目录
  或不同电脑之间导入恢复，互不冲突。

数据目录解析优先级：`ZTD_DATA_DIR` 环境变量 > 用户级指针
`os.UserConfigDir()/ZhanTieDan/zhan-tie-dan.data-dir`（Windows `%AppData%\ZhanTieDan`、
macOS `~/Library/Application Support/ZhanTieDan`、Linux `~/.config/ZhanTieDan`）>
旧版 exe 同目录的 `zhan-tie-dan.data-dir` 指针文件（读取成功后自动迁移复制到用户级
位置，相对路径按 exe 目录解析）> 平台默认（Windows 为 `%LOCALAPPDATA%\ZhanTieDan`，
macOS 的 `.app` 包内为 `~/Library/Application Support/ZhanTieDan/data`，其他平台为
启动目录下的 `data/`）。「更换数据目录」只写用户级指针。

旧版（v0.7.4 及更早）macOS 默认从启动目录的 `data/` 读数据；升级到 `.app` 后如列表为空，
在「数据安全 → 更换数据目录」选择原来的 `data/` 目录并重启即可。

### 全局唯一客户端 + 每工作目录业务服务（v0.7.6 补充 3 最终模型）

- **全局唯一客户端**：同一用户同一时刻只有 1 个客户端进程、1 个主窗口（固定 SingleInstance
  `com.lusrackhall.zhantiedan.client`，不按目录分）。再次启动（含快捷方式、带 `--data-dir`
  参数）只恢复并置前已有窗口（含托盘隐藏），不再开第二个进程/窗口。
- **每工作目录一套业务服务**：每个已绑定工作目录有自己完整的一套业务服务（自己的数据目录、
  DB、config、模板/设置、HTTP 服务、二维码），各自监听该目录 `config.json` 的 `http.port`。
  同一客户端进程内运行；顶栏 `.workdir-switcher` 同窗口切换（`GET /api/workdirs` →
  `POST /api/workdirs/switch` → `desktop_url` 同窗口导航），不新窗口、不新进程、不重启。
- **端口绑定工作目录**：配置端口 == 该工作目录业务服务实际监听端口 == 该目录二维码端口。
  端口被占用时不回落 `127.0.0.1:0`、不改端口：`port_in_use` / `port_conflict_workdir` /
  `restart_required` / `error` 持续显示 `.port-error-banner[role=alert]`（不可关闭），
  有 `.port-error-retry`（重试启动该工作目录服务）、`.port-error-change-port`（去网络设置）、
  `.port-error-restart-service`（重启此工作目录业务服务）。保存端口撞同端口另一工作目录返回 409
  `port_conflict_workdir`。`/api/qrcode*` 仅在 state==running 且 effective==configured 时 200。
- **工作目录入口**：首次启动是主窗口内的「选择工作目录」页（`.workdir-chooser`：`.chooser-head`
  的「选择工作目录」页头、`.workdir-default-card` 默认工作目录主卡片（`#enter-default`
  「进入默认工作目录」）、`.workdir-section` 的「全部工作目录」卡片列表（`.workdir-item` 的
  `.workdir-name`/`.workdir-path`/`.workdir-port`/`.workdir-state` 中文 pill/`.workdir-default`/
  `.workdir-current` 徽标/`.workdir-open`「进入」）、`.workdir-empty` 空状态、`.data-dir-setup`
  新建面板（`#setup-cancel` 取消））。顶栏 `.workdir-switcher` 菜单底部「返回工作目录选择页」
  （`.workdir-switcher-chooser`）可回到选择页；`GET /api/workdirs` 的 `chooser_url` 带
  `?workdir=` 当前路径，headless 为空串。数据安全页 `.workdir-manager` 保留新建/重命名/设默认/移除
  （只删登记不删文件）。
- **注册表**：`os.UserConfigDir()/ZhanTieDan/data-dirs.json`（v2，`default` + `dirs:[{path,name}]`，
  兼容读 v1），原子写、按规范化路径去重；旧 `zhan-tie-dan.data-dir` 指针视为默认目录项。
  `ZTD_DATA_DIR` 仍为显式指定；`-headless` 路径保持单目录单服务、无 SingleInstance。
  桌面 `--data-dir` 不再开新进程（仅作为启动时选择该已绑定工作目录的提示）。

回滚说明：v0.7.2 及更早版本不读取用户级指针；从 v0.7.3 回滚旧版后，程序会使用旧 exe
同目录指针或平台默认目录，数据不会丢失，但需在「数据安全 → 更换数据目录」重新选择
原数据目录。

## 网络与端口

桌面端使用**固定端口**语义：每个工作目录的业务服务只监听该目录的配置端口（默认 6680，
允许范围 1024–65535），不静默改端口、不回落随机回环端口。状态由 `GET /api/workdirs` 给出
（state：`running` | `port_in_use` | `port_conflict_workdir` | `restart_required` | `error`）：

- **新建/添加工作目录自动分配端口**：`Manager.Start` 在 `recomputePortConflictsLocked` 之前为新
  目录确定端口——该目录 `config.json` 的 `http.port` 未被其它工作目录占用且可 `netbind.ListenExact`
  试绑就保留；否则从 `config.DefaultHTTPPort`（6680）起向上找第一个不在 used 且可试绑的端口，用
  `config.Settings.SetPort` 只改该目录 `config.json` 的 `http.port` 并启动。原运行中的工作目录不受
  影响。全范围无可用端口 → 该目录 `error` / `error_code=no_free_port`。
- **一键「自动分配端口」**：`port_conflict_workdir` 的 `.port-error-banner` 有 `.port-error-auto-port`
  「自动分配端口」按钮（`POST /api/workdirs/auto-port`，`{"path"}`，响应同 restart：state +
  `desktop_url`）；数据安全页 `.workdir-manager` 冲突行有 `.workdir-auto-port` 按钮。点后选新端口、
  只改该目录 config 的 http.port 并起该目录服务，不再让用户改 config.json。
- 端口被其它程序占用：该工作目录业务服务不启动，主窗口 `.port-error-banner[role=alert]`
  持续显示 `port_in_use` 错误与指引；其它工作目录照常运行；该目录 `/api/qrcode.png` 返回
  503 `port_conflict`。
- 两个工作目录配置同一端口：两者都 `port_conflict_workdir`（点名对方），保存端口时直接拒绝；
  可点 `.port-error-auto-port`「自动分配端口」一键修复。
- 改端口保存后配置端口与生效端口不一致：持续 `restart_required`，点「重启此工作目录业务服务」
  只停/起该目录服务并按新端口重试；失败继续显示错误。
- **修改端口**：入口在「数据安全 → 网络设置」与手机填单海报页。确认文案明确提示「已打印的
  二维码海报将失效」；保存后由「重启此工作目录业务服务」生效（`.network-restart-service`）。
- **`ZTD_HTTP_PORT` 环境变量**：存在时覆盖配置端口（来源显示为 `env`），界面只读、禁止修改。
- **headless 模式**（测试/调试）：保留原有 10 个端口顺延行为。
- `GET /api/app/info` 与 `GET /api/settings/network` 返回 `configured_port` / `effective_port` /
  `port_source` / `port_conflict` / `service_state` 等运行态字段。

### 云端跳转二维码（v0.7.15）

- 每工作目录独立开关：手机扫码页 / 数据安全 → 网络设置的 `.cloud-redirect-toggle`
  「使用云端跳转二维码」（默认关）。开启前必须先填「云端跳转服务地址」
  （`.cloud-redirect-base-url-input`，`http.cloud_redirect_base_url`，如 `https://ztd.example.com`）；
  不填时 `PUT cloud_redirect:true` 返回 400 `cloud_redirect_base_url_required`。
- 服务地址由用户自建 Cloudflare Worker 后填入（`cloud/redirect-worker/README.md`）：
  `GET /api/settings/network` 返回 `cloud_redirect_base_url`。
- 开启后 `GET /api/settings/network` 返回 `cloud_redirect: true` 与
  `cloud_redirect_url: https://<worker>/r/<token>`（token 26 位小写 base32，持久化在
  `config.json` 的 `http.cloud_token`）；`X-Mobile-URL` 即该 URL，`X-Mobile-URLs`
  首位该 URL 后跟 IP 候选。
- App 启动、LAN IP 变化、端口变化时立即 `POST /report/<token>` 上报 `{ip,port}`，
  30 分钟心跳；失败有 `cloud_redirect_error` 提示，不影响主流程。
- Worker 部署见 `cloud/redirect-worker/README.md`：`GET /healthz`、
  `POST /report/<token>` 204、`GET /r/<token>` 302 → `http://<ip>:<port>/m`、
  未知/过期 token 404 说明页；KV TTL 7 天。
- 关闭（默认）时一切与 v0.7.14 完全一致。

## 下载

从 [GitHub Releases](https://github.com/LuSrackhall/zhan_tie_dan/releases/latest) 下载对应平台的 zip，
解压即用（未做开发者签名/公证，首次打开的提示与走法见部署文档）：

- Windows 10/11（x64）：`zhan-tie-dan-<版本>-windows-amd64.zip`（解压得到 `zhan-tie-dan.exe`）
- macOS（Apple Silicon）：`zhan-tie-dan-<版本>-macos-arm64.zip`（解压得到 `zhan-tie-dan.app`）

两个 zip 的根目录都附带 `THIRD_PARTY_LICENSES.md`（随程序包分发的第三方组件的版本、
许可类型与许可全文）。macOS 的 `zhan-tie-dan.app` 是标准应用包，Dock/Finder 显示应用图标。

## 构建

```bash
wails3 task build            # 产物在 bin/；Windows 也可用 scripts/build-windows.ps1
wails3 task darwin:package   # macOS 应用包：bin/zhan-tie-dan.app（图标 + Info.plist + ad-hoc 签名）
```

版本号通过环境变量注入（`wails3 task build VERSION=...` 的命令行参数形式不生效）：

```bash
VERSION=v0.1.0 wails3 task build          # bash：环境变量形式
```

```powershell
$env:VERSION='v0.1.0'; wails3 task build  # PowerShell：环境变量形式
```

不传 `VERSION` 时版本号回退为 `dev`。`scripts/build.sh` 与
`scripts/build-windows.ps1` 已自动处理版本注入：优先取环境变量 `VERSION`，否则用
`git describe --tags --always --dirty` 生成，失败回退 `dev`。

依赖：Go 1.26+、Node.js 20.19+（Vite 8 要求）、gcc（Windows，CGO）或 Xcode Command
Line Tools（macOS）、wails3 CLI（与 go.mod 中 wails 版本一致，当前 v3.0.0）。

应用图标源为 `build/appicon.png`（矢量源 `build/appicon.svg`），修改后运行
`wails3 task common:generate:icons` 重新生成平台图标（Windows `.ico`、macOS `.icns`）。

发布前冒烟：`cd frontend && npm run smoke:headless`（无头 Chromium 回归产物静态检查、
8 模板变体与证明人/收款方字段/签字栏差异、模板设置空白模板预览、预览渲染、窗口 resize 复渲染、旧 WebKit 缺失
API 模拟、顶栏版本号与 3 页签断言、GET /api/data/info 数据概况断言与网络设置
（app/info 端口字段、settings/network）断言；运行依赖见
[验收清单](docs/acceptance-checklist.md)的 H 节）。

发布前业务验收：`cd frontend && npm run acceptance:headless -- --browser=chromium`
（macOS 可加 `--browser=webkit` 验证 WKWebView 形态）。脚本在真实 `-headless`
服务上走完整业务路径（20 步，含 8 模板切换、模板设置空白模板预览、预印颜色、版本号/全屏布局/导航结构、
数据安全与网络设置/端口风险提示、同字段模板样式切换、每模板四边边距步骤），产出业务验收报告 HTML、
两段过程录像、示例 PDF 与用户教程（默认写入 `acceptance-out/`，查看方式见验收清单
J 节）。CI 的三端 acceptance 矩阵执行的就是同一份脚本。

## 前端第三方库

- PDF 渲染使用 [pdf.js](https://mozilla.github.io/pdf.js/)（npm 包 `pdfjs-dist`
  6.5.438，Apache License 2.0）：桌面预览（/app）与手机预览（/m）共用同一
  依赖版本，由 Vite 打包进单二进制，不引入 CDN、保持离线可用。升级时改
  `frontend/package.json` 并跑一遍两端 PDF 预览回归。
- 界面使用 [Vue](https://vuejs.org/)（npm 包 `vue` 3.5.46，MIT）。
- 随二进制分发的全部第三方组件（前端与 Go 依赖）的许可汇总见仓库根目录的
  [`THIRD_PARTY_LICENSES.md`](THIRD_PARTY_LICENSES.md)；升级依赖后按该文件
  顶部的「生成方式」重新生成。发布物不含 LGPL 组件：`canvas/text` 需要的
  `textprocessing/fribidi` 由仓库内的自写替身
  [`third_party/textprocessing-standin`](third_party/textprocessing-standin)
  提供（基于 `golang.org/x/text/unicode/bidi`，BSD-3-Clause），上游 LGPL-2.1
  的 textprocessing 不再链接进二进制。

## 文档

- [Windows 构建与部署指南](docs/deployment-windows.md)
- [macOS 部署指南](docs/deployment-macos.md)
- [验收清单](docs/acceptance-checklist.md)

## 发布

推送 `v*` tag 后，GitHub Actions（[`.github/workflows/release.yml`](.github/workflows/release.yml)）
自动在 Windows/macOS 构建并创建 GitHub Release；手动触发（workflow_dispatch）只产出
Actions artifacts，用于验证构建。

Release 资产共 6 个（验收证据链随版本发布）：

- 双平台程序包：`zhan-tie-dan-<版本>-windows-amd64.zip`、
  `zhan-tie-dan-<版本>-macos-arm64.zip`；
- 使用教程包：`zhan-tie-dan-tutorial-<版本>.zip`（教程 HTML + 演示录像 + 示例 PDF）；
- 三端验收包：`zhan-tie-dan-acceptance-<版本>-<平台>.zip`（业务验收报告 HTML +
  过程录像 + 手机侧录像 + 示例 PDF），平台为 `linux-chromium` /
  `windows-chromium` / `macos-webkit`。

验收包来自 main 上同一 commit 的 CI acceptance 工件：release job 会先等该 run
全绿（≤20 分钟，把「打 tag 前 main 全绿」变成机制），再下载三端工件并由
`scripts/package-acceptance.py` 汇总打包（每包附 SHA256SUMS 并在打包后自校验）。
解压验收包后双击「业务验收报告.html」即可离线查看逐步判定、过程截图与
「▶ 看本步过程」录像跳转。

重发布约束：CI acceptance 工件保留 90 天，对超过 90 天的旧 tag 重新发布
（rerun release）会因找不到 main 上对应 run 的工件而失败——需先重新触发该
commit 的 CI（或重新打 tag/构建）。release job 等待 main CI 的最坏时长按
20 分钟设计；若 main CI 实际耗时超过等待窗，release job 会失败，待 main CI
完成后 rerun release job 即可。

Release 创建后，在 macOS 开发机执行发版核验（下载全部 6 个资产 → zip 结构与
大小校验（Windows 包根目录 = `zhan-tie-dan.exe` + `THIRD_PARTY_LICENSES.md`；
macOS 包顶层 = `zhan-tie-dan.app/` + `THIRD_PARTY_LICENSES.md`，`.app` 结构、Info.plist
字段与 `codesign --verify --strict`（ad-hoc））→ 4 个验收/教程包
的 `SHA256SUMS` 逐个重算），输出可直接粘贴进验收记录的结论：

```bash
scripts/verify-release.sh v0.7.3   # 换成当前发版 tag
```

PR 与 main 的持续集成由 [`.github/workflows/ci.yml`](.github/workflows/ci.yml) 负责：
PR 与合入 main 时自动跑六个 job——Linux 上的 `go vet` / `go test`、前端构建
（`vue-tsc` + Vite）、三端 acceptance 矩阵（Linux·Chromium / Windows·Chromium /
macOS·WebKit，每端真实启动 `-headless` 服务走完整业务路径，上传
`acceptance-<平台>` 工件保留 90 天），以及 Windows 构建（`wails3 task build`，
产物留作 Actions artifact 排障，不创建 Release）。仅改文档（`docs/**`、根目录
`*.md`）不触发；发版构建仍由 `v*` tag 单独触发 release.yml，两者互不影响。
