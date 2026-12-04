<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { slipPdfDownloadUrl, type SlipRecord } from "../api";
import { canvasToPngBlob, downloadBlob, renderFirstPage } from "../pdf";
import { formatCents } from "../../money";

const props = defineProps<{ slip: SlipRecord }>();

defineEmits<{
  restart: [];
}>();

const canvasEl = ref<HTMLCanvasElement | null>(null);
const rendering = ref(true);
const renderError = ref("");
const exporting = ref(false);
const exportError = ref("");

const pdfUrl = computed(() => slipPdfDownloadUrl(props.slip));
const createdText = computed(() => formatTime(props.slip.created_at));
const amountText = computed(() =>
  props.slip.amount_cents === undefined ? "" : `¥${formatCents(props.slip.amount_cents)}`,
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
  document.title = `粘贴单 ${props.slip.id}`;
  void renderPdf();
});

onBeforeUnmount(() => {
  document.title = previousTitle;
});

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
  if (rendering.value) {
    return;
  }
  window.print();
}
</script>

<template>
  <section class="slip-preview">
    <div class="preview-meta screen-only">
      <span class="slip-id">{{ slip.id }}</span>
      <span>{{ createdText }}</span>
      <span v-if="slip.amount_cents !== undefined">金额 {{ amountText }}（{{ slip.amount_upper }}）</span>
      <span v-if="slip.slip_date">日期 {{ slip.slip_date }}</span>
      <span>已提交</span>
    </div>

    <div class="paper">
      <canvas ref="canvasEl" v-show="!rendering && !renderError"></canvas>
      <div v-if="rendering" class="paper-status">正在渲染预览…</div>
      <div v-else-if="renderError" class="paper-status error">
        <p>{{ renderError }}</p>
        <p>仍可直接下载 PDF：</p>
        <a class="button button-secondary" :href="pdfUrl">下载 PDF</a>
      </div>
    </div>

    <p v-if="exportError" class="form-error screen-only" role="alert">
      {{ exportError }}
    </p>

    <div class="preview-actions screen-only">
      <a class="button button-primary" :href="pdfUrl">下载 PDF</a>
      <button
        type="button"
        class="button button-secondary"
        :disabled="rendering || exporting"
        @click="exportPng"
      >
        {{ exporting ? "正在导出…" : "导出 A4 图片（PNG）" }}
      </button>
      <button
        type="button"
        class="button button-secondary"
        :disabled="rendering"
        @click="printSlip"
      >
        打印
      </button>
      <button type="button" class="button button-ghost" @click="$emit('restart')">
        再填一张
      </button>
    </div>
  </section>
</template>
