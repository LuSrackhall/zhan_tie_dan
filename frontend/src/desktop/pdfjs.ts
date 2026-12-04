// 本地 vendored pdf.js（/vendor/pdfjs/pdf.min.js）的最小类型适配。
// index.html 以 classic script 先加载 UMD 包并暴露全局 pdfjsLib；这里只声明
// 用到的调用面，不引入 npm 包、不访问 CDN，保持离线单二进制。
// 未知能力一律按最小接口收敛，禁止 any / ts-ignore。

export interface PdfViewport {
  width: number;
  height: number;
}

export interface PdfRenderTask {
  promise: Promise<void>;
  cancel(): void;
}

export interface PdfPage {
  getViewport(params: { scale: number }): PdfViewport;
  render(params: {
    canvasContext: CanvasRenderingContext2D;
    viewport: PdfViewport;
  }): PdfRenderTask;
}

export interface PdfDocument {
  numPages: number;
  getPage(pageNumber: number): Promise<PdfPage>;
  destroy(): Promise<void>;
}

interface PdfJsLib {
  GlobalWorkerOptions: { workerSrc: string };
  getDocument(params: { data: Uint8Array }): { promise: Promise<PdfDocument> };
}

declare global {
  interface Window {
    /** /vendor/pdfjs/pdf.min.js 暴露的全局对象；脚本缺失时为 undefined。 */
    pdfjsLib?: PdfJsLib;
  }
}

const WORKER_SRC = "/vendor/pdfjs/pdf.worker.min.js";

/** 取全局 pdf.js；vendor 脚本未加载时返回 null。 */
export function pdfjs(): PdfJsLib | null {
  const lib = window.pdfjsLib;
  if (!lib) {
    return null;
  }
  if (lib.GlobalWorkerOptions.workerSrc === "") {
    lib.GlobalWorkerOptions.workerSrc = WORKER_SRC;
  }
  return lib;
}

/** 从 PDF 字节加载文档。传入的字节会被复制，调用方可保留原始数据。 */
export async function loadPdf(data: ArrayBuffer): Promise<PdfDocument> {
  const lib = pdfjs();
  if (!lib) {
    throw new Error("PDF.js 未加载：缺少 /vendor/pdfjs/pdf.min.js");
  }
  // pdf.js 可能转移（detach）传入的 buffer，这里复制一份，避免消耗调用方的数据。
  const bytes = new Uint8Array(data.slice(0));
  return lib.getDocument({ data: bytes }).promise;
}
