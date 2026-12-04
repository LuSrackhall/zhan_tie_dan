/**
 * PDF.js 装配与渲染。预览画布、导出图片与打印共用同一张高分辨率画布：
 * 按 A4 横向 300 DPI 渲染一次，屏幕预览只是把它缩小显示，因此
 * 「预览所见 = 导出图片 = 打印输出」由同一份位图保证。
 */
import "../polyfills";
// legacy 构建：内嵌 core-js，覆盖现代构建依赖的 Promise.try（Safari 18.2+）
// 等高版本 API，维持 macOS 12+（Safari 17.6）支持面（同 desktop/pdfjs.ts）。
import { GlobalWorkerOptions, getDocument } from "pdfjs-dist/legacy/build/pdf.mjs";
import { createPdfJsWorker } from "../pdfjs-worker";

GlobalWorkerOptions.workerPort = createPdfJsWorker();

/** A4 横向（297mm × 210mm）在 300 DPI 下的像素宽度：297 / 25.4 × 300 ≈ 3508。 */
export const A4_LANDSCAPE_WIDTH_PX = 3508;

/**
 * 取 PDF 第一页渲染到 canvas。粘贴单固定单页，只渲染第一页。
 * 显式铺白底：canvas 默认透明，导出 PNG 时透明底在查看器中会显黑。
 */
export async function renderFirstPage(
  pdfUrl: string,
  canvas: HTMLCanvasElement,
  targetWidthPx: number = A4_LANDSCAPE_WIDTH_PX,
): Promise<void> {
  const task = getDocument({ url: pdfUrl });
  const doc = await task.promise;
  try {
    const page = await doc.getPage(1);
    const base = page.getViewport({ scale: 1 });
    const viewport = page.getViewport({ scale: targetWidthPx / base.width });
    canvas.width = Math.round(viewport.width);
    canvas.height = Math.round(viewport.height);
    await page.render({ canvas, viewport, background: "#ffffff" }).promise;
  } finally {
    await task.destroy();
  }
}

/** canvas 转 PNG Blob；toBlob 失败（内存不足等）时拒绝。 */
export function canvasToPngBlob(canvas: HTMLCanvasElement): Promise<Blob> {
  return new Promise((resolve, reject) => {
    canvas.toBlob((blob) => {
      if (blob) {
        resolve(blob);
      } else {
        reject(new Error("导出图片失败，请重试"));
      }
    }, "image/png");
  });
}

/** 触发浏览器下载一个 Blob，并延迟回收对象 URL。 */
export function downloadBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = filename;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}
