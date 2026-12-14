<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import { slipPdfDownloadUrl, type SlipRecord } from "../api";
import { canvasToPngBlob, downloadBlob, renderFirstPage } from "../pdf";
import { formatCents } from "../../money";

const props = defineProps<{ slip: SlipRecord }>();

defineEmits<{
  restart: [];
}>();

/** 全屏查看的缩放上限（1 = 纸张铺满屏幕宽度）。 */
const MAX_ZOOM = 4;
const ZOOM_STEP = 1.25;

const canvasEl = ref<HTMLCanvasElement | null>(null);
const rendering = ref(true);
const renderError = ref("");
const exporting = ref(false);
const exportError = ref("");
const idEl = ref<HTMLElement | null>(null);
const copyState = ref<"idle" | "copied" | "failed">("idle");

const pdfUrl = computed(() => slipPdfDownloadUrl(props.slip));
const createdText = computed(() => formatTime(props.slip.created_at));
const amountText = computed(() =>
  props.slip.amount_cents === undefined ? "" : `¥${formatCents(props.slip.amount_cents)}`,
);
const amountUpper = computed(() => props.slip.amount_upper ?? "");
const copyLabel = computed(() =>
  copyState.value === "copied" ? "已复制" : copyState.value === "failed" ? "请长按单号复制" : "复制",
);

function formatTime(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

let previousTitle = "";

onMounted(() => {
  previousTitle = document.title;
  document.title = `凭证助手 ${props.slip.id}`;
  void renderPdf();
});

onBeforeUnmount(() => {
  document.title = previousTitle;
  releaseFullscreen();
});

/** 渲染第一页到预览画布；导出图片、打印与全屏查看都取这一份位图。 */
async function renderPdf(): Promise<void> {
  const canvas = canvasEl.value;
  if (!canvas) {
    return;
  }
  rendering.value = true;
  renderError.value = "";
  try {
    await renderFirstPage(props.slip.pdf_url, canvas);
  } catch (err) {
    renderError.value =
      err instanceof Error ? err.message : "预览渲染失败，请下拉刷新重试";
  } finally {
    rendering.value = false;
  }
}

async function exportPng(): Promise<void> {
  const canvas = canvasEl.value;
  if (!canvas || rendering.value || exporting.value) {
    return;
  }
  exporting.value = true;
  exportError.value = "";
  try {
    const blob = await canvasToPngBlob(canvas);
    downloadBlob(blob, `${props.slip.id}-A4.png`);
  } catch (err) {
    exportError.value =
      err instanceof Error ? err.message : "导出图片失败，请重试";
  } finally {
    exporting.value = false;
  }
}

function printSlip(): void {
  if (rendering.value || renderError.value) {
    return;
  }
  window.print();
}

// ---- 单号复制 ----

/** 局域网 http 不是安全上下文，Clipboard API 不可用时的兜底。 */
function legacyCopy(text: string): boolean {
  const area = document.createElement("textarea");
  area.value = text;
  area.setAttribute("readonly", "");
  area.style.position = "fixed";
  area.style.top = "0";
  area.style.left = "0";
  area.style.opacity = "0";
  area.style.fontSize = "16px";
  document.body.appendChild(area);
  area.focus();
  area.select();
  area.setSelectionRange(0, text.length);
  let ok = false;
  try {
    ok = document.execCommand("copy");
  } catch {
    ok = false;
  }
  area.remove();
  return ok;
}

let copyTimer = 0;

async function copyId(): Promise<void> {
  const text = props.slip.id;
  let ok = false;
  if (window.isSecureContext && navigator.clipboard) {
    try {
      await navigator.clipboard.writeText(text);
      ok = true;
    } catch {
      ok = false;
    }
  }
  if (!ok) {
    ok = legacyCopy(text);
  }
  if (!ok && idEl.value) {
    // 复制被拒时选中单号，提示用户长按复制。
    window.getSelection()?.selectAllChildren(idEl.value);
  }
  copyState.value = ok ? "copied" : "failed";
  window.clearTimeout(copyTimer);
  copyTimer = window.setTimeout(() => {
    copyState.value = "idle";
  }, 2200);
}

// ---- 全屏查看 ----
//
// 同一块预览画布铺满屏幕宽度（竖屏下整张纸可见），放大后单指拖动走浏览器
// 原生滚动，双指捏合由 touch 事件缩放并保持捏合中心不动；另有 +/- 按钮。
// 不复制位图：全屏、预览、导出图片、打印用的是同一份 300 DPI 画布。

const fullscreen = ref(false);
const scrollEl = ref<HTMLDivElement | null>(null);
const paperEl = ref<HTMLElement | null>(null);
const closeEl = ref<HTMLButtonElement | null>(null);
const openEl = ref<HTMLButtonElement | null>(null);
/** 缩放 1 时的纸张显示尺寸：宽 = 滚动区宽度，高按位图比例。 */
const base = ref({ w: 0, h: 0 });
const zoom = ref(1);

const canvasStyle = computed(() =>
  fullscreen.value && base.value.w > 0
    ? { width: `${Math.round(base.value.w * zoom.value)}px` }
    : undefined,
);
const zoomText = computed(() => `${Math.round(zoom.value * 100)}%`);

function clamp(value: number, low: number, high: number): number {
  return Math.min(high, Math.max(low, value));
}

function measure(): void {
  const el = scrollEl.value;
  const canvas = canvasEl.value;
  if (!el || !canvas || !canvas.width || !canvas.height) {
    return;
  }
  const w = el.clientWidth;
  base.value = { w, h: Math.round((w * canvas.height) / canvas.width) };
}

/** 缩放到 target，并让视口内 (cx, cy) 处的纸张位置保持不动。 */
function applyZoom(target: number, cx: number, cy: number): void {
  const el = scrollEl.value;
  if (!el || !fullscreen.value) {
    return;
  }
  const next = clamp(target, 1, MAX_ZOOM);
  const current = zoom.value;
  if (next === current) {
    return;
  }
  // 舞台比视口小时靠 margin:auto 居中，滚动坐标里不含这段偏移。
  const offX = Math.max(0, (el.clientWidth - base.value.w * current) / 2);
  const offY = Math.max(0, (el.clientHeight - base.value.h * current) / 2);
  const fx = (el.scrollLeft + cx - offX) / current;
  const fy = (el.scrollTop + cy - offY) / current;
  zoom.value = next;
  const newOffX = Math.max(0, (el.clientWidth - base.value.w * next) / 2);
  const newOffY = Math.max(0, (el.clientHeight - base.value.h * next) / 2);
  // 等舞台尺寸写进 DOM 后再设滚动位置，否则会被旧的可滚动范围截断。
  void nextTick(() => {
    el.scrollLeft = fx * next + newOffX - cx;
    el.scrollTop = fy * next + newOffY - cy;
  });
}

function zoomBy(factor: number): void {
  const el = scrollEl.value;
  if (!el) {
    return;
  }
  applyZoom(zoom.value * factor, el.clientWidth / 2, el.clientHeight / 2);
}

let pinchDistance = 0;
let pinchZoom = 1;

function onTouchStart(event: TouchEvent): void {
  const a = event.touches[0];
  const b = event.touches[1];
  if (!fullscreen.value || !a || !b) {
    return;
  }
  pinchDistance = Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY);
  pinchZoom = zoom.value;
}

