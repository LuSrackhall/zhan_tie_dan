// 粘贴单版式示意（SVG）：新建页右侧「所见即所得」缩略图与模板设置里的版式预览。
//
// 服务端没有「渲染未保存草稿」的接口（也不该为预览草稿开一个写入面），这里
// 用与 internal/pdfgen/simple.go、standard.go 相同的毫米几何在前端画一张纸：
// 预印层（框线、栏名、单位字、签字线、提示）用配置的预印色，录入内容用墨色，
// 值随表单实时变化。几何常量与 Go 侧一一对应，Go 侧版式调整时这里必须同步。
//
// 坐标系：与 Go 侧一致，毫米、原点在纸张左下角、y 轴向上；SVG 的 y 轴向下，
// 这里统一用 yUp() 把 Go 的 y 换算成 SVG 的 y。
//
// 字宽是近似值（中文字面宽 ≈ 字号、数字 ≈ 0.55 倍字号），因此示意图里文字的
// 精确位置与真实 PDF 有零点几毫米的出入；框线、格位、签字线与颜色归属是准确的。

import { upperYuan } from "../money";
import type { FieldDef } from "./api";

/** A4 横版纸张尺寸（mm），与 pdfgen.PageW / PageH 一致。 */
export const PAGE_W = 297;
export const PAGE_H = 210;

/** 预印色默认值，与 config.DefaultPrintColor / pdfgen.InkPreprinted 一致。 */
const DEFAULT_PRE = "#3F7F6E";
/** 动态内容墨色取设计 token --ink（#1C2420），与 PDF 的 InkTyped（纯黑 #000000）不同：
 * 示意偏柔和，纸面以 PDF 为准。 */
const TYPED = "#1C2420";
/** 签名姓名固定浅灰，与 pdfgen.InkSignatureName 一致，不随预印色变化。 */
const SIG_NAME = "#A6A6A6";

const MM_PER_PT = 25.4 / 72;
/** 栏名与签字标签字号（pt），对应 pdfgen 的 labelPt。 */
const LABEL_PT = 11;
/** 窄栏位放不下时栏名可缩到的最小字号（pt），对应 pdfgen 的 labelMinPt。 */
const LABEL_MIN_PT = 7.5;
/** 栏名缩字号每档的步长（pt），对应 pdfgen 的 labelShrinkStep。 */
const LABEL_SHRINK_STEP = 0.25;
/** 动态内容字号（pt），对应 pdfgen 的 typedPt。 */
const TYPED_PT = 11;
/** 动态文本行高（字号倍数），对应 lineMul。 */
const LINE_MUL = 1.6;
const LABEL_MM = LABEL_PT * MM_PER_PT;
const TYPED_MM = TYPED_PT * MM_PER_PT;
/** 字体面基线以上高度与基线以下深度占字号的比例（宋体/黑体的典型值）。 */
const ASCENT_RATIO = 0.88;
const DESCENT_RATIO = 0.12;
const CELL_PAD_X = 2;
const CELL_PAD_Y = 1.6;
const TYPED_GAP = 1.2;
const STACK_GAP = 1.4;
const SIG_GAP = 1.5;
/** 签字栏姓名右侧留给手写签字的宽度（mm），宽栏/默认值，对应 pdfgen sigHandArea。 */
const SIG_HAND_AREA = 25;
/** 窄栏自适应缩减手写区时的下限（mm），对应 pdfgen sigHandAreaMin。 */
const SIG_HAND_AREA_MIN = 10;
/** 姓名区至少要完整放下的 3 字姓名，宽度按 TS 侧近似字宽度量（对应 sigMinName）。 */
const SIG_MIN_NAME = "张三丰";
/** 姓名区恰好放下 3 字姓名时的极小余量（mm），对应 pdfgen sigNameFitSlack。 */
const SIG_NAME_FIT_SLACK = 0.01;
const SIG_LINE_DROP = 1;
/** 签名姓名基线在签字线上方的高度（mm）。 */
const SIG_NAME_LIFT = 0.9;
/** 签名姓名左对齐相对签字线起点的缩进（mm）。 */
const SIG_NAME_INDENT = 2;
/** 签名姓名可用宽度 = 线宽 − 手写区 − 4mm（两侧留白）。 */
const SIG_NAME_PAD = 4;
/** 标准版大写格：数字与单位之间的间距（mm）；单位字左缘固定在格内锚点。 */
const AMOUNT_UNIT_GAP = 1.0;
const DATE_SLOT_GAP = 1;
const COUNT_SLOT = 9;
/** 日期标签位宽度（mm），对应 simpleDateLabelMaxW / standardDateLabelMaxW。 */
const DATE_LABEL_MAX_W = 36;

const HEAVY = 0.35;
const LIGHT = 0.26;

