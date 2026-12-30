<script setup lang="ts">
// 模板设置：切换当前模板（只影响之后新建）、编辑字段标签、设置预印颜色、查看八个模板的版式预览。

import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { ApiError, type MarginLimit, type Margins, type TemplateInfo } from "../api";
import LabelSettings from "../components/LabelSettings.vue";
import MarginSettings from "../components/MarginSettings.vue";
import TemplatePicker from "../components/TemplatePicker.vue";
import { PAGE_H, PAGE_W, renderSlipSketch } from "../sketch";
import { DEFAULT_PRINT_COLOR, useTemplateSettings } from "../templates";

const { settings, busy, color, loadError, refresh, switchTemplate, saveLabels, saveMargins, saveColor } =
  useTemplateSettings();

const selectedId = ref("");
const notice = ref("");
const actionError = ref("");

const colorDraft = ref(DEFAULT_PRINT_COLOR);
const colorHex = ref(DEFAULT_PRINT_COLOR);
const colorError = ref("");
const colorNotice = ref("");
const colorSaving = ref(false);

function setColorInputs(value: string): void {
  colorDraft.value = value;
  colorHex.value = value;
}

watch(
  () => settings.value?.color,
  (value) => {
    if (value) {
      setColorInputs(value);
    }
  },
  { immediate: true },
);

function onColorPick(event: Event): void {
  setColorInputs((event.target as HTMLInputElement).value.toUpperCase());
}

async function persistColor(value: string): Promise<void> {
  colorError.value = "";
  colorNotice.value = "";
  colorSaving.value = true;
  try {
    await saveColor(value);
    const saved = settings.value?.color ?? value;
    setColorInputs(saved);
    colorNotice.value = `预印颜色已保存为 ${saved}；缩略图与预印元素即时生效。`;
  } catch (err) {
    colorError.value = err instanceof ApiError ? err.message : "保存预印颜色失败，请稍后重试";
  } finally {
    colorSaving.value = false;
  }
}

function saveColorDraft(): void {
  const text = colorHex.value.trim();
  if (!/^#[0-9A-Fa-f]{6}$/.test(text)) {
    colorError.value = "请输入 #RRGGBB 格式的颜色（6 位十六进制）";
    return;
  }
  void persistColor(text.toUpperCase());
}

function restoreDefaultColor(): void {
  setColorInputs(DEFAULT_PRINT_COLOR);
  void persistColor(DEFAULT_PRINT_COLOR);
}

const templates = computed<TemplateInfo[]>(() => settings.value?.templates ?? []);
const currentId = computed(() => settings.value?.template ?? "");
const selected = computed(() => templates.value.find((item) => item.id === selectedId.value) ?? null);

const previewId = ref("");
const previewTemplate = computed(() => templates.value.find((item) => item.id === previewId.value) ?? null);
const previewSketch = computed(() => {
  const template = previewTemplate.value;
  return template ? renderSlipSketch(template.id, template.fields, {}, color.value, template.margins) : null;
});

// 当前选中模板的边距范围（按版式取接口下发的 margin_limits）。
const marginTarget = computed<{ template: TemplateInfo; limits: MarginLimit } | null>(() => {
  const template = selected.value;
  if (!template) {
    return null;
  }
  const key = template.id.startsWith("standard-a4-") ? "standard" : "simple";
  const limits = settings.value?.margin_limits[key];
  return limits ? { template, limits } : null;
});

function onPreviewKeydown(event: KeyboardEvent): void {
  if (event.key === "Escape" && previewId.value !== "") {
    previewId.value = "";
  }
}

onMounted(async () => {
  window.addEventListener("keydown", onPreviewKeydown);
  await refresh();
  selectedId.value = currentId.value;
});

onBeforeUnmount(() => {
  window.removeEventListener("keydown", onPreviewKeydown);
});

// 当前模板被顶栏切换后，选中项跟到新的当前模板。
watch(currentId, (id) => {
  if (id !== "") {
    selectedId.value = id;
  }
});

async function makeCurrent(id: string): Promise<void> {
  notice.value = "";
  actionError.value = "";
  try {
    await switchTemplate(id);
    notice.value = "已切换当前模板；只影响之后新建的粘贴单，已建的单子仍按各自的模板渲染。";
  } catch (err) {
    actionError.value = err instanceof ApiError ? err.message : "切换当前模板失败，请稍后重试";
  }
}

