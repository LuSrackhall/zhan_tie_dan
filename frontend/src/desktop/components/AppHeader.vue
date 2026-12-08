<script setup lang="ts">
import { onMounted, ref } from "vue";
import { ApiError, getAppInfo } from "../api";
import { useTemplateSettings } from "../templates";

defineProps<{ active: "list" | "form" | "preview" | "settings" | "mobile" | "data" }>();
const emit = defineEmits<{
  (e: "list"): void;
  (e: "form"): void;
  (e: "settings"): void;
  (e: "mobile"): void;
  (e: "data"): void;
}>();

const { settings, busy, switchTemplate } = useTemplateSettings();
const switchError = ref("");
const appVersion = ref("");

onMounted(async () => {
  try {
    appVersion.value = (await getAppInfo()).version;
  } catch {
    // 版本号仅用于展示：读取失败时静默隐藏。
  }
});

async function onSwitch(event: Event): Promise<void> {
  const select = event.target as HTMLSelectElement;
  const next = select.value;
  const saved = settings.value?.template ?? "";
  if (busy.value || next === "" || next === saved) {
    return;
  }
  switchError.value = "";
  try {
    await switchTemplate(next);
  } catch (err) {
    switchError.value = err instanceof ApiError ? err.message : "切换当前模板失败，请稍后重试";
    // 保存失败时把下拉框恢复为当前生效的模板。
    select.value = saved;
  }
}
</script>

<template>
  <header class="app-header">
    <div class="brand">
      <h1>原始凭证粘贴单</h1>
      <span class="brand-sub">新建 · 预览 · 打印</span>
      <span v-if="appVersion !== ''" class="app-version brand-sub" title="程序版本">{{
        appVersion
      }}</span>
    </div>
    <div class="app-tools">
      <label v-if="settings" class="template-switch-wrap">
        <span class="template-switch-label">当前模板</span>
        <select
          class="template-switch"
          :value="settings.template"
          :disabled="busy"
          @change="onSwitch"
        >
          <option
            v-for="item in settings.templates"
            :key="item.id"
            :value="item.id"
            :data-template-id="item.id"
          >
            {{ item.name }}
          </option>
        </select>
        <span v-if="switchError !== ''" class="template-switch-error" role="alert">
          {{ switchError }}
        </span>
      </label>
      <nav class="app-nav">
        <button
          type="button"
          class="btn btn-tab"
          :class="{ 'is-active': active === 'list' || active === 'preview' }"
          @click="emit('list')"
        >
          粘贴单列表
        </button>
        <button
          type="button"
          class="btn btn-tab"
          :class="{ 'is-active': active === 'settings' }"
          @click="emit('settings')"
        >
          模板设置
        </button>
        <button
          type="button"
          class="btn btn-tab"
          :class="{ 'is-active': active === 'mobile' }"
          @click="emit('mobile')"
        >
          手机填单
        </button>
        <button
          type="button"
          class="btn btn-tab"
          :class="{ 'is-active': active === 'data' }"
          @click="emit('data')"
        >
          数据安全
        </button>
        <button type="button" class="btn btn-primary" @click="emit('form')">新建粘贴单</button>
      </nav>
    </div>
  </header>
</template>
