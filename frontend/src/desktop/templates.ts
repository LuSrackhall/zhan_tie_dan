// 模板设置的共享状态：顶栏切换、新建表单与模板设置页共用同一份数据。
// 当前模板只影响之后新建的粘贴单；已建的单子永远按它自己的模板渲染。

import { computed, ref } from "vue";
import {
  ApiError,
  getTemplateSettings,
  setTemplate,
  setTemplateLabels,
  type TemplateInfo,
  type TemplateSettings,
} from "./api";

const settings = ref<TemplateSettings | null>(null);
const busy = ref(false);
const loadError = ref("");

async function refresh(): Promise<void> {
  try {
    settings.value = await getTemplateSettings();
    loadError.value = "";
  } catch (err) {
    loadError.value = err instanceof ApiError ? err.message : "读取模板设置失败";
  }
}

async function switchTemplate(id: string): Promise<void> {
  busy.value = true;
  try {
    settings.value = await setTemplate(id);
  } finally {
    busy.value = false;
  }
}

async function saveLabels(id: string, labels: Record<string, string>): Promise<void> {
  busy.value = true;
  try {
    const updated = await setTemplateLabels(id, labels);
    const currentSettings = settings.value;
    if (currentSettings) {
      settings.value = {
        ...currentSettings,
        templates: currentSettings.templates.map((item) => (item.id === updated.id ? updated : item)),
      };
    }
  } finally {
    busy.value = false;
  }
}

const current = computed<TemplateInfo | null>(() => {
  const value = settings.value;
  if (!value) {
    return null;
  }
  return value.templates.find((item) => item.id === value.template) ?? null;
});

// 摘要长度上下限与姓名类字段上限：服务端是唯一来源（slip.SummaryMinRunes /
// slip.SummaryMaxRunes / slip.NameMaxRunes），由 GET /api/settings/template 下发。
// 表单等设置读回来才渲染，读不到时返回 null——不拿本地常量兜底，避免前后端
// 各有一份定义。
const summaryMinRunes = computed<number | null>(() => settings.value?.summary_min_runes ?? null);
const summaryMaxRunes = computed<number | null>(() => settings.value?.summary_max_runes ?? null);
const nameMaxRunes = computed<number | null>(() => settings.value?.name_max_runes ?? null);

export function useTemplateSettings() {
  return {
    settings,
    current,
    summaryMinRunes,
    summaryMaxRunes,
    nameMaxRunes,
    busy,
    loadError,
    refresh,
    switchTemplate,
    saveLabels,
  };
}
