<script setup lang="ts">
import { ref } from "vue";
import MobileEntry from "./components/MobileEntry.vue";
import NewSlipForm from "./views/NewSlipForm.vue";
import SlipList from "./views/SlipList.vue";
import SlipPreview from "./views/SlipPreview.vue";
import type { Slip } from "./api";

type View =
  | { name: "list" }
  | { name: "form" }
  | { name: "preview"; slip: Slip }
  | { name: "mobile" };

const view = ref<View>({ name: "list" });
// 列表页用 key 强制重建，保证从预览/新建返回时拿到最新数据。
const listVersion = ref(0);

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

function showMobile(): void {
  view.value = { name: "mobile" };
}
</script>

<template>
  <div class="app-shell">
    <header class="app-header">
      <div class="brand">
        <h1>原始凭证粘贴单</h1>
        <span class="brand-sub">新建 · 预览 · 打印</span>
      </div>
      <nav class="app-nav">
        <button
          type="button"
          class="btn btn-tab"
          :class="{ 'is-active': view.name !== 'form' && view.name !== 'mobile' }"
          @click="showList"
        >
          粘贴单列表
        </button>
        <button
          type="button"
          class="btn btn-tab"
          :class="{ 'is-active': view.name === 'mobile' }"
          @click="showMobile"
        >
          手机填单
        </button>
        <button type="button" class="btn btn-primary" @click="showForm">新建粘贴单</button>
      </nav>
    </header>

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
      <MobileEntry v-else />
    </main>
  </div>
</template>
