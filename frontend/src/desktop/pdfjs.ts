// 桌面预览的 pdf.js 装配：与手机端共用同一个 npm 包（pdfjs-dist），
// 由 Vite 打包进产物，worker 经 worker 管线单独打包（见 ../pdfjs-worker.ts）
// ——不访问 CDN，保持离线单二进制。版本随 package.json 统一升级。
// 垫片先于 pdfjs-dist 求值（静态导入按声明顺序求值），兜底旧 WebKit 缺失的
// Promise.withResolvers。
import "../polyfills";
import { GlobalWorkerOptions, getDocument, type PDFDocumentProxy } from "pdfjs-dist";
import { createPdfJsWorker } from "../pdfjs-worker";

GlobalWorkerOptions.workerPort = createPdfJsWorker();

/** 预览组件使用的最小文档面（PDFDocumentProxy 的子集，直接复用官方类型）。 */
export type PdfDocument = PDFDocumentProxy;

/** 已加载的 PDF：文档代理 + 释放句柄。pdf.js v6 的销毁入口在加载任务上。 */
export interface PdfHandle {
  doc: PdfDocument;
  /** 释放文档与 worker 传输通道。 */
  destroy(): Promise<void>;
}

/** 从 PDF 字节加载文档。传入的字节会被复制，调用方可保留原始数据。 */
export async function loadPdf(data: ArrayBuffer): Promise<PdfHandle> {
  // pdf.js 可能转移（detach）传入的 buffer，这里复制一份，避免消耗调用方的数据。
  const bytes = new Uint8Array(data.slice(0));
  const task = getDocument({ data: bytes });
  const doc = await task.promise;
  return { doc, destroy: () => task.destroy() };
}
