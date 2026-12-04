<script setup lang="ts">
import { onMounted, ref } from "vue";
import MobileEntry from "./components/MobileEntry.vue";
import NewSlipForm from "./views/NewSlipForm.vue";
import SlipList from "./views/SlipList.vue";
import SlipPreview from "./views/SlipPreview.vue";
import { ApiError, getPrintStyle, setPrintStyle, type PrintStyle, type Slip } from "./api";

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

// 打印样式：全局设置，保存在服务端 config.json；切换后新的预览/打印
// 立即按新样式渲染（已打开的画布需重新进入预览刷新）。
const PRINT_STYLES: { value: PrintStyle; label: string }[] = [
  { value: "green-a4", label: "绿印 A4（默认）" },
  { value: "classic-a4", label: "白底黑框 A4" },
];
const printStyle = ref<PrintStyle>("green-a4");
const savedPrintStyle = ref<PrintStyle>("green-a4");
const styleBusy = ref(false);
const styleError = ref("");

onMounted(async () => {
  try {
    const settings = await getPrintStyle();
    printStyle.value = settings.style;
    savedPrintStyle.value = settings.style;
  } catch {
    // 读取失败保留默认绿印；打印样式最终由服务端决定，不影响其余功能。
  }
});

async function onStyleChange(event: Event): Promise<void> {
  const select = event.target as HTMLSelectElement;
  const next = select.value as PrintStyle;
  if (styleBusy.value || next === savedPrintStyle.value) {
    return;
  }
  styleBusy.value = true;
  styleError.value = "";
  try {
    const settings = await setPrintStyle(next);
    printStyle.value = settings.style;
    savedPrintStyle.value = settings.style;
  } catch (err) {
    styleError.value =
      err instanceof ApiError ? err.message : "切换打印样式失败，请稍后重试";
    // 保存失败时把下拉框恢复为当前生效的样式。
    select.value = savedPrintStyle.value;
  } finally {
    styleBusy.value = false;
  }
}
</script>

<template>
  <div class="app-shell">
    <header class="app-header">
      <div class="brand">
        <h1>原始凭证粘贴单</h1>
        <span class="brand-sub">新建 · 预览 · 打印</span>
      </div>
      <div class="app-tools">
        <label class="print-style" title="打印与 PDF 预览使用的版式">
          <span class="print-style-label">打印样式</span>
          <select
            :value="printStyle"
            class="print-style-select"
            :disabled="styleBusy"
            @change="onStyleChange"
          >
            <option v-for="item in PRINT_STYLES" :key="item.value" :value="item.value">
              {{ item.label }}
            </option>
          </select>
          <span v-if="styleError !== ''" class="print-style-error">{{ styleError }}</span>
        </label>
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
      </div>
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
