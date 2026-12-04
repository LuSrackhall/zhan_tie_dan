<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";

import { formatTime } from "../format";

// 手机扫码入口：二维码由后端按当前局域网 IP 实时生成（GET /api/qrcode.png），
// 因此 IP 变化后重启应用或点击「刷新二维码」即可得到新地址。
// 「最近一次手机访问」来自 GET /api/mobile-status（管理接口，仅本机可读），
// 用于排查「扫码打不开」：手机一旦成功访问，这里会显示时间与来源 IP。

type State = "loading" | "ready" | "no-lan" | "error";

const state = ref<State>("loading");
const qrSrc = ref("");
const mobileUrl = ref("");
const candidates = ref<string[]>([]);
const errorDetail = ref("");
const lastSeenAt = ref<string | null>(null);
const lastSeenIP = ref<string | null>(null);

const lastSeenText = computed(() => {
  if (!lastSeenAt.value) {
    return "尚未有手机访问";
  }
  const from = lastSeenIP.value ? `（来自 ${lastSeenIP.value}）` : "";
  return `最近一次手机访问：${formatTime(lastSeenAt.value)}${from}`;
});

let objectUrl = "";

function revokeQr() {
  if (objectUrl) {
    URL.revokeObjectURL(objectUrl);
    objectUrl = "";
  }
}

async function loadQr() {
  state.value = "loading";
  revokeQr();
  qrSrc.value = "";
  mobileUrl.value = "";
  candidates.value = [];
  errorDetail.value = "";
  try {
    const resp = await fetch("/api/qrcode.png", { cache: "no-store" });
    if (!resp.ok) {
      let detail = "";
      try {
        const body: { error?: string; detail?: string } = await resp.json();
        detail = body.detail || body.error || "";
      } catch {
        // 非 JSON 错误体时退回状态码提示。
      }
      errorDetail.value = detail || `请求失败（HTTP ${resp.status}）`;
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

async function loadMobileStatus() {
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

function refreshAll() {
  void loadQr();
  void loadMobileStatus();
}

let statusTimer: number | undefined;

onMounted(() => {
  refreshAll();
  // 手机访问后无需手动刷新页面，状态每 10 秒自动更新。
  statusTimer = window.setInterval(() => void loadMobileStatus(), 10_000);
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
    <header class="head">
      <h2>手机扫码填单</h2>
      <button type="button" class="refresh" :disabled="state === 'loading'" @click="refreshAll">
        {{ state === "loading" ? "生成中…" : "刷新二维码" }}
      </button>
    </header>
    <p class="hint">
      手机与电脑需连接同一局域网（同一 Wi-Fi），扫码直达手机填单页。
      若扫码打不开：确认手机与电脑在同一 Wi-Fi；macOS 请在「系统设置 → 网络 → 防火墙」
      中允许本应用接受传入连接；仍不行可依次尝试下方备选地址。
    </p>
    <p class="last-seen">{{ lastSeenText }}</p>

    <div v-if="state === 'loading'" class="status">正在生成二维码…</div>

    <div v-else-if="state === 'ready'" class="ready">
      <img :src="qrSrc" alt="手机扫码填单二维码" width="220" height="220" />
      <p v-if="mobileUrl" class="url">{{ mobileUrl }}</p>
      <p v-if="candidates.length > 1" class="multi">
        本机检测到多个局域网地址（二维码使用第一个）；如手机打不开，请确认电脑与手机在同一网段：
        <span v-for="url in candidates" :key="url" class="candidate">{{ url }}</span>
      </p>
    </div>

    <div v-else-if="state === 'no-lan'" class="status warn">
      <strong>未找到可用的局域网 IP，二维码暂不可用。</strong>
      <p>{{ errorDetail }}</p>
      <p>请让电脑连接网络（与手机同一 Wi-Fi / 局域网），然后点击「刷新二维码」。</p>
    </div>

    <div v-else class="status warn">
      <strong>二维码生成失败。</strong>
      <p>{{ errorDetail }}</p>
      <p>请稍后点击「刷新二维码」重试。</p>
    </div>
  </section>
</template>

<style scoped>
.mobile-entry {
  max-width: 560px;
  margin: 32px auto 0;
  padding: 20px 24px 24px;
  background: #fff;
  border: 1px solid #e2e8e5;
  border-radius: 12px;
}

.head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

h2 {
  margin: 0;
  font-size: 1.15rem;
  color: var(--accent);
}

.refresh {
  border: 1px solid var(--accent);
  background: transparent;
  color: var(--accent);
  border-radius: 8px;
  padding: 6px 14px;
  font-size: 0.85rem;
  cursor: pointer;
}

.refresh:disabled {
  opacity: 0.5;
  cursor: default;
}

.hint {
  margin: 10px 0 0;
  color: var(--ink-muted);
  font-size: 0.85rem;
  line-height: 1.6;
}

.last-seen {
  margin: 8px 0 0;
  color: var(--ink-muted);
  font-size: 0.8rem;
}

.ready {
  margin-top: 16px;
  text-align: center;
}

.ready img {
  width: 220px;
  height: 220px;
  image-rendering: pixelated;
}

.url {
  margin: 8px 0 0;
  font-family: ui-monospace, "SF Mono", Menlo, Consolas, monospace;
  font-size: 0.9rem;
  color: var(--ink);
  word-break: break-all;
}

.multi {
  margin: 10px 0 0;
  text-align: left;
  color: var(--ink-muted);
  font-size: 0.8rem;
  line-height: 1.7;
}

.candidate {
  display: block;
  font-family: ui-monospace, "SF Mono", Menlo, Consolas, monospace;
}

.status {
  margin-top: 16px;
  color: var(--ink-muted);
  font-size: 0.9rem;
  line-height: 1.7;
}

.status.warn {
  color: #92400e;
  background: #fffbeb;
  border: 1px solid #fde68a;
  border-radius: 8px;
  padding: 12px 14px;
}

.status.warn p {
  margin: 6px 0 0;
}
</style>
