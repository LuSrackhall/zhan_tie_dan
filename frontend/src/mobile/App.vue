<script setup lang="ts">
import { ref } from "vue";
import SlipForm from "./components/SlipForm.vue";
import SlipPreview from "./components/SlipPreview.vue";
import { createSlip, SlipApiError, type SlipRecord } from "./api";

const view = ref<"form" | "preview">("form");
const submitting = ref(false);
const formError = ref("");
const slip = ref<SlipRecord | null>(null);
/** 重建表单以清空字段（「再填一张」时）。 */
const formKey = ref(0);

async function handleSubmit(payload: {
  summary: string;
  handler: string;
  amount_cents: number;
  slip_date: string;
}): Promise<void> {
  if (submitting.value) {
    return;
  }
  submitting.value = true;
  formError.value = "";
  try {
    slip.value = await createSlip(payload);
    view.value = "preview";
    window.scrollTo(0, 0);
  } catch (err) {
    formError.value =
      err instanceof SlipApiError ? err.message : "提交失败，请检查网络后重试";
  } finally {
    submitting.value = false;
  }
}

function handleRestart(): void {
  slip.value = null;
  formError.value = "";
  formKey.value += 1;
  view.value = "form";
  window.scrollTo(0, 0);
}
</script>

<template>
  <main class="mobile-app">
    <header class="app-header screen-only">
      <h1>原始凭证粘贴单</h1>
      <p>填写摘要、金额、日期与经办人，提交后生成 A4 横版粘贴单</p>
    </header>

    <SlipForm
      v-if="view === 'form'"
      :key="formKey"
      :submitting="submitting"
      :error="formError"
      @submit="handleSubmit"
    />
    <SlipPreview v-else-if="slip" :slip="slip" @restart="handleRestart" />
  </main>
</template>
