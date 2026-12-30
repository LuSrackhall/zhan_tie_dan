// pdf.js 页面渲染的共享逻辑：列表右侧预览与全屏预览共用。
//
// 整个页面只有一个 pdf.js workerPort（见 pdfjs.ts）：文档的加载与销毁必须
// 串行，同一时刻只保留一个文档。这里把「取字节 → 加载 → 画到 canvas」与
// 「窗口变化后重渲染」封装起来，组件只管把容器交给它。

import { nextTick, onBeforeUnmount, onMounted, ref, watch, type Ref } from "vue";
import { ApiError, fetchSlipPDF, type Slip } from "./api";
import { acquirePdf, releasePdf, type PdfHandle } from "./pdfjs";

export type PdfLoadState = "loading" | "ready" | "error";

/** 预览画布的最大 CSS 宽度（px）。 */
const MAX_PAGE_WIDTH = 1200;
/** 画布底部预留的窗口边距（px），保证纸张按视口高度取最大时不贴边。 */
const VIEWPORT_BOTTOM_GAP = 20;
/** 文档被其他持有方抢占后重新获取的最大次数。 */
const MAX_STEAL_RETRIES = 3;

export function usePdfPages(slip: Ref<Slip | null>, container: Ref<HTMLElement | null>) {
  const state = ref<PdfLoadState>("loading");
  const errorText = ref("");

  let pdfBytes: ArrayBuffer | null = null;
  let pdf: PdfHandle | null = null;
  let loadGeneration = 0;
  let renderGeneration = 0;
  let disposed = false;
  let resizeTimer: number | undefined;

  /** 把文档各页按容器宽度渲染到 canvas；预览 = 实际 PDF。 */
  async function drawPages(handle: PdfHandle, generation: number): Promise<void> {
    const host = container.value;
    if (!host) {
      return;
    }
    const dpr = window.devicePixelRatio > 0 ? window.devicePixelRatio : 1;
    for (let n = 1; n <= handle.doc.numPages; n += 1) {
      const page = await handle.doc.getPage(n);
      if (generation !== renderGeneration || handle.stolen) {
        return;
      }
      const base = page.getViewport({ scale: 1 });
      // 宽屏时纸张按「视口可用高度」与容器宽度两者取小，避免出现纵向滚动；
      // 窄屏是单列自然滚动布局，不受视口高度约束。
      let heightFitWidth = Number.POSITIVE_INFINITY;
      if (!window.matchMedia("(max-width: 1199px)").matches) {
        const top = host.getBoundingClientRect().top;
        const availableHeight = Math.max(
          240,
          Math.min(window.innerHeight, window.innerHeight - top - VIEWPORT_BOTTOM_GAP),
        );
        heightFitWidth = availableHeight * (base.width / base.height);
      }
      const pageWidth = Math.max(
        240,
        Math.min(host.clientWidth, MAX_PAGE_WIDTH, heightFitWidth),
      );
      const viewport = page.getViewport({ scale: (pageWidth / base.width) * dpr });
      const canvas = document.createElement("canvas");
      canvas.width = Math.floor(viewport.width);
      canvas.height = Math.floor(viewport.height);
      canvas.style.width = `${pageWidth}px`;
      canvas.style.height = `${Math.round((pageWidth * viewport.height) / viewport.width)}px`;
      canvas.className = "pdf-page";
      host.appendChild(canvas);
      // pdf.js v6 直接接收 canvas；显式铺白底，避免透明底在部分查看器中显黑。
      await page.render({ canvas, viewport, background: "#ffffff" }).promise;
    }
  }

  /** 用已取到的字节重画各页；被更新的渲染取代时静默放弃。 */
  async function renderPages(): Promise<void> {
    const host = container.value;
    const bytes = pdfBytes;
    if (!host || !bytes) {
      return;
    }
    const generation = ++renderGeneration;
    if (pdf) {
      const previous = pdf;
      pdf = null;
      await releasePdf(previous);
      if (generation !== renderGeneration) {
        return;
      }
    }
    host.replaceChildren();

    for (let attempt = 0; attempt <= MAX_STEAL_RETRIES; attempt += 1) {
      if (disposed || generation !== renderGeneration) {
        return;
      }
      const handle = await acquirePdf(bytes);
      if (disposed || generation !== renderGeneration) {
        await releasePdf(handle);
        return;
      }
      pdf = handle;
      try {
        await drawPages(handle, generation);
      } catch (err) {
        if (generation !== renderGeneration) {
          return;
        }
        if (!handle.stolen) {
          throw err;
        }
      }
      if (generation !== renderGeneration) {
        return;
      }
      if (!handle.stolen) {
        return;
      }
      // 文档被另一处持有方抢占（worker 已被销毁）：重新获取后再画一遍。
      host.replaceChildren();
    }
    throw new Error("预览被其他视图抢占，重试后仍未渲染成功");
  }

  /** 取目标粘贴单的 PDF 并渲染；slip 为空时只回到加载态。 */
  async function load(): Promise<void> {
    const target = slip.value;
    const generation = ++loadGeneration;
    renderGeneration += 1;
    if (pdf) {
      const previous = pdf;
      pdf = null;
      void releasePdf(previous);
    }
    pdfBytes = null;
    state.value = "loading";
    errorText.value = "";
    if (!target) {
      return;
    }
    try {
      const bytes = await fetchSlipPDF(target);
      if (disposed || generation !== loadGeneration) {
        return;
      }
      pdfBytes = bytes;
      state.value = "ready";
      await nextTick();
      await renderPages();
    } catch (err) {
      if (disposed || generation !== loadGeneration) {
        return;
      }
      errorText.value = err instanceof ApiError ? err.message : "PDF 生成或渲染失败";
      state.value = "error";
    }
  }

  /** 窗口变化后的重渲染：失败必须可见（写入错误态并可重试），不能静默清空。 */
  async function rerender(): Promise<void> {
    try {
      await renderPages();
    } catch {
      errorText.value = "窗口变化后重新渲染 PDF 失败，请重试";
      state.value = "error";
    }
  }

  function onResize(): void {
    window.clearTimeout(resizeTimer);
    resizeTimer = window.setTimeout(() => {
      if (state.value === "ready") {
        void rerender();
      }
    }, 250);
  }

  // 只在 id / template_id / updated_at 真正变化时重新拉取：列表刷新（focus /
  // 可见性 / SSE）会把同一张单据换成新对象，但值不变时 PDF 不变，不能因此
  // 卸载重取。多源 watch 按元素比较（单 getter 返回新数组会恒不相等）。
  // 模板切换会同时改 template_id 与 updated_at，必须重取；边距是每模板设置
  // （PUT /api/settings/template-margins 不推进 slip.updated_at），改边距后的
  // 预览刷新靠切页重挂载/重新拉取，与这个 watch 无关。
  watch(
    [() => slip.value?.id, () => slip.value?.template_id, () => slip.value?.updated_at],
    () => {
      void load();
    },
    { immediate: true },
  );

  onMounted(() => {
    window.addEventListener("resize", onResize);
  });

  onBeforeUnmount(() => {
    disposed = true;
    loadGeneration += 1;
    renderGeneration += 1;
    window.removeEventListener("resize", onResize);
    window.clearTimeout(resizeTimer);
    if (pdf) {
      const previous = pdf;
      pdf = null;
      void releasePdf(previous);
    }
  });

  return { state, errorText, load };
}
