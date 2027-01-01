<script setup lang="ts">
// 扫码页：二维码 + 状态 + 可打印的 A4 竖版海报（打印出来贴墙用）。

import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import QrPoster from "../components/QrPoster.vue";
import { formatTime } from "../format";
import { getAppInfo, restartWorkdirService, type AppInfo } from "../api";
import { useNetworkSettings } from "../network";
import { useTemplateSettings } from "../templates";

// 二维码由后端按当前局域网 IP 实时生成（GET /api/qrcode.png），因此 IP 变化后
// 点击「刷新二维码」即可得到新地址。「最近一次手机访问」来自
// GET /api/mobile-status（管理接口，仅本机可读），用于排查「扫码打不开」。

type State = "loading" | "ready" | "no-lan" | "conflict" | "error";

const emit = defineEmits<{
  (e: "back"): void;
}>();

const { current, refresh: refreshTemplate } = useTemplateSettings();

const state = ref<State>("loading");
const qrSrc = ref("");
const mobileUrl = ref("");
const candidates = ref<string[]>([]);
const errorDetail = ref("");
const lastSeenAt = ref<string | null>(null);
const lastSeenIP = ref<string | null>(null);

// 端口冲突横幅需要 app info 里的冲突类型与配置端口；读取失败时退回通用文案。
const appInfo = ref<AppInfo | null>(null);

const {
  network,
  loadError: networkLoadError,
  saving: savingPort,
  cloudSaving,
  notice: networkNotice,
  error: networkError,
  envLocked,
  refresh: refreshNetwork,
  save: saveNetworkPort,
  saveCloudRedirect,
} = useNetworkSettings();
const portInput = ref("");
const showPortEditor = ref(false);

// 只监听端口值本身，避免 10 秒轮询刷新对象时覆盖用户正在输入的端口。
watch(
  () => network.value?.port,
  (port) => {
    if (port !== undefined) {
      portInput.value = String(port);
    }
  },
  { immediate: true },
);

const conflictMessage = computed(() => {
  const st = appInfo.value?.service_state;
  if (st) {
    switch (st.state) {
      case "port_in_use":
        return `端口 ${st.configured_port} 被其它程序占用，手机扫码填单不可用。请关闭占用该端口的程序，或到 数据安全 → 网络设置 换一个端口，然后点「重启此工作目录业务服务」。`;
      case "port_conflict_workdir":
        return `与工作目录「${st.conflict_with}」的端口 ${st.configured_port} 冲突，请到 数据安全 → 网络设置 改其中一个端口。`;
      case "restart_required":
        return `端口已改为 ${st.configured_port}，当前服务仍用 ${st.effective_port}。点「重启此工作目录业务服务」后生效。`;
      case "error":
        return st.error_detail || st.error_code || "工作目录业务服务异常";
    }
  }
  return "端口被占用，手机扫码填单当前不可用。请关闭占用该端口的程序，或到「数据安全 → 网络设置」处理后点「重启此工作目录业务服务」。";
});

// 该目录业务服务非 running（含 restart_required）时禁用打印并显示错误入口。
const serviceRunning = computed(() => {
  const st = appInfo.value?.service_state;
  return !st || st.state === "running";
});

const lastSeenText = computed(() => {
  if (!lastSeenAt.value) {
    return "尚未有手机访问";
  }
  const from = lastSeenIP.value ? `（来自 ${lastSeenIP.value}）` : "";
  return `最近一次手机访问：${formatTime(lastSeenAt.value)}${from}`;
});

// 备选地址：优先用后端下发的全部局域网地址；只有一个时退回二维码地址。
const allCandidates = computed(() => {
  if (candidates.value.length > 0) {
    return candidates.value;
  }
  return mobileUrl.value !== "" ? [mobileUrl.value] : [];
});

let objectUrl = "";
let statusTimer: number | undefined;

function revokeQr(): void {
  if (objectUrl !== "") {
    URL.revokeObjectURL(objectUrl);
    objectUrl = "";
  }
}

