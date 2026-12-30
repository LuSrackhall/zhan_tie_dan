# 验收清单：Windows / macOS 真机（凭证助手 v0.7.3）

> 使用方式：发布/部署前在目标电脑上按清单逐项执行，把每项结果
> （通过/失败 + 备注）记入「实测结果」列。失败项应回到对应实现或
> [`docs/deployment-windows.md`](./deployment-windows.md) /
> [`docs/deployment-macos.md`](./deployment-macos.md) 的排查章节处理后再验。
>
> 适用版本 v0.7.3（SSE 实时刷新、数据目录随升级保留、列表重构）：桌面窗口改走
> 本机 TCP（`http://127.0.0.1:<端口>/app/`），手机提交后桌面列表约 1 秒内自动
> 更新，启动日志可见「SSE 已连接」；数据目录指针迁到用户级配置目录
> `os.UserConfigDir()/ZhanTieDan/`，首次启动自动迁移旧 exe 同目录指针；列表支持
> 表头排序（日期/金额/创建时间）、搜索（单号/事由/经办人/金额）与双击打开。
> v0.7.2 的固定端口语义（默认 6680，端口被占用时仅监听本机回环临时端口并显示
> 冲突横幅）保持不变；数据库 schema 仍为 v4，可从 v0.6.x/v0.7.x 直接覆盖升级
> （升级前建议先在「数据安全」页导出备份）。
> G 为 macOS 真机项（v0.1.1 热修：多网卡扫码与分发加固，仍适用）。
>
> 模板术语：内置八个模板——`simple-a4-hw`「简明粘贴单（经办人+证明人）」（默认）、
> `simple-a4-rb`「简明粘贴单（报销人）」、`standard-a4-hw`「标准粘贴单（经办人+证明人）」、
> `standard-a4-rb`「标准粘贴单（报销人）」，以及带「收款方」字段的 `simple-a4-hw-payee`、
> `simple-a4-rb-payee`、`standard-a4-hw-payee`、`standard-a4-rb-payee`。「当前模板」只决定之后新建的粘贴单；
> 已建的单子永远按它自己的模板渲染。
>
> 迁移与升级：数据库 schema v4 **不可降级**，升级前备份整个 `data/` 目录；旧单
> `photo-a4` → `simple-a4-hw`、`scan1601-a4` → `standard-a4-rb` 自动重映射；旧配置的
> `print.style`（green-a4 → simple-a4-hw、classic-a4 → standard-a4-rb）、`print.template`
> 与 `print.labels` 旧键同样自动迁移；新增 `print.color`（默认 `#3F7F6E`）。
>
> 建议记录环境：电脑型号、Windows 版本、WebView2 版本、打印机型号、纸张规格、
> 手机型号与系统版本。

## A. 构建与启动

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| A-1 | 在 Windows 构建机执行 `powershell -ExecutionPolicy Bypass -File scripts/build-windows.ps1` | 退出码 0；生成 `bin/zhan-tie-dan.exe`；打印大小与 SHA256 | |
| A-2 | 执行 `... build-windows.ps1 -SmokeTest` | 冒烟测试通过：`/m/` 返回 200，进程自动退出 | |
| A-3 | 把 exe 复制到目标电脑（无构建环境），双击运行 | 应用窗口打开并默认最大化，无 WebView2/依赖缺失报错；顶栏小字显示版本号（发布包为 v0.7.3，开发构建为 dev） | |
| A-4 | 首次启动后查看 `%LOCALAPPDATA%\ZhanTieDan\` | 自动生成 `config.json`、`zhan-tie-dan.db`（及 `-wal`/`-shm`） | |
| A-5 | 首次启动时观察防火墙弹窗（或按文档 §5 建立入站规则） | 已放行专用网络 TCP 端口（默认 6680） | |
| A-6 | 按部署文档 §3–§4 在一台**全新电脑**上完整走一遍安装流程 | 文档步骤可照做、无缺页；WebView2 检测与安装说明有效 | |
| A-7 | 核对版本号展示：顶栏小字、窗口标题、数据安全页「数据概况」与导出备份 `manifest.json` | 四处版本一致（`app_version`）；窗口标题为「凭证助手 v0.7.3」；顶栏 `.app-version` 文本非空 | |

## B. 桌面端全链路（选模板 → 新建 → 预览 → 打印/另存）

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| B-0 | 查看顶栏与列表页工具栏 | 顶栏恰 3 个页签：粘贴单列表 / 模板设置 / 数据安全；无「手机填单」「新建粘贴单」；列表页工具栏含「新建粘贴单」与「手机填单」；任一页面内容区铺满窗口（1920/2560 宽屏下左右边距 ≤24px） | |
| B-1 | 新建粘贴单：摘要、经办人分别留空提交 | 均有必填提示，不产生记录 | |
| B-2 | 金额留空（或输入 0、非法格式）、日期清空、附件数留空或填非整数后分别提交 | 均被拦截并给出必填/格式提示（金额需大于 0、最多两位小数、上限 999999999.99 元；附件数 0–9999 的整数），不产生记录 | |
| B-3 | 摘要只填 5 个有效字（空白不计）后提交 | 被拦截并提示「至少 6 个字」；填到 6 个字后可提交 | |
| B-3b | 摘要填到 120 个字（上限由服务端定义，桌面端从 `GET /api/settings/template` 读取） | 计数显示 `120/120` 并提示已达上限；可提交 | |
| B-3c | 摘要填到 121 个字后提交 | 被拦截并提示「最多 120 字」；绕过前端直接调 `POST /api/slips` 同样返回 400 `field_too_long`；旧单不受影响 | |
| B-4 | 在顶栏「当前模板」下拉框确认选项 | 恰有 8 个模板且顺序为 `simple-a4-hw`、`simple-a4-rb`、`standard-a4-hw`、`standard-a4-rb`、`simple-a4-hw-payee`、`simple-a4-rb-payee`、`standard-a4-hw-payee`、`standard-a4-rb-payee`，显示新名称；默认当前模板为 `simple-a4-hw`「简明粘贴单（经办人+证明人）」 | |
| B-4b | 当前模板切到 `standard-a4-rb`，再打开新建页 | 表单字段标签随模板变化（摘要→「事由」、金额→「合计金额」、经办人→「报销人」、附件数→「单据及附件共（页）」），不再出现「证明人」；右侧版式示意为标准版、签字区 3 栏（报销人/复核/批准） | |
| B-4c | 当前模板切到 `standard-a4-hw`，再打开新建页 | 出现「证明人」字段；字段标签为「事由」「合计金额」「经办人」「单据及附件共（页）」；右侧版式示意签字区 4 栏（经办人/证明人/复核/批准） | |
| B-4d | 当前模板切到 `simple-a4-rb`，再打开新建页 | 字段为「费用名称」「金额」「报销人」「附单据（张）」，不再出现「证明人」；右侧版式示意为简明版、签字区仅「报销人」1 栏，右侧仍带「附单据 N 张」 | |
| B-5 | 当前模板为 `simple-a4-hw` 时填写摘要（多行、接近上限长度）、金额（如 1234.56）、日期、经办人、附件数与「证明人」，提交 | 进入预览页；长摘要正常换行；金额输入下方实时显示大写预览；右侧版式示意随输入实时变化 | |
| B-6 | 核对预览 PDF 版式（`simple-a4-hw`） | A4 横版预印色（默认绿）；标题「原始凭证粘贴单」；摘要印入右侧竖栏「费用名称」格；金额（两位小数）印入右侧「金额」格；右侧竖栏只有费用名称/金额数据格与「领导审批」，**没有「合计」行**；人民币大写印入粘贴区下方「合计人民币（大写）」底栏；表格外下方签字区有「经办人」「证明人」姓名与签字线，右对齐「附单据 N 张」；日期空位左侧有预印色「日期：」标签，日期印入右上「年 月 日」空位；其余格子空白 | |
| B-7 | 当前模板切到 `standard-a4-rb` 后建一张单，核对预览 PDF 版式 | A4 横版预印色（默认绿）；标题下有英文副标题；粘贴区下方是「事由」行（摘要）；再下方是金额行——「金额（大写）」标签格、11 个单位小格（每格绿色单位字在右、黑色大写数字紧邻其左、同一基线横向排列）、右侧「合计金额 ￥ 小写 元」；日期行左侧为日期、右侧为「单据及附件共 N 页」；表格外下方是「报销人」「复核」「批准」三个签字栏 | |
| B-8 | 切换当前模板后，回到列表查看此前建的单子 | 此前建的单子仍按各自的模板渲染（列表行带模板标签，八种模板混排）；新模板只影响之后新建的单子 | |
| B-9 | 点「打印」 | 系统默认 PDF 程序打开该 PDF；在阅读器中可进入打印对话框 | |
| B-10 | 点「另存 PDF」并保存 | 对话框保存成功，生成可打开的 PDF 文件 | |
| B-11 | 把预览与另存文件、打印对话框里的内容对比 | 三者是同一份 PDF（所见即所印） | |
| B-12 | 打开「模板设置」，修改某字段标签（如「经办人」改为「报销经办」）、保存，再看新建页与预览 | 输入框不再用 maxlength 提前截断，按码点计数并显示 `n/8`（输入框可填到第 9 个字，此时显示 `9/8` 并提示「最多 8 个字（当前 9 个）」、「保存标签」被禁用）；保存后新建页字段名与纸面栏名同步变化；窄栏位（费用名称、金额、事由）在纸面自动缩小字号，8 字标签不会被截断；点「恢复默认」后回到默认标签；标签只改显示文字，不改字段本身。注：`standard-a4-hw` 四栏签字区每栏约 68.25mm，签字标签建议不超过 6 字——8 字标签会导致该栏机器姓名不显示（接受现状，默认 3 字标签不受影响） | |
| B-12b | 打开「模板设置」，把日期标签改成别的（如「填单日期」），保存后看预览 PDF、新建页示意与手机表单 | 预览 PDF 的日期行印出「填单日期：」加「年 月 日」空位；新建页右侧版式示意与手机表单的日期标签同步为「填单日期」；未覆盖日期标签时纸面仍是默认的「日期：」 | |
| B-12c | 打开「模板设置」，把「预印颜色」改为 `#8A5A2B` 并保存，再查看预览 PDF、新建页示意与手机表单 | 预印元素（框线、栏名、单位字、签字线等）变为新色；动态录入内容仍为黑色、签名姓名仍为浅灰；重启应用后颜色保持；点「恢复默认」后回到 `#3F7F6E` | |
| B-12d | 在预印颜色输入框填入非法值（如 `#XYZ` 或 `red`）后保存 | 被拒绝并给出错误提示（接口返回 400 `invalid_color`）；原预印颜色不变 | |

