<script setup lang="ts">
import { computed, ref } from "vue";
import { ApiError, createSlip, type Slip } from "../api";
import { handlerCapacityHint, summaryCapacityHint } from "../format";
import { AMOUNT_MAX_CENTS, formatCents, parseYuanInput, todayISO, upperYuan } from "../../money";

const emit = defineEmits<{
  (e: "created", slip: Slip): void;
  (e: "cancel"): void;
}>();

// 与版式容量对齐的输入上限：摘要 5 行 × 7 个汉字，经办人 1 行 ≈ 6 个汉字；
// 上限放宽一倍余量，超出打印容量的部分由输入框下方的提示明确告知。
const SUMMARY_MAX = 100;
const HANDLER_MAX = 20;

const summary = ref("");
const handler = ref("");
const amountInput = ref("");
const slipDate = ref(todayISO());
const submitting = ref(false);
const fieldErrors = ref({ summary: "", handler: "", amount: "", date: "" });
const submitError = ref("");

const summaryLength = computed(() => [...summary.value].length);
const handlerLength = computed(() => [...handler.value].length);
const summaryHint = computed(() => summaryCapacityHint(summary.value.trim()));
const handlerHint = computed(() => handlerCapacityHint(handler.value.trim()));
// 金额（分）：非法或超出 (0, 10 亿元] 时为 null；大写预览取自本地实现，
// 服务端结果权威（建单响应里的 amount_upper）。
const amountCents = computed(() => parseYuanInput(amountInput.value));
const amountUpperPreview = computed(() => {
  const cents = amountCents.value;
  return cents === null ? "" : upperYuan(cents);
});
const canSubmit = computed(() => !submitting.value);

function validate(): boolean {
  const errors = { summary: "", handler: "", amount: "", date: "" };
  const summaryText = summary.value.trim();
  const handlerText = handler.value.trim();

  if (summaryText === "") {
    errors.summary = "请填写事项摘要";
  } else if ([...summaryText].length > SUMMARY_MAX) {
    errors.summary = `摘要过长：最多 ${SUMMARY_MAX} 字（当前 ${[...summaryText].length} 字）`;
  }
  if (handlerText === "") {
    errors.handler = "请填写经办人";
  } else if ([...handlerText].length > HANDLER_MAX) {
    errors.handler = `经办人过长：最多 ${HANDLER_MAX} 字（当前 ${[...handlerText].length} 字）`;
  }
  if (amountInput.value.trim() === "") {
    errors.amount = "请填写金额";
  } else if (amountCents.value === null) {
    errors.amount = `金额需为大于 0、最多两位小数的数字（上限 ${formatCents(AMOUNT_MAX_CENTS)} 元）`;
  }
  if (slipDate.value === "") {
    errors.date = "请选择日期";
  }

  fieldErrors.value = errors;
  return errors.summary === "" && errors.handler === "" && errors.amount === "" && errors.date === "";
}

async function submit(): Promise<void> {
  submitError.value = "";
  if (!validate()) {
    return;
  }
  const cents = amountCents.value;
  if (cents === null) {
    return; // validate 已拦截，仅用于类型收窄
  }
  submitting.value = true;
  try {
    const slip = await createSlip({
      summary: summary.value.trim(),
      handler: handler.value.trim(),
      amount_cents: cents,
      slip_date: slipDate.value,
    });
    emit("created", slip);
  } catch (err) {
    submitError.value =
      err instanceof ApiError ? err.message : "提交失败，请稍后重试";
    submitting.value = false;
  }
}
</script>

<template>
  <section class="panel form-panel">
    <header class="panel-head">
      <h2>新建粘贴单</h2>
      <p class="panel-sub">摘要、经办人、金额与日期将打印在粘贴单上；其余栏目留空手写。</p>
    </header>

    <form class="slip-form" @submit.prevent="submit">
      <label class="field">
        <span class="field-label">
          事项摘要 <em class="required">*</em>
          <span class="counter" :class="{ 'is-over': summaryLength > SUMMARY_MAX }">
            {{ summaryLength }}/{{ SUMMARY_MAX }}
          </span>
        </span>
        <textarea
          v-model="summary"
          rows="4"
          placeholder="例如：购买财务室办公用品一批（打印纸、文件夹）"
          :disabled="submitting"
        ></textarea>
        <span v-if="fieldErrors.summary !== ''" class="field-error">{{ fieldErrors.summary }}</span>
        <span v-else-if="summaryHint !== ''" class="field-warn">{{ summaryHint }}</span>
        <span v-else class="field-tip">将打印在右侧「费用名称」格，支持换行。</span>
      </label>

      <div class="field-row">
        <label class="field">
          <span class="field-label">
            金额（元） <em class="required">*</em>
          </span>
          <input
            v-model="amountInput"
            type="text"
            inputmode="decimal"
            placeholder="例如：1234.56"
            :disabled="submitting"
          />
          <span v-if="fieldErrors.amount !== ''" class="field-error">{{ fieldErrors.amount }}</span>
          <span v-else-if="amountUpperPreview !== ''" class="field-tip">大写：{{ amountUpperPreview }}</span>
          <span v-else class="field-tip">最多两位小数；打印在右侧「金额」格与底部大写栏。</span>
        </label>

        <label class="field">
          <span class="field-label">
            日期 <em class="required">*</em>
          </span>
          <input v-model="slipDate" type="date" :disabled="submitting" />
          <span v-if="fieldErrors.date !== ''" class="field-error">{{ fieldErrors.date }}</span>
          <span v-else class="field-tip">打印在头部「年 月 日」处。</span>
        </label>
      </div>

      <label class="field">
        <span class="field-label">
          经办人 <em class="required">*</em>
          <span class="counter" :class="{ 'is-over': handlerLength > HANDLER_MAX }">
            {{ handlerLength }}/{{ HANDLER_MAX }}
          </span>
        </span>
        <input
          v-model="handler"
          type="text"
          placeholder="例如：张三"
          :disabled="submitting"
        />
        <span v-if="fieldErrors.handler !== ''" class="field-error">{{ fieldErrors.handler }}</span>
        <span v-else-if="handlerHint !== ''" class="field-warn">{{ handlerHint }}</span>
        <span v-else class="field-tip">将打印在底部「报销人」格。</span>
      </label>

      <p v-if="submitError !== ''" class="form-error">{{ submitError }}</p>

      <div class="form-actions">
        <button type="submit" class="btn btn-primary" :disabled="!canSubmit">
          {{ submitting ? "正在生成…" : "生成并预览" }}
        </button>
        <button type="button" class="btn" :disabled="submitting" @click="emit('cancel')">
          取消
        </button>
      </div>
    </form>
  </section>
</template>