export interface SketchValues {
  summary?: string;
  handler?: string;
  witness?: string;
  payee?: string;
  amountCents?: number | null;
  date?: string;
  attachments?: number | null;
}

/** 四边边距（mm）：表格外框（版心）距纸张四边的距离；与 template.Margins 一致。 */
export interface Margins {
  left: number;
  right: number;
  top: number;
  bottom: number;
}

/** 简明版默认边距，与 Go template.DefaultMargins（simple）一致：现状几何。 */
export const SIMPLE_DEFAULT_MARGINS: Margins = { left: 12, right: 12, top: 30, bottom: 26 };
/** 标准版默认边距，与 Go template.DefaultMargins（standard）一致：现状几何。 */
export const STANDARD_DEFAULT_MARGINS: Margins = { left: 12, right: 12, top: 36, bottom: 26 };

export interface SketchLabels {
  date: string;
  summary: string;
  amount: string;
  handler: string;
  attachments: string;
  witness: string;
  payee: string;
}

interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}

interface Attrs {
  [name: string]: string | number;
}

function rect(x: number, y: number, w: number, h: number): Rect {
  return { x, y, w, h };
}
function top(r: Rect): number {
  return r.y + r.h;
}
function right(r: Rect): number {
  return r.x + r.w;
}
function centerX(r: Rect): number {
  return r.x + r.w / 2;
}
function centerY(r: Rect): number {
  return r.y + r.h / 2;
}