> 兼容说明：v0.2.0 之前创建、未记录金额、日期与附件数的旧单，在预览与重打时金额格、
> 大写格留空、日期处保持「年　　月　　日」空白、附件数留空（兼容行为，不算验收失败）。
> 旧单按迁移映射改为 `simple-a4-hw` / `standard-a4-rb`，可正常预览、重打与作废，摘要不会被改写。

## C. 管理面板（列表 / 筛选 / 作废 / 重打）

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| C-1 | 打开列表 | 表头 `.list-table-head` 含 日期 / 事由 / 金额 / 经办人 / 模板 / 状态 / 操作 7 列；每行显示日期（含创建时间）、摘要与单号、金额（右对齐等宽数字，悬停显示大写）、经办人、模板标签、状态（有效/已作废）与操作按钮；宽屏下右侧显示选中单据的纸张预览与关键信息 | |
| C-1b | 点击「金额」表头，再点一次切换升/降序；对「日期」「创建时间」重复 | 默认按创建时间倒序；点击金额后按金额降序、首行金额最大，再点一次升序、首行金额最小；日期与创建时间同理可排序，表头有升降序指示 | |
| C-1c | 在工具栏搜索框输入某张单的单号，再分别输入事由 / 经办人 / 金额片段；最后输入不存在的关键词 | 列表仅保留匹配行；无匹配时显示「没有匹配的粘贴单」与「清除搜索」按钮，点击后恢复完整列表 | |
| C-1d | 单击一行；再双击该行（或按 ↑/↓ 切换选中后按 Enter） | 单击行选中高亮并在右侧预览；双击（或 Enter）进入全屏预览；键盘上下键可切换选中行 | |
| C-2 | 按状态筛选（有效/已作废/全部） | 列表按筛选结果过滤 | |
| C-3 | 对一条记录点「作废」 | 有二次确认；确认后状态变为已作废；默认列表不再显示 | |
| C-4 | 筛选「已作废」查看 | 作废记录仍可查看 | |
| C-5 | 对任一条记录点「打开」（已作废为「查看」） | 打开该记录的全屏预览，可再次打印或另存 | |
| C-6 | 把窗口缩到 1200px 以下 | 列表退化为单列，右侧预览消失；点击行直接进入全屏预览 | |

## D. 手机扫码全流程（同一局域网）

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| D-1 | 桌面端在粘贴单列表页工具栏点「手机填单」，手机扫码 | 手机浏览器打开 `/m` 表单页；地址为 `http://<局域网IP>:<端口>/m`；页面顶部标明当前模板名 | |
| D-2 | 查看手机页 | 页面没有任何模板选择控件（扫码端不能选模板）；表单字段、标签与附件数单位跟随电脑端设定的当前模板 | |
| D-3 | 手机表单按当前模板填写各项并提交（摘要至少 6 个有效字；金额、日期、经办人、附件数与模板专有字段均必填） | 提交成功页显示单号（可复制）、生成时间、金额大写与粘贴单预览，PDF 正常渲染；列表里该记录的模板等于电脑端的当前模板 | |
| D-4 | 摘要不足 6 个有效字 | 提交按钮禁用并提示；服务端同样拒绝（400 `summary_too_short`） | |
| D-4b | 摘要填到 120 个字（上限由服务端定义，手机端从 `GET /api/template/current` 读取） | 计数显示 `120/120` 并提示已达上限；可提交 | |
| D-4c | 摘要填到 121 个字（含 emoji，按码点计） | 输入框不再用 maxlength 提前截断：计数显示 `121/120`、提交按钮禁用并提示「最多 120 个字，当前 121 个字」；绕过前端直接调 `POST /api/slips` 返回 400 `field_too_long` | |
| D-5 | 在电脑端切换当前模板后刷新手机页 | 表单字段随之变化；之后建的单按新模板落库 | |
| D-6 | 手机下载 PDF | PDF 可打开，版式与桌面端同一模板一致 | |
| D-7 | 手机导出 A4 图片（PNG） | 图片保存成功，内容完整清晰 | |
| D-8 | 手机调用系统打印（有打印条件时） | 打印输出与预览一致；无打印条件时记录「不适用」 | |
| D-9 | 回桌面端查看列表（保持列表页不切换、不操作） | 手机提交的记录在约 3 秒内自动出现在桌面列表（服务端 SSE 推送，无需切页或手动刷新），来源显示「手机」；桌面窗口直连本机 TCP，启动日志出现「SSE 已连接」且订阅数 ≥1 | |
| D-10 | 断开电脑网络（或切换网段）后刷新二维码 | 界面提示二维码不可用且原因明确；恢复网络后刷新二维码可正常扫码 | |
| D-11 | 用手机访问管理类接口：`GET /api/slips`（列表）、`PUT /api/settings/template`（切换模板）与 `POST /api/slips/{id}/void`（作废） | 返回 403 `loopback_required`（管理面只允许本机访问） | |