async function loadQr(): Promise<void> {
  state.value = "loading";
  revokeQr();
  qrSrc.value = "";
  mobileUrl.value = "";
  candidates.value = [];
  errorDetail.value = "";
  try {
    const resp = await fetch("/api/qrcode.png", { cache: "no-store" });
    if (!resp.ok) {
      let code = "";
      let detail = "";
      try {
        const body: { error?: string; detail?: string } = await resp.json();
        code = body.error ?? "";
        detail = body.detail || body.error || "";
      } catch {
        // 非 JSON 错误体时退回状态码提示。
      }
      errorDetail.value = detail || `请求失败（HTTP ${resp.status}）`;
      if (resp.status === 503 && code === "port_conflict") {
        state.value = "conflict";
        return;
      }
      state.value = resp.status === 503 ? "no-lan" : "error";
      return;
    }
    const blob = await resp.blob();
    objectUrl = URL.createObjectURL(blob);
    qrSrc.value = objectUrl;
    mobileUrl.value = resp.headers.get("X-Mobile-URL") ?? "";
    const urls = resp.headers.get("X-Mobile-URLs") ?? "";
    candidates.value = urls
      .split(",")
      .map((item) => item.trim())
      .filter(Boolean);
    state.value = "ready";
  } catch (err) {
    errorDetail.value = err instanceof Error ? err.message : String(err);
    state.value = "error";
  }
}

async function loadMobileStatus(): Promise<void> {
  try {
    const resp = await fetch("/api/mobile-status", { cache: "no-store" });
    if (!resp.ok) {
      return;
    }
    const body: { last_seen_at?: string | null; remote_ip?: string | null } = await resp.json();
    lastSeenAt.value = body.last_seen_at ?? null;
    lastSeenIP.value = body.remote_ip ?? null;
  } catch {
    // 状态探测失败不影响二维码主流程，保留上一次结果。
  }
}

async function loadAppInfo(): Promise<void> {
  try {
    appInfo.value = await getAppInfo();
  } catch {
    // 冲突横幅的文案增强；读取失败时退回通用文案。
  }
}

async function savePort(): Promise<void> {
  const saved = await saveNetworkPort(portInput.value);
  if (saved) {
    showPortEditor.value = false;
    void loadQr();
    void loadAppInfo();
    void refreshNetwork();
  }
}

async function toggleCloudRedirect(event: Event): Promise<void> {
  const input = event.target as HTMLInputElement;
  const saved = await saveCloudRedirect(input.checked);
  if (saved) {
    void loadQr();
    void loadAppInfo();
    void refreshNetwork();
  } else {
    input.checked = network.value?.cloud_redirect ?? false;
  }
}

async function restartService(): Promise<void> {
  const path = appInfo.value?.service_state?.path ?? "";
  if (path === "") {
    return;
  }
  try {
    const st = await restartWorkdirService(path);
    if (st.desktop_url) {
      window.location.assign(st.desktop_url);
      return;
    }
  } catch {
    // 请求失败也回读一次状态，刷新错误文案。
  }
  void loadQr();
  void loadAppInfo();
  void refreshNetwork();
}

function refreshAll(): void {
  void loadQr();
  void loadMobileStatus();
  void refreshTemplate();
  void refreshNetwork();
  void loadAppInfo();
}

// 打印海报：靠 @media print 只输出海报，并按 A4 竖版排版。
// 用 window.print() 而不是 Wails 的 Window.Print()：后者在 macOS 上用原生打印
// 操作并强制横向纸张，A4 竖版海报会被印成横向。
function printPoster(): void {
  window.print();
}

onMounted(() => {
  refreshAll();
  // 手机访问后无需手动刷新页面，状态每 10 秒自动更新。
  statusTimer = window.setInterval(() => {
    void loadMobileStatus();
    void refreshNetwork();
  }, 10_000);
});

onBeforeUnmount(() => {
  revokeQr();
  if (statusTimer !== undefined) {
    window.clearInterval(statusTimer);
  }
});
</script>

