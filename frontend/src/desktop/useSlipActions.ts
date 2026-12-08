// 打印与另存：列表右侧预览与全屏预览共用同一套调用与提示。

import { ref, type Ref } from "vue";
import { ApiError, printSlip, saveSlip, type Slip } from "./api";

export function useSlipActions(slip: Ref<Slip | null>) {
  const busy = ref<"" | "print" | "save">("");
  const notice = ref("");
  const actionError = ref("");

  async function doPrint(): Promise<void> {
    const target = slip.value;
    if (busy.value !== "" || !target) {
      return;
    }
    busy.value = "print";
    notice.value = "";
    actionError.value = "";
    try {
      const result = await printSlip(target);
      notice.value = result.opened
        ? "已用系统 PDF 阅读器打开，请在打印对话框中确认。"
        : "打印请求已发送。";
    } catch (err) {
      actionError.value = err instanceof ApiError ? err.message : "打印失败，请稍后重试";
    } finally {
      busy.value = "";
    }
  }

  async function doSave(): Promise<void> {
    const target = slip.value;
    if (busy.value !== "" || !target) {
      return;
    }
    busy.value = "save";
    notice.value = "";
    actionError.value = "";
    try {
      const result = await saveSlip(target);
      if (result.saved) {
        notice.value = result.path ? `已保存到：${result.path}` : "已保存。";
      } else {
        notice.value = "已取消另存。";
      }
    } catch (err) {
      actionError.value = err instanceof ApiError ? err.message : "另存失败，请稍后重试";
    } finally {
      busy.value = "";
    }
  }

  return { busy, notice, actionError, doPrint, doSave };
}
