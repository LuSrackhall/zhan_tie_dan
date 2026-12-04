<script setup lang="ts">
import { onMounted, ref } from "vue";
import { ApiError, checkHealth, listSlips, type Slip } from "../api";
import { formatTime, sourceLabel, statusLabel } from "../format";

const emit = defineEmits<{
  (e: "new"): void;
  (e: "open", slip: Slip): void;
}>();

type LoadState = "loading" | "ready" | "error";

const state = ref<LoadState>("loading");
const errorText = ref("");
const slips = ref<Slip[]>([]);

async function load(): Promise<void> {
  state.value = "loading";
  errorText.value = "";
  try {
    await checkHealth();
    slips.value = await listSlips();
    state.value = "ready";
  } catch (err) {
    errorText.value =
      err instanceof ApiError ? err.message : "加载失败，请稍后重试";
    state.value = "error";
  }
}

onMounted(load);
</script>

<template>
  <section class="panel list-panel">
    <header class="panel-head list-head">
      <div>
        <h2>粘贴单列表</h2>
        <p class="panel-sub">
          <template v-if="state === 'ready'">
            共 {{ slips.length }} 张 · 点击任意一行打开预览
          </template>
          <template v-else> 最近的粘贴单会显示在这里 </template>
        </p>
      </div>
      <button type="button" class="btn btn-primary" @click="emit('new')">新建粘贴单</button>
    </header>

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
      <p class="state-title">还没有粘贴单</p>
      <p>点击右上角「新建粘贴单」录入第一张。</p>
      <div class="state-actions">
        <button type="button" class="btn btn-primary" @click="emit('new')">新建粘贴单</button>
      </div>
    </div>

    <table v-else class="slip-table">
      <thead>
        <tr>
          <th>编号</th>
          <th class="col-summary">摘要</th>
          <th>经办人</th>
          <th>创建时间</th>
          <th>来源</th>
          <th>状态</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="slip in slips"
          :key="slip.id"
          class="slip-row"
          tabindex="0"
          @click="emit('open', slip)"
          @keydown.enter="emit('open', slip)"
        >
          <td class="mono">{{ slip.id }}</td>
          <td class="col-summary cell-summary" :title="slip.summary">{{ slip.summary }}</td>
          <td>{{ slip.handler }}</td>
          <td class="mono">{{ formatTime(slip.created_at) }}</td>
          <td>{{ sourceLabel(slip.source) }}</td>
          <td>
            <span class="status-badge" :class="slip.status">{{ statusLabel(slip.status) }}</span>
          </td>
        </tr>
      </tbody>
    </table>
  </section>
</template>
