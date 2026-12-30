<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { ApiError, createSlip, type FieldDef, type Slip } from "../api";
import { useTemplateSettings } from "../templates";
import {
  ATTACHMENTS_MAX,
  effectiveRunes,
  fieldLabel,
  runeLength,
  trimmedRuneLength,
} from "../format";
import { AMOUNT_MAX_CENTS, formatCents, parseYuanInput, todayISO, upperYuan } from "../../money";
import { PAGE_H, PAGE_W, renderSlipSketch } from "../sketch";

const emit = defineEmits<{
  (e: "created", slip: Slip): void;
  (e: "cancel"): void;
}>();

const {
  current,
  color,
  summaryMinRunes,
  summaryMaxRunes,
  nameMaxRunes,
  loadError,
  refresh,
} = useTemplateSettings();

// 表单值：公共字段单列，模板专有字段（如 witness）按模板定义动态渲染。
const values = reactive({
  summary: "",
  amountInput: "",
  slipDate: todayISO(),
  handler: "",
  attachments: "1",
});
const extra = reactive<Record<string, string>>({});
const fieldErrors = ref<Record<string, string>>({});
const submitError = ref("");
const submitting = ref(false);

onMounted(() => {
  void refresh();
});

const fields = computed<FieldDef[]>(() => current.value?.fields ?? []);
const templateId = computed(() => current.value?.id ?? "");
const extraFields = computed(() => fields.value.filter((field) => !field.core));

// 摘要长度上下限都取接口下发的值（服务端 slip.SummaryMinRunes /
// slip.SummaryMaxRunes）。表单只在设置读回来之后渲染（见模板里的 v-else），
// 所以这里拿到的不是 null；类型上仍收窄一次，缺失时按 0 处理只会让校验更严，
// 不会放行。
const summaryMin = computed(() => summaryMinRunes.value ?? 0);
const summaryMax = computed(() => summaryMaxRunes.value ?? 0);
// 经办人与模板专有字段（证明人等姓名）共用接口下发的同一个上限。
const nameMax = computed(() => nameMaxRunes.value ?? 0);

const summaryValid = computed(() => effectiveRunes(values.summary));
// 上限按码点计、空白也算字，首尾空白不计（与服务端 Normalize 后同口径）。
const summaryLength = computed(() => trimmedRuneLength(values.summary));
/** 摘要有效字数不足（服务端同样以 summary_too_short 拒绝）。 */
const summaryShort = computed(() => summaryValid.value < summaryMin.value);
/** 摘要超过接口下发的上限（服务端同样以 field_too_long 拒绝）。 */
const summaryOver = computed(() => summaryLength.value > summaryMax.value);
const summaryAtLimit = computed(() => summaryLength.value === summaryMax.value);
const amountCents = computed(() => parseYuanInput(values.amountInput));
const amountUpperPreview = computed(() =>
  amountCents.value === null ? "" : upperYuan(amountCents.value),
);
const attachmentsCount = computed(() => {
  const text = values.attachments.trim();
  if (!/^\d+$/.test(text)) {
    return null;
  }
  const n = Number(text);
  return Number.isSafeInteger(n) && n >= 0 && n <= ATTACHMENTS_MAX ? n : null;
});

// 右侧所见即所得：与 PDF 绘制器同一套几何的 SVG 示意，值随表单实时变化。
const sketch = computed(() =>
  renderSlipSketch(
    templateId.value,
    fields.value,
    {
      summary: values.summary,
      handler: values.handler,
      witness: extra.witness ?? "",
      payee: extra.payee ?? "",
      amountCents: amountCents.value,
      date: values.slipDate,
      attachments: attachmentsCount.value,
    },
    color.value,
    current.value?.margins,
  ),
);

