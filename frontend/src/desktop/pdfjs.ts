// 桌面预览的 pdf.js 装配：与手机端共用同一个 npm 包（pdfjs-dist），
// 由 Vite 打包进产物，worker 经 worker 管线单独打包（见 ../pdfjs-worker.ts）
// ——不访问 CDN，保持离线单二进制。版本随 package.json 统一升级。
//
// 用 legacy 构建而不是默认的现代构建：6.5.438 现代构建在 worker 的
// MessageHandler 分发中无条件调用 Promise.try（Safari 18.2+），而 macOS 12
// 可获得的最高 Safari 是 17.6——手写垫片覆盖不全，legacy 产物内嵌 core-js，
// 自带 Promise.try 等高版本 API 的降级实现。
// 垫片仍先于 pdfjs-dist 求值（静态导入按声明顺序求值），兜底旧 WebKit 缺失的
// Promise.withResolvers。
import "../polyfills";
import {
  GlobalWorkerOptions,
  getDocument,
  type PDFDocumentProxy,
} from "pdfjs-dist/legacy/build/pdf.mjs";
import { createPdfJsWorker } from "../pdfjs-worker";

GlobalWorkerOptions.workerPort = createPdfJsWorker();

/** 预览组件使用的最小文档面（PDFDocumentProxy 的子集，直接复用官方类型）。 */
export type PdfDocument = PDFDocumentProxy;

/**
 * 已加载的 PDF。持有方只应通过 acquirePdf / releasePdf 管理它：
 * stolen 为 true 表示文档已被另一处 acquirePdf 接管并销毁。
 */
export interface PdfHandle {
  doc: PdfDocument;
  stolen: boolean;
  /** 销毁文档；调用方应使用 releasePdf，而不是直接调用它。 */
  destroy(): Promise<void>;
}

/** 从 PDF 字节加载文档。传入的字节会被复制，调用方可保留原始数据。 */
async function loadPdf(data: ArrayBuffer): Promise<PdfHandle> {
  // pdf.js 可能转移（detach）传入的 buffer，这里复制一份，避免消耗调用方的数据。
  const bytes = new Uint8Array(data.slice(0));
  const task = getDocument({ data: bytes });
  const doc = await task.promise;
  return {
    doc,
    stolen: false,
    destroy: async () => {
      if (!task.destroyed) {
        await task.destroy();
      }
    },
  };
}

// 整个页面共用一个 workerPort，而 pdf.js 对同一个 port 只保留一个 PDFWorker：
// 销毁其中任何一个文档都会连带终止这个 worker，销毁进行中（_pendingDestroy）
// 再 getDocument 会直接抛错。因此文档的加载与销毁必须串行，并且同一时刻只
// 保留一个文档：acquirePdf 先销毁仍存活的文档，releasePdf 只销毁自己仍持有
// 的那一个（已被接管的文档已被销毁，重复销毁会连带打断新文档）。
let live: PdfHandle | null = null;
let queue: Promise<unknown> = Promise.resolve();

function enqueue<T>(op: () => Promise<T>): Promise<T> {
  const result = queue.then(op, op);
  queue = result.then(
    () => undefined,
    () => undefined,
  );
  return result;
}

/** 加载一份文档；此前仍存活的文档会先被销毁。 */
export function acquirePdf(data: ArrayBuffer): Promise<PdfHandle> {
  return enqueue(async () => {
    if (live) {
      const previous = live;
      live = null;
      previous.stolen = true;
      await previous.destroy().catch(() => undefined);
    }
    const handle = await loadPdf(data);
    live = handle;
    return handle;
  });
}

/** 释放一份文档；已被接管的文档不会重复销毁。 */
export function releasePdf(handle: PdfHandle): Promise<void> {
  return enqueue(async () => {
    if (live !== handle) {
      return;
    }
    live = null;
    await handle.destroy().catch(() => undefined);
  });
}
