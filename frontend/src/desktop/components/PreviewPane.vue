<script setup lang="ts">
// 列表右侧的纸张预览：选中单据的 PDF（pdf.js canvas）+ 关键信息 + 操作。

import { computed, ref, toRef } from "vue";
import type { Slip } from "../api";
import { fieldValue, formatTime } from "../format";
import { usePdfPages } from "../usePdfPages";
import { useSlipActions } from "../useSlipActions";
import Stamp from "./Stamp.vue";

const props = defineProps<{ slip: Slip }>();
const emit = defineEmits<{ (e: "open", slip: Slip): void }>();

const pagesRef = ref<HTMLDivElement | null>(null);
const slipRef = toRef(props, "slip");
const { state, errorText, load } = usePdfPages(slipRef, pagesRef);
const { busy, notice, actionError, doPrint, doSave } = useSlipActions(slipRef);

// 只列有值的字段：旧数据缺的字段（金额、日期、附件数）不占位置。
const details = computed(() =>
  props.slip.fields
    .map((field) => ({ key: field.key, label: field.label, value: fieldValue(props.slip, field) }))
    .filter((item) => item.value !== ""),
);
</script>

<template>
  <aside class="preview-pane">
    <header class="preview-pane-head">
      <div class="preview-pane-title">
        <span class="mono preview-id">{{ slip.id }}</span>
        <Stamp :tone="slip.status === 'voided' ? 'voided' : 'valid'">
          {{ slip.status === "voided" ? "已作废" : "有效" }}
        </Stamp>
        <span class="template-tag">{{ slip.template_name || slip.template_id }}</span>
      </div>
      <div class="preview-pane-actions">
        <button
          type="button"
          class="btn btn-small"
          :disabled="busy !== '' || state !== 'ready'"
          @click="doSave"
        >
          {{ busy === "save" ? "正在打开保存对话框…" : "另存 PDF" }}
        </button>
        <button
          type="button"
          class="btn btn-small btn-primary"
          :disabled="busy !== '' || state !== 'ready'"
          @click="doPrint"
        >
          {{ busy === "print" ? "正在打开…" : "打印" }}
        </button>
        <button type="button" class="btn btn-small" @click="emit('open', slip)">打开全屏预览</button>
      </div>
    </header>

    <p v-if="slip.status === 'voided'" class="preview-note preview-voided-note">
      该粘贴单已于 {{ slip.voided_at ? formatTime(slip.voided_at) : "此前" }} 作废，仅供存档查看与重打。
    </p>
    <p v-if="notice !== ''" class="preview-notice">{{ notice }}</p>
    <p v-if="actionError !== ''" class="form-error">{{ actionError }}</p>

    <div class="preview-pane-body">
      <div class="preview-pane-paper">
        <div v-if="state === 'loading'" class="state-panel state-panel-compact">
          <p>正在生成并渲染 PDF…</p>
        </div>
        <div v-else-if="state === 'error'" class="state-panel is-error state-panel-compact">
          <p class="state-title">无法预览这份粘贴单</p>
          <p>{{ errorText }}</p>
          <div class="state-actions">
            <button type="button" class="btn btn-small btn-primary" @click="load">重试</button>
          </div>
        </div>
        <div v-else ref="pagesRef" class="pdf-pages"></div>
      </div>

      <dl class="preview-pane-facts">
        <template v-for="item in details" :key="item.key">
          <dt>{{ item.label }}</dt>
          <dd>{{ item.value }}</dd>
        </template>
        <dt>来源</dt>
        <dd>{{ slip.source === "mobile" ? "手机" : "桌面" }} · {{ formatTime(slip.created_at) }}</dd>
      </dl>
    </div>
  </aside>
</template>
