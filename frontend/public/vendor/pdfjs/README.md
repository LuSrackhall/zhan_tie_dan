# pdf.js（vendored）

- 版本：pdf.js 3.11.174（UMD 构建，暴露全局 `pdfjsLib`）
- 来源：Mozilla pdf.js 官方发行版（Apache License 2.0，见同目录 LICENSE）
- 用途：桌面预览页（`/app/`）渲染粘贴单 PDF；`index.html` 以 classic script
  加载 `pdf.min.js`，worker 指向同目录的 `pdf.worker.min.js`。
- 约定：不引入 npm 包、不访问 CDN，保持离线单二进制（与 tengshou 先例一致）。
  升级时整体替换这两个文件并更新版本号；`npm run build` 会把本目录原样复制到
  `internal/webassets/dist/vendor/pdfjs/`，由 go:embed 打进二进制。
