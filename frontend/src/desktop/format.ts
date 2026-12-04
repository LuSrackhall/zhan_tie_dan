// 展示格式化与表单长度提示。

import { formatCents } from "../money";

/** 把 API 的 UTC 时间（毫秒精度）格式化为本地时间 "YYYY-MM-DD HH:mm"。 */
export function formatTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) {
    return iso;
  }
  const p = (n: number): string => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

/** 金额（分）的界面展示，如 "¥1234.56"；未填（undefined）返回空串。 */
export function amountDisplay(cents?: number): string {
  return cents === undefined ? "" : `¥${formatCents(cents)}`;
}

/** 来源的中文标签。 */
export function sourceLabel(source: string): string {
  return source === "mobile" ? "手机" : "桌面";
}

/** 状态的中文标签。 */
export function statusLabel(status: string): string {
  return status === "voided" ? "已作废" : "有效";
}

// 打印容量估算：与 internal/pdfgen 的版式实测对齐（11pt 宋体，费用名称格
// 内宽 28.6mm ≈ 每行 7 个全角字、最多 5 行；报销人格内宽 26mm ≈ 6 个全角字）。
const SUMMARY_UNITS_PER_LINE = 14; // 全角计 2、半角计 1，即每行约 7 个汉字
const SUMMARY_MAX_LINES = 5;
const HANDLER_MAX_UNITS = 12;

/** 打印单位：全角字符按 2、半角按 1 估算（近似字形宽度）。 */
function printUnits(text: string): number {
  let units = 0;
  for (const ch of text) {
    const cp = ch.codePointAt(0) ?? 0;
    units += cp > 0xff ? 2 : 1;
  }
  return units;
}

/** 摘要超出打印区域时的提示；未超出返回空串。 */
export function summaryCapacityHint(text: string): string {
  let lines = 0;
  for (const para of text.split(/\r?\n/)) {
    lines += Math.max(1, Math.ceil(printUnits(para) / SUMMARY_UNITS_PER_LINE));
  }
  if (lines <= SUMMARY_MAX_LINES) {
    return "";
  }
  return `摘要超出打印区域：打印时只保留前 ${SUMMARY_MAX_LINES} 行（约 ${SUMMARY_MAX_LINES * 7} 个汉字），当前约 ${lines} 行。`;
}

/** 经办人超出打印区域时的提示；未超出返回空串。 */
export function handlerCapacityHint(text: string): string {
  if (printUnits(text) <= HANDLER_MAX_UNITS) {
    return "";
  }
  return "经办人超出打印区域：打印时会被截断（约 6 个汉字以内）。";
}
