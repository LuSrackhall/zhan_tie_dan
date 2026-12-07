<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import type { CreateSlipInput, CurrentTemplate, FieldDef } from "../api";
import {
  AMOUNT_MAX_CENTS,
  ATTACHMENTS_MAX,
  effectiveRunes,
  formatCents,
  parseYuanInput,
  runeLength,
  trimmedRuneLength,
  todayISO,
  upperYuan,
} from "../../money";

const props = defineProps<{
  template: CurrentTemplate;
  submitting: boolean;
  error: string;
  /** 重建表单时保留的已填值（按字段 key 的原始输入）；缺省表示全新表单。 */
  initialValues?: Record<string, string> | null;
}>();

const emit = defineEmits<{
  submit: [payload: CreateSlipInput];
}>();

/** 验收脚本依赖的固定控件 ID；其余字段按 key 生成。 */
const FIXED_IDS: Record<string, string> = {
  summary: "summary",
  amount: "amount",
  date: "slip-date",
  handler: "handler",
  attachments: "attachments",
};

function fieldId(f: FieldDef): string {
  return FIXED_IDS[f.key] ?? `field-${f.key}`;
}

const values = reactive<Record<string, string>>({});
for (const f of props.template.fields) {
  // 附件数默认 1：粘贴单总要贴单据，步进器让「改一下」比「从零输入」快。
  values[f.key] = f.kind === "date" ? todayISO() : f.kind === "count" ? "1" : "";
  // 模板变更后重建表单：保留用户已填的值。公共字段在两模板下 key 相同，
  // 专有字段只有新模板声明了才有输入框，别的模板留下的值不会进表单。
  const kept = props.initialValues?.[f.key];
  if (typeof kept === "string" && kept !== "") {
    values[f.key] = kept;
  }
}

function raw(f: FieldDef): string {
  return values[f.key] ?? "";
}

/** 首次点提交后才显示各字段的缺失提示（金额与数量格式错误即时显示）。 */
const attempted = ref(false);

interface FieldGroup {
  id: string;
  title: string;
  fields: FieldDef[];
}

/** 按字段类型分组：事项 / 金额与日期 / 人员 / 附件数；模板没有的组不出现。 */
const groups = computed<FieldGroup[]>(() => {
  const matter: FieldDef[] = [];
  const money: FieldDef[] = [];
  const people: FieldDef[] = [];
  const count: FieldDef[] = [];
  for (const f of props.template.fields) {
    switch (f.kind) {
      case "summary":
        matter.push(f);
        break;
      case "amount":
      case "date":
        money.push(f);
        break;
      case "text":
        people.push(f);
        break;
      case "count":
        count.push(f);
        break;
      default:
        break;
    }
  }
  // 组名是「金额与日期」：金额在前，日期在后。
  money.sort((a, b) => (a.kind === "amount" ? 0 : 1) - (b.kind === "amount" ? 0 : 1));
  return [
    { id: "matter", title: "事项", fields: matter },
    { id: "money", title: "金额与日期", fields: money },
    { id: "people", title: "人员", fields: people },
    { id: "count", title: "附件数", fields: count },
  ].filter((g) => g.fields.length > 0);
});

const summaryField = computed(() => props.template.fields.find((f) => f.kind === "summary"));
const amountField = computed(() => props.template.fields.find((f) => f.kind === "amount"));

// 摘要长度上下限与姓名类字段上限都取接口下发的值（slip.SummaryMinRunes /
// slip.SummaryMaxRunes / slip.NameMaxRunes）：fetchCurrentTemplate 已校验
// 三者是整数。
const summaryMin = computed(() => props.template.summary_min_runes);
const summaryMax = computed(() => props.template.summary_max_runes);
const nameMax = computed(() => props.template.name_max_runes);

const summaryEffective = computed(() =>
  summaryField.value ? effectiveRunes(raw(summaryField.value)) : summaryMin.value,
);
/** 上限按码点计、空白也算字，首尾空白不计（与服务端 Normalize 后同口径）。 */
const summaryLength = computed(() =>
  summaryField.value ? trimmedRuneLength(raw(summaryField.value)) : 0,
);
/** 摘要不足下限个有效字符时禁用提交（服务端同样拒绝）。 */
const summaryShort = computed(() => summaryEffective.value < summaryMin.value);
/** 摘要超出上限：输入框不再用 maxlength 截断（它按 UTF-16 码元计，emoji 会被提前截掉一半），超限由计数、提示与提交禁用按码点拦截。 */
const summaryOver = computed(() => summaryLength.value > summaryMax.value);
const summaryCounterText = computed(() =>
  summaryShort.value
    ? `有效 ${summaryEffective.value} 字，至少 ${summaryMin.value} 个字`
    : `有效 ${summaryEffective.value} 字`,
);

