<script setup lang="ts">
import { computed, ref } from "vue";

/** 摘要建议长度上限：打印格约容 35 字，留出余量避免误输过长。 */
const SUMMARY_MAX = 120;
/** 经办人姓名长度上限：报销人格约容 6-7 个汉字。 */
const HANDLER_MAX = 20;

const props = defineProps<{
  submitting: boolean;
  error: string;
}>();

const emit = defineEmits<{
  submit: [payload: { summary: string; handler: string }];
}>();

const summary = ref("");
const handler = ref("");
const localError = ref("");

const visibleError = computed(() => localError.value || props.error);

function onSubmit(): void {
  if (props.submitting) {
    return;
  }
  const trimmedSummary = summary.value.trim();
  const trimmedHandler = handler.value.trim();
  if (!trimmedSummary) {
    localError.value = "请填写事项摘要";
    return;
  }
  if (!trimmedHandler) {
    localError.value = "请填写经办人";
    return;
  }
  localError.value = "";
  emit("submit", { summary: trimmedSummary, handler: trimmedHandler });
}
</script>

<template>
  <form class="slip-form" novalidate @submit.prevent="onSubmit">
    <p v-if="visibleError" class="form-error" role="alert">{{ visibleError }}</p>

    <div class="field">
      <div class="field-label">
        <label for="summary">事项摘要<span class="field-required">必填</span></label>
        <span class="field-counter">{{ summary.length }}/{{ SUMMARY_MAX }}</span>
      </div>
      <textarea
        id="summary"
        v-model="summary"
        :maxlength="SUMMARY_MAX"
        rows="4"
        placeholder="例如：购买财务室打印纸与硒鼓"
      ></textarea>
      <p class="field-hint">
        打印时印入「费用名称」格，约容 35 字，超出部分以省略号截断；其余栏目按模板留空手写。
      </p>
    </div>

    <div class="field">
      <div class="field-label">
        <label for="handler">经办人<span class="field-required">必填</span></label>
      </div>
      <input
        id="handler"
        v-model="handler"
        :maxlength="HANDLER_MAX"
        type="text"
        placeholder="姓名"
        enterkeyhint="done"
        autocomplete="name"
      />
      <p class="field-hint">打印时印入「报销人」格。</p>
    </div>

    <button
      type="submit"
      class="button button-primary"
      :disabled="submitting"
      :aria-busy="submitting"
    >
      {{ submitting ? "正在提交…" : "提交并生成 PDF" }}
    </button>
  </form>
</template>
