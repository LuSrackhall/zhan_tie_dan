<script setup lang="ts">
// 模板设置：切换当前模板（只影响之后新建）、编辑字段标签、查看两模板的版式预览。

import { computed, onMounted, ref, watch } from "vue";
import { ApiError, type TemplateInfo } from "../api";
import LabelSettings from "../components/LabelSettings.vue";
import TemplatePicker from "../components/TemplatePicker.vue";
import { useTemplateSettings } from "../templates";

const { settings, busy, loadError, refresh, switchTemplate, saveLabels } = useTemplateSettings();

const selectedId = ref("");
const notice = ref("");
const actionError = ref("");

const templates = computed<TemplateInfo[]>(() => settings.value?.templates ?? []);
const currentId = computed(() => settings.value?.template ?? "");
const selected = computed(() => templates.value.find((item) => item.id === selectedId.value) ?? null);

onMounted(async () => {
  await refresh();
  selectedId.value = currentId.value;
});

// 当前模板被顶栏切换后，选中项跟到新的当前模板。
watch(currentId, (id) => {
  if (id !== "") {
    selectedId.value = id;
  }
});

async function makeCurrent(id: string): Promise<void> {
  notice.value = "";
  actionError.value = "";
  try {
    await switchTemplate(id);
    notice.value = "已切换当前模板；只影响之后新建的粘贴单，已建的单子仍按各自的模板渲染。";
  } catch (err) {
    actionError.value = err instanceof ApiError ? err.message : "切换当前模板失败，请稍后重试";
  }
}

async function save(id: string, labels: Record<string, string>): Promise<void> {
  notice.value = "";
  actionError.value = "";
  try {
    await saveLabels(id, labels);
    notice.value = "标签已保存；纸面、录入表单、列表与详情同步生效。";
  } catch (err) {
    actionError.value = err instanceof ApiError ? err.message : "保存标签失败，请稍后重试";
  }
}
</script>

<template>
  <section class="panel settings-panel">
    <header class="panel-head">
      <h2>模板设置</h2>
      <p class="panel-sub">
        当前模板决定之后新建的粘贴单用哪张版式；标签可按模板改写，改完立即在纸面与表单上生效。
      </p>
    </header>

    <p v-if="loadError !== ''" class="form-error">{{ loadError }}</p>
    <p v-if="notice !== ''" class="list-notice">{{ notice }}</p>
    <p v-if="actionError !== ''" class="form-error">{{ actionError }}</p>

    <div v-if="settings" class="settings-layout">
      <section class="settings-block">
        <h3>当前模板</h3>
        <TemplatePicker
          :templates="templates"
          :current-id="currentId"
          :selected-id="selectedId"
          :busy="busy"
          @select="selectedId = $event"
          @make-current="makeCurrent"
        />
      </section>

      <section v-if="selected" class="settings-block">
        <LabelSettings :key="selected.id" :template="selected" :busy="busy" @save="save(selected.id, $event)" />
      </section>
    </div>
    <div v-else-if="loadError === ''" class="state-panel">
      <p>正在读取模板设置…</p>
    </div>
  </section>
</template>
