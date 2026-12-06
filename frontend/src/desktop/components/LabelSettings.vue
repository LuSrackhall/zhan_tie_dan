<script setup lang="ts">
import { computed, reactive, watch } from "vue";
import type { FieldDef, TemplateInfo } from "../api";
import { defaultLabel } from "../defaults";
import { LABEL_MAX_RUNES, runeLength } from "../format";
import { PAGE_H, PAGE_W, renderSlipSketch } from "../sketch";

const props = defineProps<{ template: TemplateInfo; busy: boolean }>();
const emit = defineEmits<{ (e: "save", labels: Record<string, string>): void }>();

// 草稿：每个字段当前生效的标签（已应用覆盖）。保存时只提交与默认不同的项，
// 未改动的默认标签不会被固化成覆盖。
const draft = reactive<Record<string, string>>({});

function resetDraft(): void {
  for (const key of Object.keys(draft)) {
    delete draft[key];
  }
  for (const field of props.template.fields) {
    draft[field.key] = field.label;
  }
}

watch(() => [props.template.id, props.template.fields], resetDraft, { immediate: true });

const errors = computed(() => {
  const out: Record<string, string> = {};
  for (const field of props.template.fields) {
    const text = (draft[field.key] ?? "").trim();
    if (text === "") {
      out[field.key] = "标签不能为空";
    } else if (runeLength(text) > LABEL_MAX_RUNES) {
      out[field.key] = `最多 ${LABEL_MAX_RUNES} 个字（当前 ${runeLength(text)} 个）`;
    }
  }
  return out;
});

const valid = computed(() => Object.values(errors.value).every((text) => text === ""));

const dirty = computed(() =>
  props.template.fields.some((field) => (draft[field.key] ?? "").trim() !== field.label),
);

const overrides = computed(() => {
  const out: Record<string, string> = {};
  for (const field of props.template.fields) {
    const text = (draft[field.key] ?? "").trim();
    if (text !== "" && text !== defaultLabel(props.template.id, field.key)) {
      out[field.key] = text;
    }
  }
  return out;
});

const overriddenCount = computed(
  () =>
    props.template.fields.filter(
      (field) => field.label !== defaultLabel(props.template.id, field.key),
    ).length,
);

// 右侧版式预览用草稿标签实时重画：改一个字就能看到纸上的栏名跟着变。
const previewFields = computed<FieldDef[]>(() =>
  props.template.fields.map((field) => ({
    ...field,
    label: (draft[field.key] ?? "").trim() || defaultLabel(props.template.id, field.key),
  })),
);
const sketch = computed(
  () => renderSlipSketch(props.template.id, previewFields.value, {}).svg,
);

function isOverridden(field: FieldDef): boolean {
  return (draft[field.key] ?? "").trim() !== defaultLabel(props.template.id, field.key);
}

function restore(field: FieldDef): void {
  draft[field.key] = defaultLabel(props.template.id, field.key);
}
</script>

<template>
  <div class="label-settings">
    <header class="label-settings-head">
      <h3>{{ template.name }} · 字段标签</h3>
      <p class="panel-sub">
        标签只改显示文字，不改字段本身；保存后纸面、录入表单、列表与详情同步生效。
        <template v-if="overriddenCount > 0">当前有 {{ overriddenCount }} 项覆盖。</template>
      </p>
    </header>

    <div class="label-rows">
      <div v-for="field in template.fields" :key="field.key" class="label-row">
        <span class="label-row-name">
          {{ field.label }}
          <span class="label-row-key mono">{{ field.key }}</span>
          <span v-if="isOverridden(field)" class="stamp is-valid">已覆盖</span>
        </span>
        <span class="label-row-input">
          <input
            v-model="draft[field.key]"
            type="text"
            :maxlength="LABEL_MAX_RUNES"
            :aria-label="`${field.key} 的标签`"
            :disabled="busy"
          />
          <span v-if="errors[field.key]" class="field-error">{{ errors[field.key] }}</span>
          <span v-else class="field-tip">
            默认：{{ defaultLabel(template.id, field.key) }}
            <span class="counter" :class="{ 'is-over': runeLength(draft[field.key] ?? '') >= LABEL_MAX_RUNES }">
              {{ runeLength(draft[field.key] ?? "") }}/{{ LABEL_MAX_RUNES }}
            </span>
          </span>
        </span>
        <button
          type="button"
          class="btn btn-small btn-ghost"
          :disabled="busy || !isOverridden(field)"
          @click="restore(field)"
        >
          恢复默认
        </button>
      </div>
    </div>

    <div class="form-actions">
      <button
        type="button"
        class="btn btn-primary"
        :disabled="busy || !valid || !dirty"
        @click="emit('save', overrides)"
      >
        {{ busy ? "正在保存…" : "保存标签" }}
      </button>
      <button type="button" class="btn" :disabled="busy || !dirty" @click="resetDraft">
        放弃更改
      </button>
    </div>

    <div class="sketch-paper">
      <svg
        class="sketch"
        :viewBox="`0 0 ${PAGE_W} ${PAGE_H}`"
        role="img"
        :aria-label="`${template.name} 版式预览`"
        v-html="sketch"
      ></svg>
    </div>
  </div>
</template>
