// 人民币金额的解析、展示与中文大写（前端副本）。
//
// 服务端 internal/rmb 是唯一权威实现；本模块只服务于表单实时预览与界面
// 展示，提交后的金额大写以服务端计算为准（API 返回 amount_upper）。
//
// 与服务端 internal/rmb/rmb_test.go 共用同一测试向量清单：
//   0 → 零元整；0.05 → 零元零伍分；0.50 → 零元伍角；1.05 → 壹元零伍分；
//   10.10 → 壹拾元壹角；1001 → 壹仟零壹元整；1010.01 → 壹仟零壹拾元零壹分；
//   100000000 → 壹亿元整；
//   123456789.12 → 壹亿贰仟叁佰肆拾伍万陆仟柒佰捌拾玖元壹角贰分。

/** 金额上限（分）：10 亿元，与服务端 slip.AmountMaxCents 对齐。 */
export const AMOUNT_MAX_CENTS = 100_000_000_000;

/** 附件数上限：与服务端 slip.AttachmentsMax 对齐。 */
export const ATTACHMENTS_MAX = 9999;

/**
 * 姓名类文本字段的长度上限：与服务端 slip.ExtraValueMaxRunes 对齐。
 * 经办人服务端只要求非空，这里取同一上限避免无意义的超长输入。
 */
export const NAME_MAX_RUNES = 20;

/**
 * Go `unicode.IsSpace` 的 JS 等价字符类，是仓库里唯一的一份空白定义：桌面端与
 * 手机端的 effectiveRunes 都用它。刻意与 `\s` 区分开：`\s` 多算 U+FEFF
 * （Go 不视其为空白）、少算 U+0085（Go 视为空白），两端口径不一致会让
 * 「刚好 6 个字」的摘要在前端放行、服务端拒绝。
 *
 * 集合：U+0020、\t \n \v \f \r、U+0085、U+00A0、U+1680、U+2000–U+200A、
 * U+2028、U+2029、U+202F、U+205F、U+3000；不含 U+FEFF、U+200B。
 */
const GO_SPACE = /[\t\n\v\f\r \u00a0\u0085\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]/u;

/**
 * 去掉所有空白字符（含半角空格、全角空格 U+3000 与换行）后的字符数，
 * 与服务端 slip.EffectiveRunes 同一口径；按码点计数。
 */
export function effectiveRunes(s: string): number {
  let n = 0;
  for (const ch of s) {
    if (!GO_SPACE.test(ch)) {
      n += 1;
    }
  }
  return n;
}

/**
 * 字符数（按码点计，空白也算字）。摘要上限按这个口径计数，与服务端
 * utf8.RuneCountInString 同一个数：上限问的是「纸面装不装得下」。
 */
export function runeLength(s: string): number {
  return [...s].length;
}

/**
 * 去掉首尾空白后的字符数。首尾空白按 Go `strings.TrimSpace`（unicode.IsSpace）
 * 的口径识别，与服务端 Normalize 后的计数一致：服务端先 TrimSpace 再数码点，
 * 摘要上限必须按这个数比较——按 JS 的 `trim()`（不认 U+0085 等）数，以这些
 * 空白结尾的摘要两端会差出一个字。空白字符类只在 GO_SPACE 定义一份。
 */
export function trimmedRuneLength(s: string): number {
  const edge = new RegExp(`^${GO_SPACE.source}+|${GO_SPACE.source}+$`, "gu");
  return [...s.replace(edge, "")].length;
}

/** 大写数字，charAt 取值。 */
const DIGITS = "零壹贰叁肆伍陆柒捌玖";
/** 4 位一组的组单位（自低组起）。 */
const GROUP_UNITS = ["", "万", "亿", "万亿", "亿亿"];
/** 组内单位（自低位起）。 */
const DIGIT_UNITS = ["", "拾", "佰", "仟"];

/** 把 1..9999 的组值转成大写（不含组单位）；组内连续零合并，末尾零不读。 */
function upperGroup(g: number): string {
  let out = "";
  let zeroPending = false;
  for (let pos = 3; pos >= 0; pos -= 1) {
    const d = Math.floor(g / 10 ** pos) % 10;
    if (d === 0) {
      if (out !== "") {
        zeroPending = true;
      }
      continue;
    }
    if (zeroPending) {
      out += "零";
      zeroPending = false;
    }
    out += DIGITS.charAt(d) + (DIGIT_UNITS[pos] ?? "");
  }
  return out;
}

/** 把非负整数元转成大写（不含「元」）；0 返回「零」。 */
function upperInteger(n: number): string {
  if (n === 0) {
    return "零";
  }
  const groups: number[] = [];
  let rest = n;
  while (rest > 0) {
    groups.push(rest % 10000);
    rest = Math.floor(rest / 10000);
  }
  let out = "";
  let zeroPending = false;
  for (let i = groups.length - 1; i >= 0; i -= 1) {
    const g = groups[i] ?? 0;
    if (g === 0) {
      if (out !== "") {
        zeroPending = true;
      }
      continue;
    }
    // 组间整组为零或本组高位为零时补「零」。
    if (out !== "" && (zeroPending || g < 1000)) {
      out += "零";
    }
    out += upperGroup(g) + (GROUP_UNITS[i] ?? "");
    zeroPending = false;
  }
  return out;
}

/** 把分转成人民币中文大写；非正数按「零元整」处理（服务端校验禁止负数）。 */
export function upperYuan(cents: number): string {
  if (!Number.isFinite(cents) || cents <= 0) {
    return "零元整";
  }
  const whole = Math.trunc(cents);
  const yuan = Math.floor(whole / 100);
  const jiao = Math.floor(whole / 10) % 10;
  const fen = whole % 10;
  let out = upperInteger(yuan) + "元";
  if (jiao === 0 && fen === 0) {
    out += "整";
  } else if (fen === 0) {
    out += DIGITS.charAt(jiao) + "角";
  } else if (jiao === 0) {
    // 元位之后缺角：以「零」占位再读分，如 1.05 → 壹元零伍分。
    out += "零" + DIGITS.charAt(fen) + "分";
  } else {
    out += DIGITS.charAt(jiao) + "角" + DIGITS.charAt(fen) + "分";
  }
  return out;
}

/** 把分格式化为两位小数的元字符串，如 123456 → "1234.56"。 */
export function formatCents(cents: number): string {
  const abs = Math.abs(Math.trunc(cents));
  const sign = cents < 0 ? "-" : "";
  return `${sign}${Math.trunc(abs / 100)}.${String(abs % 100).padStart(2, "0")}`;
}

/**
 * 校验并解析用户输入的元字符串：必须形如 ^\d+(\.\d{1,2})?$，
 * 且金额在 (0, 10 亿元] 内；非法输入返回 null。
 */
export function parseYuanInput(text: string): number | null {
  const trimmed = text.trim();
  if (!/^\d+(\.\d{1,2})?$/.test(trimmed)) {
    return null;
  }
  const [yuanPart, fracPart] = trimmed.split(".");
  const fraction = (fracPart ?? "").padEnd(2, "0");
  const cents = Number(yuanPart ?? "0") * 100 + Number(fraction);
  if (!Number.isSafeInteger(cents) || cents <= 0 || cents > AMOUNT_MAX_CENTS) {
    return null;
  }
  return cents;
}

/** 本地日历日的 YYYY-MM-DD，用作日期输入框默认值。 */
export function todayISO(): string {
  const d = new Date();
  const pad = (n: number): string => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}