function onTouchMove(event: TouchEvent): void {
  const a = event.touches[0];
  const b = event.touches[1];
  const el = scrollEl.value;
  if (!fullscreen.value || !a || !b || !el || pinchDistance <= 0) {
    return;
  }
  // 双指手势由这里接管，阻止浏览器对页面本身缩放。
  event.preventDefault();
  const distance = Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY);
  if (distance <= 0) {
    return;
  }
  const rect = el.getBoundingClientRect();
  applyZoom(
    (pinchZoom * distance) / pinchDistance,
    (a.clientX + b.clientX) / 2 - rect.left,
    (a.clientY + b.clientY) / 2 - rect.top,
  );
}

function onTouchEnd(event: TouchEvent): void {
  if (event.touches.length < 2) {
    pinchDistance = 0;
  }
}

/** Safari 的 gesturestart 不受 touch-action 约束，全屏时单独拦下页面捏合。 */
function onGestureStart(event: Event): void {
  if (fullscreen.value) {
    event.preventDefault();
  }
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === "Escape") {
    closeFullscreen();
    return;
  }
  if (event.key !== "Tab") {
    return;
  }
  // 焦点留在全屏层内：层外的内容已 inert，这里只处理首尾循环。
  const focusable = paperEl.value?.querySelectorAll<HTMLElement>(
    "button:not(:disabled)",
  );
  if (!focusable || focusable.length === 0) {
    return;
  }
  const first = focusable[0];
  const last = focusable[focusable.length - 1];
  const active = document.activeElement;
  if (event.shiftKey && (active === first || !paperEl.value?.contains(active))) {
    event.preventDefault();
    last?.focus();
  } else if (!event.shiftKey && (active === last || !paperEl.value?.contains(active))) {
    event.preventDefault();
    first?.focus();
  }
}

let resizeTimer = 0;

function onResize(): void {
  window.clearTimeout(resizeTimer);
  resizeTimer = window.setTimeout(() => {
    if (!fullscreen.value) {
      return;
    }
    measure();
    zoom.value = clamp(zoom.value, 1, MAX_ZOOM);
  }, 120);
}

let previousOverflow = "";

