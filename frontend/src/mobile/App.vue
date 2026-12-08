<script setup lang="ts">
import { onMounted, ref } from "vue";
import SlipForm from "./components/SlipForm.vue";
import SlipResult from "./components/SlipResult.vue";
import {
  createSlip,
  fetchCurrentTemplate,
  isTemplateChangedError,
  sameTemplate,
  SlipApiError,
  type CreateSlipInput,
  type CurrentTemplate,
  type SlipRecord,
} from "./api";
import { formatCents } from "../money";

const view = ref<"form" | "result">("form");
const submitting = ref(false);
const formError = ref("");
/** 模板变更后的一行提示；随下一次提交或「再填一张」清空。 */
const formNotice = ref("");
const slip = ref<SlipRecord | null>(null);
/** 重建表单以清空字段（「再填一张」时）。 */
const formKey = ref(0);
/** 重建表单时保留的已填值（按字段 key）；「再填一张」时为空。 */
const preservedValues = ref<Record<string, string> | null>(null);

const template = ref<CurrentTemplate | null>(null);
const loading = ref(true);
const loadError = ref("");

/** 预印色是全局 CSS 变量：拿到当前模板后同步到根元素，手机端预印元素跟随配置。 */
function applyPreprintedColor(color: string | undefined): void {
  if (color) {
    document.documentElement.style.setProperty("--preprinted", color);
  }
}

async function loadTemplate(): Promise<void> {
  loading.value = true;
  loadError.value = "";
  try {
    template.value = await fetchCurrentTemplate();
    applyPreprintedColor(template.value.color);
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

/** 把已提交的表单值转成按字段 key 的原始输入值，供重建后的表单接着填。 */
function preservedFrom(payload: CreateSlipInput): Record<string, string> {
  return {
    summary: payload.summary,
    handler: payload.handler,
    amount: formatCents(payload.amount_cents),
    date: payload.slip_date,
    attachments: String(payload.attachments),
    ...payload.extra,
  };
}

/**
 * 提交被拒且错误指向模板变更时重载当前模板。模板确实变了才重建表单并保留
 * 已填的值（新模板的专有字段输入框随之出现）；重载失败或模板没变时返回
 * false，由调用方展示原错误。
 */
async function reloadAfterTemplateChange(payload: CreateSlipInput): Promise<boolean> {
  let latest: CurrentTemplate;
  try {
    latest = await fetchCurrentTemplate();
  } catch {
    return false;
  }
  if (sameTemplate(template.value, latest)) {
    return false;
  }
  template.value = latest;
  applyPreprintedColor(latest.color);
  preservedValues.value = preservedFrom(payload);
  formError.value = "";
  formNotice.value = "当前模板已变更，已按新模板更新表单";
  formKey.value += 1;
  window.scrollTo(0, 0);
  return true;
}

async function handleSubmit(payload: CreateSlipInput): Promise<void> {
  if (submitting.value) {
    return;
  }
  submitting.value = true;
  formError.value = "";
  formNotice.value = "";
  try {
    slip.value = await createSlip(payload);
    view.value = "result";
    window.scrollTo(0, 0);
  } catch (err) {
    const message =
      err instanceof SlipApiError ? err.message : "提交失败，请检查网络后重试";
    if (!(isTemplateChangedError(err) && (await reloadAfterTemplateChange(payload)))) {
      formError.value = message;
    }
  } finally {
    submitting.value = false;
  }
}

async function handleRestart(): Promise<void> {
  slip.value = null;
  formError.value = "";
  formNotice.value = "";
  preservedValues.value = null;
  view.value = "form";
  window.scrollTo(0, 0);
  // 「再填一张」按最新模板重建表单：桌面可能已切换模板或改了字段标签。
  // 重载失败时停在错误面板（可重试），不拿可能过期的模板继续建单。
  await loadTemplate();
  formKey.value += 1;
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

    <template v-else-if="view === 'form'">
      <p v-if="formNotice" class="form-notice" role="status">{{ formNotice }}</p>
      <SlipForm
        :key="formKey"
        :template="template"
        :submitting="submitting"
        :error="formError"
        :initial-values="preservedValues"
        @submit="handleSubmit"
      />
    </template>

    <SlipResult v-else-if="slip" :slip="slip" @restart="handleRestart" />
  </main>
</template>
