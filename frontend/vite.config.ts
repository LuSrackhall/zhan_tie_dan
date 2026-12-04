import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";
import { fileURLToPath } from "node:url";

// 前端产物固定输出到 internal/webassets/dist（desktop/ 与 mobile/ 两个入口），
// 由 Go 侧 //go:embed 打进单二进制；/app/ 与 /m/ 静态服务都按相对路径取资源。
export default defineConfig({
  plugins: [vue()],
  // 同一产物同时挂在 /app/ 与 /m/ 两个前缀下，资源引用必须用相对路径。
  base: "./",
  server: {
    host: "127.0.0.1",
    // wails3 dev 会把 Vite 端口通过 WAILS_VITE_PORT 传下来。
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
    proxy: {
      // 开发时页面由 Vite 提供，API 请求转发给本机 Go 服务。
      "/api": `http://127.0.0.1:${process.env.ZTD_HTTP_PORT || 6680}`,
    },
  },
  build: {
    outDir: "../internal/webassets/dist",
    // 清理交给 scripts/clean-dist.mjs：入库的 dist/.keep 必须保留，
    // 否则干净 clone 下 go:embed 会编译失败。
    emptyOutDir: false,
    // 语法基线对齐文档承诺的 macOS 12+（WKWebView 随系统 Safari，最低 Safari 15）
    // 与 Windows WebView2 旧装机（Chrome 98）：pdfjs-dist 6.x 的 legacy 产物
    // 仍含 ES2022 class static block（Safari 16.4+ 语法），不降级会让旧 WebKit
    // 上 /app 整页白屏。Promise.withResolvers 属运行时 API，无法靠语法降级，由
    // src/polyfills.ts 垫片覆盖。
    target: ["safari15", "chrome98"],
    sourcemap: false,
    rollupOptions: {
      input: {
        desktop: fileURLToPath(new URL("./desktop/index.html", import.meta.url)),
        mobile: fileURLToPath(new URL("./mobile/index.html", import.meta.url)),
      },
    },
  },
  worker: {
    // pdf.js 以模块 worker 形式使用 worker（其内部 new Worker(..., {type:"module"})），
    // 这里保持一致，让 worker 产物与主包共享同一语法基线（build.target）。
    format: "es",
  },
});