## E. 真机打印打样（与实物照片比对）

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| E-1 | 用真实打印机、A4 纸张、**实际大小（100%，不缩放）**、横向打印一张 | 单页打印成功，纸张与版心位置正确 | |
| E-2 | 与用户提供的实物粘贴单照片逐项比对（`simple-a4-hw`）：标题、预印色线框分区、粘贴区、右侧竖栏（费用名称/金额/领导审批，无合计行）、粘贴区下方「合计人民币（大写）」底栏、右上日期行（预印色「日期：」+「年 月 日」空位）、表格外下方的签字区 | 版式与实物一致；打印内容共六处：「费用名称=摘要」「金额=小写金额（两位小数）」「合计人民币（大写）=大写金额」「经办人=姓名」「证明人=姓名」「附单据 N 张」与右上日期，其余留空 | |
| E-3 | 与参考扫描件逐项比对（`standard-a4-rb`）：标题与英文副标题、粘贴区、「事由」行、金额行（金额（大写）标签格 + 11 个单位小格 + 合计金额 ￥ 小写 元）、日期行右侧「单据及附件共 N 页」、表格外下方「报销人 / 复核 / 批准」 | 版式与扫描件一致；大写金额逐格横向排列（每个数字紧邻其绿色单位字左侧、同一基线），小写金额印在「￥」与「元」之间；报销人栏印姓名，复核与批准留空 | |
| E-4 | 打印长摘要与普通摘要各一张（八个模板各一张） | 文字不溢出格子、不压线；超出格位的摘要截断为省略号 | |
| E-5 | 连续打印多张（≥10 张，八种模板混排） | 输出稳定、不重不漏，每张按它自己绑定的模板渲染 | |
| E-6 | 若实际纸张为 16 开或其他规格 | 记录版心差异并反馈（八个模板都按 A4 横版验收） | |
| E-7 | 覆盖日期标签后打一张（八种模板各一张），核对标签覆盖的日期印在纸面哪个位置 | `simple-*`：标签印在日期空位左侧并右对齐，空位位置不变；`standard-*`：标签印在日期行左端，日期空位随之向右推，右侧「单据及附件共 N 页」位置不变 | |

## F. 可靠性与数据安全

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| F-1 | 录入若干记录后强制断电/强制结束进程，再启动 | 已提交记录完整，无损坏提示 | |
| F-2 | 退出应用后把数据目录完整复制一份；清空（或改名）数据目录后启动 | 列表为空（证明数据目录即全部数据） | |
| F-3 | 用 F-2 的备份覆盖回数据目录并启动 | 列表与备份时完全一致（备份/恢复演练通过） | |
| F-4 | 改变电脑局域网 IP（换网络）后重启应用 | 二维码地址自动更新为新 IP，手机可扫码 | |
| F-5 | 按部署文档 §8 配置开机自启，注销/重启后登录 | 应用自动启动，窗口可用 | |
| F-6 | 按部署文档 §9 演练一次升级（备份 → 替换 exe → 启动；v0.6.0 起 DB v4 不可降级，必须先备份 `data/`） | 升级后数据完整、功能正常；旧单模板按迁移映射正常显示 | |
| F-7 | 连续运行一个工作日（常开） | 应用不崩溃；期间新建/打印均正常 | |

## G. macOS 真机（v0.1.1 热修：多网卡扫码与分发加固）

> 适用于 macOS 真机验收：验收机需存在虚拟机/Docker 产生的虚拟网桥
> （如 `bridge100`/`bridge101`）与物理 Wi-Fi 网卡（如 `en1`），以覆盖
> 「二维码选错 IP」的回归场景。防火墙恢复步骤见
> [`docs/deployment-macos.md`](./deployment-macos.md) §3。

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| G-1 | 存在虚拟机网桥（Docker/虚拟机软件生成 `bridge*`）时打开「手机扫码」入口 | 二维码与 `X-Mobile-URL` 指向物理网卡（默认路由出口，如 Wi-Fi 的 `10.8.8.x`）地址；`X-Mobile-URLs` 不含 `192.168.*` 虚拟网桥地址（只有一个候选时不出现该响应头） | |
| G-2 | 首次启动防火墙弹窗点「拒绝」，用手机扫码；随后按部署文档 §3 恢复为「允许」后重试 | 拒绝期间手机打不开 `/m`；按文档操作后手机可正常扫码打开 | |
| G-3 | 手机与 Mac 连同一 Wi-Fi，扫码打开 `/m` 并提交一张粘贴单 | `/m` 正常打开、建单成功；桌面「手机扫码」区显示「最近一次手机访问：〈时间〉（来自 〈手机 IP〉）」 | |
| G-4 | 存在多个候选地址时按页面提示逐个尝试备选地址 | 提示文案覆盖「同一 Wi-Fi / macOS 防火墙允许 / 逐个尝试备选地址」三项，且备选地址可用 | |
| G-5 | 对 v0.1.1 macOS 发布包执行 `codesign --verify --strict zhan-tie-dan.app` | 校验通过（ad-hoc 签名），Gatekeeper 首次打开指引与文档一致 | |

## H. 发布前脚本化 headless 冒烟（自动项，开发机执行）

> 目的：把「产物语法基线 / PDF 预览渲染 / 预览窗口 resize 复渲染 / 旧版
> WebKit 缺失 API」这类只能在发布前自动发现的回归固化下来（v0.2.1 起）。
> 脚本在真实 `-headless` 服务 + 打包产物上跑无头 Chromium，不替代下方
> A–G 真机项，但应在打 tag 前全部通过。
>
> CI 同步：headless 冒烟已升级为三端 acceptance 矩阵（`.github/workflows/ci.yml`
> 的 acceptance job，Linux·Chromium / Windows·Chromium / macOS·WebKit 各一份），
> PR 与 main 推送时自动执行：每端在真实 runner 上启动服务、跑完整业务验收
> （含本节全部冒烟断言），并上传 `acceptance-<平台>` 工件（报告/录像/示例 PDF/
> 教程，保留 90 天）。本节本地手工冒烟保留为发版前在目标机上的步骤，H-1 / H-2
> 的操作方式不变；三端验收报告怎么看见 J 节。

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| H-1 | 在 `frontend/` 下执行 `npm run smoke:headless`（脚本会自动 `npm run build`、`go build` 并启动隔离服务；依赖见下） | 全部检查 PASS，退出码 0：产物 `static{` 计数为 0；顶栏 `.app-version` 非空且恰 3 个页签（粘贴单列表 / 模板设置 / 数据安全）；模板下拉恰有 4 个新模板（顺序固定：simple-a4-hw / simple-a4-rb / standard-a4-hw / standard-a4-rb），各变体的证明人字段与签字栏数正确；/app 预览渲染出 canvas；resize 两次与「返回列表再进入」均有画面；删除 Safari 15 缺失 API 全集合（page/worker realm）后 /app 与 /m 预览仍正常渲染；`GET /api/app/info` 含 configured_port/effective_port/port_source/port_conflict/lan_available 且 `GET /api/settings/network` 返回 200（headless 为 env 来源）；`GET /api/data/info` 返回绝对数据目录、数据库大小与合计占用大于 0、单据数 ≥ 1、schema 版本 ≥ 4、备份目录非空且无待应用导入 | |
| H-2 | 用对照模式验证模拟有效：在任意现代 pdf.js 构建（如修复前 7d723ce）上执行 `SMOKE_EXPECT_OLD_API_FAILURE=1 node scripts/smoke-headless.mjs`（对照模式不自动构建前端，需该树 `dist` 已构建） | 输出 PASS：模拟下预览必然失败（canvas 不出现，页面报 `TypeError: Promise.try is not a function` 或同类；且「worker realm 注入生效」断言通过） | |

脚本依赖（开发机，不随发布包分发）：

