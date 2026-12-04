<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import { ApiError, fetchSlipPDF, printSlip, saveSlip, type Slip } from "../api";
import { amountDisplay, formatTime } from "../format";
import { loadPdf, type PdfHandle } from "../pdfjs";

const props = defineProps<{ slip: Slip }>();
const emit = defineEmits<{
  (e: "back"): void;
  (e: "again"): void;
}>();

type LoadState = "loading" | "ready" | "error";

const state = ref<LoadState>("loading");
const errorText = ref("");
const notice = ref("");
const actionError = ref("");
const busy = ref<"" | "print" | "save">("");
const pagesRef = ref<HTMLDivElement | null>(null);

const MAX_PAGE_WIDTH = 900;

let pdfBytes: ArrayBuffer | null = null;
let pdf: PdfHandle | null = null;
let renderGeneration = 0;
let resizeTimer: number | undefined;

/** 按容器宽度（不超过 MAX_PAGE_WIDTH）把各页渲染到 canvas；预览 = 实际 PDF。 */
async function renderPages(): Promise<void> {
  const container = pagesRef.value;
  if (!container || !pdfBytes) {
    return;
  }
  const generation = ++renderGeneration;

  if (pdf) {
    // 必须先等 destroy 完成再 loadPdf：桌面/手机共用同一个 workerPort，
    // pdf.js 在 destroy 的同步段即置 _pendingDestroy，立刻 getDocument 会
    // 命中守卫抛错，预览区清空后无法恢复（窗口 resize 即触发）。
    await pdf.destroy().catch(() => undefined);
    pdf = null;
  }
  container.replaceChildren();
  if (generation !== renderGeneration) {
    return;
  }

  const handle = await loadPdf(pdfBytes);
  if (generation !== renderGeneration) {
    void handle.destroy().catch(() => undefined);
    return;
  }
  pdf = handle;

  const cssWidth = Math.max(320, Math.min(container.clientWidth, MAX_PAGE_WIDTH));
  const dpr = window.devicePixelRatio > 0 ? window.devicePixelRatio : 1;

  try {
    for (let n = 1; n <= handle.doc.numPages; n += 1) {
      const page = await handle.doc.getPage(n);
      if (generation !== renderGeneration) {
        return;
      }
      const base = page.getViewport({ scale: 1 });
      const viewport = page.getViewport({ scale: (cssWidth / base.width) * dpr });
      const canvas = document.createElement("canvas");
      canvas.width = Math.floor(viewport.width);
      canvas.height = Math.floor(viewport.height);
      canvas.style.width = `${cssWidth}px`;
      canvas.style.height = `${Math.round((cssWidth * viewport.height) / viewport.width)}px`;
      canvas.className = "pdf-page";
      container.appendChild(canvas);
      // pdf.js v6 直接接收 canvas；显式铺白底，避免透明底在部分查看器中显黑。
      await page.render({ canvas, viewport, background: "#ffffff" }).promise;
    }
  } catch (err) {
    // 仅当前 generation 的失败向上抛；被更新的渲染取代时的失败
    // （destroy 引发的 "worker is being destroyed" 等）属于预期噪音。
    if (generation !== renderGeneration) {
      return;
    }
    throw err;
  }
}

async function load(): Promise<void> {
  state.value = "loading";
  errorText.value = "";
  notice.value = "";
  actionError.value = "";
  try {
    pdfBytes = await fetchSlipPDF(props.slip);
    state.value = "ready";
    await nextTick();
    await renderPages();
  } catch (err) {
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

async function doPrint(): Promise<void> {
  if (busy.value !== "") {
    return;
  }
  busy.value = "print";
  notice.value = "";
  actionError.value = "";
  try {
    const result = await printSlip(props.slip);
    notice.value = result.opened
      ? "已用系统 PDF 阅读器打开，请在打印对话框中确认。"
      : "打印请求已发送。";
  } catch (err) {
    actionError.value = err instanceof ApiError ? err.message : "打印失败，请稍后重试";
  } finally {
    busy.value = "";
  }
}

async function doSave(): Promise<void> {
  if (busy.value !== "") {
    return;
  }
  busy.value = "save";
  notice.value = "";
  actionError.value = "";
  try {
    const result = await saveSlip(props.slip);
    if (result.saved) {
      notice.value = result.path ? `已保存到：${result.path}` : "已保存。";
    } else {
      notice.value = "已取消另存。";
    }
  } catch (err) {
    actionError.value = err instanceof ApiError ? err.message : "另存失败，请稍后重试";
  } finally {
    busy.value = "";
  }
}

onMounted(() => {
  window.addEventListener("resize", onResize);
  void load();
});

onBeforeUnmount(() => {
  renderGeneration += 1;
  window.removeEventListener("resize", onResize);
  window.clearTimeout(resizeTimer);
  if (pdf) {
    void pdf.destroy().catch(() => undefined);
    pdf = null;
  }
});
</script>

<template>
  <section class="panel preview-panel">
    <header class="panel-head preview-head">
      <div class="preview-meta">
        <h2>
          粘贴单预览
          <span class="mono preview-id">{{ slip.id }}</span>
          <span v-if="slip.status === 'voided'" class="status-badge voided preview-status">已作废</span>
        </h2>
        <p class="panel-sub">
          {{ formatTime(slip.created_at) }} · 经办人：{{ slip.handler }}<template
            v-if="slip.amount_cents !== undefined"
          >
            · 金额：{{ amountDisplay(slip.amount_cents) }}（{{ slip.amount_upper }}）</template
          ><template v-if="slip.slip_date"> · 日期：{{ slip.slip_date }}</template>
        </p>
      </div>
      <div class="preview-actions">
        <button type="button" class="btn" @click="emit('back')">返回列表</button>
        <button
          type="button"
          class="btn"
          :disabled="busy !== '' || state !== 'ready'"
          @click="doSave"
        >
          {{ busy === "save" ? "正在打开保存对话框…" : "另存 PDF" }}
        </button>
        <button
          type="button"
          class="btn btn-primary"
          :disabled="busy !== '' || state !== 'ready'"
          @click="doPrint"
        >
          {{ busy === "print" ? "正在打开…" : "打印" }}
        </button>
      </div>
    </header>

    <p class="preview-note">
      下方预览、打印与另存使用同一份 PDF 数据；打印会打开系统默认 PDF 阅读器。
    </p>
    <p v-if="slip.status === 'voided'" class="preview-note preview-voided-note">
      该粘贴单已于 {{ slip.voided_at ? formatTime(slip.voided_at) : "此前" }} 作废，此处仅供存档查看与重打。
    </p>
    <p v-if="notice !== ''" class="preview-notice">{{ notice }}</p>
    <p v-if="actionError !== ''" class="form-error">{{ actionError }}</p>

    <div v-if="state === 'loading'" class="state-panel">
      <p>正在生成并渲染 PDF…</p>
    </div>

    <div v-else-if="state === 'error'" class="state-panel is-error">
      <p class="state-title">无法预览这份粘贴单</p>
      <p>{{ errorText }}</p>
      <div class="state-actions">
        <button type="button" class="btn btn-primary" @click="load">重试</button>
        <button type="button" class="btn" @click="emit('back')">返回列表</button>
      </div>
    </div>

    <div v-else ref="pagesRef" class="pdf-pages"></div>

    <footer v-if="state === 'ready'" class="preview-footer">
      <button type="button" class="btn" @click="emit('again')">再建一张</button>
    </footer>
  </section>
</template>
