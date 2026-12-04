/**
 * 统一创建 pdf.js 使用的 Web Worker（桌面 /app 与手机 /m 共用）。
 *
 * 不再用 ?url 把 node_modules 里的 pdf.worker.min.mjs 原样拷贝进产物：原样
 * 拷贝会绕过 build.target 的语法降级与垫片注入，packaged 产物仍含 ES2022
 * class static block（Safari 16.4+ 语法）与裸 Promise.withResolvers() 调用，
 * 旧 WebKit 上 worker 解析/运行失败，PDF 预览断裂。
 *
 * 这里让 Vite 以 worker 管线重新打包 pdfjs-worker-entry.ts：产物与主包同一
 * 语法基线（build.target），并内置 Promise.withResolvers 垫片。worker 实例
 * 通过 GlobalWorkerOptions.workerPort 交给 pdf.js（pdf.js v6 官方支持的接法，
 * 由调用方负责生命周期；task.destroy() 不会终止该 worker）。
 */
import PdfJsWorker from "./pdfjs-worker-entry?worker";

/** 创建一个 pdf.js worker（模块 worker，与 pdf.js 自建 worker 的形式一致）。 */
export function createPdfJsWorker(): Worker {
  return new PdfJsWorker();
}
