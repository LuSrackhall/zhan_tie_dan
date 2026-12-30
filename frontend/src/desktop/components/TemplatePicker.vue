<script setup lang="ts">
import { computed } from "vue";
import type { TemplateInfo } from "../api";
import { PAGE_H, PAGE_W, renderSlipSketch } from "../sketch";

const props = defineProps<{
  templates: TemplateInfo[];
  currentId: string;
  selectedId: string;
  busy: boolean;
  color: string;
}>();
const emit = defineEmits<{
  (e: "select", id: string): void;
  (e: "make-current", id: string): void;
  (e: "preview", id: string): void;
}>();

// 版式预览：空白单（只有预印层），用与 PDF 绘制器相同的几何画出。
const cards = computed(() =>
  props.templates.map((template) => ({
    template,
    sketch: renderSlipSketch(template.id, template.fields, {}, props.color, template.margins).svg,
  })),
);
</script>

<template>
  <div class="template-picker">
    <article
      v-for="card in cards"
      :key="card.template.id"
      class="template-card"
      :class="{
        'is-selected': card.template.id === selectedId,
        'is-current': card.template.id === currentId,
      }"
    >
      <button
        type="button"
        class="template-card-body"
        :data-template-id="card.template.id"
        :aria-pressed="card.template.id === selectedId"
        @click="emit('select', card.template.id)"
      >
        <span class="template-card-copy">
          <span class="template-card-name">{{ card.template.name }}</span>
          <span class="template-card-id mono">{{ card.template.id }}</span>
          <span class="template-card-fields">
            {{ card.template.fields.map((field) => field.label).join(" · ") }}
          </span>
        </span>
        <span class="sketch-paper sketch-paper-small">
          <svg
            class="sketch"
            :viewBox="`0 0 ${PAGE_W} ${PAGE_H}`"
            aria-hidden="true"
            v-html="card.sketch"
          ></svg>
        </span>
      </button>
      <div class="template-card-foot">
        <span v-if="card.template.id === currentId" class="stamp is-valid">当前模板</span>
        <button
          v-else
          type="button"
          class="btn btn-small"
          :disabled="busy"
          @click="emit('make-current', card.template.id)"
        >
          设为当前模板
        </button>
        <button
          type="button"
          class="btn btn-small template-card-preview"
          :data-template-id="card.template.id"
          :disabled="busy"
          @click="emit('preview', card.template.id)"
        >
          预览
        </button>
      </div>
    </article>
  </div>
</template>
