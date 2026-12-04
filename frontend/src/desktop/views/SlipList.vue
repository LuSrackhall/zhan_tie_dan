<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { ApiError, checkHealth, listSlips, voidSlip, type Slip } from "../api";
import { amountDisplay, formatTime, sourceLabel, statusLabel } from "../format";

const emit = defineEmits<{
  (e: "new"): void;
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

const filter = ref<Filter>("active");
const state = ref<LoadState>("loading");
const errorText = ref("");
const slips = ref<Slip[]>([]);
// confirmingId / voidingId 分开：前者是作废二次确认的行，后者是正在提交的行。
const confirmingId = ref("");
const voidingId = ref("");
const notice = ref("");
const actionError = ref("");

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
    slips.value = await listSlips(filter.value === "all" ? undefined : filter.value);
    state.value = "ready";
  } catch (err) {
    errorText.value =
      err instanceof ApiError ? err.message : "加载失败，请稍后重试";
    state.value = "error";
  }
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

onMounted(load);
</script>

<template>
  <section class="panel list-panel">
    <header class="panel-head list-head">
      <div>
        <h2>粘贴单列表</h2>
        <p class="panel-sub">{{ filterHint }}</p>
      </div>
      <button type="button" class="btn btn-primary" @click="emit('new')">新建粘贴单</button>
    </header>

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
    </div>

    <p v-if="notice !== ''" class="list-notice">{{ notice }}</p>
    <p v-if="actionError !== ''" class="form-error list-action-error">{{ actionError }}</p>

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
        <p>点击右上角「新建粘贴单」录入第一张；已作废的记录可在「已作废」中查看。</p>
        <div class="state-actions">
          <button type="button" class="btn btn-primary" @click="emit('new')">新建粘贴单</button>
        </div>
      </template>
      <template v-else-if="filter === 'voided'">
        <p class="state-title">没有已作废的粘贴单</p>
        <p>作废后的记录会保留在这里，可随时查看或重打。</p>
      </template>
      <template v-else>
        <p class="state-title">还没有粘贴单</p>
        <p>点击右上角「新建粘贴单」录入第一张。</p>
        <div class="state-actions">
          <button type="button" class="btn btn-primary" @click="emit('new')">新建粘贴单</button>
        </div>
      </template>
    </div>

    <table v-else class="slip-table">
      <thead>
        <tr>
          <th>编号</th>
          <th class="col-summary">摘要</th>
          <th>金额</th>
          <th>经办人</th>
          <th>日期</th>
          <th>创建时间</th>
          <th>来源</th>
          <th>状态</th>
          <th class="col-actions">操作</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="slip in slips"
          :key="slip.id"
          class="slip-row"
          :class="{ 'is-voided': slip.status === 'voided' }"
          tabindex="0"
          @click="emit('open', slip)"
          @keydown.enter="emit('open', slip)"
        >
          <td class="mono">{{ slip.id }}</td>
          <td class="col-summary cell-summary" :title="slip.summary">{{ slip.summary }}</td>
          <td>
            <div v-if="slip.amount_cents !== undefined" class="cell-amount">
              <span class="amount-lower">{{ amountDisplay(slip.amount_cents) }}</span>
              <span class="amount-upper" :title="slip.amount_upper">{{ slip.amount_upper }}</span>
            </div>
            <span v-else class="cell-empty">—</span>
          </td>
          <td>{{ slip.handler }}</td>
          <td class="mono">{{ slip.slip_date ?? "—" }}</td>
          <td class="mono">{{ formatTime(slip.created_at) }}</td>
          <td>{{ sourceLabel(slip.source) }}</td>
          <td>
            <span class="status-badge" :class="slip.status">{{ statusLabel(slip.status) }}</span>
            <span v-if="slip.voided_at" class="voided-at">{{ formatTime(slip.voided_at) }} 作废</span>
          </td>
          <td class="col-actions">
            <div class="row-actions" @click.stop @keydown.stop>
              <template v-if="confirmingId === slip.id">
                <span class="confirm-text">确认作废？</span>
                <button
                  type="button"
                  class="btn btn-small btn-danger"
                  :disabled="voidingId !== ''"
                  @click="confirmVoid(slip)"
                >
                  {{ voidingId === slip.id ? "正在作废…" : "确认作废" }}
                </button>
                <button
                  type="button"
                  class="btn btn-small"
                  :disabled="voidingId !== ''"
                  @click="cancelVoid"
                >
                  取消
                </button>
              </template>
              <template v-else>
                <button type="button" class="btn btn-small" @click="emit('open', slip)">
                  {{ slip.status === "voided" ? "查看" : "重打" }}
                </button>
                <button
                  v-if="slip.status === 'active'"
                  type="button"
                  class="btn btn-small btn-danger"
                  :disabled="voidingId !== ''"
                  @click="askVoid(slip)"
                >
                  作废
                </button>
              </template>
            </div>
          </td>
        </tr>
      </tbody>
    </table>
  </section>
</template>
