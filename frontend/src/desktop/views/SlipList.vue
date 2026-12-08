<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { ApiError, checkHealth, listSlips, subscribeSlipEvents, voidSlip, type Slip } from "../api";
import PreviewPane from "../components/PreviewPane.vue";
import SlipRow from "../components/SlipRow.vue";

const emit = defineEmits<{
  (e: "new"): void;
  (e: "mobile"): void;
  (e: "open", slip: Slip): void;
}>();

type LoadState = "loading" | "ready" | "error";
/** 列表筛选：默认只看有效；已作废记录保留，可切换查看。 */
type Filter = "active" | "voided" | "all";

const FILTERS: { value: Filter; label: string }[] = [
  { value: "active", label: "有效" },
  { value: "voided", label: "已作废" },
  { value: "all", label: "全部" },
];

// 主从布局的断点：与 desktop.css 里的 @media (max-width: 1099px) 保持一致。
// 窄屏退化为单列，没有右侧预览可看，点击行直接进入全屏预览。
const NARROW_QUERY = "(max-width: 1099px)";
const narrow = ref(false);
let media: MediaQueryList | null = null;

function onMediaChange(event: MediaQueryListEvent): void {
  narrow.value = event.matches;
}

const filter = ref<Filter>("active");
const state = ref<LoadState>("loading");
const errorText = ref("");
const slips = ref<Slip[]>([]);
const selectedId = ref("");
// confirmingId / voidingId 分开：前者是作废二次确认的行，后者是正在提交的行。
const confirmingId = ref("");
const voidingId = ref("");
const notice = ref("");
const actionError = ref("");

const selected = computed(() => slips.value.find((slip) => slip.id === selectedId.value) ?? null);

// SSE 事件流与后台刷新状态：事件连发时 debounce 合并，刷新期间只排队一次。
let eventSource: EventSource | null = null;
let refreshTimer: number | null = null;
let refreshInFlight = false;
let refreshQueued = false;

const filterHint = computed(() => {
  switch (filter.value) {
    case "active":
      return "已作废的粘贴单默认隐藏，可切换到「已作废」查看";
    case "voided":
      return "作废记录保留在此，可查看或重打";
    default:
      return "包含有效与已作废的全部记录";
  }
});

async function load(): Promise<void> {
  state.value = "loading";
  errorText.value = "";
  try {
    await checkHealth();
    const list = await listSlips(filter.value === "all" ? undefined : filter.value);
    slips.value = list;
    // 选中的单子不在新列表里（被作废后切到别的筛选）时，落到第一张。
    if (!list.some((slip) => slip.id === selectedId.value)) {
      selectedId.value = list[0]?.id ?? "";
    }
    state.value = "ready";
  } catch (err) {
    errorText.value =
      err instanceof ApiError ? err.message : "加载失败，请稍后重试";
    state.value = "error";
  }
}

/**
 * 后台刷新：收到 SSE 变更事件或窗口重新可见/聚焦时调用。
 * 保持当前筛选与选中项，不切到 loading 态；选中的单子被作废
 * （不再出现在当前筛选的新列表里）时安全落到第一张。
 */
async function refresh(): Promise<void> {
  if (refreshInFlight) {
    refreshQueued = true;
    return;
  }
  refreshInFlight = true;
  try {
    const list = await listSlips(filter.value === "all" ? undefined : filter.value);
    slips.value = list;
    if (!list.some((slip) => slip.id === selectedId.value)) {
      selectedId.value = list[0]?.id ?? "";
    }
    state.value = "ready";
    errorText.value = "";
  } catch {
    // 后台刷新失败保持现有列表；EventSource 由浏览器自动重连，focus 兜底也会再试。
  } finally {
    refreshInFlight = false;
    if (refreshQueued) {
      refreshQueued = false;
      void refresh();
    }
  }
}

/** 变更事件可能连发（如建单后紧接作废），debounce ~300ms 合并为一次刷新。 */
function scheduleRefresh(delay = 300): void {
  if (refreshTimer !== null) {
    window.clearTimeout(refreshTimer);
  }
  refreshTimer = window.setTimeout(() => {
    refreshTimer = null;
    void refresh();
  }, delay);
}

function onSlipsChanged(): void {
  scheduleRefresh();
}

function onVisibilityChange(): void {
  if (document.visibilityState === "visible") {
    scheduleRefresh(0);
  }
}

function onWindowFocus(): void {
  scheduleRefresh(0);
}

function setFilter(next: Filter): void {
  if (filter.value === next) {
    return;
  }
  filter.value = next;
}

watch(filter, () => {
  confirmingId.value = "";
  notice.value = "";
  actionError.value = "";
  void load();
});

function select(slip: Slip): void {
  if (narrow.value) {
    emit("open", slip);
    return;
  }
  selectedId.value = slip.id;
}

function askVoid(slip: Slip): void {
  if (voidingId.value !== "") {
    return;
  }
  confirmingId.value = slip.id;
  notice.value = "";
  actionError.value = "";
}

function cancelVoid(): void {
  if (voidingId.value !== "") {
    return;
  }
  confirmingId.value = "";
}

