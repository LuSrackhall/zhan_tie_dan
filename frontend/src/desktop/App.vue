<script setup lang="ts">
import { onMounted, ref, watch } from "vue";
import AppHeader from "./components/AppHeader.vue";
import type { Slip } from "./api";
import { useTemplateSettings } from "./templates";
import DataSafety from "./views/DataSafety.vue";
import MobileEntry from "./views/MobileEntry.vue";
import NewSlipForm from "./views/NewSlipForm.vue";
import SlipList from "./views/SlipList.vue";
import SlipPreview from "./views/SlipPreview.vue";
import TemplateSettings from "./views/TemplateSettings.vue";

type View =
  | { name: "list" }
  | { name: "form" }
  | { name: "preview"; slip: Slip }
  | { name: "settings" }
  | { name: "mobile" }
  | { name: "data" };

const view = ref<View>({ name: "list" });
// 列表页用 key 强制重建，保证从预览/新建返回时拿到最新数据。
const listVersion = ref(0);
const { refresh, color } = useTemplateSettings();

// 预印色是全局 CSS 变量：设置加载或保存后同步到根元素，桌面端预印元素即时变色。
watch(
  color,
  (value) => {
    document.documentElement.style.setProperty("--preprint", value);
  },
  { immediate: true },
);

function showList(): void {
  listVersion.value += 1;
  view.value = { name: "list" };
}

function showForm(): void {
  view.value = { name: "form" };
}

function showPreview(slip: Slip): void {
  view.value = { name: "preview", slip };
}

function showSettings(): void {
  view.value = { name: "settings" };
}

function showMobile(): void {
  view.value = { name: "mobile" };
}

function showData(): void {
  view.value = { name: "data" };
}

// 顶栏的模板切换与模板设置页共用同一份设置。
onMounted(() => {
  void refresh();
});
</script>

<template>
  <div class="app-shell">
    <AppHeader
      :active="view.name"
      @list="showList"
      @form="showForm"
      @settings="showSettings"
      @mobile="showMobile"
      @data="showData"
    />

    <main class="app-main">
      <SlipList
        v-if="view.name === 'list'"
        :key="listVersion"
        @new="showForm"
        @open="showPreview"
      />
      <NewSlipForm
        v-else-if="view.name === 'form'"
        @created="showPreview"
        @cancel="showList"
      />
      <SlipPreview
        v-else-if="view.name === 'preview'"
        :slip="view.slip"
        @back="showList"
        @again="showForm"
      />
      <TemplateSettings v-else-if="view.name === 'settings'" />
      <MobileEntry v-else-if="view.name === 'mobile'" />
      <DataSafety v-else-if="view.name === 'data'" />
    </main>
  </div>
</template>
