// 展示格式化、表单长度提示与字段标签辅助。

import { formatCents } from "../money";
import type { FieldDef, Slip } from "./api";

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

// 与服务端 internal/slip 的常量对齐；服务端是唯一权威。
/** 摘要去掉所有空白后的有效字符数下限。 */
export const SUMMARY_MIN_RUNES = 6;
/** 附件数上限。 */
export const ATTACHMENTS_MAX = 9999;
/** 模板专有字段值（姓名等）的长度上限。 */
export const TEXT_MAX_RUNES = 20;
/** 标签覆盖的长度上限（去除首尾空白后的字符数）。 */
export const LABEL_MAX_RUNES = 8;

// Go 的 unicode.IsSpace 认的空白集合：ASCII 控制空白与空格、U+0085、U+00A0，
// 以及 Unicode White_Space（U+1680、U+2000–U+200A、U+2028、U+2029、U+202F、
// U+205F、全角空格 U+3000）。不照搬 JS 的 \s：它多认 U+FEFF、少认 U+0085，
// 口径会与服务端不一致。
const WHITESPACE =
  /[\t\n\v\f\r\u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]/gu;

/** 摘要去掉所有空白（含全角空格与换行）后的字符数，与 slip.EffectiveRunes 同口径。 */
export function effectiveRunes(text: string): number {
  return [...text.replace(WHITESPACE, "")].length;
}

/** 字符数（按码点计）。 */
export function runeLength(text: string): number {
  return [...text].length;
}

/** 粘贴单在某字段上的展示值；未填（旧数据）时返回空串。 */
export function fieldValue(slip: Slip, field: FieldDef): string {
  switch (field.key) {
    case "date":
      return slip.slip_date ?? "";
    case "summary":
      return slip.summary;
    case "amount":
      return slip.amount_cents === undefined
        ? ""
        : `${amountDisplay(slip.amount_cents)}（${slip.amount_upper ?? ""}）`;
    case "handler":
      return slip.handler;
    case "attachments":
      return slip.attachments === null ? "" : `${slip.attachments} ${field.unit ?? ""}`.trim();
    default:
      return slip.extra[field.key] ?? "";
  }
}

/** 字段 key 的显示标签（已应用该模板的覆盖）；字段不存在时返回 fallback。 */
export function fieldLabel(fields: FieldDef[], key: string, fallback: string): string {
  return fields.find((f) => f.key === key)?.label ?? fallback;
}

/** 模板的短名：去掉括号里的补充说明，用于顶栏等紧凑位置。 */
export function shortTemplateName(name: string): string {
  return name.replace(/（[^）]*）$/, "");
}
