---
plan_slug: paste-slip
phase: tasks
rig: zhan_tie_dan
rig_root: /Volumes/SSD980/dsh-safe/zhan_tie_dan
artifact_root: /Volumes/SSD980/dsh-safe/zhan_tie_dan/plans
requirements_file: /Volumes/SSD980/dsh-safe/zhan_tie_dan/plans/paste-slip/requirements.md
implementation_plan_file: /Volumes/SSD980/dsh-safe/zhan_tie_dan/plans/paste-slip/implementation-plan.md
status: created
created_at: '2026-12-04T05:20:00Z'
updated_at: '2026-12-04T05:22:42Z'
created_beads_at: '2026-12-04T05:22:42Z'
---

# Tasks: 粘贴单 v1

全部任务归入一个实现 convoy（ps-impl），按依赖顺序推进：

| key | 类型 | 内容 | 依赖 |
|---|---|---|---|
| ps-scaffold | task P0 | Wails v3 + Vue 3 工程脚手架（go:embed、dev 脚本） | — |
| ps-store | task P1 | SQLite store + slip 模型（ID 生成、状态机、迁移） | ps-scaffold |
| ps-pdfgen | feature P1 | canvas 绘制横版绿印粘贴单 PDF（中文字体） | ps-scaffold |
| ps-httpapi | task P1 | 本机 HTTP API + /app /m 路由（管理面回环限制） | ps-scaffold, ps-store, ps-pdfgen |
| ps-desktop-ui | feature P1 | 桌面：新建表单 + PDF.js 预览 + 打印/另存 | ps-httpapi |
| ps-admin-ui | feature P2 | 管理面板：列表/筛选/作废/重打 | ps-desktop-ui |
| ps-mobile-ui | feature P2 | 手机页：表单 + 预览 + 下载 PDF/导出图片/打印 | ps-httpapi |
| ps-qr | task P2 | 局域网 IP 探测 + 二维码入口 | ps-httpapi, ps-mobile-ui |
| ps-package | chore P2 | Windows 构建脚本 + 部署文档 + 验收清单 | ps-desktop-ui, ps-admin-ui, ps-mobile-ui, ps-qr |

## Bead Creation Payload

