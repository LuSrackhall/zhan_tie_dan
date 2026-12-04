---
plan_slug: paste-slip
phase: implementation-plan
rig: zhan_tie_dan
rig_root: /Volumes/SSD980/dsh-safe/zhan_tie_dan
artifact_root: /Volumes/SSD980/dsh-safe/zhan_tie_dan/plans
requirements_file: /Volumes/SSD980/dsh-safe/zhan_tie_dan/plans/paste-slip/requirements.md
status: approved
created_at: 2026-12-04T05:20:00Z
updated_at: 2026-12-04T05:20:00Z
---

# Implementation Plan: 粘贴单 v1

## Summary

Wails v3.0.0 桌面壳 + Vue 3 前端 + 纯 Go 后端，单二进制。核心链路：
键入（桌面表单或手机网页）→ SQLite 落库 → tdewolff/canvas 矢量绘制 A4 横版绿印粘贴单 PDF →
应用内 PDF.js 预览 → 打印（系统打印对话框）/ 另存 / 手机端下载 PDF 或导出 A4 图片。

与先例 tengshou 对齐的工程模式：Wails 窗口只是壳，UI 由本机 HTTP 服务提供
（`/app` 桌面界面、`/m` 手机界面），CLI 也能起同一套服务便于测试；
前端产物 go:embed 进二进制；SQLite 用 modernc.org/sqlite（无 CGO）。

## Current System

greenfield。rig `zhan_tie_dan` 为空仓库（仅 `.gitignore` 一次初始化提交）。
版式蓝本已验证：`/Volumes/SSD980/dsh-safe_scratch/zhan-tie-dan-template/template.html`
（横版 A4、绿印、右侧竖栏、底部横栏、大粘贴区），用户已确认可行。
先例参考：`/Volumes/SSD980/dsh-safe/tengshou`（Wails v3.0.0、Vue 3.5、pdfdoc/fonts.go 的中文字体处理、
go-qrcode 局域网入口、PDF.js 预览）。

## Proposed Implementation

### 工程结构

```
cmd/zhan-tie-dan/         Wails v3 入口（窗口 + Assets.Handler + 服务装配）
internal/app/             生命周期、配置（端口、数据目录）
internal/httpapi/         本机 HTTP：/app、/m、/api/*（管理面仅回环）
internal/store/           SQLite（modernc）迁移、slip CRUD
internal/slip/            模型与校验（摘要/经办人必填；状态机 active→voided）
internal/pdfgen/          tdewolff/canvas 版式绘制 → PDF（唯一版式事实来源）
internal/netinfo/         局域网 IPv4 探测（二维码 URL）
frontend/                 Vue 3 + Vite + TS；desktop/ 与 mobile/ 两个入口
scripts/                  dev 与 Windows 构建脚本
```

### 数据模型（SQLite，WAL）

`slip` 表：`id`（PS-YYYYMMDD-NNNN，当日序号）、`summary`、`handler`、`source`（desktop|mobile）、
`status`（active|voided）、`created_at`、`updated_at`、`voided_at`。
PDF 不放库：`<data_dir>/pdfs/<id>.pdf` 按需重新生成（DB 为唯一事实来源）。
数据目录：Windows `%LOCALAPPDATA%\ZhanTieDan\`，dev 模式默认 `./data`。

### PDF 版式（pdfgen）

- A4 横向 297×210mm，页边距 12/9/11mm；印刷绿 `#0f7a58`，线宽 1.3px 等效 0.35mm。
- 版式与已确认模板一致：标题居中；右上「年 月 日」留空；左侧「原始凭证粘贴处」大框；
  右侧竖栏 费用名称/金额/合计/领导审批/附单据 张（费用名称格印摘要，其余留空）；
  底部横栏 合计人民币（大写）/负责人/复核/审核/报销人（报销人格印经办人姓名，其余留空）。
- 中文字体：沿用 tengshou `pdfdoc/fonts.go` 的解析策略（用户字体目录 > macOS 宋体 > 开源思源宋体），
  带 `-ccmp,-locl,...` 安全特性开关；渲染前用探针字符串校验缺字并在日志报出。

### HTTP API（本机）

- `POST /api/slips` `{summary, handler, source}` → `{id, pdf_url}`（桌面与手机共用）。
- `GET /api/slips?status=`、`GET /api/slips/{id}`、`GET /api/slips/{id}/pdf`（application/pdf）。
- `POST /api/slips/{id}/void`；管理类接口仅接受回环来源。
- `GET /api/qrcode.png` 局域网入口二维码；`GET /m` 手机页；`GET /app` 桌面页。
- 服务监听 `0.0.0.0:6680`（端口可配）。

### 桌面 UI（Vue，/app）

路由：新建（摘要 textarea + 经办人 + 提交）→ 预览（PDF.js 渲染 `pdf_url`，
按钮：打印 / 另存 PDF / 返回）→ 列表（摘要、经办人、时间、来源、状态；作废；重打；二维码按钮）。

### 手机 UI（Vue，/m）

表单（同字段）→ 提交 → 预览（pdf.js 渲染到 canvas）→
按钮：下载 PDF、导出 A4 图片（canvas → PNG）、打印（window.print，打印机可用时）。

### 打印链路（设计定稿）

- 桌面主路径：预览页「打印」→ 后端用系统默认 PDF 程序打开生成的 PDF（用户在系统打印对话框确认）；
  「另存 PDF」走 Wails 保存对话框。不实现静默直打（v1 保持简单可控）。
- 手机：调用浏览器/系统打印（AirPrint/Mopria 等，同网有打印机才可用）；否则下载 PDF/图片到有打印条件的机器。

### 可靠性与部署

- 应用启动即完成 DB 迁移与服务就绪；SQLite WAL；PDF 可随时从 DB 重建。
- Windows 打包：`scripts/build-windows.ps1`（wails3 build）；部署文档含 WebView2 说明与
  可选的开机自启（启动文件夹快捷方式）。目标机由用户负责。

## Testing

- `go test ./...`：slip 校验、store CRUD（t.TempDir）、pdfgen（单页 A4、关键文字存在、
  版式几何 golden）、httpapi（httptest，含回环限制）。
- 手动验收：真打印机打印一张比对实物照片；手机同网扫码全流程；断电重启后数据完整。

## Rollout

先 macOS `wails3 dev` 打通全链路 → Windows 构建 → 财务室电脑部署 → 用真实打印机打样确认版式与纸张。

## Open Questions

- 金额/大写/附单据张数/日期是否需要由工具打印（v1 留空手写；用户后续决定）。
- 打印机型号/纸张细节在部署时实测；纸张若为 16 开则调整版心。
- 做账复用（复制/导出格式）待用户主导明确（S6/S7）。