- Node.js 20.19+ 与 Go 1.26+（与构建依赖一致）；前端依赖已 `npm ci`。
- `playwright-core`：脚本依次查找 `PLAYWRIGHT_CORE_PATH`、仓库
  `node_modules`；都没有时 `npm i -D playwright-core`（不下载浏览器）。
- Chromium：优先 `SMOKE_CHROMIUM=<可执行文件>`；否则自动搜索
  `~/Library/Caches/ms-playwright`（macOS）/ `~/.cache/ms-playwright`（Linux）/
  `%LOCALAPPDATA%\ms-playwright`（Windows）下的 `chromium-*`，再回退系统 Chrome。
- 其他：`SKIP_FRONTEND_BUILD=1` 复用现有 dist；`SMOKE_KEEP=1` 保留临时数据目录。

## I. 发版后核验（自动项，macOS 开发机执行）

> 目的：Release 发布后立即核验 GitHub 上的实际资产，防止「CI 绿但发布
> 资产缺文件/传错包」这类只在下载侧暴露的问题（v0.2.1 起）。脚本只读取
> 资产，不运行下载的二进制。

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| I-1 | 在仓库根目录执行 `scripts/verify-release.sh <tag>`（如 `scripts/verify-release.sh v0.7.3`；需已登录 `gh`） | 退出码 0：6 个 zip 全部下载成功；Windows 程序包 `unzip -t` 完整性通过、根目录含 `zhan-tie-dan.exe` 与 `THIRD_PARTY_LICENSES.md` 且不多不少、许可汇总非空、二进制大小在合理区间；macOS 程序包顶层仅 `zhan-tie-dan.app/` 与 `THIRD_PARTY_LICENSES.md`，`.app` 内含 `Contents/MacOS/zhan-tie-dan`、`Contents/Info.plist`（CFBundleIconFile=icons、CFBundleExecutable=zhan-tie-dan、CFBundleIdentifier=com.lusrackhall.zhantiedan、CFBundleName=凭证助手）、`Contents/Resources/icons.icns`、`Contents/_CodeSignature/CodeResources`，主二进制可执行且大小在合理区间，`codesign --verify --strict zhan-tie-dan.app` 通过（ad-hoc）；3 个验收包与 1 个教程包 `unzip -t` 通过、包内文件清单与约定一致、`SHA256SUMS` 与包内文件逐个重算一致、PDF 以 `%PDF-` 开头且 HTML/录像非空；输出「核验结论」表格，可整段粘贴到本清单/PR 描述 | |

## J. 三端自动验收报告与教程包怎么看（自动项，CI / Release 产出）

> 目的：发布产品里自带「一眼能看的验证报告」与「面向用户的使用教程」，
> 开发（macOS/WebKit）、测试（CI 三端）、发布（Release 资产）保持一致
> （ztd-b1zo 起）。
>
> 第三方许可相关：许可汇总随两个平台包分发（见 I-1），其正文由
> `python3 -I scripts/verify-third-party-licenses.py` 核验（退出码 0）；
> 发布物不含 LGPL 组件——`textprocessing/fribidi` 由仓库内的自写替身
> `third_party/textprocessing-standin` 提供，上游 LGPL-2.1 的
> textprocessing 不再链接进二进制（见 THIRD_PARTY_LICENSES.md 第 3.4、8 节）。CI 的 acceptance 矩阵每端产出 5 个文件；发版时 release job
> 从 main 同 commit 的 CI run 取回三端工件，打包成 3 个验收包与 1 个教程包
> 随 Release 发布（资产共 6 个）。

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| J-1 | CI：打开 PR / main 的 Actions run，查看 Acceptance（Linux·Chromium / Windows·Chromium / macOS·WebKit）三个 job | 全部绿色；每个 job 的 artifacts 里有 `acceptance-<平台>`（保留 90 天），含业务验收报告.html、验收过程录像.webm、手机侧录像.webm、示例粘贴单.pdf、粘贴单使用教程.html | |
| J-2 | 下载任一端的 `acceptance-<平台>` 工件并解压，双击「业务验收报告.html」 | 单文件离线打开：顶部显示版本/commit/运行环境/浏览器/时间与总分；每一步有判定、过程截图（点击放大）与「▶ 看本步过程」；两段录像可播放并可按步骤跳转；示例 PDF 可打开，含中文与金额大写 | |
| J-3 | 打开「粘贴单使用教程.html」 | 面向用户的 5 步教程（安装启动 / 选择模板 / 填写粘贴单 / 预览与打印·另存 / 手机扫码填单），三段式文案与截图齐全，不出现测试元信息与测试题注（resize 像素占比等）；演示录像可播放、可调速度 | |
| J-4 | 发版后检查 Release 资产 | 共 6 个：双平台程序包、`zhan-tie-dan-tutorial-<tag>.zip`、3 个 `zhan-tie-dan-acceptance-<tag>-<平台>.zip`；每个包内 SHA256SUMS 与文件一致（解压后 `shasum -a 256 -c SHA256SUMS`） | |
| J-5 | release job 发版前提 | tag 指向的 commit 在 main 上的 CI run 必须 completed 且 success（release job 轮询 ≤20 分钟）；否则发布失败——「打 tag 前 main 全绿」是机制而不是约定 | |

> 重发布与超时处置：CI acceptance 工件保留 90 天；对超过 90 天的旧 tag 重新发布
> （rerun release）会因找不到 main 上对应 run 的工件而失败，需先重新触发该
> commit 的 CI（或重新打 tag/构建）。release job 等待 main CI 的窗口见 J-5
> （≤20 分钟）；若 main CI 最坏时长超过等待窗，release job 会失败，待 main CI
> 完成后 rerun release job 即可。

本地发版前自测（不替代 J-1 的 CI 三端证据）：

```bash
cd frontend
npm run acceptance:headless -- --browser=chromium   # Linux/Windows 形态
npm run acceptance:headless -- --browser=webkit     # macOS WKWebView 形态
# 产物在 acceptance-out/；打包演练（三端工件目录可用占位文件）：
python3 -I scripts/package-acceptance.py --tag v0.0.0 \
  --evidence-dir <三端工件目录> --out-dir /tmp/acceptance
```

## K. 数据安全（v0.7.0 新增）

