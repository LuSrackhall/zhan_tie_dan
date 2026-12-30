<script setup lang="ts">
import { computed, reactive, watch } from "vue";
import type { MarginLimit, Margins, TemplateInfo } from "../api";

const props = defineProps<{ template: TemplateInfo; limits: MarginLimit; busy: boolean }>();
const emit = defineEmits<{ (e: "save", margins: Margins): void }>();

type Field = keyof Margins;
type Draft = Record<Field, number | "">;

const FIELDS: { key: Field; label: string }[] = [
  { key: "left", label: "左边距" },
  { key: "right", label: "右边距" },
  { key: "top", label: "上边距" },
  { key: "bottom", label: "下边距" },
];

// 纸张尺寸（mm），与服务端 template.PageWidthMM / PageHeightMM 一致。
const PAGE_W = 297;
const PAGE_H = 210;

// 草稿初始为当前生效边距；保存后父组件刷新 template.margins，草稿随之重置。
const draft = reactive<Draft>({ left: 12, right: 12, top: 30, bottom: 26 });

function resetDraft(): void {
  const m = props.template.margins;
  draft.left = m.left;
  draft.right = m.right;
  draft.top = m.top;
  draft.bottom = m.bottom;
}

watch(
  () => [
    props.template.id,
    props.template.margins.left,
    props.template.margins.right,
    props.template.margins.top,
    props.template.margins.bottom,
  ],
  resetDraft,
  { immediate: true },
);

/** 草稿里已填成数字的边；未填或非数字的边缺席。 */
const numbers = computed<Partial<Margins>>(() => {
  const out: Partial<Margins> = {};
  for (const f of FIELDS) {
    const v = draft[f.key];
    if (typeof v === "number" && Number.isFinite(v)) {
      out[f.key] = v;
    }
  }
  return out;
});

// 前端按接口下发的 margin_limits 预校验（与服务端 ValidateMargins 同口径）。
const errors = computed<Record<Field, string>>(() => {
  const out: Record<Field, string> = { left: "", right: "", top: "", bottom: "" };
  for (const f of FIELDS) {
    const v = draft[f.key];
    if (typeof v !== "number" || !Number.isFinite(v)) {
      out[f.key] = `${f.label}必须填写数字`;
    } else if (v < props.limits.min[f.key]) {
      out[f.key] = `${f.label}不能小于 ${props.limits.min[f.key]}mm`;
    } else if (v > props.limits.max[f.key]) {
      out[f.key] = `${f.label}不能大于 ${props.limits.max[f.key]}mm`;
    }
  }
  return out;
});

const maxSumLR = computed(() => PAGE_W - props.limits.min_form_width);
const maxSumTB = computed(() => PAGE_H - props.limits.min_form_height);

const comboError = computed(() => {
  if (FIELDS.some((f) => errors.value[f.key] !== "")) {
    return "";
  }
  const n = numbers.value;
  if (n.left === undefined || n.right === undefined || n.top === undefined || n.bottom === undefined) {
    return "";
  }
  if (n.left + n.right > maxSumLR.value) {
    return `左边距 + 右边距 超过上限 ${maxSumLR.value}mm（表格宽至少 ${props.limits.min_form_width}mm）`;
  }
  if (n.top + n.bottom > maxSumTB.value) {
    return `上边距 + 下边距 超过上限 ${maxSumTB.value}mm（表格高至少 ${props.limits.min_form_height}mm）`;
  }
  return "";
});

const valid = computed(() => FIELDS.every((f) => errors.value[f.key] === "") && comboError.value === "");

const dirty = computed(() =>
  FIELDS.some((f) => numbers.value[f.key] !== props.template.margins[f.key]),
);

const isDefault = computed(() =>
  FIELDS.every((f) => props.template.margins[f.key] === props.template.default_margins[f.key]),
);

function save(): void {
  const n = numbers.value;
  if (!valid.value || n.left === undefined || n.right === undefined || n.top === undefined || n.bottom === undefined) {
    return;
  }
  emit("save", { left: n.left, right: n.right, top: n.top, bottom: n.bottom });
}

/** 恢复默认：草稿填回默认边距并立即保存（等于默认即清除该模板的覆盖）。 */
function restoreDefault(): void {
  const d = props.template.default_margins;
  draft.left = d.left;
  draft.right = d.right;
  draft.top = d.top;
  draft.bottom = d.bottom;
  emit("save", { left: d.left, right: d.right, top: d.top, bottom: d.bottom });
}
</script>

<template>
  <div class="margin-settings">
    <header class="label-settings-head">
      <h3>{{ template.name }} · 四边边距（mm）</h3>
      <p class="panel-sub">
        边距是表格外框（版心）距纸张四边的距离；默认值即现状版式，改动后预览与之后打印的 PDF 立即生效。
      </p>
    </header>

    <div class="margin-rows">
      <div v-for="field in FIELDS" :key="field.key" class="margin-row">
        <span class="margin-row-name">{{ field.label }}</span>
        <span class="label-row-input">
          <input
            v-model.number="draft[field.key]"
            type="number"
            step="0.5"
            :min="limits.min[field.key]"
            :max="limits.max[field.key]"
            :aria-label="`${field.label}（mm）`"
            :disabled="busy"
          />
          <span v-if="errors[field.key]" class="field-error">{{ errors[field.key] }}</span>
          <span v-else class="field-tip">
            范围 {{ limits.min[field.key] }}–{{ limits.max[field.key] }}mm · 默认：{{ template.default_margins[field.key] }}mm
          </span>
        </span>
      </div>
    </div>
    <p v-if="comboError !== ''" class="form-error margin-combo-error">{{ comboError }}</p>

    <div class="form-actions">
      <button type="button" class="btn btn-primary" :disabled="busy || !valid || !dirty" @click="save">
        {{ busy ? "正在保存…" : "保存边距" }}
      </button>
      <button type="button" class="btn" :disabled="busy || isDefault" @click="restoreDefault">
        恢复默认
      </button>
    </div>
  </div>
</template>
