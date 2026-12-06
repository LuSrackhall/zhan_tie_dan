<script setup lang="ts">
// 全屏纸张工作台：纸张居中，工具条贴近纸张顶部；打印/另存为主操作。

import { computed, ref, toRef } from "vue";
import type { Slip } from "../api";
import Stamp from "../components/Stamp.vue";
import { fieldValue, formatTime } from "../format";
import { usePdfPages } from "../usePdfPages";
import { useSlipActions } from "../useSlipActions";

const props = defineProps<{ slip: Slip }>();
const emit = defineEmits<{
  (e: "back"): void;
  (e: "again"): void;
}>();

const pagesRef = ref<HTMLDivElement | null>(null);
const slipRef = toRef(props, "slip");
const { state, errorText, load } = usePdfPages(slipRef, pagesRef);
const { busy, notice, actionError, doPrint, doSave } = useSlipActions(slipRef);

const details = computed(() =>
  props.slip.fields
    .map((field) => ({ key: field.key, label: field.label, value: fieldValue(props.slip, field) }))
    .filter((item) => item.value !== ""),
);
</script>

<template>
  <section class="panel preview-panel">
    <header class="preview-head">
      <div class="preview-meta">
        <h2>
          粘贴单预览
          <span class="mono preview-id">{{ slip.id }}</span>
          <Stamp :tone="slip.status === 'voided' ? 'voided' : 'valid'">
            {{ slip.status === "voided" ? "已作废" : "有效" }}
          </Stamp>
        </h2>
        <p class="panel-sub">
          {{ slip.template_name || slip.template_id }} · {{ formatTime(slip.created_at) }}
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

    <p v-if="slip.status === 'voided'" class="preview-note preview-voided-note">
      该粘贴单已于 {{ slip.voided_at ? formatTime(slip.voided_at) : "此前" }} 作废，此处仅供存档查看与重打。
    </p>
    <p v-if="notice !== ''" class="preview-notice">{{ notice }}</p>
    <p v-if="actionError !== ''" class="form-error">{{ actionError }}</p>

    <div class="preview-desk">
      <div class="preview-desk-paper">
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
      </div>

      <aside class="preview-desk-side">
        <dl class="preview-pane-facts">
          <template v-for="item in details" :key="item.key">
            <dt>{{ item.label }}</dt>
            <dd>{{ item.value }}</dd>
          </template>
          <dt>来源</dt>
          <dd>{{ slip.source === "mobile" ? "手机" : "桌面" }}</dd>
        </dl>
        <p class="preview-note">预览、打印与另存使用同一份 PDF 数据；打印会打开系统默认 PDF 阅读器。</p>
        <button type="button" class="btn" @click="emit('again')">再建一张</button>
      </aside>
    </div>
  </section>
</template>
