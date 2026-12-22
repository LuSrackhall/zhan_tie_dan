<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { ApiError, getAppInfo, getWorkdirs, switchWorkdir, type WorkdirServiceState } from "../api";
import { useTemplateSettings } from "../templates";

defineProps<{ active: "list" | "form" | "preview" | "settings" | "mobile" | "data" }>();
const emit = defineEmits<{
  (e: "list"): void;
  (e: "settings"): void;
  (e: "data"): void;
}>();

const { settings, busy, switchTemplate } = useTemplateSettings();
const switchError = ref("");
const appVersion = ref("");
const workDirs = ref<WorkdirServiceState[]>([]);
const workDirMenuOpen = ref(false);
const workDirBusy = ref(false);
const workDirError = ref("");
const chooserUrl = ref("");
const currentWorkDirName = computed(() => {
  const current = workDirs.value.find((item) => item.is_current);
  return current?.name || current?.path || "工作目录";
});

function stateText(state: string): string {
  const names: Record<string, string> = {
    running: "运行中",
    port_in_use: "端口被占用",
    port_conflict_workdir: "端口冲突",
    restart_required: "待重启",
    error: "服务异常",
  };
  return names[state] || state;
}

async function loadWorkDirs(): Promise<void> {
  try {
    const info = await getWorkdirs();
    workDirs.value = info.workdirs ?? [];
    chooserUrl.value = info.chooser_url ?? "";
  } catch {
    // 工作目录切换器仅顶栏辅助入口：读取失败时静默隐藏。
  }
}

function openChooser(): void {
  workDirMenuOpen.value = false;
  window.location.assign(chooserUrl.value);
}

function toggleWorkDirMenu(): void {
  workDirMenuOpen.value = !workDirMenuOpen.value;
  if (workDirMenuOpen.value) {
    void loadWorkDirs();
  }
}

async function switchWorkDir(item: WorkdirServiceState): Promise<void> {
  if (workDirBusy.value) {
    return;
  }
  if (item.is_current) {
    workDirMenuOpen.value = false;
    return;
  }
  workDirBusy.value = true;
  workDirError.value = "";
  try {
    const result = await switchWorkdir(item.path);
    window.location.assign(result.desktop_url);
    workDirMenuOpen.value = false;
  } catch (err) {
    workDirError.value = err instanceof ApiError ? err.message : "切换工作目录失败，请稍后重试";
  } finally {
    workDirBusy.value = false;
  }
}

onMounted(async () => {
  try {
    appVersion.value = (await getAppInfo()).version;
  } catch {
    // 版本号仅用于展示：读取失败时静默隐藏。
  }
  void loadWorkDirs();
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
      <h1>凭证助手</h1>
      <span class="brand-sub">新建 · 预览 · 打印</span>
      <span v-if="appVersion !== ''" class="app-version brand-sub" title="程序版本">{{
        appVersion
      }}</span>
    </div>
    <div class="app-tools">
      <div class="workdir-switcher">
        <button
          type="button"
          class="workdir-switcher-button"
          aria-haspopup="listbox"
          :aria-expanded="workDirMenuOpen"
          @click="toggleWorkDirMenu"
        >
          <span class="workdir-switcher-label">工作目录</span>
          <span class="workdir-switcher-current">{{ currentWorkDirName }}</span>
        </button>
        <div v-if="workDirMenuOpen" class="workdir-switcher-menu" role="listbox">
          <button
            v-for="item in workDirs"
            :key="item.path"
            type="button"
            class="workdir-switcher-item"
            :class="{ 'is-current': item.is_current }"
            :disabled="workDirBusy"
            @click="switchWorkDir(item)"
          >
            <span class="workdir-switcher-item-name">{{ item.name }}</span>
            <span class="workdir-switcher-item-path">{{ item.path }}</span>
            <span v-if="item.is_current" class="workdir-switcher-current-badge">当前</span>
            <span
              class="workdir-switcher-item-state"
              :class="['workdir-switcher-state-' + item.state, item.state === 'running' ? 'workdir-switcher-running' : '']"
            >{{ stateText(item.state) }}</span>
            <span class="workdir-switcher-item-port">端口 {{ item.configured_port }}</span>
          </button>
          <p v-if="workDirError !== ''" class="workdir-switcher-error" role="alert">{{ workDirError }}</p>
          <div class="workdir-switcher-divider"></div>
          <button v-if="chooserUrl !== ''" type="button" class="workdir-switcher-chooser" @click="openChooser">
            返回工作目录选择页
          </button>
        </div>
      </div>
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
          :class="{ 'is-active': active === 'list' || active === 'form' || active === 'preview' || active === 'mobile' }"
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
          :class="{ 'is-active': active === 'data' }"
          @click="emit('data')"
        >
          数据安全
        </button>
      </nav>
    </div>
  </header>
</template>
