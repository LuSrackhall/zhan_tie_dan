/**
 * pdf.js worker 入口：经 Vite worker 管线打包（见 src/pdfjs-worker.ts）。
 *
 * 先安装 Promise.withResolvers 垫片，再加载 pdf.js worker 实现——后者在
 * WorkerMessageHandler 类的 static 初始化块里自建 worker 消息通道，静态块
 * 在类定义（即模块求值）时执行，必须晚于垫片。
 *
 * 用 legacy 构建：现代构建的 worker 在 MessageHandler 分发中无条件调用
 * Promise.try（Safari 18.2+），legacy 产物内嵌 core-js 自带其降级实现。
 */
import "./polyfills";
import "pdfjs-dist/legacy/build/pdf.worker.min.mjs";