async function confirmVoid(slip: Slip): Promise<void> {
  if (voidingId.value !== "") {
    return;
  }
  voidingId.value = slip.id;
  actionError.value = "";
  try {
    const voided = await voidSlip(slip);
    confirmingId.value = "";
    notice.value = `已将 ${voided.id} 作废；默认列表隐藏，可在「已作废」中查看。`;
    await load();
  } catch (err) {
    actionError.value =
      err instanceof ApiError ? err.message : "作废失败，请稍后重试";
    // 作废失败常见于记录刚被作废（409）：刷新列表让状态与服务端一致。
    await load();
  } finally {
    voidingId.value = "";
  }
}

onMounted(() => {
  media = window.matchMedia(NARROW_QUERY);
  narrow.value = media.matches;
  media.addEventListener("change", onMediaChange);
  void load();
  // 手机建单/作废后由服务端推送 slips-changed，列表无需用户切页即可更新。
  eventSource = subscribeSlipEvents(onSlipsChanged);
  document.addEventListener("visibilitychange", onVisibilityChange);
  window.addEventListener("focus", onWindowFocus);
});

onBeforeUnmount(() => {
  media?.removeEventListener("change", onMediaChange);
  media = null;
  if (refreshTimer !== null) {
    window.clearTimeout(refreshTimer);
    refreshTimer = null;
  }
  eventSource?.close();
  eventSource = null;
  document.removeEventListener("visibilitychange", onVisibilityChange);
  window.removeEventListener("focus", onWindowFocus);
});
</script>

<template>
  <section class="panel list-panel">
    <header class="panel-head list-head">
      <div class="list-title">
        <h2>粘贴单列表</h2>
        <p class="panel-sub">{{ filterHint }}</p>
        <span class="list-hint">单击选中预览，双击打开</span>
      </div>
      <div class="list-toolbar">
        <div class="filter-tabs" role="group" aria-label="按状态筛选">
          <button
            v-for="item in FILTERS"
            :key="item.value"
            type="button"
            class="filter-tab"
            :class="{ 'is-active': filter === item.value }"
            :aria-pressed="filter === item.value"
            @click="setFilter(item.value)"
          >
            {{ item.label }}
          </button>
        </div>
        <span v-if="state === 'ready'" class="list-count">共 {{ slips.length }} 张</span>
        <button type="button" class="btn" @click="emit('mobile')">手机填单</button>
        <button type="button" class="btn btn-primary" @click="emit('new')">新建粘贴单</button>
      </div>
    </header>

    <p v-if="notice !== ''" class="list-notice">{{ notice }}</p>
    <p v-if="actionError !== ''" class="form-error list-action-error">{{ actionError }}</p>

    <div class="list-layout">
      <div class="list-main">
        <div v-if="state === 'loading'" class="state-panel">
          <p>正在连接本机服务…</p>
        </div>

        <div v-else-if="state === 'error'" class="state-panel is-error">
          <p class="state-title">无法加载粘贴单</p>
          <p>{{ errorText }}</p>
          <div class="state-actions">
            <button type="button" class="btn btn-primary" @click="load">重试</button>
          </div>
        </div>

        <div v-else-if="slips.length === 0" class="state-panel">
          <template v-if="filter === 'active'">
            <p class="state-title">当前没有有效粘贴单</p>
            <p>点击右上角「新建粘贴单」录入第一张，或点「手机填单」用手机扫码填写；已作废的记录可在「已作废」中查看。</p>
            <div class="state-actions">
              <button type="button" class="btn" @click="emit('mobile')">手机填单</button>
              <button type="button" class="btn btn-primary" @click="emit('new')">新建粘贴单</button>
            </div>
          </template>
          <template v-else-if="filter === 'voided'">
            <p class="state-title">没有已作废的粘贴单</p>
            <p>作废后的记录会保留在这里，可随时查看或重打。</p>
          </template>
          <template v-else>
            <p class="state-title">还没有粘贴单</p>
            <p>点击右上角「新建粘贴单」录入第一张，或点「手机填单」扫码填写。</p>
            <div class="state-actions">
              <button type="button" class="btn" @click="emit('mobile')">手机填单</button>
              <button type="button" class="btn btn-primary" @click="emit('new')">新建粘贴单</button>
            </div>
          </template>
        </div>

        <ul v-else class="slip-list">
          <SlipRow
            v-for="slip in slips"
            :key="slip.id"
            :slip="slip"
            :selected="!narrow && slip.id === selectedId"
            :confirming="confirmingId === slip.id"
            :voiding="voidingId !== ''"
            @select="select"
            @open="emit('open', $event)"
            @ask-void="askVoid"
            @cancel-void="cancelVoid"
            @confirm-void="confirmVoid"
          />
        </ul>
      </div>

      <PreviewPane v-if="!narrow && selected" :slip="selected" @open="emit('open', $event)" />
      <aside v-else-if="!narrow" class="preview-pane preview-pane-empty">
        <p class="state-title">选择一张粘贴单</p>
        <p>选中左侧的单据，这里显示它的纸张预览与关键信息。</p>
      </aside>
    </div>
  </section>
</template>
