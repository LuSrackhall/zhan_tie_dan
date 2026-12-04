<script setup lang="ts">
import { computed, ref } from "vue";
import { AMOUNT_MAX_CENTS, formatCents, parseYuanInput, todayISO, upperYuan } from "../../money";

/** 摘要建议长度上限：打印格约容 35 字，留出余量避免误输过长。 */
const SUMMARY_MAX = 120;
/** 经办人姓名长度上限：报销人格约容 6-7 个汉字。 */
const HANDLER_MAX = 20;

const props = defineProps<{
  submitting: boolean;
  error: string;
}>();

const emit = defineEmits<{
  submit: [
    payload: { summary: string; handler: string; amount_cents: number; slip_date: string },
  ];
}>();

const summary = ref("");
const handler = ref("");
const amountInput = ref("");
const slipDate = ref(todayISO());
const localError = ref("");

const visibleError = computed(() => localError.value || props.error);
// 金额（分）：非法或超出 (0, 10 亿元] 时为 null；大写预览用本地实现，
// 服务端结果权威（建单响应里的 amount_upper）。
const amountCents = computed(() => parseYuanInput(amountInput.value));
const amountUpperPreview = computed(() => {
  const cents = amountCents.value;
  return cents === null ? "" : upperYuan(cents);
});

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
  if (amountCents.value === null) {
    localError.value = `金额需为大于 0、最多两位小数的数字（上限 ${formatCents(AMOUNT_MAX_CENTS)} 元）`;
    return;
  }
  if (!slipDate.value) {
    localError.value = "请选择日期";
    return;
  }
  if (!trimmedHandler) {
    localError.value = "请填写经办人";
    return;
  }
  localError.value = "";
  emit("submit", {
    summary: trimmedSummary,
    handler: trimmedHandler,
    amount_cents: amountCents.value,
    slip_date: slipDate.value,
  });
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
        <label for="amount">金额（元）<span class="field-required">必填</span></label>
      </div>
      <input
        id="amount"
        v-model="amountInput"
        type="text"
        inputmode="decimal"
        placeholder="例如：1234.56"
        autocomplete="off"
      />
      <p v-if="amountUpperPreview" class="field-hint">大写：{{ amountUpperPreview }}</p>
      <p v-else class="field-hint">
        最多两位小数；打印在右侧「金额」格与底部「合计人民币（大写）」栏。
      </p>
    </div>

    <div class="field">
      <div class="field-label">
        <label for="slip-date">日期<span class="field-required">必填</span></label>
      </div>
      <input id="slip-date" v-model="slipDate" type="date" />
      <p class="field-hint">打印在头部「年 月 日」处。</p>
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