function escape(text: string): string {
  return text.replace(/[&<>"]/g, (c) => `&#${c.charCodeAt(0)};`);
}

function renderAttrs(attrs: Attrs): string {
  return Object.entries(attrs)
    .map(([name, value]) => `${name}="${escape(String(value))}"`)
    .join(" ");
}

class Svg {
  private readonly parts: string[] = [];

  constructor(private readonly ink: string) {}

  private add(tag: string, attrs: Attrs): void {
    this.parts.push(`<${tag} ${renderAttrs(attrs)}/>`);
  }

  private text(text: string, attrs: Attrs): void {
    this.parts.push(`<text ${renderAttrs(attrs)}>${escape(text)}</text>`);
  }

  line(x1: number, y1: number, x2: number, y2: number, width: number): void {
    this.add("line", { x1, y1: yUp(y1), x2, y2: yUp(y2), stroke: this.ink, "stroke-width": width });
  }

  frame(r: Rect, width: number): void {
    this.add("rect", {
      x: r.x,
      y: yUp(top(r)),
      width: r.w,
      height: r.h,
      fill: "none",
      stroke: this.ink,
      "stroke-width": width,
    });
  }

  /** 预印文字；x 为左端、右端（end）或中心（center）。 */
  pre(
    text: string,
    x: number,
    baseline: number,
    opts: { center?: boolean; end?: boolean; size?: number; spacing?: number } = {},
  ): void {
    const attrs: Attrs = { x, y: yUp(baseline), "font-size": opts.size ?? LABEL_MM, fill: this.ink };
    if (opts.center) {
      attrs["text-anchor"] = "middle";
    } else if (opts.end) {
      attrs["text-anchor"] = "end";
    }
    if (opts.spacing !== undefined && opts.spacing !== 0) {
      attrs["letter-spacing"] = opts.spacing;
    }
    this.text(text, attrs);
  }

  /** 动态内容（墨色）。 */
  typed(
    text: string,
    x: number,
    baseline: number,
    opts: { center?: boolean; end?: boolean; size?: number } = {},
  ): void {
    const attrs: Attrs = { x, y: yUp(baseline), "font-size": opts.size ?? TYPED_MM, fill: TYPED };
    if (opts.center) {
      attrs["text-anchor"] = "middle";
    } else if (opts.end) {
      attrs["text-anchor"] = "end";
    }
    this.text(text, attrs);
  }

  /** 签名姓名（固定浅灰，不随预印色变化）。 */
  sig(text: string, x: number, baseline: number, opts: { size?: number } = {}): void {
    const attrs: Attrs = { x, y: yUp(baseline), "font-size": opts.size ?? TYPED_MM, fill: SIG_NAME };
    this.text(text, attrs);
  }

  /** 动态黑色「⊗」：圆 + 两条对角线，对应 pdfgen 的带圈叉向量绘制。 */
  circledCross(cx: number, cy: number, radius: number, width: number): void {
    this.add("circle", { cx, cy: yUp(cy), r: radius, fill: "none", stroke: TYPED, "stroke-width": width });
    const d = radius / Math.SQRT2;
    for (const [x1, y1, x2, y2] of [
      [cx - d, cy - d, cx + d, cy + d],
      [cx - d, cy + d, cx + d, cy - d],
    ] as const) {
      this.add("line", { x1, y1: yUp(y1), x2, y2: yUp(y2), stroke: TYPED, "stroke-width": width });
    }
  }

  toString(): string {
    return this.parts.join("");
  }
}

/** Go 侧坐标（原点左下、y 向上）换算为 SVG 坐标（原点左上、y 向下）。 */
function yUp(y: number): number {
  return Math.round((PAGE_H - y) * 1000) / 1000;
}

/** 让 size 字号的文字在 r 里垂直居中的基线，对应 centerBaseline。 */
function centerBaseline(r: Rect, size = LABEL_MM): number {
  return centerY(r) - ((ASCENT_RATIO - DESCENT_RATIO) * size) / 2;
}

/**
 * sizes 自上而下在 r 里整体垂直居中时各自的基线，对应 stackBaselines。
 * 近似：Go 侧用真实字体度量，这里用字号比例。
 */
function stackBaselines(r: Rect, ...sizes: number[]): number[] {
  let h = -STACK_GAP;
  for (const size of sizes) {
    h += (ASCENT_RATIO + DESCENT_RATIO) * size + STACK_GAP;
  }
  let baseline = centerY(r) + h / 2;
  const out: number[] = [];
  for (const size of sizes) {
    baseline -= ASCENT_RATIO * size;
    out.push(baseline);
    baseline -= DESCENT_RATIO * size + STACK_GAP;
  }
  return out;
}

/** 排版宽度：逐字宽度之和，字距只计入字符之间（对应 spacedWidth）。 */
function textWidth(text: string, size: number, spacing = 0): number {
  let w = 0;
  for (const ch of text) {
    w += (ch.codePointAt(0) ?? 0) > 0x2e7f ? size : size * 0.55;
  }
  const n = [...text].length;
  return spacing !== 0 && n > 1 ? w + spacing * (n - 1) : w;
}

/** 单行裁到 maxW 以内：超宽时逐字回退并补省略号；连一个字都放不下返回空串。 */
function fitLine(text: string, maxW: number, size: number, spacing = 0): string {
  if (text === "" || maxW <= 0) {
    return "";
  }
  if (textWidth(text, size, spacing) <= maxW) {
    return text;
  }
  const ellipsis = "…";
  let out = text;
  while (out !== "" && textWidth(out + ellipsis, size, spacing) > maxW) {
    out = [...out].slice(0, -1).join("");
  }
  return out === "" ? "" : out + ellipsis;
}

/** 按字折行（保留显式换行）；返回的行都不超过 maxW。 */
function wrapText(text: string, maxW: number, size: number): string[] {
  const lines: string[] = [];
  for (const para of text.replace(/\r\n/g, "\n").split("\n")) {
    let cur = "";
    let curW = 0;
    for (const ch of para) {
      const w = textWidth(ch, size);
      if (cur !== "" && curW + w > maxW) {
        lines.push(cur);
        cur = "";
        curW = 0;
      }
      cur += ch;
      curW += w;
    }
    lines.push(cur);
  }
  while (lines.length > 0 && lines[lines.length - 1] === "") {
    lines.pop();
  }
  return lines;
}

/** 折行结果裁到 maxLines 行；被截断时末行回退并补省略号。返回是否发生了截断。 */
function clipLines(lines: string[], maxLines: number, maxW: number, size: number): { lines: string[]; clipped: boolean } {
  if (lines.length <= maxLines) {
    return { lines, clipped: false };
  }
  const clipped = lines.slice(0, maxLines);
  clipped[maxLines - 1] = fitLine(clipped[maxLines - 1] + "…", maxW, size);
  return { lines: clipped, clipped: true };
}

/** 在 r 里自上而下印动态文本块（对应 drawTypedBlock）；返回是否发生了截断。 */
function drawTypedBlock(svg: Svg, text: string, r: Rect): boolean {
  const trimmed = text.trim();
  if (trimmed === "") {
    return false;
  }
  const lineH = TYPED_MM * LINE_MUL;
  const maxLines = Math.max(0, Math.floor((r.h - 2 * CELL_PAD_Y) / lineH + 1e-9));
  if (maxLines < 1) {
    return false;
  }
  const inner = r.w - 2 * CELL_PAD_X;
  const wrapped = wrapText(trimmed, inner, TYPED_MM);
  const { lines, clipped } = clipLines(wrapped, maxLines, inner, TYPED_MM);
  let baseline = top(r) - CELL_PAD_Y - ASCENT_RATIO * TYPED_MM;
  for (const line of lines) {
    if (line !== "") {
      svg.typed(line, r.x + CELL_PAD_X, baseline);
    }
    baseline -= lineH;
  }
  return clipped;
}

/**
 * 签字栏（对应 drawSignature）：预印色「标签：」→ 签字线紧跟标签延伸到栏位右缘；
 * 姓名固定浅灰印在线上方、线起点 +2mm，右侧留签名手写区（宽栏 ≥25mm，窄栏按
 * 可用宽缩减到 ≥10mm、优先放得下 3 字姓名，与 pdfgen.signatureHandArea 同规则），
 * 超出截断省略号。
 */
function drawSignature(svg: Svg, x: number, baseline: number, w: number, label: string, name: string): void {
  const end = x + w;
  const labelText = `${label}：`;
  svg.pre(labelText, x, baseline);
  const lineStart = x + textWidth(labelText, LABEL_MM) + SIG_GAP;
  const lineY = baseline - SIG_LINE_DROP;
  svg.line(lineStart, lineY, end, lineY, LIGHT);
  const avail = end - lineStart;
  const handArea = Math.min(
    SIG_HAND_AREA,
    Math.max(SIG_HAND_AREA_MIN, avail - SIG_NAME_PAD - textWidth(SIG_MIN_NAME, TYPED_MM) - SIG_NAME_FIT_SLACK),
  );
  const fitted = fitLine(name, avail - handArea - SIG_NAME_PAD, TYPED_MM);
  if (fitted !== "") {
    svg.sig(fitted, lineStart + SIG_NAME_INDENT, lineY + SIG_NAME_LIFT);
  }
}

/** 右对齐「标签 N 单位」：标签与单位预印绿，数字墨色并居中于固定格位。 */
function drawAttachmentCount(
  svg: Svg,
  rightX: number,
  baseline: number,
  label: string,
  unit: string,
  n: number | null | undefined,
): void {
  const text = n === null || n === undefined ? "" : String(n);
  const slot = Math.max(COUNT_SLOT, textWidth(text, TYPED_MM));
  const unitX = rightX - textWidth(unit, LABEL_MM);
  const numX = unitX - SIG_GAP - slot;
  svg.pre(label, numX - SIG_GAP - textWidth(label, LABEL_MM), baseline);
  if (text !== "") {
    svg.typed(text, numX + slot / 2, baseline, { center: true });
  }
  svg.pre(unit, unitX, baseline);
}

const DATE_SLOTS: { unit: string; slot: number }[] = [
  { unit: "年", slot: 13 },
  { unit: "月", slot: 9 },
  { unit: "日", slot: 9 },
];

/** 「年 月 日」式日期：单位字预印绿，数字墨色、右对齐贴近单位字。 */
function drawDateSlots(svg: Svg, x: number, baseline: number, date: string | undefined): void {
  const parts = (date ?? "").split("-");
  const texts = [parts[0] ?? "", parts[1] ?? "", parts[2] ?? ""];
  DATE_SLOTS.forEach((s, i) => {
    const value = texts[i] ?? "";
    if (value !== "") {
      svg.typed(String(Number(value)), x + s.slot - DATE_SLOT_GAP, baseline, { end: true });
    }
    x += s.slot;
    svg.pre(s.unit, x, baseline);
    x += textWidth(s.unit, LABEL_MM);
  });
}

/**
 * 日期行的预印绿标签「<标签>：」。end 为 true 时 x 是标签右端（标签紧贴它右侧
 * 的日期空位），否则 x 是左端。标签过长时截断为省略号且不越出 maxW，日期空位
 * 不被挤动（对应 pdfgen.drawDateLabel）。
 */
function drawDateLabel(svg: Svg, label: string, x: number, baseline: number, maxW: number, end: boolean): void {
  svg.pre(fitLine(`${label}：`, maxW, LABEL_MM), x, baseline, end ? { end: true } : {});
}

/**
 * 日期行上的「<收款方标签>：<值>」：预印色标签 + 墨色值，同一基线左对齐；
 * 值空只印标签，超宽用 fitLine 截断（对应 pdfgen.drawPayeeLine）。
 */
function drawPayeeLine(svg: Svg, x: number, baseline: number, maxW: number, label: string, value: string): void {
  const labelText = fitLine(`${label}：`, maxW, LABEL_MM);
  svg.pre(labelText, x, baseline);
  const w = textWidth(labelText, LABEL_MM);
  if (w >= maxW) {
    return;
  }
  const text = value.trim();
  if (text === "") {
    return;
  }
  svg.typed(fitLine(text, maxW - w, TYPED_MM), x + w, baseline);
}

function dateSlotsWidth(): number {
  return DATE_SLOTS.reduce((sum, s) => sum + s.slot + textWidth(s.unit, LABEL_MM), 0);
}

function formatAmount(cents: number): string {
  const abs = Math.abs(Math.trunc(cents));
  return `${cents < 0 ? "-" : ""}${Math.trunc(abs / 100)}.${String(abs % 100).padStart(2, "0")}`;
}

/**
 * 单元格里的预印栏名：水平居中；垂直方向默认取格中心基线，传入 baseline 时
 * 用传入的基线（例如合计金额格里与金额行叠放的上排基线）。放不下时依次降级，
 * 与 pdfgen.drawCellLabel 同一规则：带字距放不下先去字距；LABEL_PT 仍放不下
 * 就逐档缩小字号（每档 LABEL_SHRINK_STEP，最小 LABEL_MIN_PT）；缩到下限仍放不下
 * 才截断为省略号。缩小后的字号只影响这一条标签，基线保持传入值不变。
 */
function drawCellLabel(svg: Svg, text: string, r: Rect, spacing: number, baseline = centerBaseline(r)): void {
  const maxW = r.w - 2 * CELL_PAD_X;
  const ls = textWidth(text, LABEL_MM, spacing) > maxW ? 0 : spacing;
  let size = LABEL_MM;
  while (size > LABEL_MIN_PT * MM_PER_PT && textWidth(text, size, ls) > maxW) {
    size = Math.max(LABEL_MIN_PT * MM_PER_PT, size - LABEL_SHRINK_STEP * MM_PER_PT);
  }
  svg.pre(fitLine(text, maxW, size, ls), centerX(r), baseline, { center: true, spacing: ls, size });
}

function drawTitle(svg: Svg, centerX: number, baseline: number): void {
  svg.pre("原始凭证粘贴单", centerX, baseline, {
    center: true,
    size: 20 * MM_PER_PT,
    spacing: 3,
  });
}

// ---------- 简明版：simple-a4-hw / simple-a4-rb（与 simple.go 的常量一一对应） ----------

const SIMPLE = {
  sideW: 62,
  feeW: 32,
  headH: 9,
  dataH: 28,
  labelH: 13,
  upperH: 14,
  upperPad: 3,
  titleOffset: 12,
  dateGap: 5.5,
  hintPt: 14,
  hintSubPt: 9,
  signGapY: 9,
  // sigW 是默认/宽表格下每个签字栏的宽度上限；窄表格按可用宽自适应缩小，
  // 右侧为「附单据 N 张」附件数块预留 attachmentReserve（50mm：默认标签约
  // 27.5mm，最长 8 字标签覆盖约 47mm），与 pdfgen.simpleAttachmentReserve 一致。
  sigW: 84,
  sigGapX: 10,
  attachmentReserve: 50,
};

function drawSimple(
  svg: Svg,
  labels: SketchLabels,
  v: SketchValues,
  unit: string,
  hasWitness: boolean,
  hasPayee: boolean,
  m: Margins,
): boolean {
  const c = SIMPLE;
  const form = rect(m.left, m.bottom, PAGE_W - m.left - m.right, PAGE_H - m.top - m.bottom);
  const sideX = right(form) - c.sideW;
  const amountX = sideX + c.feeW;
  const headY = top(form) - c.headH;
  const dataY = headY - c.dataH;
  // 简明版没有「合计」行：领导审批紧贴数据格，腾出的高度由下方留白吸收。
  const approvalY = dataY - c.labelH;
  const paste = rect(form.x, form.y + c.upperH, sideX - form.x, form.h - c.upperH);
  const upper = rect(form.x, form.y, sideX - form.x, c.upperH);
  const feeHead = rect(sideX, headY, c.feeW, c.headH);
  const amountHead = rect(amountX, headY, right(form) - amountX, c.headH);
  const fee = rect(sideX, dataY, c.feeW, c.dataH);
  const amount = rect(amountX, dataY, right(form) - amountX, c.dataH);
  const approval = rect(sideX, approvalY, c.sideW, c.labelH);

  svg.frame(form, HEAVY);
  svg.line(sideX, form.y, sideX, top(form), HEAVY);
  svg.line(form.x, paste.y, sideX, paste.y, HEAVY);
  svg.line(sideX, feeHead.y, right(form), feeHead.y, LIGHT);
  svg.line(sideX, fee.y, right(form), fee.y, LIGHT);
  svg.line(sideX, approval.y, right(form), approval.y, LIGHT);
  svg.line(amount.x, fee.y, amount.x, top(form), LIGHT);

  drawTitle(svg, centerX(form), top(form) + c.titleOffset);
  // 日期空位右对齐于表格右缘；标签右对齐印在空位左侧（对应 simpleHeader）。
  const dateBaseline = top(form) + c.dateGap;
  const slotsX = right(form) - dateSlotsWidth();
  drawDateLabel(svg, labels.date, slotsX - SIG_GAP, dateBaseline, DATE_LABEL_MAX_W, true);
  drawDateSlots(svg, slotsX, dateBaseline, v.date);
  if (hasPayee) {
    const titleW = textWidth("原始凭证粘贴单", 20 * MM_PER_PT, 3);
    drawPayeeLine(svg, form.x, dateBaseline, centerX(form) - titleW / 2 - SIG_GAP - form.x, labels.payee, v.payee ?? "");
  }

  // 粘贴区提示：两行整体在粘贴区居中（对应 stackBaselines）。
  const [hintBaseline = centerY(paste), subBaseline = centerY(paste)] = stackBaselines(
    paste,
    c.hintPt * MM_PER_PT,
    c.hintSubPt * MM_PER_PT,
  );
  svg.pre("原始凭证粘贴处", centerX(paste), hintBaseline, {
    center: true,
    size: c.hintPt * MM_PER_PT,
    spacing: 2,
  });
  svg.pre("发票、收据等按顺序从左至右粘贴", centerX(paste), subBaseline, {
    center: true,
    size: c.hintSubPt * MM_PER_PT,
  });

  drawCellLabel(svg, labels.summary, feeHead, 0.6);
  drawCellLabel(svg, labels.amount, amountHead, 0.6);
  const truncated = drawTypedBlock(svg, v.summary ?? "", fee);
  if (v.amountCents !== null && v.amountCents !== undefined) {
    const text = fitLine(formatAmount(v.amountCents), amount.w - 2 * CELL_PAD_X, TYPED_MM);
    svg.typed(text, centerX(amount), centerBaseline(amount, TYPED_MM), { center: true });
  }
  drawCellLabel(svg, "领导审批", approval, 1.0);

  const upperBaseline = centerBaseline(upper);
  let x = upper.x + c.upperPad;
  const upperLabel = "合计人民币（大写）";
  svg.pre(upperLabel, x, upperBaseline, { spacing: 0.5 });
  x += textWidth(upperLabel, LABEL_MM, 0.5) + TYPED_GAP;
  if (v.amountCents !== null && v.amountCents !== undefined) {
    svg.typed(fitLine(upperYuan(v.amountCents), right(upper) - c.upperPad - x, TYPED_MM), x, upperBaseline);
  }

  const signBaseline = form.y - c.signGapY;
  // 签字栏宽随表格宽自适应：默认边距（form.w=273）下仍为 84mm。
  const sigW = Math.min(c.sigW, Math.max(0, (form.w - c.attachmentReserve - c.sigGapX) / 2));
  drawSignature(svg, form.x, signBaseline, sigW, labels.handler, v.handler ?? "");
  if (hasWitness) {
    drawSignature(svg, form.x + sigW + c.sigGapX, signBaseline, sigW, labels.witness, v.witness ?? "");
  }
  drawAttachmentCount(svg, right(form), signBaseline, labels.attachments, unit, v.attachments);
  return truncated;
}

// ---------- 标准版：standard-a4-hw / standard-a4-rb（与 standard.go 的常量一一对应） ----------

const STANDARD = {
  labelW: 30,
  totalW: 62,
  reasonH: 16,
  amountH: 20,
  unitPt: 12,
  digitPt: 12,
  titleOffset: 20.5,
  subOffset: 13.5,
  subPt: 8,
  dateGap: 6.5,
  signGapY: 9,
  // 与 Go standardPayeeGapFromDate 同为 16mm：标准版收款方离开日期、位于日期行中部。
  payeeGapFromDate: 16,
};

const CELL_UNITS = ["亿", "仟", "佰", "拾", "万", "仟", "佰", "拾", "元", "角", "分"];
const DIGITS = ["零", "壹", "贰", "叁", "肆", "伍", "陆", "柒", "捌", "玖"];
const CELL_DIVISORS = [100_000_000, 10_000_000, 1_000_000, 100_000, 10_000, 1_000, 100, 10, 1];

/** 与 rmb.Cells 同规则：把金额映射到 11 个单位格，空串表示该格留空。 */
function amountCells(cents: number): string[] {
  const cells: string[] = Array.from({ length: 11 }, () => "");
  const digit = (n: number): string => DIGITS[n] ?? "";
  if (cents <= 0) {
    cells[8] = digit(0);
    return cells;
  }
  const yuan = Math.trunc(cents / 100);
  const jiao = Math.trunc(cents / 10) % 10;
  const fen = cents % 10;
  if (yuan === 0) {
    cells[8] = digit(0);
  } else {
    let seen = false;
    let zeroPending = false;
    for (let i = 0; i < CELL_DIVISORS.length; i += 1) {
      const d = Math.trunc(yuan / (CELL_DIVISORS[i] ?? 1)) % 10;
      if (d === 0) {
        if (seen) {
          zeroPending = true;
        }
        continue;
      }
      if (zeroPending) {
        cells[i - 1] = digit(0);
        zeroPending = false;
      }
      cells[i] = digit(d);
      seen = true;
    }
  }
  if (jiao === 0 && fen === 0) {
    // 整元：角分格留空。
  } else if (fen === 0) {
    cells[9] = digit(jiao);
  } else if (jiao === 0) {
    cells[9] = digit(0);
    cells[10] = digit(fen);
  } else {
    cells[9] = digit(jiao);
    cells[10] = digit(fen);
  }
  return cells;
}

function drawStandard(
  svg: Svg,
  labels: SketchLabels,
  v: SketchValues,
  unit: string,
  hasWitness: boolean,
  hasPayee: boolean,
  m: Margins,
): boolean {
  const c = STANDARD;
  const form = rect(m.left, m.bottom, PAGE_W - m.left - m.right, PAGE_H - m.top - m.bottom);
  const reasonY = form.y + c.amountH;
  const pasteY = reasonY + c.reasonH;
  const cellsX = form.x + c.labelW;
  const totalX = right(form) - c.totalW;
  const cellW = (totalX - cellsX) / CELL_UNITS.length;
  const paste = rect(form.x, pasteY, form.w, top(form) - pasteY);
  const reasonLabel = rect(form.x, reasonY, c.labelW, c.reasonH);
  const reasonText = rect(cellsX, reasonY, right(form) - cellsX, c.reasonH);
  const amountLabel = rect(form.x, form.y, c.labelW, c.amountH);
  const total = rect(totalX, form.y, c.totalW, c.amountH);
  const dateBaseline = top(form) + c.dateGap;
  const signBaseline = form.y - c.signGapY;

  svg.frame(form, HEAVY);
  svg.line(form.x, paste.y, right(form), paste.y, HEAVY);
  svg.line(form.x, reasonLabel.y, right(form), reasonLabel.y, LIGHT);
  svg.line(right(reasonLabel), reasonLabel.y, right(reasonLabel), paste.y, LIGHT);
  svg.line(right(amountLabel), form.y, right(amountLabel), reasonLabel.y, LIGHT);
  svg.line(total.x, form.y, total.x, reasonLabel.y, LIGHT);

  drawTitle(svg, centerX(form), top(form) + c.titleOffset);
  svg.pre("PASTE THE ORIGINAL RECEIPT", centerX(form), top(form) + c.subOffset, {
    center: true,
    size: c.subPt * MM_PER_PT,
    spacing: 0.5,
  });
  const dateLabel = fitLine(`${labels.date}：`, DATE_LABEL_MAX_W, LABEL_MM);
  svg.pre(dateLabel, form.x, dateBaseline);
  const dateSlotsX = form.x + textWidth(dateLabel, LABEL_MM) + SIG_GAP;
  drawDateSlots(svg, dateSlotsX, dateBaseline, v.date);
  drawAttachmentCount(svg, right(form), dateBaseline, labels.attachments, unit, v.attachments);
  if (hasPayee) {
    const attText = v.attachments === null || v.attachments === undefined ? "" : String(v.attachments);
    const attSlot = Math.max(COUNT_SLOT, textWidth(attText, LABEL_MM));
    const attW = textWidth(labels.attachments, LABEL_MM) + SIG_GAP + attSlot + SIG_GAP + textWidth(unit, LABEL_MM);
    const payeeX = dateSlotsX + dateSlotsWidth() + SIG_GAP + c.payeeGapFromDate;
    drawPayeeLine(svg, payeeX, dateBaseline, right(form) - attW - SIG_GAP - payeeX, labels.payee, v.payee ?? "");
  }

  drawCellLabel(svg, labels.summary, reasonLabel, 1.0);
  const truncated = drawTypedBlock(svg, v.summary ?? "", reasonText);

  drawCellLabel(svg, "金额（大写）", amountLabel, 0);
  const unitSize = c.unitPt * MM_PER_PT;
  const digitSize = c.digitPt * MM_PER_PT;
  const digitSlotW = textWidth("壹", digitSize);
  const hasAmount = v.amountCents !== null && v.amountCents !== undefined;
  const chars = hasAmount
    ? amountCells(v.amountCents as number)
    : Array.from({ length: CELL_UNITS.length }, () => "");
  // firstIdx 是第一个非空字符的下标（「零」也算非空）：它之前的高位格打 ⊗。
  const firstIdx = chars.findIndex((ch) => ch !== "");
  const crossRadius = (digitSize * 0.75) / 2;
  CELL_UNITS.forEach((u, i) => {
    const cell = rect(cellsX + i * cellW, form.y, cellW, c.amountH);
    // 横向：单位字左缘固定在格内锚点（格中心 + (数字槽宽 + 间距)/2），
    // 黑色数字右对齐至单位左侧、同一基线（对应 standard.go）。
    const baseline = centerBaseline(cell, Math.max(digitSize, unitSize));
    const unitX = centerX(cell) + (digitSlotW + AMOUNT_UNIT_GAP) / 2;
    svg.pre(u, unitX, baseline, { size: unitSize });
    if (!hasAmount) {
      return; // 旧数据：数字格全部留空，只印单位
    }
    // 财务规范：最高有效位之前的不涉及高位打 ⊗，涉及范围内空格补「零」。
    if (firstIdx >= 0 && i < firstIdx) {
      svg.circledCross(unitX - AMOUNT_UNIT_GAP - digitSlotW / 2, centerY(cell), crossRadius, 0.25);
      return;
    }
    const char = chars[i] === "" ? "零" : (chars[i] ?? "零");
    svg.typed(char, unitX - AMOUNT_UNIT_GAP - textWidth(char, digitSize), baseline, { size: digitSize });
  });

  const [totalLabelBaseline = centerY(total), totalAmountBaseline = centerY(total)] = stackBaselines(
    total,
    LABEL_MM,
    LABEL_MM,
  );
  // 栏名在上、金额行在下，两行整体在格内居中（对应 standard.go 的 stackBaselines）。
  drawCellLabel(svg, labels.amount, total, 0.6, totalLabelBaseline);
  const text = v.amountCents === null || v.amountCents === undefined ? "" : formatAmount(v.amountCents);
  const slot = Math.max(COUNT_SLOT, textWidth(text, LABEL_MM));
  const yenW = textWidth("￥", LABEL_MM);
  const yuanW = textWidth("元", LABEL_MM);
  const numX = centerX(total) - (yenW + SIG_GAP + slot + SIG_GAP + yuanW) / 2 + yenW + SIG_GAP;
  svg.pre("￥", numX - SIG_GAP - yenW, totalAmountBaseline);
  if (text !== "") {
    svg.typed(text, numX, totalAmountBaseline);
  }
  svg.pre("元", numX + slot + SIG_GAP, totalAmountBaseline);

  // 签字区：rb = 报销人、复核、批准（3 栏）；hw = 经办人、证明人、复核、批准（4 栏等宽）。
  const cols = hasWitness ? 4 : 3;
  const colW = form.w / cols;
  drawSignature(svg, form.x, signBaseline, colW, labels.handler, v.handler ?? "");
  let col = 1;
  if (hasWitness) {
    drawSignature(svg, form.x + col * colW, signBaseline, colW, labels.witness, v.witness ?? "");
    col += 1;
  }
  drawSignature(svg, form.x + col * colW, signBaseline, colW, "复核", "");
  drawSignature(svg, form.x + (col + 1) * colW, signBaseline, colW, "批准", "");
  return truncated;
}

export interface SketchResult {
  /** SVG 片段（<svg> 内部内容），坐标系为毫米、viewBox 0 0 297 210。 */
  svg: string;
  /** 摘要超出纸面格位被截断（提示用户）。 */
  truncated: boolean;
}

/**
 * 画出某模板的整页示意。fields 是该模板的字段定义（标签已应用覆盖）；
 * values 为空时对应位置留白，与服务端「缺值留白」一致。color 是预印色
 * （#RRGGBB），缺省用默认绿兜底。margins 是该模板的四边边距（mm），
 * 缺省用对应版式的默认边距（现状几何）。
 */
export function renderSlipSketch(
  templateId: string,
  fields: FieldDef[],
  values: SketchValues,
  color: string = DEFAULT_PRE,
  margins?: Margins,
): SketchResult {
  const labelOf = (key: string, fallback: string): string =>
    fields.find((f) => f.key === key)?.label ?? fallback;
  const labels: SketchLabels = {
    date: labelOf("date", "日期"),
    summary: labelOf("summary", "摘要"),
    amount: labelOf("amount", "金额"),
    handler: labelOf("handler", "经办人"),
    attachments: labelOf("attachments", "附件"),
    witness: labelOf("witness", "证明人"),
    payee: labelOf("payee", "收款方"),
  };
  const unit = fields.find((f) => f.key === "attachments")?.unit ?? "张";
  // hw / rb 变体由模板字段决定：有 witness 字段即「经办人+证明人」。
  const hasWitness = fields.some((f) => f.key === "witness");
  const hasPayee = fields.some((f) => f.key === "payee");

  const standard = templateId.startsWith("standard-a4-");
  const m = margins ?? (standard ? STANDARD_DEFAULT_MARGINS : SIMPLE_DEFAULT_MARGINS);
  const svg = new Svg(color);
  const truncated = standard
    ? drawStandard(svg, labels, values, unit, hasWitness, hasPayee, m)
    : drawSimple(svg, labels, values, unit, hasWitness, hasPayee, m);
  return { svg: svg.toString(), truncated };
}