> 目标：确认「数据安全」页的占用查看与备份/导入/更换数据目录行为与实现计划
> 一致。导入**重启应用后生效**；备份包是**明文 zip**（含全部
> 单据与设置），演练请使用演示数据并妥善保管备份文件。

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| K-1 | 打开「数据安全」页（顶栏第三个页签） | 概况卡显示数据目录路径（可复制）与目录来源（环境变量/指针文件/平台默认）、数据库/配置/字体大小与合计占用、有效/已作废单据数、schema 版本、程序版本与上次自动备份时间；路径与「更换数据目录」处的当前目录一致 | |
| K-2 | 对照列表筛选核对单据数 | 概况卡「X 有效 · Y 已作废」与列表的状态筛选结果一致 | |
| K-3 | 点「导出备份」并保存 | 得到 `zhan-tie-dan-backup-YYYYMMDD-HHmmss.zip`；解压后含 `manifest.json`、`zhan-tie-dan.db`、`config.json` 与 `fonts/`（自定义字体，如有）；`manifest.json` 的 `format` 为 `zhan-tie-dan-backup-v1`、`app_schema_version` 与页面 schema 版本一致、`app_version` 与程序版本一致、`font_count` 与 `fonts/` 内文件数一致；数据库文件可用 SQLite 打开；界面明确提示备份为明文 | |
| K-4 | 用损坏/非 zip 文件调 `POST /api/data/import`（或选择该文件导入） | 返回 400 `invalid_backup`，页面显示中文错误；当前数据不变 | |
| K-5 | 导入一份本应用导出的备份 | 校验通过后提示「已校验并暂存，重启应用后生效」；重启前页面顶部有 pending_import 提示；重启后当前数据被替换，`backups/pre-import-<时间>.zip` 生成；自动备份最多保留 5 个 | |
| K-6 | 更换数据目录：选择空文件夹并确认 | 提示重启后生效；重启后应用在目标目录新建空库与默认配置；原数据目录不受影响 | |
| K-7 | 更换数据目录：选择已有 `zhan-tie-dan.db` 的文件夹并确认 | 提示重启后生效；重启后接管该目录数据（列表与文件内数据一致）；若目标库 schema 版本高于当前程序、数据库损坏、`config.json` 非法或目录不可写则拒绝并提示原因 | |
| K-8 | 多套数据演练：分别在两个数据目录各建一张单，来回切换 | 两套数据互不混杂；在 A 目录导出的备份可导入 B 目录（重启后生效），单据不冲突 | |
| K-9 | 核对数据目录指针：用户级 `os.UserConfigDir()/ZhanTieDan/zhan-tie-dan.data-dir` 与旧版 exe 同目录的 `zhan-tie-dan.data-dir` | 优先级 `ZTD_DATA_DIR` > 用户级指针 > 旧 exe 同目录指针（读取成功后自动迁移到用户级）> 平台默认符合 README「数据安全」章节说明；指针为相对路径时按指针文件所在目录解析 | |
| K-10 | 在 `ZTD_DATA_DIR` 生效时调用 `POST /api/data/change-dir` | 返回 400 `env_override`，提示「当前由环境变量 ZTD_DATA_DIR 指定数据目录，更换不会生效」；指针文件不被写入；数据安全页目录来源显示为环境变量 | |
| K-11 | 从旧版升级：把旧版 exe 同目录的 `zhan-tie-dan.data-dir`（指向已有数据目录）放到新版 exe 同目录后启动 | 用户级位置 `os.UserConfigDir()/ZhanTieDan/zhan-tie-dan.data-dir` 自动生成且内容与旧指针的解析结果一致（相对路径会按旧 exe 目录解析为绝对路径）；列表沿用旧数据目录的数据；删除旧指针后重启仍使用该目录（用户级指针优先） | |
| K-12 | 模拟升级后列表为空（旧指针不在新 exe 同目录）：在「数据安全 → 更换数据目录」选择旧数据目录并重启 | 列表恢复为旧数据；用户级指针指向该目录；README「升级后列表为空」恢复说明可照做 | |

## L. 网络设置与固定端口（v0.7.2 新增）

> 目标：确认桌面模式使用**固定端口**语义——端口被占用时不再静默顺延，手机入口
> 只在配置端口上可用；端口可在界面查看/修改，修改必须提示「已打印的二维码海报
> 将失效」且「重启此工作目录业务服务」后生效；`ZTD_HTTP_PORT` 覆盖时界面只读。

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| L-1 | 打开「数据安全」页，查看「网络设置」区块 | 显示 `.network-settings`；`.network-port-current` 含配置端口与当前生效端口（默认均为 6680）；`.network-port-source` 显示「配置文件（config）」；修改端口输入框（1024–65535）与「保存端口」按钮可用 | |
| L-2 | 在「网络设置」输入新端口（如 6700）并点「保存端口」，先在确认框点「取消」，再重复并点「确定」 | 第一次取消后不发请求、端口不变；第二次确认框文案必须含「已打印的二维码海报将失效」；确认后保存成功并显示「端口已保存为 6700，请点「重启此工作目录业务服务」使其生效；生效后重新打印二维码海报。」；点 `.network-restart-service` 后生效端口变为 6700 | |
| L-3 | 打开「手机填单」海报页，查看端口区 | 出现 `.poster-port`（配置端口与当前生效端口）与「修改端口」按钮；修改流程复用同一确认文案与重启提示 | |
| L-4 | 用其它程序占住某工作目录的配置端口（如 6680）后启动桌面程序 | 该工作目录业务服务不启动（state=port_in_use、effective_port=0、不回落），主窗口 `.port-error-banner[role=alert]` 显示 port_in_use 错误与处理指引（关程序/换端口/重试）；其它工作目录照常；该目录 `GET /api/qrcode.png` 返回 503 `port_conflict`；按指引处理后 `.port-error-retry` 可恢复 | |
| L-5 | 在第一个实例运行时再次双击启动程序（同一数据目录） | v0.7.6 补充 3 起为全局唯一客户端：已有主窗口（含托盘隐藏）被唤起置前，第二个进程立即退出，无第二窗口/服务；见 O-18..O-31 | |
| L-6 | 设置 `ZTD_HTTP_PORT`（如 9100）后启动，打开「数据安全 → 网络设置」并尝试修改 | `.network-port-source` 显示「环境变量 ZTD_HTTP_PORT（env）」；输入框与「保存端口」均禁用；直接调 `PUT /api/settings/network` 返回 409 `env_override`，配置文件不被改写 | |
| L-7 | 以 `-headless` 启动并占住配置端口 | headless 保留原有 10 个端口顺延行为，启动日志输出配置端口、实际端口与冲突状态；`/api/app/info` 的 `effective_port` 为实际端口 | |

## M. v0.7.3 真机回归（SSE 实时刷新 / 数据目录迁移 / 列表）

> 目标：确认 v0.7.3 三条修复在真机上成立——桌面窗口直连本机 TCP 后 SSE 真正
> 可用；数据目录指针保存在用户级配置目录并自动迁移旧 exe 指针；列表重构后
> 排序/搜索/双击打开可用。自动化等价断言见 H-1 与 CI 三端 acceptance。

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| M-1 | 启动 macOS 桌面程序，查看服务启动日志 | 日志出现「SSE 已连接」且 `subscribers` ≥ 1（桌面列表页的 EventSource 已建立） | |
| M-2 | 保持桌面列表页不切换，用浏览器打开 `http://<本机>:<端口>/m/` 提交一张粘贴单 | 桌面列表约 1 秒内自动出现新行，无需切页或手动刷新；截图/录像留档 | |
| M-3 | 按 K-11 演练旧 exe 同目录指针升级 | 用户级指针自动生成且内容一致，列表沿用旧数据目录；证据留档 | |
| M-4 | 按 K-12 演练升级后列表为空的恢复路径 | 重新选择旧数据目录并重启后列表恢复，用户级指针指向旧目录 | |

## N. 托盘常驻（v0.7.5 新增）

> 目标：确认关闭主窗口只隐藏到托盘、本机 HTTP 服务继续可用，托盘菜单可打开主窗口与退出。
> 人工验证证据要求（各平台人工验证记录）：逐平台记录验证环境（系统版本）、验证日期
> 与截图或录屏证据；无真机验证的平台如实注明「未验证」及原因，不得虚报。

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| N-1 | 启动非 headless 桌面程序 → 关闭主窗口 → 查看进程与 `curl http://127.0.0.1:<端口>/api/app/info` → 托盘菜单点「打开主窗口」 → 托盘菜单点「退出」 | 窗口消失但进程仍在、`/api/app/info` 仍返回 200；托盘有图标，菜单有「打开主窗口」「退出」；点「打开主窗口」窗口恢复；点「退出」后进程结束 | macOS 27.2 图形会话（2026-12-15）：通过（托盘菜单含「打开主窗口」「退出」；关窗后窗口消失、进程仍在、`/api/app/info` 仍返回 200；「打开主窗口」窗口恢复；「退出」进程结束）。Windows：未验证（无 Windows 真机）；Linux：未验证（无 Linux 真机） |

## O. 全局唯一客户端 + 每工作目录业务服务（v0.7.6 补充 3 最终模型）