async function save(id: string, labels: Record<string, string>): Promise<void> {
  notice.value = "";
  actionError.value = "";
  try {
    await saveLabels(id, labels);
    notice.value = "标签已保存；纸面、录入表单、列表与详情同步生效。";
  } catch (err) {
    actionError.value = err instanceof ApiError ? err.message : "保存标签失败，请稍后重试";
  }
}

async function saveMarginsFor(id: string, margins: Margins): Promise<void> {
  notice.value = "";
  actionError.value = "";
  try {
    await saveMargins(id, margins);
    notice.value = "边距已保存；预览与之后打印的 PDF 立即生效。";
  } catch (err) {
    actionError.value = err instanceof ApiError ? err.message : "保存边距失败，请稍后重试";
  }
}
</script>

<template>
  <section class="panel settings-panel">
    <header class="panel-head">
      <h2>模板设置</h2>
      <p class="panel-sub">
        当前模板决定之后新建的粘贴单用哪张版式；标签可按模板改写，边距可按模板调整（mm），改完立即在纸面与表单上生效。
      </p>
    </header>

    <p v-if="loadError !== ''" class="form-error">{{ loadError }}</p>
    <p v-if="notice !== ''" class="list-notice">{{ notice }}</p>
    <p v-if="actionError !== ''" class="form-error">{{ actionError }}</p>

    <div v-if="settings" class="settings-layout">
      <section class="settings-block">
        <h3>当前模板</h3>
        <TemplatePicker
          :templates="templates"
          :current-id="currentId"
          :selected-id="selectedId"
          :busy="busy"
          :color="color"
          @select="selectedId = $event"
          @make-current="makeCurrent"
          @preview="previewId = $event"
        />
      </section>

      <section class="settings-block ink-color">
        <h3>预印颜色</h3>
        <p class="panel-sub">
          预印色作用于框线、栏名、单位字与签字线；动态录入内容与签名姓名颜色不变。
        </p>
        <div class="ink-color-row">
          <input
            class="ink-color-input"
            type="color"
            :value="colorDraft"
            :disabled="colorSaving || busy"
            aria-label="选择预印颜色"
            @input="onColorPick"
          />
          <input
            class="ink-color-hex"
            type="text"
            v-model="colorHex"
            spellcheck="false"
            placeholder="#3F7F6E"
            :disabled="colorSaving || busy"
            aria-label="预印颜色十六进制值"
          />
          <button
            type="button"
            class="btn btn-primary"
            :disabled="colorSaving || busy"
            @click="saveColorDraft"
          >
            {{ colorSaving ? "正在保存…" : "保存颜色" }}
          </button>
          <button type="button" class="btn" :disabled="colorSaving || busy" @click="restoreDefaultColor">
            恢复默认
          </button>
        </div>
        <p v-if="colorError !== ''" class="form-error">{{ colorError }}</p>
        <p v-else-if="colorNotice !== ''" class="list-notice">{{ colorNotice }}</p>
      </section>

      <section v-if="selected" class="settings-block">
        <LabelSettings
          :key="selected.id"
          :template="selected"
          :busy="busy"
          @save="save(selected.id, $event)"
        />
      </section>

      <section v-if="marginTarget" class="settings-block">
        <MarginSettings
          :key="'margin-' + marginTarget.template.id"
          :template="marginTarget.template"
          :limits="marginTarget.limits"
          :busy="busy"
          @save="saveMarginsFor(marginTarget.template.id, $event)"
        />
      </section>
    </div>
    <div v-else-if="loadError === ''" class="state-panel">
      <p>正在读取模板设置…</p>
    </div>

    <div
      v-if="previewTemplate && previewSketch"
      class="template-preview-overlay"
      @click.self="previewId = ''"
    >
      <section
        class="template-preview-dialog"
        role="dialog"
        aria-modal="true"
        aria-label="模板预览"
      >
        <header class="template-preview-head">
          <div>
            <h3>模板预览</h3>
            <p class="template-preview-name">{{ previewTemplate.name }}</p>
          </div>
          <span class="stamp is-valid template-preview-blank">空白模板（未填数据）</span>
          <button type="button" class="btn btn-small template-preview-close" @click="previewId = ''">
            关闭
          </button>
        </header>
        <div class="template-preview-paper">
          <svg
            class="sketch"
            :viewBox="`0 0 ${PAGE_W} ${PAGE_H}`"
            aria-hidden="true"
            v-html="previewSketch.svg"
          ></svg>
        </div>
        <footer class="template-preview-foot">
          模板 ID：{{ previewTemplate.id }} · 字段：{{ previewTemplate.fields.map((field) => field.label).join(" · ") }}
        </footer>
      </section>
    </div>
  </section>
</template>