// 金额（分）：非法或超出 (0, AMOUNT_MAX_CENTS] 时为 null；大写预览用本地实现，
// 服务端结果权威（建单响应里的 amount_upper）。
const amountCents = computed(() =>
  amountField.value ? parseYuanInput(raw(amountField.value)) : null,
);
const amountUpper = computed(() => {
  const cents = amountCents.value;
  return cents === null ? "" : upperYuan(cents);
});

/** 校验一个字段，返回可直接展示的中文提示；空串表示通过。规则与服务端 slip.Draft.Validate 对齐。 */
function validate(f: FieldDef): string {
  const value = raw(f).trim();
  switch (f.kind) {
    case "summary": {
      if (!value) {
        return "请填写摘要";
      }
      const n = effectiveRunes(value);
      if (n < summaryMin.value) {
        return `至少 ${summaryMin.value} 个字，还差 ${summaryMin.value - n} 个`;
      }
      const total = trimmedRuneLength(value);
      return total > summaryMax.value
        ? `最多 ${summaryMax.value} 个字，当前 ${total} 个字`
        : "";
    }
    case "amount":
      if (!value) {
        return "请填写金额";
      }
      return parseYuanInput(value) === null
        ? `金额需大于 0、最多两位小数（上限 ${formatCents(AMOUNT_MAX_CENTS)} 元）`
        : "";
    case "date": {
      if (!value) {
        return "请选择日期";
      }
      const year = Number(value.slice(0, 4));
      return year < 1900 || year > 2100 ? "年份需在 1900–2100 之间" : "";
    }
    case "count":
      if (!value) {
        return "请填写数量";
      }
      return /^\d{1,4}$/.test(value) ? "" : `请输入 0–${ATTACHMENTS_MAX} 的整数`;
    case "text":
      if (!value) {
        return f.required ? `请填写${f.label}` : "";
      }
      // 姓名类字段按码点计、内部空白也算字，与服务端 Normalize（只去首尾空白）后
      // utf8.RuneCountInString 同一个数；effectiveRunes 会忽略内部空白，放行服务端拒绝的输入。
      return runeLength(value) > nameMax.value ? `最多 ${nameMax.value} 个字` : "";
    default:
      return "";
  }
}

interface Hint {
  text: string;
  tone: "muted" | "error";
}

/** 字段下方的单行提示：只保留必要信息（金额大写、格式错误、提交后的缺失项）。 */
function hint(f: FieldDef): Hint {
  const problem = validate(f);
  if (problem) {
    const typed = raw(f).trim() !== "";
    // 金额、数量与摘要超限即时显示；其余缺失项在首次点提交后才提示。
    const immediate =
      f.kind === "amount" || f.kind === "count" || (f.kind === "summary" && summaryOver.value);
    if (attempted.value || (typed && immediate)) {
      return { text: problem, tone: "error" };
    }
    return { text: "", tone: "muted" };
  }
  if (f.kind === "amount") {
    return { text: `大写：${amountUpper.value}`, tone: "muted" };
  }
  // 摘要达到上限时给出提示（计数已显示 n/上限，这里说明「到头了」）。
  if (f.kind === "summary" && summaryLength.value === summaryMax.value) {
    return { text: `已达 ${summaryMax.value} 字上限`, tone: "muted" };
  }
  return { text: "", tone: "muted" };
}

function fieldLabel(f: FieldDef): string {
  return f.kind === "amount" ? `${f.label}（元）` : f.label;
}

function stepCount(f: FieldDef, delta: number): void {
  const current = /^\d{1,4}$/.test(raw(f).trim()) ? Number(raw(f).trim()) : 0;
  const next = Math.min(ATTACHMENTS_MAX, Math.max(0, current + delta));
  values[f.key] = String(next);
}