> 目标：确认「客户端 = 全局唯一的窗口生命周期；业务服务 = 每个工作目录一套」。
> 补充 3 取代 Addendum 1/2 的按数据目录多实例/多窗口/`--data-dir` 新进程模型。
> 以下对应 requirements 补充 3 的 S-1..S-14 验收矩阵。

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| O-18 | 全新安装，无绑定 | 主窗口内出现工作目录选择页；新建（选文件夹→起名→可设默认）后该工作目录业务服务起在它的配置端口（默认 6680），进入主界面（S-1）  | 未做（无 GUI 会话）；自动化等价断言见 plans/data-dir-binding-v1/evidence/ztd-cpjsc/manual-O-acceptance.md |
| O-19 | 已有多个工作目录冷启动 | 所有已绑定工作目录的业务服务各自起在各自配置端口；选择页逐项显示端口与状态（S-2）  | 未做（无 GUI 会话）；自动化等价断言见 plans/data-dir-binding-v1/evidence/ztd-cpjsc/manual-O-acceptance.md |
| O-20 | 顶栏切换工作目录 | 同一窗口立即切到该目录的界面/接口（数据、模板、设置全是该目录的），不新窗口、不新进程、不重启（S-3）  | 未做（无 GUI 会话）；自动化等价断言见 plans/data-dir-binding-v1/evidence/ztd-cpjsc/manual-O-acceptance.md |
| O-21 | 客户端已运行时再次双击/快捷方式/带 `--data-dir` | 已有主窗口恢复并置前；无第二进程、无第二窗口；当前工作目录不变（S-4）  | 未做（无 GUI 会话）；自动化等价断言见 plans/data-dir-binding-v1/evidence/ztd-cpjsc/manual-O-acceptance.md |
| O-22 | 两个工作目录分别配 6680 / 6681 | 各自 running，互不干扰，二维码分别带各自端口（S-5）  | 未做（无 GUI 会话）；自动化等价断言见 plans/data-dir-binding-v1/evidence/ztd-cpjsc/manual-O-acceptance.md |
| O-23 | 改大端端口保存（配置=新，服务还在旧） | 该工作目录持续显示 restart_required 错误 +「重启此工作目录业务服务」；点击后按新端口重起成功，提示消失；二维码用新端口（S-6）  | 未做（无 GUI 会话）；自动化等价断言见 plans/data-dir-binding-v1/evidence/ztd-cpjsc/manual-O-acceptance.md |
| O-24 | 改到一个被其它程序占用的端口并重启服务 | 不回落；显示 port_in_use 错误与处理指引（关程序 / 换端口 / 重试）；其它工作目录不受影响（S-7）  | 未做（无 GUI 会话）；自动化等价断言见 plans/data-dir-binding-v1/evidence/ztd-cpjsc/manual-O-acceptance.md |
| O-25 | 启动时配置端口被其它程序占用 | 该工作目录不启动，主窗口可见错误指引；其它工作目录照常运行；不能生成该目录二维码（S-8）  | 未做（无 GUI 会话）；自动化等价断言见 plans/data-dir-binding-v1/evidence/ztd-cpjsc/manual-O-acceptance.md |
| O-26 | 两个工作目录配置了同一端口 | 两者都标 port_conflict_workdir（指名对方）并要求改其一；不悄悄让一个赢；保存端口时直接拒绝同值（S-9）  | 未做（无 GUI 会话）；自动化等价断言见 plans/data-dir-binding-v1/evidence/ztd-cpjsc/manual-O-acceptance.md |
| O-27 | 工作目录业务服务失败时切换/使用别的工作目录 | 正常切换、正常使用，无连带失败（S-10）  | 未做（无 GUI 会话）；自动化等价断言见 plans/data-dir-binding-v1/evidence/ztd-cpjsc/manual-O-acceptance.md |
| O-28 | 新建/重命名/设默认/移除工作目录 | 新建即起服务；重命名/设默认即时；移除先停服务、只删登记不删文件（S-11）  | 未做（无 GUI 会话）；自动化等价断言见 plans/data-dir-binding-v1/evidence/ztd-cpjsc/manual-O-acceptance.md |
| O-29 | 关窗到托盘 / 退出 | 托盘期所有业务服务仍在；退出后全停，下次启动重新起（S-12）  | 未做（无 GUI 会话）；自动化等价断言见 plans/data-dir-binding-v1/evidence/ztd-cpjsc/manual-O-acceptance.md |
| O-30 | 从 v0.7.5 升级 | 旧指针/默认数据自动成为唯一工作目录；不丢数据；首次进入选择页（S-13）  | 未做（无 GUI 会话）；自动化等价断言见 plans/data-dir-binding-v1/evidence/ztd-cpjsc/manual-O-acceptance.md |
| O-31 | `-headless` 测试路径 | 行为不变：单目录单服务、无 SingleInstance（S-14）  | 未做（无 GUI 会话）；自动化等价断言见 plans/data-dir-binding-v1/evidence/ztd-cpjsc/manual-O-acceptance.md |

## P. 工作目录选择页 UX 重设计（v0.7.7）

> 目标：确认选择页信息层级、卡片化、文案精简，以及顶栏「返回工作目录选择页」入口。

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| P-1 | 打开工作目录选择页（有多个工作目录） | 页头（凭证助手 →「选择工作目录」→「选择一个工作目录进入」）；默认工作目录主卡片（「进入默认工作目录」主按钮）；「全部工作目录」卡片列表（名称/路径/端口/中文状态 pill/默认·当前徽标/「进入」）；旧两段长说明与 hint 不再出现 | |
| P-2 | 无工作目录时打开选择页 → 点「新建工作目录…」 | 空状态卡片「还没有工作目录」+「选择一个文件夹，作为你的第一个工作目录」+「新建工作目录…」；新建面板：标题「新建工作目录」、选择文件夹…、名称、设为默认工作目录、创建并进入、取消 | |
| P-3 | 顶栏工作目录切换器菜单底部点「返回工作目录选择页」 | 同窗口回到选择页；当前工作目录卡有「当前」徽标；切换器状态文案为中文（运行中/端口被占用/端口冲突/待重启/服务异常） | |
| P-4 | 从选择页点其他工作目录的「进入」 | 同窗口切到该工作目录（S-3 不回归） | |
| P-5 | 触发 port_in_use / port_conflict_workdir / restart_required 错误 | 错误横幅为标题 + 一行文案（带工作目录名/端口/原因/指引），原 port-error-banner[role=alert] 与 3 个按钮（port-error-retry / port-error-change-port / port-error-restart-service）保留 | |
| P-6 | 选择页停留输入名称时等 3 秒轮询 | 数据未变化不重绘；输入不被打断、焦点不丢；已展开的新建面板不闪 | |
| P-7 | `-headless` 下 GET /api/workdirs | chooser_url 为空串；顶栏工作目录菜单无「返回工作目录选择页」入口；切换器仍在 | |

## Q. 工作目录新建端口自动分配与冲突修复（v0.7.8）

> 目标：确认新建/添加工作目录自动分配可用端口（原运行目录不受影响），以及 port_conflict_workdir 可一键「自动分配端口」。

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| Q-1 | 原工作目录（6680）运行中 → 选择页「新建工作目录…」选空文件夹并创建 | 原目录仍「运行中」、端口不变可进；新目录自动显示端口 ≠6680 且「运行中」可进（不再 port_conflict_workdir） | |
| Q-2 | 添加已有数据目录（其 config 用 6680 撞原目录） | 自动分配新端口并起服务，原目录不受影响 | |
| Q-3 | 旧同端口冲突页面 → 点「自动分配端口」 | 该目录变「运行中」，端口为新的可用端口（不再提示手改 config） | |
| Q-4 | 外部程序占用 6681 → 新建目录 | 自动跳到下一个可用端口，不报 port_in_use | |
| Q-5 | 无回归：手动保存同端口、port_in_use、S-1..S-14/P-1..P-7 | 手动保存同端口 409 `port_conflict_workdir`、port_in_use 不回落、S/P 不回归 | |

## R. 模板新增「收款方」字段（v0.7.9）