```yaml
target_rig: zhan_tie_dan
labels: [paste-slip, v1]
convoys:
  - key: ps-impl
    title: 粘贴单 v1 实现
    description: "按 plans/paste-slip 的需求与实现方案实现粘贴单 v1：Wails v3 + Vue 3 桌面客户端、本机 HTTP、手机扫码页、canvas PDF 生成与管理面板。"
    beads:
      - key: ps-scaffold
        title: "工程脚手架：Wails v3 + Vue 3 + go:embed"
        type: task
        priority: P0
        description: "初始化 rig 仓库工程骨架：cmd/zhan-tie-dan（Wails v3 入口）、internal/ 各包空实现、frontend/（Vite + Vue 3 + TS，desktop 与 mobile 两个入口）、scripts/ dev 脚本；前端构建产物 go:embed 进二进制；wails3 dev 能打开窗口显示占位页。参考先例 /Volumes/SSD980/dsh-safe/tengshou 的壳与前端模式。"
        acceptance_criteria:
          - "wails3 dev 打开窗口并显示 Vue 占位页"
          - "go build ./... 通过；前端 npm run build 产物被 go:embed 打进二进制"
          - "目录结构符合 plans/paste-slip/implementation-plan.md"
        files: [cmd/zhan-tie-dan, internal, frontend, scripts]
        verification: ["wails3 dev（手测）", "go build ./...", "cd frontend && npm ci && npm run build"]
      - key: ps-store
        title: "SQLite 存储与 slip 模型"
        type: task
        priority: P1
        description: "modernc.org/sqlite（无 CGO）实现 store 与 slip 模型：slip 表（id/summary/handler/source/status/created_at/updated_at/voided_at）、WAL、迁移；ID 形如 PS-YYYYMMDD-NNNN 且当日序号并发安全；状态机 active→voided；数据目录 Windows %LOCALAPPDATA%/ZhanTieDan、dev 模式 ./data。"
        acceptance_criteria:
          - "slip CRUD 与作废状态机单测覆盖（t.TempDir 临时库）"
          - "ID 生成并发安全且格式正确"
          - "DB 迁移幂等；WAL 开启"
        dependencies: [ps-scaffold]
        files: [internal/store, internal/slip]
        verification: ["go test ./internal/store ./internal/slip"]
      - key: ps-pdfgen
        title: "canvas 粘贴单 PDF 生成器"
        type: feature
        priority: P1
        description: "tdewolff/canvas 矢量绘制 A4 横版绿印粘贴单（297x210mm、绿 #0f7a58、标题/年月日留空/大粘贴区/右侧竖栏/底部横栏），摘要印入费用名称格、经办人印入报销人格，其余留空；中文字体解析沿用 tengshou pdfdoc/fonts.go 策略（用户字体目录 > 系统宋体 > 开源字体），含缺字探针与安全字体特性。版式事实来源为本模块，蓝本见 /Volumes/SSD980/dsh-safe_scratch/zhan-tie-dan-template/template.html。"
        acceptance_criteria:
          - "输入摘要+经办人输出单页 A4 横向 PDF，几何与蓝本一致（golden 测试）"
          - "中文正常嵌入，关键文字可提取（无 U+FFFD）"
          - "摘要换行、长文本不溢出费用名称格"
        dependencies: [ps-scaffold]
        files: [internal/pdfgen]
        verification: ["go test ./internal/pdfgen", "生成样例 PDF 与实物照片人工比对"]
      - key: ps-httpapi
        title: "本机 HTTP API 与服务路由"
        type: task
        priority: P1
        description: "internal/httpapi：POST /api/slips、GET /api/slips?status=、GET /api/slips/{id}、GET /api/slips/{id}/pdf、POST /api/slips/{id}/void、GET /api/qrcode.png、GET /app、GET /m；监听 0.0.0.0:6680（可配）；管理类接口仅接受回环来源；前端静态资源 go:embed。"
        acceptance_criteria:
          - "全部端点 httptest 覆盖，含回环限制与错误码"
          - "手机路径 /m 与 API 可从局域网访问，管理面仅回环"
          - "端口可通过配置修改"
        dependencies: [ps-scaffold, ps-store, ps-pdfgen]
        files: [internal/httpapi, internal/app, internal/config]
        verification: ["go test ./internal/httpapi", "curl 冒烟各端点"]
      - key: ps-desktop-ui
        title: "桌面 UI：新建表单 + PDF.js 预览 + 打印/另存"
        type: feature
        priority: P1
        description: "Vue 桌面界面（/app）：新建（摘要 textarea、经办人、提交校验）、预览页（PDF.js 渲染 pdf_url，按钮：打印打开系统 PDF 阅读器、另存 PDF 走保存对话框）、入口导向列表。打不开/服务未就绪时有错误提示。"
        acceptance_criteria:
          - "桌面全链路手测通过：新建→预览→打印/另存"
          - "表单空值/超长有提示；提交失败有反馈"
          - "预览与最终打印为同一 PDF"
        dependencies: [ps-httpapi]
        files: [frontend/src/desktop]
        verification: ["wails3 dev 手测全链路"]
      - key: ps-admin-ui
        title: "管理面板：列表/筛选/作废/重打"
        type: feature
        priority: P2
        description: "列表页显示摘要、经办人、时间、来源、状态；按状态筛选；作废二次确认；重打打开 PDF 预览；作废记录保留可查。"
        acceptance_criteria:
          - "列表/筛选/作废/重打全部可用，状态迁移正确"
          - "作废后默认列表隐藏、可筛选查看"
        dependencies: [ps-desktop-ui]
        files: [frontend/src/desktop]
        verification: ["wails3 dev 手测"]
      - key: ps-mobile-ui
        title: "手机网页：表单 + 预览 + 下载/导出图片/打印"
        type: feature
        priority: P2
        description: "手机端 /m：表单（同字段）→ 提交 → 预览页（pdf.js 渲染到 canvas）→ 下载 PDF、导出 A4 PNG、window.print 打印（有打印机时）。移动端布局适配，单页操作尽量少点击。"
        acceptance_criteria:
          - "手机浏览器扫码打开、提交、预览、下载 PDF、导出 A4 图片全流程通过"
          - "window.print 打印样式输出与预览一致（有打印条件时）"
          - "提交后的记录出现在桌面管理列表"
        dependencies: [ps-httpapi]
        files: [frontend/src/mobile]
        verification: ["手机同网实测全流程"]
      - key: ps-qr
        title: "局域网 IP 探测与二维码入口"
        type: task
        priority: P2
        description: "internal/netinfo 探测当前非回环 IPv4；后端生成指向 http://<lan-ip>:<port>/m 的二维码 PNG（skip2/go-qrcode）；桌面页显示二维码；多网卡/IP 缺失时给提示。"
        acceptance_criteria:
          - "桌面页二维码可被手机扫开 /m"
          - "IP 变化重启后二维码地址自动更新"
          - "无局域网 IP 时有明确提示"
        dependencies: [ps-httpapi, ps-mobile-ui]
        files: [internal/netinfo, frontend/src/desktop]
        verification: ["手机实测扫码"]
      - key: ps-package
        title: "Windows 构建与部署文档"
        type: chore
        priority: P2
        description: "scripts/build-windows.ps1（wails3 build）；README 部署说明：WebView2 运行时、数据目录与备份、可选开机自启（启动文件夹快捷方式）；附打印与扫码验收清单。"
        acceptance_criteria:
          - "Windows 上按脚本可产出可运行 exe"
          - "部署文档覆盖 WebView2、自启动、备份、升级"
          - "验收清单包含真机打印打样与手机扫码项"
        dependencies: [ps-desktop-ui, ps-admin-ui, ps-mobile-ui, ps-qr]
        files: [scripts, README.md, docs]
        verification: ["Windows 目标机或 CI 构建并运行"]
```

## Created Beads

| Key | Kind | Bead ID | Title |
|---|---|---|---|
| ps-impl | convoy | ztd-wez | 粘贴单 v1 实现 |
| ps-scaffold | bead | ztd-1yi | 工程脚手架：Wails v3 + Vue 3 + go:embed |
| ps-store | bead | ztd-2jj | SQLite 存储与 slip 模型 |
| ps-pdfgen | bead | ztd-age | canvas 粘贴单 PDF 生成器 |
| ps-httpapi | bead | ztd-cqj | 本机 HTTP API 与服务路由 |
| ps-desktop-ui | bead | ztd-7fg | 桌面 UI：新建表单 + PDF.js 预览 + 打印/另存 |
| ps-admin-ui | bead | ztd-92j | 管理面板：列表/筛选/作废/重打 |
| ps-mobile-ui | bead | ztd-o35 | 手机网页：表单 + 预览 + 下载/导出图片/打印 |
| ps-qr | bead | ztd-wbv | 局域网 IP 探测与二维码入口 |
| ps-package | bead | ztd-uhe | Windows 构建与部署文档 |