async function openFullscreen(): Promise<void> {
  if (fullscreen.value || rendering.value || renderError.value) {
    return;
  }
  fullscreen.value = true;
  previousOverflow = document.documentElement.style.overflow;
  document.documentElement.style.overflow = "hidden";
  window.addEventListener("keydown", onKeydown);
  window.addEventListener("resize", onResize);
  await nextTick();
  measure();
  zoom.value = 1;
  scrollEl.value?.scrollTo(0, 0);
  closeEl.value?.focus();
}

function closeFullscreen(): void {
  if (!fullscreen.value) {
    return;
  }
  fullscreen.value = false;
  releaseFullscreen();
  // 关闭后预览区才解除 inert，等 DOM 更新完再把焦点还给「全屏查看」。
  void nextTick(() => openEl.value?.focus());
}

function releaseFullscreen(): void {
  window.removeEventListener("keydown", onKeydown);
  window.removeEventListener("resize", onResize);
  window.clearTimeout(resizeTimer);
  document.documentElement.style.overflow = previousOverflow;
  pinchDistance = 0;
}
</script>

<template>
  <section class="slip-result">
    <div class="success-card screen-only" :inert="fullscreen || undefined">
      <div class="success-head">
        <span class="stamp">已生成</span>
        <h2>提交成功</h2>
      </div>

      <dl class="success-facts">
        <div class="fact">
          <dt>单号</dt>
          <dd>
            <span ref="idEl" class="slip-id">{{ slip.id }}</span>
            <button type="button" class="copy-button" @click="copyId">{{ copyLabel }}</button>
          </dd>
        </div>
        <div class="fact">
          <dt>生成时间</dt>
          <dd class="tabular">{{ createdText }}</dd>
        </div>
        <div v-if="amountUpper" class="fact">
          <dt>金额大写</dt>
          <dd>{{ amountUpper }}</dd>
        </div>
        <div v-if="amountText" class="fact">
          <dt>金额</dt>
          <dd class="tabular">{{ amountText }}</dd>
        </div>
      </dl>

      <button type="button" class="button button-primary" @click="$emit('restart')">
        再填一张
      </button>
    </div>

    <div class="preview-section">
      <div class="preview-toolbar screen-only" :inert="fullscreen || undefined">
        <h3>粘贴单预览</h3>
        <button
          ref="openEl"
          type="button"
          class="button button-quiet"
          :disabled="rendering || !!renderError"
          @click="openFullscreen"
        >
          全屏查看
        </button>
      </div>

      <div
        ref="paperEl"
        class="paper"
        :class="{ 'is-fullscreen': fullscreen }"
        :role="fullscreen ? 'dialog' : undefined"
        :aria-modal="fullscreen ? 'true' : undefined"
        :aria-label="fullscreen ? '全屏查看粘贴单' : undefined"
      >
        <div v-if="fullscreen" class="fullscreen-bar">
          <button
            type="button"
            class="icon-button"
            aria-label="缩小"
            :disabled="zoom <= 1.001"
            @click="zoomBy(1 / ZOOM_STEP)"
          >
            −
          </button>
          <span class="zoom-level" aria-live="polite">{{ zoomText }}</span>
          <button
            type="button"
            class="icon-button"
            aria-label="放大"
            :disabled="zoom >= MAX_ZOOM - 0.001"
            @click="zoomBy(ZOOM_STEP)"
          >
            ＋
          </button>
          <button
            ref="closeEl"
            type="button"
            class="button button-quiet fullscreen-close"
            @click="closeFullscreen"
          >
            关闭
          </button>
        </div>

        <div
          ref="scrollEl"
          class="paper-scroll"
          @touchstart.passive="onTouchStart"
          @touchmove="onTouchMove"
          @touchend.passive="onTouchEnd"
          @touchcancel.passive="onTouchEnd"
          @gesturestart="onGestureStart"
        >
          <canvas ref="canvasEl" v-show="!rendering && !renderError" :style="canvasStyle"></canvas>
          <div v-if="rendering" class="paper-status">正在渲染预览…</div>
          <div v-else-if="renderError" class="paper-status error">
            <p>{{ renderError }}</p>
            <div class="paper-status-actions">
              <button type="button" class="button button-secondary" @click="renderPdf">
                重试
              </button>
              <a class="button button-secondary" :href="pdfUrl">下载 PDF</a>
            </div>
          </div>
        </div>
      </div>

      <p v-if="exportError" class="form-error screen-only" role="alert">
        {{ exportError }}
      </p>

      <div class="preview-actions screen-only" :inert="fullscreen || undefined">
        <a class="button button-primary" :href="pdfUrl">下载 PDF</a>
        <div class="preview-actions-secondary">
          <button
            type="button"
            class="button button-secondary"
            :disabled="rendering || !!renderError || exporting"
            @click="exportPng"
          >
            {{ exporting ? "正在导出…" : "导出图片" }}
          </button>
          <button
            type="button"
            class="button button-secondary"
            :disabled="rendering || !!renderError"
            @click="printSlip"
          >
            打印
          </button>
        </div>
      </div>
    </div>
  </section>
</template>