> 目标：确认新增 4 个带「收款方」填写项字段的模板（非签字栏），8 个模板注册表/下拉/版式/文档全链路正确。

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| R-1 | 打开「当前模板」下拉框 | 恰有 8 个模板：原 4 个顺序不变（`simple-a4-hw`、`simple-a4-rb`、`standard-a4-hw`、`standard-a4-rb`），新增 4 个在末尾依次为 `simple-a4-hw-payee`「简明粘贴单（经办人+证明人+收款方）」、`simple-a4-rb-payee`「简明粘贴单（报销人+收款方）」、`standard-a4-hw-payee`「标准粘贴单（经办人+证明人+收款方）」、`standard-a4-rb-payee`「标准粘贴单（报销人+收款方）」；默认仍 `simple-a4-hw` | |
| R-2 | 当前模板切到 `simple-a4-rb-payee` → 打开新建页 | 出现必填「收款方」字段（模板专有字段，非 Core）；填「收款方」值 → 右侧 sketch 顶部日期行显示「收款方：<值>」→ 提交预览/PDF 正确，签字区仍 1 栏（报销人） | |
| R-3 | 当前模板切到 `simple-a4-hw-payee` → 打开新建页 | 有「证明人」+「收款方」两个字段；签字区仍 2 栏（经办人、证明人），收款方不在签字区（无签字线、无灰色签名姓名） | |
| R-4 | `standard-a4-hw-payee` / `standard-a4-rb-payee` 同 R-2/R-3 | 标准版日期空位之后（日期 slots 结束 + gap）印「收款方：<值>」；签字区 4 / 3 栏；无签字线、无灰色签名姓名、不增签字栏数 | |
| R-5 | 模板设置里把「收款方」标签改名；缺收款方提交；超 20 字；原 4 模板回归 | 标签覆盖「收款方」改名生效；缺收款方 400 `field_required`；超 20 字 `field_too_long`；extra 只收本模板声明 key；原 4 模板无回归 | |

## S. 模板设置空白模板预览（v0.7.10）

> 目标：确认模板设置页每个模板卡片都有「预览」按钮，点开可看无数据空白模板的全尺寸版式，关闭不改当前状态。

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| S-1 | 打开「模板设置」页 | 每个模板卡片都有「预览」按钮（`.template-card-preview`，共 8 个，不嵌在卡片主体按钮内） | |
| S-2 | 点任一模板的「预览」按钮 | 打开「模板预览」弹层（`.template-preview-dialog`）：模板名 +「空白模板（未填数据）」+ 大尺寸空白版式图（约 1040px 宽、297:210 等比）；能看清全部预印标签（含收款方/证明人/签字栏差异），无示例数据 | |
| S-3 | 点「关闭」按钮 / 点遮罩 / 按 Esc | 弹层关闭；不改当前模板、已选模板与标签设置 | |
| S-4 | 改标签覆盖、预印色并保存后重开预览 | 预览按最新标签与预印色显示（未覆盖时用默认标签） | |
| S-5 | 无回归：模板切换、新建、预览等原流程 | 原功能不受影响 | |

## T. 标准粘贴单版式微调（v0.7.11）

> 目标：确认标准版 4 个模板金额行只保留两端分隔线、带收款方模板的收款方离开日期且在日期行中部，简明版零回归。

| 编号 | 步骤 | 预期结果 | 实测结果 |
|---|---|---|---|
| T-1 | 预览标准版 4 模板（`standard-a4-hw` / `standard-a4-rb` / `standard-a4-hw-payee` / `standard-a4-rb-payee`）的金额行 | 金额行只有「亿」左边（`lay.AmountLabel.Right()`）与「分」右边（`lay.Total.X`）两条竖线，连同左标签格/右合计格共 3 条；中间 10 条单位竖线消失；11 个单位字与黑色大写数字位置不变；sketch 与 PDF 一致 | |
| T-2 | 预览 `standard-a4-hw-payee` / `standard-a4-rb-payee`，填收款方值并改标签覆盖 | 收款方在日期行中部、明显离开日期（距日期结束 ≥10mm，实取 16mm + sigGap）、与右侧「单据及附件共」不重叠；标签覆盖与值显示正常；简明版收款方位置不变 | |
| T-3 | 回归简明版 4 模板与模板设置预览/新建页 sketch | 简明版 4 模板零回归；标准版 sketch 新建页实时预览、模板设置预览/卡片缩略图与 PDF 一致 | |

## U. mDNS 手机入口（v0.7.12）

> 目标：确认每工作目录独立的「使用 mDNS 主机名」开关（默认关）：开 = `http://zhan-tie-dan.local:<port>/m`，关 = 原 IP:端口。

| 编号 | 步骤 | 预期结果 | 实测结果 |
| --- | --- | --- | --- |
| U-1 | 默认（`http.mdns` 未配置或 false）打开手机扫码页 / 请求 GET /api/qrcode.png | X-Mobile-URL 与现状完全一致（`http://<lan-ip>:<port>/m`），既有测试全过 | 自动化（2026-12-30，macOS 27.3，`acceptance-headless.mjs` 第 19 步）：通过——`/api/settings/network` 默认 `mdns=false`、`mdns_active=false`、`mdns_error=""`；`GET /api/qrcode.png` 200 且 `X-Mobile-URL=http://10.8.10.110:55267/m`；`httpapi` 单测 `TestNetworkSettingGet` / `TestQRCode` 通过。真机 GUI：未做（无 GUI 会话）。 |
| U-2 | 打开「使用 mDNS 主机名（.local）」开关并保存 | 二维码/海报 URL 变为 `http://zhan-tie-dan.local:<port>/m`；X-Mobile-URLs 首选该 hostname URL 且其后仍有 IP 候选；二维码内容即该 URL | 自动化（2026-12-30，macOS 27.3）：通过——`acceptance-headless.mjs` 第 19 步在 `-headless` 真实进程中启动 mDNS 广播（`mdns_active=true`、`mdns_error=""`），`X-Mobile-URL=http://zhan-tie-dan.local:55267/m`、`X-Mobile-URLs` 首位为 hostname URL 并含 2 个 IP 候选；`internal/mdnsadv` 真实组播集成测试 `TestAdvertiserRealMulticastQuery` 通过（同机 miekg/dns A 查询收到首选 IP 10.8.10.110，Stop 后不再应答）；启动失败路径由 `TestManagerNetworkSettingMDNSStartFailureHTTP` 覆盖（`mdns_active=false`、`mdns_error` 含原因、二维码回退 IP URL）。 |
| U-3 | 关闭开关并保存 | 二维码立即回到 `http://<lan-ip>:<port>/m`，原样 | 自动化（2026-12-30，macOS 27.3，`acceptance-headless.mjs` 第 19 步）：通过——`PUT {"mdns":false}` → 200 `mdns=false`、`mdns_active=false`、`mdns_error=""`，`X-Mobile-URL` 回到 `http://10.8.10.110:55267/m`。 |
| U-4 | 两个工作目录，一个开一个不开 | 两目录 `http.mdns` 各自独立生效，一开一关互不影响；同机多目录都开只广播一份 | 自动化（Go 单测）：`worksvc` `TestManagerSyncMDNS`、`TestManagerSyncMDNSOnStartup`、`TestManagerSyncMDNSSingleBroadcastForMultipleDirs` 覆盖两目录都开只 Start 一次、只关一个仍运行、全关才 Stop（进程级单例广播）。真实双目录进程级抓包：未实测（无 GUI 会话）；自动化等价覆盖同一进程只创建一份 `mdnsadv.Advertiser`。 |
| U-5 | 手机（iOS / Android 12+）与电脑同一 Wi-Fi 扫码 | 能解析 `zhan-tie-dan.local` 并打开 `/m` | **未实测（无 iOS / Android 12+ 真机）**。同机自动化等价验证（2026-12-30，macOS 27.3，en1 10.8.10.110）：`TestAdvertiserRealMulticastQuery` 通过——绑定首选 IP 所在网卡向 224.0.0.251:5353 发真实 mDNS A 查询，收到 `zhan-tie-dan.local → 10.8.10.110` 应答。已知限制：较旧 Android、开启 AP 隔离/组播过滤/部分 VPN 的网络可能无法解析 `.local`，此时关闭开关回退 IP 地址（README / deployment-windows 已注明）。 |
| U-6 | 重启应用 / IP 变化后，用已打印的旧海报扫码 | 仍可打开（mDNS 现场解析到新 IP） | **真机重启/IP 变化实测：未做**（无 iOS / Android 真机，未改 DHCP）。自动化等价验证：`mdnsadv` 单测覆盖 IP 变化时旧地址 TTL=0 goodbye + 新地址 announce、Stop 发送 goodbye、首选 IP 换网卡时在新网卡重建监听并 goodbye/announce、找不到网卡时下周期重查；真实组播测试覆盖 Stop 后不再应答。缓存失效后客户端重新查询即可解析到新 IP。 |

