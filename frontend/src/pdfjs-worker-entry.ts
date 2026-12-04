/**
 * pdf.js worker 入口：经 Vite worker 管线打包（见 src/pdfjs-worker.ts）。
 *
 * 先安装 Promise.withResolvers 垫片，再加载 pdf.js worker 实现——后者在
 * WorkerMessageHandler 类的 static 初始化块里自建 worker 消息通道，静态块
 * 在类定义（即模块求值）时执行，必须晚于垫片。
 */
import "./polyfills";
import "pdfjs-dist/build/pdf.worker.min.mjs";