<template>
  <section class="mobile-entry">
    <div class="mobile-entry-side no-print">
      <header class="mobile-entry-head">
        <h2>手机扫码填单</h2>
        <div class="mobile-entry-actions">
          <button type="button" class="btn" @click="emit('back')">返回列表</button>
          <button type="button" class="btn" :disabled="state === 'loading'" @click="refreshAll">
            {{ state === "loading" ? "生成中…" : "刷新二维码" }}
          </button>
          <button
            type="button"
            class="btn btn-primary"
            :disabled="state !== 'ready' || !serviceRunning"
            @click="printPoster"
          >
            打印海报
          </button>
        </div>
      </header>
      <p class="hint">
        手机与电脑需连接同一 Wi-Fi，扫码直达手机填单页；单子按「当前模板」（{{ current?.name ?? "读取中" }}）生成。
        若扫码打不开：确认同网段并允许防火墙，或依次尝试下方备选地址。
      </p>
      <p class="last-seen">{{ lastSeenText }}</p>

      <div v-if="state === 'conflict' || !serviceRunning" class="port-conflict-banner" role="alert">
        <span class="port-conflict-text">
          {{ conflictMessage }}
          <template v-if="!appInfo && errorDetail !== ''">（{{ errorDetail }}）</template>
        </span>
        <button type="button" class="btn btn-small port-error-retry" @click="refreshAll">刷新状态</button>
        <button type="button" class="btn btn-small port-error-restart-service" @click="restartService">
          重启此工作目录业务服务
        </button>
        <button type="button" class="btn btn-small port-error-change-port" @click="emit('back')">
          返回列表
        </button>
      </div>

      <div class="poster-port-block">
        <div class="poster-port-row">
          <span v-if="network" class="poster-port">
            配置端口 {{ network.port }} · 当前生效端口 {{ network.effective_port }}
          </span>
          <span v-else class="poster-port">端口读取中…</span>
          <button
            type="button"
            class="btn btn-small"
            :disabled="network === null || envLocked || savingPort"
            :title="envLocked ? '当前端口由环境变量 ZTD_HTTP_PORT 指定，界面不可修改' : ''"
            @click="showPortEditor = !showPortEditor"
          >
            修改端口
          </button>
        </div>
        <p v-if="networkLoadError !== ''" class="form-error">{{ networkLoadError }}</p>
        <p v-else-if="network && network.port_source === 'env'" class="field-tip">
          当前端口由环境变量 ZTD_HTTP_PORT 指定，界面不可修改。
        </p>
        <div v-if="showPortEditor && !envLocked" class="poster-port-editor">
          <input
            v-model="portInput"
            class="network-port-input"
            type="number"
            min="1024"
            max="65535"
            step="1"
            inputmode="numeric"
            :disabled="savingPort"
          />
          <button
            type="button"
            class="btn btn-primary"
            :disabled="savingPort"
            @click="savePort"
          >
            {{ savingPort ? "保存中…" : "保存端口" }}
          </button>
          <button type="button" class="btn" :disabled="savingPort" @click="showPortEditor = false">
            取消
          </button>
        </div>
        <p v-if="networkNotice !== ''" class="network-restart-hint">{{ networkNotice }}</p>
        <p v-if="networkError !== ''" class="form-error">{{ networkError }}</p>
        <div class="cloud-redirect-block">
          <label class="cloud-redirect-toggle">
            <input
              type="checkbox"
              class="cloud-redirect-input"
              :checked="network?.cloud_redirect ?? false"
              :disabled="network === null || cloudSaving"
              @change="toggleCloudRedirect"
            />
            <span>使用云端跳转二维码</span>
          </label>
          <p class="field-tip">电脑需联网；手机与电脑需同一 Wi-Fi</p>
          <p v-if="network?.cloud_redirect && network?.cloud_redirect_url" class="field-tip cloud-redirect-url">
            {{ network.cloud_redirect_url }}
          </p>
          <p v-if="network?.cloud_redirect && network?.cloud_redirect_error" class="form-error cloud-redirect-error">
            {{ network.cloud_redirect_error }}
          </p>
        </div>
      </div>

      <div v-if="state === 'loading'" class="status">正在生成二维码…</div>

      <div v-else-if="state === 'no-lan'" class="status warn">
        <strong>未找到可用的局域网 IP，二维码暂不可用。</strong>
        <p>{{ errorDetail }}</p>
        <p>请让电脑连接网络（与手机同一 Wi-Fi / 局域网），然后点击「刷新二维码」。</p>
      </div>

      <div v-else-if="state === 'error'" class="status warn">
        <strong>二维码生成失败。</strong>
        <p>{{ errorDetail }}</p>
        <p>请稍后点击「刷新二维码」重试。</p>
      </div>

      <div class="mobile-entry-guide">
        <div>
          <h3>使用步骤</h3>
          <ol class="mobile-steps">
            <li>手机与电脑连接同一 Wi-Fi。</li>
            <li>用手机相机扫码，或手动打开下方任一地址。</li>
            <li>填写摘要、金额等信息，提交后自动生成 PDF。</li>
          </ol>
        </div>
        <div v-if="allCandidates.length > 0">
          <h3>备选地址</h3>
          <ul class="candidate-list">
            <li v-for="url in allCandidates" :key="url">
              <span class="candidate">{{ url }}</span>
            </li>
          </ul>
        </div>
      </div>
    </div>

    <div class="mobile-entry-poster">
      <div v-if="state === 'loading'" class="state-panel no-print">
        <p>正在生成海报…</p>
      </div>
      <QrPoster
        v-else-if="state === 'ready'"
        :qr-src="qrSrc"
        :url="mobileUrl"
        :template-name="current?.name ?? ''"
      />
      <div v-else class="state-panel no-print">
        <p class="state-title">海报暂不可用</p>
        <p>二维码就绪后，这里显示可打印的 A4 竖版扫码海报。</p>
      </div>
    </div>
  </section>
</template>