function validate(): boolean {
  const errors: Record<string, string> = {};
  const summaryText = values.summary.trim();
  const handlerText = values.handler.trim();

  if (summaryText === "") {
    errors.summary = "请填写事项摘要";
  } else if (summaryShort.value) {
    errors.summary = `摘要至少 ${summaryMin.value} 个字（当前有效 ${summaryValid.value} 个）`;
  } else if (summaryOver.value) {
    errors.summary = `摘要过长：最多 ${summaryMax.value} 字（当前 ${summaryLength.value} 字）`;
  }
  if (values.amountInput.trim() === "") {
    errors.amount = "请填写金额";
  } else if (amountCents.value === null) {
    errors.amount = `金额需为大于 0、最多两位小数的数字（上限 ${formatCents(AMOUNT_MAX_CENTS)} 元）`;
  }
  if (values.slipDate === "") {
    errors.date = "请选择日期";
  }
  if (handlerText === "") {
    errors.handler = "请填写" + fieldLabel(fields.value, "handler", "经办人");
  } else if (runeLength(handlerText) > nameMax.value) {
    errors.handler = `${fieldLabel(fields.value, "handler", "经办人")}过长：最多 ${nameMax.value} 字（当前 ${runeLength(handlerText)} 字）`;
  }
  if (attachmentsCount.value === null) {
    errors.attachments = `请填写 0–${ATTACHMENTS_MAX} 的整数`;
  }
  for (const field of extraFields.value) {
    const text = (extra[field.key] ?? "").trim();
    if (text === "" && field.required) {
      errors[field.key] = `请填写${field.label}`;
    } else if (runeLength(text) > nameMax.value) {
      errors[field.key] = `${field.label}过长：最多 ${nameMax.value} 字（当前 ${runeLength(text)} 字）`;
    }
  }

  fieldErrors.value = errors;
  return Object.keys(errors).length === 0;
}