## V. 同字段模板样式切换 + 每模板四边边距（v0.7.13）

> 目标：确认有效粘贴单可在字段 key 集合完全相同的模板间只换版式（字段值原样保留），以及每个模板可独立调整四边边距（默认=现状；改后 PDF 与前端示意同步）。

| 编号 | 步骤 | 预期结果 | 实测结果 |
| --- | --- | --- | --- |
| V-1 | 列表行「换样式」：有效单点击 `.row-switch-btn` 弹 `.switch-style-dialog` | 弹窗含单号、当前模板 → 目标模板名与「字段内容不变」说明；确认后行模板标签/右侧预览 PDF/打印按新版式渲染并提示成功，字段值（摘要/经办人/金额/日期/附件数/证明人）全部保留；SSE 发布 `template_changed` | 自动化（2026-12-30，macOS 27.3，`acceptance-headless.mjs` 第 20 步）：通过——有效单行 `.row-switch-btn` 打开 `.switch-style-dialog`（含单号、「简明粘贴单（经办人+证明人）→ 标准粘贴单（经办人+证明人）」与「字段内容不变」）；确认后行 `.template-tag` 变为标准模板名、`.list-notice` 提示成功、右侧预览 canvas 非白重新渲染（非白占比 0.002）；API：`POST /api/slips` 带 `switchable_templates=[standard-a4-hw]`，`PUT /api/slips/{id}/template` 200 后 template_id/template_name/fields 换新且 summary/handler/amount_cents/amount_upper/slip_date/attachments/extra.witness 逐项不变、切回 200；`template_switch_test.go` 覆盖 SSE `template_changed` 与 PDF 按新模板边距渲染。 |
| V-2 | 取消 / Esc / 点遮罩关闭弹窗 | 取消、Esc、点遮罩均不产生任何改动（API 数据与行模板标签不变） | 自动化（2026-12-30，macOS 27.3，`acceptance-headless.mjs` 第 20 步）：通过——取消 / Esc / 点遮罩三种方式均关闭弹窗，且 API 与行模板标签保持原模板不变。 |
| V-3 | 字段集合不同的模板不可互切 | 界面无入口（`switchable_templates` 仅同字段搭档）；`PUT /api/slips/{id}/template` 返回 409 `incompatible_template`（中文 detail）；未注册 400 `invalid_template`、不存在 404 | 自动化（2026-12-30，macOS 27.3，`acceptance-headless.mjs` 第 20 步 + Go 单测）：通过——`PUT` 切 `standard-a4-rb` 返回 409 `incompatible_template`；界面只给同字段搭档入口（`switchable_templates` 仅含同字段集合模板）；未注册模板 400 `invalid_template`、不存在单 404、空 template_id 400（`template_switch_test.go`）。 |
| V-4 | 已作废单不可切换 | 作废单行无「换样式」按钮、`switchable_templates` 为 `[]`；API 409 `not_active` | 自动化（2026-12-30，macOS 27.3，`acceptance-headless.mjs` 第 20 步 + Go 单测）：通过——作废单行无 `.row-switch-btn`；API 切换作废单返回 409 `not_active`（`template_switch_test.go` / `TestSwitchSlipTemplateRejections`）。 |
| V-5 | 模板设置页四边边距 | 默认值=现状（不改时版式零变化）；改四边保存后模板卡缩略图/空白预览/新建表单右侧示意/PDF 同步按新边距渲染（sketch 外框随 left/right/top/bottom 变化）；「恢复默认」回落到现状；越界输入被拒（400 `invalid_margins` 中文原因）且保存按钮禁用；每模板独立（改 A 不影响 B）；`print.margins` 等于默认时删除该条 | 自动化（2026-12-30，macOS 27.3，`acceptance-headless.mjs` 第 21 步 + Go 单测）：通过——8 模板默认 `margins == default_margins`（simple top=30、standard top=36）、顶层 `margin_limits` 含 simple/standard 的 min/max/min_form_width/min_form_height；`PUT /api/settings/template-margins` simple-a4-hw `{20,16,34,30}` → 200 生效且其它模板仍默认，越界 top=10 → 400 `invalid_margins`（含「上边距」）、未知模板 400 `invalid_template`；界面 `.margin-row` 4 输入 20/16/34/30，模板卡与空白预览 sketch 外框 x=20,y=34,w=261,h=146，上边距填 10 →「上边距不能小于 22mm」且保存禁用，恢复默认 → 12/12/30/26、外框 x=12,y=30,w=273,h=154，保存 →「边距已保存；预览与之后打印的 PDF 立即生效。」且新建表单示意 sketch 同步；`settings_test.go` 覆盖 config.json 写入/重载/等于默认时删除、标签保存保留边距、每模板独立；`template_margins_test.go` 覆盖 PDF 按配置边距渲染。 |
| V-6 | 回归 | 默认边距下 PDF 几何与 v0.7.12 逐项一致（既有 pdfgen 几何测试全过）；旧 `config.json` 无 `print.margins` 零迁移；`print.margins` 未知模板键报错、非法数值条目回落默认；`ValidateFile` 同口径 | 自动化（Go 单测，2026-12-30）：通过——`go test -count=1 ./internal/template ./internal/slip ./internal/store ./internal/config ./internal/pdfgen ./internal/httpapi` 全 ok；默认/零值边距几何与 v0.7.12 逐项一致（`pdfgen/margins_test.go` 零值与默认等价断言，既有 `drawers_test.go` 几何断言改从 `template.DefaultMargins` 推导）；旧 `config.json` 无 `print.margins` → `Print.Margins == nil` 零迁移；`print.margins` 未知模板键报错、非法数值/缺边条目回落默认、`ValidateFile` 同口径（`config_test.go`）。 |

## 结果汇总

| 分区 | 通过 | 失败 | 备注 |
|---|---|---|---|
| A 构建与启动 | | | |
| B 桌面全链路 | | | |
| C 管理面板 | | | |
| D 手机扫码 | | | |
| E 打印打样 | | | |
| F 可靠性与数据 | | | |
| G macOS 热修 | | | |
| H 发布前自动冒烟 | | | |
| I 发版后核验 | | | |
| J 三端验收报告与教程包 | | | |
| K 数据安全 | | | |
| L 网络设置与固定端口 | | | |
| M v0.7.3 真机回归 | | | |
| N 托盘常驻 | | | |
| O 全局唯一客户端 + 每工作目录业务服务 | | | |
| P 工作目录选择页 UX 重设计 | | | |
| Q 工作目录新建端口自动分配与冲突修复 | | | |
| R 模板新增「收款方」字段 | | | |
| S 模板设置空白模板预览 | | | |
| T 标准粘贴单版式微调 | | | |
| U mDNS 手机入口 | | | |
| V 同字段模板样式切换 + 每模板四边边距 | | | |

验收结论：☐ 通过　☐ 有条件通过（附问题清单）　☐ 不通过

验收人 / 日期：＿＿＿＿＿＿＿＿＿＿
