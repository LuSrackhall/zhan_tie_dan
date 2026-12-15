<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import AppHeader from "./components/AppHeader.vue";
import { getAppInfo, type AppInfo, type Slip } from "./api";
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

// 端口冲突状态在启动时读取一次：冲突只会因重启应用而改变，不需要轮询。
const appInfo = ref<AppInfo | null>(null);

const conflictMessage = computed(() => {
  const info = appInfo.value;
  if (!info || info.port_conflict === "") {
    return "";
  }
  if (info.port_conflict === "already_running") {
    return "凭证助手已在运行。请使用已打开的窗口；如需重新打开，请先关闭正在运行的实例。";
  }
  return `端口 ${info.configured_port} 被占用，手机扫码填单当前不可用。请关闭占用该端口的程序后重启，或在「数据安全 → 网络设置」更换端口。`;
});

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

async function loadAppInfo(): Promise<void> {
  try {
    appInfo.value = await getAppInfo();
  } catch {
    // 冲突横幅属于启动增强提示：读取失败时保持隐藏，不影响主流程。
  }
}

// 顶栏的模板切换与模板设置页共用同一份设置。
onMounted(() => {
  void refresh();
  void loadAppInfo();
});
</script>

<template>
  <div class="app-shell">
    <AppHeader
      :active="view.name"
      @list="showList"
      @settings="showSettings"
      @data="showData"
    />

    <main class="app-main">
      <div
        v-if="conflictMessage !== '' && view.name !== 'mobile'"
        class="port-conflict-banner"
        role="alert"
      >
        <span class="port-conflict-text">{{ conflictMessage }}</span>
        <button type="button" class="btn btn-small" @click="showData">前往网络设置</button>
      </div>
      <SlipList
        v-if="view.name === 'list'"
        :key="listVersion"
        @new="showForm"
        @mobile="showMobile"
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
      <MobileEntry v-else-if="view.name === 'mobile'" @back="showList" />
      <DataSafety v-else-if="view.name === 'data'" />
    </main>
  </div>
</template>