function onSubmit(): void {
  if (props.submitting || summaryShort.value || summaryOver.value) {
    return;
  }
  attempted.value = true;
  const invalid = props.template.fields.filter((f) => validate(f) !== "");
  const firstInvalid = invalid[0];
  if (firstInvalid) {
    document.getElementById(fieldId(firstInvalid))?.focus();
    return;
  }

  const byKind = (kind: FieldDef["kind"]): FieldDef | undefined =>
    props.template.fields.find((f) => f.kind === kind);
  const summary = byKind("summary");
  const handler = props.template.fields.find((f) => f.key === "handler");
  const date = byKind("date");
  const count = byKind("count");
  const amount = amountCents.value;
  if (!summary || !handler || !date || !count || amount === null) {
    return;
  }

  const extra: Record<string, string> = {};
  for (const f of props.template.fields) {
    if (f.core || f.kind !== "text") {
      continue;
    }
    const value = raw(f).trim();
    if (value) {
      extra[f.key] = value;
    }
  }

  emit("submit", {
    summary: raw(summary).trim(),
    handler: raw(handler).trim(),
    amount_cents: amount,
    slip_date: raw(date).trim(),
    attachments: Number(raw(count).trim()),
    extra,
  });
}
</script>

<template>
  <form class="slip-form" novalidate @submit.prevent="onSubmit">
    <fieldset v-for="group in groups" :key="group.id" class="form-group">
      <legend>{{ group.title }}</legend>

      <div
        v-for="f in group.fields"
        :key="f.key"
        class="field"
        :class="{ 'is-invalid': hint(f).tone === 'error' }"
      >
        <div class="field-label">
          <label :for="fieldId(f)">
            {{ fieldLabel(f) }}<span v-if="f.required" class="field-required">必填</span>
          </label>
          <span v-if="f.kind === 'summary'" class="summary-counts">
            <span
              class="summary-counter"
              :class="{ 'is-short': summaryShort }"
              aria-live="polite"
            >
              {{ summaryCounterText }}
            </span>
            <span class="summary-limit" :class="{ 'is-over': summaryOver }" aria-live="polite">
              {{ summaryLength }}/{{ summaryMax }}
            </span>
          </span>
        </div>

        <textarea
          v-if="f.kind === 'summary'"
          :id="fieldId(f)"
          v-model="values[f.key]"
          rows="3"
          placeholder="例如：购买打印纸、硒鼓等办公用品"
          :aria-invalid="hint(f).tone === 'error'"
        ></textarea>

        <input
          v-else-if="f.kind === 'amount'"
          :id="fieldId(f)"
          v-model="values[f.key]"
          type="text"
          inputmode="decimal"
          placeholder="0.00"
          autocomplete="off"
          enterkeyhint="next"
          :aria-invalid="hint(f).tone === 'error'"
          aria-describedby="amount-tip"
        />

        <input
          v-else-if="f.kind === 'date'"
          :id="fieldId(f)"
          v-model="values[f.key]"
          type="date"
          min="1900-01-01"
          max="2100-12-31"
        />

        <div v-else-if="f.kind === 'count'" class="stepper">
          <button
            type="button"
            class="stepper-button"
            aria-label="减少"
            @click="stepCount(f, -1)"
          >
            −
          </button>
          <input
            :id="fieldId(f)"
            v-model="values[f.key]"
            type="text"
            inputmode="numeric"
            pattern="[0-9]*"
            autocomplete="off"
            enterkeyhint="done"
            :aria-invalid="hint(f).tone === 'error'"
          />
          <span v-if="f.unit" class="field-unit">{{ f.unit }}</span>
          <button
            type="button"
            class="stepper-button"
            aria-label="增加"
            @click="stepCount(f, 1)"
          >
            ＋
          </button>
        </div>

        <input
          v-else-if="f.kind === 'text'"
          :id="fieldId(f)"
          v-model="values[f.key]"
          type="text"
          placeholder="姓名"
          :autocomplete="f.key === 'handler' ? 'name' : 'off'"
          :enterkeyhint="f.key === 'handler' ? 'next' : 'done'"
          :aria-invalid="hint(f).tone === 'error'"
        />

        <p
          v-if="hint(f).text"
          :id="f.kind === 'amount' ? 'amount-tip' : undefined"
          class="field-tip"
          :class="{ 'is-error': hint(f).tone === 'error' }"
        >
          {{ hint(f).text }}
        </p>
      </div>
    </fieldset>

    <p v-if="error" class="form-error" role="alert">{{ error }}</p>

    <div class="form-actions">
      <button
        type="submit"
        class="button button-primary"
        :disabled="submitting || summaryShort || summaryOver"
        :aria-busy="submitting"
      >
        {{ submitting ? "正在提交…" : "提交并生成 PDF" }}
      </button>
    </div>
  </form>
</template>
