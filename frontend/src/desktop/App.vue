<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import AppHeader from "./components/AppHeader.vue";
import { autoAssignWorkdirPort, getWorkdirs, restartWorkdirService, type Slip, type WorkdirServiceState, type WorkdirsInfo } from "./api";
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

// 工作目录业务服务状态（GET /api/workdirs 轮询：状态会因改端口/重启服务而变）。
const workdirsInfo = ref<WorkdirsInfo | null>(null);
let workdirTimer: number | undefined;

const currentService = computed<WorkdirServiceState | null>(() => {
  const info = workdirsInfo.value;
  if (!info) {
    return null;
  }
  return info.workdirs.find((item) => item.is_current) ?? info.workdirs.find((item) => item.path === info.active) ?? null;
});

const serviceMessage = computed(() => {
  const st = currentService.value;
  if (!st || st.state === "running") {
    return "";
  }
  switch (st.state) {
    case "port_in_use":
      return `端口 ${st.configured_port} 被其它程序占用，手机扫码填单不可用。请关闭占用该端口的程序，或到 数据安全 → 网络设置 换一个端口，然后点「重启此工作目录业务服务」。`;
    case "port_conflict_workdir":
      return `与工作目录「${st.conflict_with}」的端口 ${st.configured_port} 冲突。可点「自动分配端口」分配空闲端口。`;
    case "restart_required":
      return `端口已改为 ${st.configured_port}，当前服务仍用 ${st.effective_port}。点「重启此工作目录业务服务」后生效。`;
    case "error":
      return st.error_detail || st.error_code || "工作目录业务服务异常";
    default:
      return st.error_detail || "工作目录业务服务未运行";
  }
});

async function loadWorkdirs(): Promise<void> {
  try {
    workdirsInfo.value = await getWorkdirs();
  } catch {
    // 服务状态读不到时不阻塞主流程。
  }
}

async function retryService(): Promise<void> {
  const st = currentService.value;
  if (!st) {
    return;
  }
  try {
    const next = await restartWorkdirService(st.path);
    if (next.desktop_url) {
      window.location.assign(next.desktop_url);
      return;
    }
  } catch {
    // 重启请求失败：回读状态，让横幅显示当前错误。
  }
  await loadWorkdirs();
}

async function autoAssignPort(): Promise<void> {
  const st = currentService.value;
  if (!st) {
    return;
  }
  try {
    const next = await autoAssignWorkdirPort(st.path);
    if (next.desktop_url) {
      window.location.assign(next.desktop_url);
      return;
    }
  } catch {
    // 自动分配端口失败：回读状态，让横幅显示当前错误。
  }
  await loadWorkdirs();
}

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
  void loadWorkdirs();
  workdirTimer = window.setInterval(() => void loadWorkdirs(), 3000);
});

onBeforeUnmount(() => {
  if (workdirTimer !== undefined) {
    window.clearInterval(workdirTimer);
  }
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
        v-if="serviceMessage !== '' && view.name !== 'mobile'"
        class="port-error-banner"
        role="alert"
      >
        <span class="port-error-text">{{ serviceMessage }}</span>
        <button type="button" class="btn btn-small port-error-retry" @click="retryService">
          重试启动该工作目录服务
        </button>
        <button
          v-if="currentService?.state === 'port_conflict_workdir'"
          type="button"
          class="btn btn-small port-error-auto-port"
          @click="autoAssignPort"
        >
          自动分配端口
        </button>
        <button
          v-if="currentService?.state === 'restart_required'"
          type="button"
          class="btn btn-small port-error-restart-service"
          @click="retryService"
        >
          重启此工作目录业务服务
        </button>
        <button type="button" class="btn btn-small port-error-change-port" @click="showData">
          前往网络设置
        </button>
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
