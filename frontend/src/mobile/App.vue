<script setup lang="ts">
import { onMounted, ref } from "vue";
import SlipForm from "./components/SlipForm.vue";
import SlipResult from "./components/SlipResult.vue";
import {
  createSlip,
  fetchCurrentTemplate,
  SlipApiError,
  type CreateSlipInput,
  type CurrentTemplate,
  type SlipRecord,
} from "./api";

const view = ref<"form" | "result">("form");
const submitting = ref(false);
const formError = ref("");
const slip = ref<SlipRecord | null>(null);
/** 重建表单以清空字段（「再填一张」时）。 */
const formKey = ref(0);

const template = ref<CurrentTemplate | null>(null);
const loading = ref(true);
const loadError = ref("");

async function loadTemplate(): Promise<void> {
  loading.value = true;
  loadError.value = "";
  try {
    template.value = await fetchCurrentTemplate();
  } catch (err) {
    loadError.value =
      err instanceof SlipApiError ? err.message : "加载表单失败，请刷新重试";
  } finally {
    loading.value = false;
  }
}

onMounted(() => {
  void loadTemplate();
});

async function handleSubmit(payload: CreateSlipInput): Promise<void> {
  if (submitting.value) {
    return;
  }
  submitting.value = true;
  formError.value = "";
  try {
    slip.value = await createSlip(payload);
    view.value = "result";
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
      <p v-if="template">{{ template.template_name }} · 填单后生成 A4 粘贴单</p>
    </header>

    <div v-if="loading" class="state-panel screen-only" role="status">
      正在加载表单…
    </div>

    <div v-else-if="loadError || !template" class="state-panel is-error screen-only" role="alert">
      <p>{{ loadError || "表单定义加载失败，请刷新重试" }}</p>
      <button type="button" class="button button-secondary" @click="loadTemplate">
        重试
      </button>
    </div>

    <SlipForm
      v-else-if="view === 'form'"
      :key="formKey"
      :template="template"
      :submitting="submitting"
      :error="formError"
      @submit="handleSubmit"
    />

    <SlipResult v-else-if="slip" :slip="slip" @restart="handleRestart" />
  </main>
</template>