async function submit(): Promise<void> {
  submitError.value = "";
  if (summaryShort.value) {
    // 提交按钮已禁用；这里兜住回车提交等旁路，直接给出同一条校验提示。
    validate();
    return;
  }
  if (!validate()) {
    return;
  }
  const cents = amountCents.value;
  const attachments = attachmentsCount.value;
  if (cents === null || attachments === null) {
    return; // validate 已拦截，仅用于类型收窄
  }
  const payloadExtra: Record<string, string> = {};
  for (const field of extraFields.value) {
    const text = (extra[field.key] ?? "").trim();
    if (text !== "") {
      payloadExtra[field.key] = text;
    }
  }
  submitting.value = true;
  try {
    // 模板由服务端按「当前模板」决定：新建页不提供模板选择。
    const slip = await createSlip({
      summary: values.summary.trim(),
      handler: values.handler.trim(),
      amount_cents: cents,
      slip_date: values.slipDate,
      attachments,
      extra: payloadExtra,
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
    <div class="form-layout">
      <div class="form-side">
        <header class="panel-head">
          <h2>新建粘贴单</h2>
          <p class="panel-sub">
            左侧填写，右侧实时显示将要打印的粘贴单；模板与字段标签由「当前模板」决定。
          </p>
        </header>

        <p v-if="loadError !== ''" class="form-error">{{ loadError }}</p>
        <p v-else-if="!current" class="state-panel state-panel-compact">
          <p>正在读取当前模板…</p>
        </p>

        <form v-else class="slip-form" @submit.prevent="submit">
          <label class="field">
            <span class="field-label">
              {{ fieldLabel(fields, "summary", "摘要") }} <em class="required">*</em>
              <span class="counter" :class="{ 'is-over': summaryShort }">
                有效 {{ summaryValid }} 字
              </span>
              <span class="counter" :class="{ 'is-over': summaryOver }">
                {{ summaryLength }}/{{ summaryMax }}
              </span>
            </span>
            <textarea
              v-model="values.summary"
              rows="4"
              placeholder="例如：购买财务室办公用品一批（打印纸、文件夹）"
              :disabled="submitting"
            ></textarea>
            <span v-if="fieldErrors.summary" class="field-error">{{ fieldErrors.summary }}</span>
            <span v-else-if="summaryShort" class="field-warn">
              至少 {{ summaryMin }} 个字（空白不计），当前有效 {{ summaryValid }} 个。
            </span>
            <span v-else-if="summaryOver" class="field-warn">
              摘要过长：最多 {{ summaryMax }} 字（当前 {{ summaryLength }} 字）；超出纸面容量的部分打印时截断为省略号。
            </span>
            <span v-else-if="summaryAtLimit" class="field-tip">已达 {{ summaryMax }} 字上限。</span>
            <span v-else class="field-tip">已满足「至少 {{ summaryMin }} 个字」，还可填 {{ summaryMax - summaryLength }} 字。</span>
          </label>

          <div class="field-row">
            <label class="field">
              <span class="field-label">
                {{ fieldLabel(fields, "amount", "金额") }}（元） <em class="required">*</em>
              </span>
              <input
                v-model="values.amountInput"
                type="text"
                inputmode="decimal"
                placeholder="例如：1234.56"
                :disabled="submitting"
              />
              <span v-if="fieldErrors.amount" class="field-error">{{ fieldErrors.amount }}</span>
              <span v-else-if="amountUpperPreview !== ''" class="field-tip">大写：{{ amountUpperPreview }}</span>
              <span v-else class="field-tip">最多两位小数。</span>
            </label>

            <label class="field">
              <span class="field-label">
                {{ fieldLabel(fields, "date", "日期") }} <em class="required">*</em>
              </span>
              <input v-model="values.slipDate" type="date" :disabled="submitting" />
              <span v-if="fieldErrors.date" class="field-error">{{ fieldErrors.date }}</span>
              <span v-else class="field-tip">印在纸面头部。</span>
            </label>
          </div>

          <div class="field-row">
            <label class="field">
              <span class="field-label">
                {{ fieldLabel(fields, "handler", "经办人") }} <em class="required">*</em>
                <span class="counter" :class="{ 'is-over': runeLength(values.handler) > nameMax }">
                  {{ runeLength(values.handler) }}/{{ nameMax }}
                </span>
              </span>
              <input
                v-model="values.handler"
                type="text"
                placeholder="例如：张三"
                :disabled="submitting"
              />
              <span v-if="fieldErrors.handler" class="field-error">{{ fieldErrors.handler }}</span>
              <span v-else class="field-tip">印在签字栏，后留手写签字线。</span>
            </label>

            <label class="field">
              <span class="field-label">
                {{ fieldLabel(fields, "attachments", "附件数") }}（{{
                  fields.find((f) => f.key === "attachments")?.unit ?? "张"
                }}） <em class="required">*</em>
              </span>
              <input
                v-model="values.attachments"
                type="text"
                inputmode="numeric"
                placeholder="例如：3"
                :disabled="submitting"
              />
              <span v-if="fieldErrors.attachments" class="field-error">{{ fieldErrors.attachments }}</span>
              <span v-else class="field-tip">0–{{ ATTACHMENTS_MAX }} 的整数。</span>
            </label>
          </div>

          <label v-for="field in extraFields" :key="field.key" class="field">
            <span class="field-label">
              {{ field.label }} <em v-if="field.required" class="required">*</em>
              <span class="counter" :class="{ 'is-over': runeLength(extra[field.key] ?? '') > nameMax }">
                {{ runeLength(extra[field.key] ?? "") }}/{{ nameMax }}
              </span>
            </span>
            <input
              v-model="extra[field.key]"
              type="text"
              placeholder="例如：李四"
              :disabled="submitting"
            />
            <span v-if="fieldErrors[field.key]" class="field-error">{{ fieldErrors[field.key] }}</span>
            <span v-else class="field-tip">{{ field.key === "payee" ? "印在纸面日期行。" : "本模板专有字段，印在签字栏。" }}</span>
          </label>

          <p v-if="submitError !== ''" class="form-error">{{ submitError }}</p>

          <div class="form-actions">
            <button type="submit" class="btn btn-primary" :disabled="submitting || summaryShort || summaryOver">
              {{ submitting ? "正在生成…" : "生成并预览" }}
            </button>
            <button type="button" class="btn" :disabled="submitting" @click="emit('cancel')">
              取消
            </button>
          </div>
        </form>
      </div>

      <aside class="form-preview">
        <p class="form-preview-head">
          <span>实时预览 · {{ current?.name ?? "" }}</span>
          <span class="form-preview-note">示意版式；提交后以 PDF 预览为准</span>
        </p>
        <div class="sketch-paper">
          <svg
            class="sketch"
            :viewBox="`0 0 ${PAGE_W} ${PAGE_H}`"
            role="img"
            aria-label="当前模板的粘贴单示意"
            v-html="sketch.svg"
          ></svg>
        </div>
        <p v-if="sketch.truncated" class="field-warn">
          摘要超出纸面格位：打印时只保留格内部分，更长的内容会被截断为省略号。
        </p>
      </aside>
    </div>
  </section>
</template>
