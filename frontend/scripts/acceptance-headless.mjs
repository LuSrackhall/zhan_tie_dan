#!/usr/bin/env node
/**
 * 三端业务验收（CI acceptance 矩阵与本地发版前验收同一脚本）。
 *
 * 在真实 -headless 服务 + go:embed 打包产物上走完整业务路径，每一步记录
 * 判定、过程截图与相对录像起点的开始时间，结束后生成：
 *
 *   业务验收报告.html    自包含报告（截图 base64 内嵌，录像同目录相对引用）
 *   验收过程录像.webm    桌面端完整操作过程（Playwright recordVideo）
 *   手机侧录像.webm      手机页面（/m）的独立录像
 *   示例粘贴单.pdf       服务真实生成的示例 PDF（含金额大写与当前样式）
 *   粘贴单使用教程.html  面向最终用户的三段式教程（不含测试元信息）
 *
 * 步骤（与产品需求逐项对应）：
 *   准备：产物静态检查（dist 全部 JS 的 static{ 计数为 0）
 *   1 启动与首页
 *   2 新建粘贴单（金额/日期输入 + 大写自动生成断言）
 *   3 模板切换（simple-a4-hw / standard-a4-rb / standard-a4-hw / simple-a4-rb，
 *     经服务端设置接口确认；逐模板断言字段与签字栏差异）
 *   4 /app 预览（pdf.js canvas 非白）
 *   5 预印颜色（PUT #8A5A2B → GET 确认 → 预览 PDF 采样预印框线像素接近新色且
 *     黑色文字仍在 → 恢复 #3F7F6E 并确认）
 *   6 resize 与返回重进复渲染
 *   7 版本号、全屏布局与导航结构（.app-version 非空；.app-nav 恰 3 页签；
 *     列表页工具栏含新建粘贴单与手机填单并可返回；列表行常驻 .row-chevron；
 *     .list-table-head 表头 7 列；.list-search 输入单号后仅剩该行；金额排序后
 *     首行金额最大；1100×800 / 1150×800 / 1180×800 下 .list-table 无水平溢出、
 *     行操作区不压住 .preview-pane（若可见）、「打开」按钮可见可点；
 *     1200×800 / 1280×800 / 1440×900 下表格完整放下、行操作区不超出 .list-main；
 *     1920×1080 / 2560×1440 下 .app-main 铺满）
 *   8 旧 API 全集合删除模拟（page + worker realm，含 workerChunkServed 断言）
 *   9 /m 手机页建单与预览（无模板选择控件；建单跟随当前模板；桌面列表
 *     不切页、不操作桌面即在 10s 内自动出现该新行）
 *   10 /m 手机页跟随模板变更（再填一张按新模板重建；提交失败自动重载并保留
 *     已填公共字段；未声明的 extra key 不落库）
 *   11 摘要空白口径（桌面/手机「有效 5 字」并禁用提交，服务端 400）
 *   12 摘要长度上限同源（接口下发上下限；两端计数；服务端上限/上限+1 边界）
 *   13 姓名长度口径（手机端含内部空格的超限姓名本地拦截且不发 POST；服务端 400）
 *   14 保存示例 PDF（%PDF- 魔数 + 服务端金额大写核对）
 *   15 数据安全（页面概况与 /api/data/info 一致；导出 zip 魔数与条目结构；
 *      损坏备份导入 400 invalid_backup）
 *   16 网络设置与端口风险提示（/api/app/info 端口字段；数据安全页 .network-settings
 *      的端口与来源显示；env 覆盖时输入/保存禁用；手机填单页 .poster-port 与
 *      「修改端口」；二维码 200；修改端口确认文案存在于构建产物）
 *   17 模板设置空白模板预览（模板设置页 8 张模板卡都有「预览」按钮 .template-card-preview；
 *      点开 .template-preview-dialog：模板名 +「空白模板（未填数据）」+ 大尺寸空白版式；
 *      关闭按钮 / Esc / 点遮罩可关且不改当前模板；标签覆盖与预印色后重开按最新显示）
 *   18 同字段模板样式切换（API：simple-a4-hw → standard-a4-hw 200 且字段值/extra 不变、
 *      切回成功、standard-a4-rb 409 incompatible_template、作废单 409 not_active；
 *      UI：有效单行 .row-switch-btn → .switch-style-dialog（当前→目标模板名 + 字段内容不变），
 *      取消/Esc/点遮罩无改动，确认后行 .template-tag 换新、成功提示、右侧预览 PDF 重新渲染；
 *      作废单行无 .row-switch-btn；防回归：对选中单计数 GET /api/slips/{id}/pdf，
 *      派发 window focus 触发列表刷新（单据未变）后 PDF 请求数不增，切换模板后必须重取）
 *   19 每模板四边边距（API：GET /api/settings/template 的 margins/default_margins/margin_limits；
 *      PUT /api/settings/template-margins 合法 200 生效且其它模板独立、越界 400 invalid_margins
 *      中文原因、未知模板 400 invalid_template；UI：模板设置页 .margin-row 4 个输入、
 *      卡片/空白预览 sketch 外框随边距变化、越界禁用保存、恢复默认回到 {12,12,30,26}、
 *      保存合法值生效、新建表单示意同步）
 *   20 云端跳转二维码（GET /api/settings/network 的 cloud_redirect 默认 false；PUT cloud_redirect
 *      true → cloud_redirect_url=https://<worker>/r/<token>，X-Mobile-URL 为该 URL、
 *      X-Mobile-URLs 首位该 URL 且含 IP 候选；数据安全页与手机填单页有 .cloud-redirect-toggle
 *      开关；关 → 回到原 IP URL）
 *
 * 页面异常（pageerror）并入判定：主流程 / 旧 API 模拟 / /m 三处都挂
 * page.on('pageerror')，全部汇总进最后一步「全程无页面异常」——任何一个来源
 * 出现未捕获异常，这一步即 FAIL、退出码非 0（各步自己的判定照旧保留）。
 * 步骤 11–13 另开的 /m 页用 420×900 的独立手机视口（不录进手机侧录像）。
 *
 * 用法（在本文件上级 frontend 目录）：
 *   node scripts/acceptance-headless.mjs --browser=chromium --out-dir=acceptance-out
 *   node scripts/acceptance-headless.mjs --browser=webkit   --out-dir=acceptance-out
 *
 * 环境变量：
 * - PLAYWRIGHT_CORE_PATH / SMOKE_CHROMIUM / SMOKE_BIN / SKIP_FRONTEND_BUILD
 *   与 smoke-headless.mjs 相同（共享 scripts/lib/headless-common.mjs）；
 * - ACCEPTANCE_WEBKIT：webkit 可执行文件路径覆盖（缺省由 playwright-core
 *   从浏览器缓存解析）；
 * - ACCEPTANCE_KEEP=1 保留临时目录（服务数据/原始录像）便于排查。
 */
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import os, { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { inflateRawSync } from "node:zlib";
import {
  assertNameLengthRule,
  assertNoErrorPanel,
  assertSummaryMaxLengthRule,
  assertSummaryWhitespaceRule,
  buildServerBinary,
  canvasCount,
  checkStaticBlocks,
  delay,
  fillMobileForm,
  MOBILE_FIELD_IDS,
  mobileExtraFieldId,
  oldApisInitScript,
  openSlipPreview,
  printResults,
  resolveChromium,
  resolvePlaywrightCore,
  runNpm,
  startProxy,
  startServer,
  stopServer,
  waitCanvasRendered,
} from "./lib/headless-common.mjs";
import { TUTORIAL_SECTIONS } from "./lib/acceptance-copy.mjs";
import {
  MAIN_VIDEO_NAME,
  MOBILE_VIDEO_NAME,
  PDF_NAME,
  REPORT_NAME,
  TUTORIAL_NAME,
  renderAcceptanceReportHtml,
  renderTutorialHtml,
} from "./lib/acceptance-html.mjs";

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const frontendDir = path.resolve(scriptDir, "..");
const repoRoot = path.resolve(frontendDir, "..");
const distDir = path.join(repoRoot, "internal", "webassets", "dist");

const KEEP_TMP = process.env.ACCEPTANCE_KEEP === "1";

/** 内置模板 ID（顺序即下拉框顺序）与默认模板/预印色。 */
const TEMPLATE_IDS = [
  "simple-a4-hw",
  "simple-a4-rb",
  "standard-a4-hw",
  "standard-a4-rb",
  "simple-a4-hw-payee",
  "simple-a4-rb-payee",
  "standard-a4-hw-payee",
  "standard-a4-rb-payee",
];
const DEFAULT_TEMPLATE = "simple-a4-hw";
const DEFAULT_PRINT_COLOR = "#3F7F6E";
const CUSTOM_PRINT_COLOR = "#8A5A2B";

/** 验收用的演示数据（虚构）。 */
const DEMO = {
  summary: "购买财务室办公用品一批（打印纸、文件夹）",
  amount: "1234.56",
  amountUpper: "壹仟贰佰叁拾肆元伍角陆分",
  handler: "张三",
  payee: "赵六",
};

function parseArgs(argv) {
  const options = { browser: "chromium", outDir: "" };
  for (const arg of argv) {
    if (arg === "--help" || arg === "-h") {
      console.log("用法：node scripts/acceptance-headless.mjs --browser=chromium|webkit --out-dir=<目录>");
      process.exit(0);
    } else if (arg === "--browser=chromium" || arg === "--browser=webkit") {
      options.browser = arg.slice("--browser=".length);
    } else if (arg.startsWith("--browser=")) {
      throw new Error(`不支持的浏览器：${arg.slice("--browser=".length)}（可选 chromium / webkit）`);
    } else if (arg.startsWith("--out-dir=")) {
      options.outDir = arg.slice("--out-dir=".length);
    } else {
      throw new Error(`未知参数：${arg}`);
    }
  }
  if (!options.outDir) {
    options.outDir = path.join(repoRoot, "acceptance-out");
  }
  options.outDir = path.resolve(options.outDir);
  return options;
}

function errorSummary(error) {
  if (error instanceof Error) {
    return error.message.split("\n")[0] ?? error.message;
  }
  return String(error);
}

function todayISO() {
  const now = new Date();
  const pad = (n) => String(n).padStart(2, "0");
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
}

function gitInfo() {
  const git = (args) => {
    try {
      return execFileSync("git", args, { cwd: repoRoot, encoding: "utf8" }).trim();
    } catch {
      return "";
    }
  };
  return {
    version: process.env.ZTD_VERSION || git(["describe", "--tags", "--always", "--dirty"]) || "unknown",
    commit: git(["rev-parse", "HEAD"]) || "unknown",
  };
}

function osLabel() {
  const release = os.release();
  if (process.platform === "darwin") {
    return `macOS ${release}`;
  }
  if (process.platform === "win32") {
    return `Windows ${release}`;
  }
  return `Linux ${release}`;
}

/** 截图（可选在 selector 上画红色高亮框，截完恢复原样）。 */
async function capture(page, caption, { selector } = {}) {
  let highlighted = false;
  if (selector) {
    highlighted = await page
      .evaluate((sel) => {
        const el = document.querySelector(sel);
        if (!el) {
          return false;
        }
        el.setAttribute("data-acceptance-outline", el.style.outline);
        el.setAttribute("data-acceptance-offset", el.style.outlineOffset);
        el.style.outline = "3px solid #d02f28";
        el.style.outlineOffset = "2px";
        return true;
      }, selector)
      .catch(() => false);
  }
  const png = await page.screenshot();
  if (highlighted) {
    await page
      .evaluate(() => {
        document.querySelectorAll("[data-acceptance-outline]").forEach((el) => {
          el.style.outline = el.getAttribute("data-acceptance-outline") || "";
          el.style.outlineOffset = el.getAttribute("data-acceptance-offset") || "";
          el.removeAttribute("data-acceptance-outline");
          el.removeAttribute("data-acceptance-offset");
        });
      })
      .catch(() => {});
  }
  return { caption, png };
}

async function fetchCurrentTemplate(base) {
  const resp = await fetch(`${base}/api/settings/template`);
  if (!resp.ok) {
    throw new Error(`读取当前模板失败：HTTP ${resp.status}`);
  }
  const body = await resp.json();
  return body.template;
}

async function waitForTemplate(base, templateId, timeoutMs = 10000) {
  const deadline = Date.now() + timeoutMs;
  let last = "";
  while (Date.now() < deadline) {
    last = await fetchCurrentTemplate(base);
    if (last === templateId) {
      return;
    }
    await delay(120);
  }
  throw new Error(`当前模板未在超时内变为 ${templateId}（当前 ${last}）`);
}

/** 切换当前模板（管理类接口，脚本与服务同机）。 */
async function setCurrentTemplate(base, templateId) {
  const resp = await fetch(`${base}/api/settings/template`, {
    method: "PUT",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ template: templateId }),
  });
  if (!resp.ok) {
    throw new Error(`切换当前模板到 ${templateId} 失败：HTTP ${resp.status} ${await resp.text()}`);
  }
  await waitForTemplate(base, templateId);
}

/** 读取完整模板设置（当前模板 + 全部模板 + 预印色 + 各长度上限）。 */
async function fetchTemplateSettings(base) {
  const resp = await fetch(`${base}/api/settings/template`);
  if (!resp.ok) {
    throw new Error(`读取模板设置失败：HTTP ${resp.status}`);
  }
  return resp.json();
}

async function waitForPrintColor(base, color, timeoutMs = 10000) {
  const deadline = Date.now() + timeoutMs;
  let last = "";
  while (Date.now() < deadline) {
    last = (await fetchTemplateSettings(base)).color ?? "";
    if (last === color) {
      return;
    }
    await delay(120);
  }
  throw new Error(`当前预印颜色未在超时内变为 ${color}（当前 ${last || "未下发"}）`);
}

/** 设置预印颜色（PUT /api/settings/print-color，管理类接口）。 */
async function setPrintColor(base, color) {
  const resp = await fetch(`${base}/api/settings/print-color`, {
    method: "PUT",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ color }),
  });
  if (!resp.ok) {
    throw new Error(`设置预印颜色 ${color} 失败：HTTP ${resp.status} ${await resp.text()}`);
  }
  await waitForPrintColor(base, color);
}

/**
 * 采样 PDF canvas 的像素分布：统计接近目标预印色、接近默认绿与中性深色
 * （录入文字）的像素数量。预印色只作用于框线/栏名等预印层，动态录入内容
 * 仍为黑色，因此「新色像素出现 + 旧绿像素消失 + 中性深色像素仍在」三者
 * 同时成立才算通过。
 */
async function sampleCanvasInk(page, selector) {
  return page.evaluate((sel) => {
    const canvas = document.querySelector(sel);
    if (!(canvas instanceof HTMLCanvasElement) || !canvas.width || !canvas.height) {
      return null;
    }
    const context = canvas.getContext("2d");
    if (!context) {
      return null;
    }
    let data;
    try {
      data = context.getImageData(0, 0, canvas.width, canvas.height).data;
    } catch {
      return null;
    }
    const near = (r, g, b, target, tolerance) =>
      Math.abs(r - target[0]) <= tolerance &&
      Math.abs(g - target[1]) <= tolerance &&
      Math.abs(b - target[2]) <= tolerance;
    const TARGET = [0x8a, 0x5a, 0x2b]; // #8A5A2B
    const GREEN = [0x3f, 0x7f, 0x6e]; // #3F7F6E
    let total = 0;
    let targetPixels = 0;
    let greenPixels = 0;
    let darkPixels = 0;
    for (let i = 0; i < data.length; i += 4) {
      if (data[i + 3] < 128) {
        continue;
      }
      total += 1;
      const r = data[i];
      const g = data[i + 1];
      const b = data[i + 2];
      if (near(r, g, b, TARGET, 24)) {
        targetPixels += 1;
      }
      if (near(r, g, b, GREEN, 24)) {
        greenPixels += 1;
      }
      // 只统计近黑的中性色像素：三通道接近（差 ≤16）且最大通道 ≤80。
      // 黑色文字在各平台都会保留近黑像素核；而 #A6A6A6 灰色签名姓名
      // （最大通道 166）等灰色预印文字不会被计入，绿 #3F7F6E 与自定义棕
      // #8A5A2B 等彩色预印墨的通道差远大于 16，连抗锯齿边缘也不会命中。
      const maxChannel = Math.max(r, g, b);
      const minChannel = Math.min(r, g, b);
      if (maxChannel <= 80 && maxChannel - minChannel <= 16) {
        darkPixels += 1;
      }
    }
    return { total, targetPixels, greenPixels, darkPixels, width: canvas.width, height: canvas.height };
  }, selector);
}

function inkPixelThreshold(sample) {
  return Math.max(200, Math.floor(sample.total * 0.0002));
}

// 近黑文字像素的最低存在性下限：判据收紧到 maxChannel≤80 后，Linux/FreeType
// 上 CJK 小字的近黑像素核很少（历史实测仅几十个），这里只验证「确实画出了
// 黑色录入文字」；灰色签名姓名 #A6A6A6 不满足上面的判据，无法凑出这些像素。
const MIN_DARK_TEXT_PIXELS = 10;

/**
 * 等待 canvas 像素分布满足条件后用最后一次采样做断言：PDF 渲染分块推进，
 * waitCanvasRendered 只保证版面出现（框线就足以超过非白阈值），文字可能稍后
 * 才画完；颜色步骤要采样动态黑字，必须先等到条件满足（超时则返回最后采样，
 * 由调用方的断言给出具体失败原因）。
 */
async function waitCanvasInk(page, selector, predicate, timeoutMs = 20000) {
  const deadline = Date.now() + timeoutMs;
  let last = null;
  while (Date.now() < deadline) {
    last = await sampleCanvasInk(page, selector);
    if (last && predicate(last)) {
      return last;
    }
    await delay(120);
  }
  return last;
}

/** 读取新建页右侧版式示意里的签字栏标签（如「经办人：」「复核：」）。 */
async function sketchSignatureLabels(page) {
  return page.evaluate(() => {
    const svg = document.querySelector(".form-preview .sketch");
    if (!svg) {
      return null;
    }
    const signatureLabels = new Set(["经办人：", "报销人：", "证明人：", "复核：", "批准："]);
    return [...svg.querySelectorAll("text")]
      .map((el) => (el.textContent ?? "").trim())
      .filter((text) => signatureLabels.has(text));
  });
}

/** 断言版式示意的签字栏恰为 expected（顺序即绘制顺序）。 */
async function assertSketchSignatureLabels(page, expected, context) {
  const labels = await sketchSignatureLabels(page);
  if (!labels) {
    throw new Error(`${context}：未找到右侧版式示意（.form-preview .sketch）`);
  }
  if (labels.join(",") !== expected.join(",")) {
    throw new Error(
      `${context}：签字区应为 ${expected.length} 栏（${expected.join(" / ")}），实际 ${labels.length} 栏（${labels.join(" / ") || "无"}）`,
    );
  }
  return labels;
}

/** 按 ID 读取一张粘贴单的 API 表示（建单响应与列表里是同一形状）。 */
async function fetchSlip(base, slipId) {
  const resp = await fetch(`${base}/api/slips/${encodeURIComponent(slipId)}`);
  if (!resp.ok) {
    throw new Error(`读取粘贴单 ${slipId} 失败：HTTP ${resp.status}`);
  }
  return resp.json();
}

async function reopenSlip(page, slipId) {
  await page.getByRole("button", { name: "返回列表" }).click();
  await openSlipPreview(page, slipId);
}

/**
 * 合计金额格的版式断言（对齐 Go 侧 TestScanColumnsAndPlacement）：
 * 「合计金额」栏名与「￥ 小写 元」金额行是两行叠放，栏名必须印在金额行上方
 * 且两行字形不相交。SVG 的 y 轴向下：栏名的 y 必须小于金额行的 y；两行基线
 * 间距小于一个字号时字形上下相交（上行字身底 = 基线 + 0.12 字号，下行字身顶
 * = 基线 - 0.88 字号），因此间距必须不小于字号。
 */
async function assertTotalCellStacked(page, amountText) {
  const stack = await page.evaluate((expected) => {
    const svg = document.querySelector(".form-preview .sketch");
    if (!svg) {
      return null;
    }
    const rows = [...svg.querySelectorAll("text")].map((el) => ({
      text: el.textContent ?? "",
      y: Number(el.getAttribute("y")),
      size: Number(el.getAttribute("font-size")),
      fill: el.getAttribute("fill"),
    }));
    const label = rows.find((row) => row.text === "合计金额");
    // 金额行：合计金额格里的动态墨色数字（示意里墨色只用动态内容）。
    const amount = rows.find((row) => row.text === expected && row.fill !== "#3F7F6E");
    return label && amount ? { label, amount } : null;
  }, amountText);
  if (!stack) {
    throw new Error(`右侧示意里未找到「合计金额」栏名或金额行「${amountText}」`);
  }
  const gap = stack.amount.y - stack.label.y;
  if (!(stack.label.y < stack.amount.y) || gap < stack.label.size) {
    throw new Error(
      `「合计金额」栏名应印在金额行上方且两行不相交：栏名 y=${stack.label.y}，金额行 y=${stack.amount.y}，间距 ${gap.toFixed(3)}mm（字号 ${stack.label.size.toFixed(3)}mm）`,
    );
  }
  return gap;
}

async function seedSlip(base) {
  const resp = await fetch(`${base}/api/slips`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({
      summary: "验收演示-已存在的历史记录",
      handler: "演示",
      source: "desktop",
      amount_cents: 5600,
      slip_date: todayISO(),
      attachments: 3,
      extra: { witness: "王五" },
    }),
  });
  if (resp.status !== 201) {
    throw new Error(`播种粘贴单失败：HTTP ${resp.status} ${await resp.text()}`);
  }
  return resp.json();
}

/** 与数据安全页 formatBytes 相同的 1024 进制人类可读格式（用于页面文本断言）。 */
function formatBytesText(bytes) {
  if (!Number.isFinite(bytes) || bytes <= 0) {
    return "0 B";
  }
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = bytes;
  let index = 0;
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024;
    index += 1;
  }
  return index === 0 ? `${Math.round(value)} B` : `${value.toFixed(1)} ${units[index]}`;
}

/**
 * 解析 zip 中央目录（只依赖 Node 内置能力，避免为验收脚本引入 unzip 依赖）。
 * 返回 { name, method, compressedSize, localHeaderOffset } 列表。
 */
function readZipEntries(buf) {
  let eocd = -1;
  const searchStart = Math.max(0, buf.length - 22 - 65535);
  for (let i = buf.length - 22; i >= searchStart; i -= 1) {
    if (buf.readUInt32LE(i) === 0x06054b50) {
      eocd = i;
      break;
    }
  }
  if (eocd < 0) {
    throw new Error("不是有效 zip：未找到 End of Central Directory");
  }
  const entryCount = buf.readUInt16LE(eocd + 10);
  let offset = buf.readUInt32LE(eocd + 16);
  const entries = [];
  for (let i = 0; i < entryCount; i += 1) {
    if (buf.readUInt32LE(offset) !== 0x02014b50) {
      throw new Error(`zip 中央目录第 ${i + 1} 项签名异常`);
    }
    const entry = {
      method: buf.readUInt16LE(offset + 10),
      compressedSize: buf.readUInt32LE(offset + 20),
      localHeaderOffset: buf.readUInt32LE(offset + 42),
      name: buf.subarray(offset + 46, offset + 46 + buf.readUInt16LE(offset + 28)).toString("utf8"),
    };
    entries.push(entry);
    offset += 46 + buf.readUInt16LE(offset + 28) + buf.readUInt16LE(offset + 30) + buf.readUInt16LE(offset + 32);
  }
  return entries;
}

/** 读取 zip 条目内容（支持 stored/deflate，本应用备份包只用这两类）。 */
function readZipEntry(buf, entry) {
  const localHeaderOffset = entry.localHeaderOffset;
  if (buf.readUInt32LE(localHeaderOffset) !== 0x04034b50) {
    throw new Error(`zip 条目 ${entry.name} 的本地文件头签名异常`);
  }
  const dataStart = localHeaderOffset + 30 + buf.readUInt16LE(localHeaderOffset + 26) + buf.readUInt16LE(localHeaderOffset + 28);
  const data = buf.subarray(dataStart, dataStart + entry.compressedSize);
  if (entry.method === 0) {
    return data;
  }
  if (entry.method === 8) {
    return inflateRawSync(data);
  }
  throw new Error(`zip 条目 ${entry.name} 使用了不支持的压缩方法 ${entry.method}`);
}

async function main() {
  const options = parseArgs(process.argv.slice(2));
  const startedAt = new Date();
  const outDir = options.outDir;
  rmSync(outDir, { recursive: true, force: true });
  mkdirSync(outDir, { recursive: true });

  console.log(`== 粘贴单业务验收（${options.browser}）==`);
  console.log(`-- 输出目录：${outDir}`);

  const workDir = mkdtempSync(path.join(tmpdir(), "ztd-acceptance-"));
  const videoDirMain = path.join(workDir, "video-main");
  const videoDirMobile = path.join(workDir, "video-mobile");
  mkdirSync(videoDirMain, { recursive: true });
  mkdirSync(videoDirMobile, { recursive: true });

  const steps = [];
  let server = null;
  let browser = null;
  let mainContext = null;
  let mainVideo = null;
  let mobileContext = null;
  let mobileVideo = null;
  let mobilePage = null;
  let mainClockStart = 0;
  let mobileClockStart = 0;
  let browserLabel = options.browser;
  let desktopSlipId = "";
  let pdfInfo = { exists: false, sizeBytes: 0 };
  // 三处页面（主流程 / 旧 API 模拟 / /m）的未捕获异常全部汇总到最后的
  // 「全程无页面异常」一步判定；任一来源出现异常即验收失败、退出码非 0。
  const pageErrors = { main: [], sim: [], mobile: [] };
  const MOBILE_VIEWPORT = { width: 420, height: 900 };

  /** 运行一步：记录判定、截图与开始时间；失败不中断后续步骤。 */
  async function runStep({ action, expected, player, failurePage }, fn) {
    const startedAtMs = Date.now();
    const step = { action, expected, actual: "", verdict: "通过", screenshots: [], startedAtMs, player, seekSeconds: null };
    console.log(`\n-- 步骤 ${steps.length + 1}：${action}`);
    try {
      step.actual = (await fn(step)) ?? "";
    } catch (err) {
      step.verdict = "未通过";
      step.actual = `失败：${errorSummary(err)}`;
      if (failurePage) {
        try {
          step.screenshots.push(await capture(await failurePage(), "失败时的界面"));
        } catch {
          // 失败截图采集失败不影响判定。
        }
      }
    }
    steps.push(step);
    console.log(`${step.verdict === "通过" ? "PASS" : "FAIL"}  ${action}${step.actual ? ` — ${step.actual}` : ""}`);
    return step;
  }

  try {
    if (process.env.SKIP_FRONTEND_BUILD !== "1") {
      console.log("-- npm run build（frontend）");
      await runNpm(["run", "build"], { cwd: frontendDir });
    }
    const prepStep = await runStep(
      {
        action: "准备：产物静态检查",
        expected: "internal/webassets/dist 下全部 JS 的 static{ 计数为 0（旧 WebKit 语法基线）",
        player: null,
      },
      async () => {
        const check = checkStaticBlocks(distDir, repoRoot);
        if (check.total !== 0) {
          throw new Error(`static{ 计数为 ${check.total}：${check.rows.join("，")}`);
        }
        return `${check.files} 个 JS 产物，static{ 计数 0`;
      },
    );
    void prepStep;

    console.log("-- go build（嵌入 dist 的 -headless 服务）");
    const bin = await buildServerBinary({ repoRoot, workDir });
    server = await startServer(bin, workDir);
    const base = `http://127.0.0.1:${server.port}`;
    console.log(`-- 服务已就绪：${base}`);

    const seed = await seedSlip(base);

    const playwright = resolvePlaywrightCore(frontendDir, repoRoot);
    if (options.browser === "webkit") {
      const launchOptions = { headless: true };
      if (process.env.ACCEPTANCE_WEBKIT) {
        launchOptions.executablePath = process.env.ACCEPTANCE_WEBKIT;
      }
      browser = await playwright.webkit.launch(launchOptions);
    } else {
      const executablePath = resolveChromium();
      console.log(`-- Chromium：${executablePath}`);
      browser = await playwright.chromium.launch({ executablePath, headless: true });
    }
    browserLabel = `${options.browser} ${browser.version()}`;
    console.log(`-- 浏览器：${browserLabel}`);

    mainClockStart = Date.now();
    mainContext = await browser.newContext({
      viewport: { width: 1440, height: 960 },
      recordVideo: { dir: videoDirMain, size: { width: 1440, height: 960 } },
    });
    const page = await mainContext.newPage();
    mainVideo = page.video();
    page.on("pageerror", (err) => pageErrors.main.push(String(err)));

    /**
     * 为步骤 11–13 打开一个手机视口（420×900）的 /m 页并挂上 pageerror 采集。
     * 这三步的手机页原先借用桌面 context（1440×960），截图标着「手机页」却是
     * 桌面尺寸；独立 context 不带 recordVideo，因此不进手机侧录像。
     */
    async function openMobilePage() {
      const context = await browser.newContext({ viewport: MOBILE_VIEWPORT });
      const mobilePage = await context.newPage();
      mobilePage.on("pageerror", (err) => pageErrors.mobile.push(String(err)));
      return {
        page: mobilePage,
        close: () => context.close().catch(() => undefined),
      };
    }

    /** 回到列表页再进新建页，让桌面表单以空白状态开始（步骤之间互不残留）。 */
    async function openBlankDesktopForm() {
      await page.locator(".app-nav button", { hasText: "粘贴单列表" }).click();
      await page.locator(".list-panel").waitFor({ state: "visible", timeout: 10000 });
      await page.locator(".list-toolbar").getByRole("button", { name: "新建粘贴单" }).click();
      await page.locator(".slip-form").waitFor({ state: "visible", timeout: 10000 });
      // 直接点「新建粘贴单」时视图名不变，表单组件不会重建、上一轮的输入会残留；
      // 经列表页绕一圈才会重新挂载，这里确认表单确实回到了空白。
      const summary = page.getByPlaceholder("例如：购买财务室办公用品一批（打印纸、文件夹）");
      if ((await summary.inputValue()) !== "") {
        throw new Error("新建页的摘要未回到空白：上一步的输入残留");
      }
      if ((await page.locator(".slip-form .field-error").count()) !== 0) {
        throw new Error("新建页仍显示上一步的字段错误");
      }
    }
    if (process.env.ACCEPTANCE_INJECT_PAGEERROR === "1") {
      // 自检用：人为注入一个未捕获异常，验证 pageerror 采集确实会让验收失败。
      await page.evaluate(() => {
        setTimeout(() => {
          throw new Error("ACCEPTANCE_INJECT_PAGEERROR 注入的页面异常");
        }, 0);
      });
    }

    // 1 启动与首页。
    await runStep(
      {
        action: "启动与首页",
        expected:
          "打开 /app/ 后列表页正常加载，可见已存在的粘贴单与顶部模板切换 / 模板设置 / 数据安全；列表页工具栏含新建粘贴单与手机填单；旧的「打印样式」控件已不存在",
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        await page.goto(`${base}/app/`, { waitUntil: "domcontentloaded" });
        await page.locator(".slip-row", { hasText: seed.id }).first().waitFor({ state: "visible", timeout: 20000 });
        const title = (await page.locator(".app-header h1").innerText()).trim();
        if (!title.includes("凭证助手")) {
          throw new Error(`首页标题异常：${title}`);
        }
        const templateSelect = page.locator(".template-switch");
        await templateSelect.waitFor({ state: "visible", timeout: 10000 });
        const optionIds = await templateSelect
          .locator("option")
          .evaluateAll((options) => options.map((option) => option.getAttribute("data-template-id")));
        if (optionIds.join(",") !== TEMPLATE_IDS.join(",")) {
          throw new Error(`当前模板下拉框选项异常：${optionIds.join(" / ")}（期望 ${TEMPLATE_IDS.join(" / ")}）`);
        }
        if ((await page.locator(".print-style, .print-style-select").count()) !== 0) {
          throw new Error("页面仍存在旧的「打印样式」控件");
        }
        step.screenshots.push(await capture(page, "打开应用后的粘贴单列表页", { selector: ".list-panel" }));
        return `列表页加载成功，标题「${title}」，可见历史记录 ${seed.id}；当前模板下拉框含 ${optionIds.join(" / ")}`;
      },
    );

    // 2 新建粘贴单（金额/日期 + 大写断言）。
    const slipDate = todayISO();
    await runStep(
      {
        action: "新建粘贴单（金额/日期与大写）",
        expected: `按当前模板（${DEFAULT_TEMPLATE}）填写摘要、金额 ${DEMO.amount}、日期、经办人、附件数与模板专有字段「证明人」后，金额下方实时显示大写「${DEMO.amountUpper}」，右侧实时预览随之更新；提交进入预览并渲染 PDF`,
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        await page.locator(".list-toolbar").getByRole("button", { name: "新建粘贴单" }).click();
        await page.locator(".form-panel").waitFor({ state: "visible", timeout: 10000 });
        // 表单等当前模板读回来才渲染（.form-panel 先出现，.slip-form 后出现）。
        await page.locator(".slip-form").waitFor({ state: "visible", timeout: 10000 });
        // 字段标签跟随当前模板：simple-a4-hw 下摘要叫「费用名称」，并多出模板专有字段「证明人」。
        for (const label of ["费用名称", "金额", "日期", "经办人", "附单据", "证明人"]) {
          if ((await page.locator(".slip-form .field-label", { hasText: label }).count()) !== 1) {
            throw new Error(`新建页缺少当前模板的字段标签「${label}」`);
          }
        }
        await page.getByPlaceholder("例如：购买财务室办公用品一批（打印纸、文件夹）").fill(DEMO.summary);
        await page.getByPlaceholder("例如：1234.56").fill(DEMO.amount);
        await page.locator('.slip-form input[type="date"]').fill(slipDate);
        await page.getByPlaceholder("例如：张三").fill(DEMO.handler);
        await page.getByPlaceholder("例如：3").fill("3");
        await page.getByPlaceholder("例如：李四").fill("李四");
        const tip = page.locator(".slip-form .field-tip", { hasText: "大写：" }).first();
        await tip.waitFor({ state: "visible", timeout: 5000 });
        const tipText = (await tip.innerText()).trim();
        if (!tipText.includes(DEMO.amountUpper)) {
          throw new Error(`金额大写预览不符：${tipText}（期望包含 ${DEMO.amountUpper}）`);
        }
        // 所见即所得：右侧版式示意随表单实时变化，带上经办人姓名。
        const sketch = page.locator(".form-preview .sketch");
        await sketch.waitFor({ state: "visible", timeout: 5000 });
        const sketchText = (await sketch.textContent()) ?? "";
        if (!sketchText.includes(DEMO.handler)) {
          throw new Error("右侧实时预览未随表单更新（示意里没有经办人姓名）");
        }
        step.screenshots.push(
          await capture(page, "填写摘要、金额、日期、经办人、附件数与证明人；金额下方实时显示人民币大写，右侧实时预览同步更新", {
            selector: ".slip-form",
          }),
        );
        await page.getByRole("button", { name: "生成并预览" }).click();
        const ratio = await waitCanvasRendered(page, "canvas.pdf-page");
        await assertNoErrorPanel(page);
        desktopSlipId = (await page.locator(".preview-id").innerText()).trim();
        const created = await fetchSlip(base, desktopSlipId);
        if (created.template_id !== DEFAULT_TEMPLATE) {
          throw new Error(`新建的粘贴单应绑定当前模板 ${DEFAULT_TEMPLATE}，实际 ${created.template_id}`);
        }
        step.screenshots.push(await capture(page, "提交后进入预览页，PDF 已渲染", { selector: ".preview-panel" }));
        return `建单成功（${desktopSlipId}，模板 ${created.template_id}），大写自动生成「${DEMO.amountUpper}」，预览非白像素占比 ${ratio.toFixed(4)}`;
      },
    );

    // 3 模板切换（simple-a4-hw → standard-a4-rb → standard-a4-hw → simple-a4-rb → simple-a4-rb-payee → simple-a4-hw）。
    await runStep(
      {
        action: "模板切换（8 模板变体）",
        expected:
          "顶栏当前模板从 simple-a4-hw 切到 standard-a4-rb（摘要标签「事由」、无「证明人」、签字区 3 栏）→ standard-a4-hw（有「证明人」、签字区 4 栏）→ simple-a4-rb（无「证明人」、签字区 1 栏且带附单据）→ simple-a4-rb-payee（有必填「收款方」、填后 sketch 出现「收款方：<值>」、签字区仍 1 栏）→ 切回 simple-a4-hw；每次按当前模板建单的 template_id 与版式绑定正确，此前建的单子模板不变",
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        if (!desktopSlipId) {
          throw new Error("上一步未创建粘贴单，无法验证模板切换");
        }
        const before = await fetchCurrentTemplate(base);
        if (before !== DEFAULT_TEMPLATE) {
          throw new Error(`初始当前模板应为 ${DEFAULT_TEMPLATE}，实际 ${before}`);
        }
        const templateSelect = page.locator(".template-switch");
        const createdSlips = [{ id: desktopSlipId, templateId: DEFAULT_TEMPLATE }];
        const assertCreated = async (slipId, templateId, label) => {
          const slip = await fetchSlip(base, slipId);
          if (slip.template_id !== templateId) {
            throw new Error(`${label}：粘贴单 ${slipId} 的 template_id 应为 ${templateId}，实际 ${slip.template_id}`);
          }
          createdSlips.push({ id: slipId, templateId });
          for (const item of createdSlips) {
            const stored = await fetchSlip(base, item.id);
            if (stored.template_id !== item.templateId) {
              throw new Error(`切换当前模板不应改动已建单子的模板：${item.id} 应为 ${item.templateId}，实际 ${stored.template_id}`);
            }
          }
        };
        const openNewForm = async () => {
          await page.locator(".app-nav button", { hasText: "粘贴单列表" }).click();
          await page.locator(".list-panel").waitFor({ state: "visible", timeout: 10000 });
          await page.locator(".list-toolbar").getByRole("button", { name: "新建粘贴单" }).click();
          await page.locator(".slip-form").waitFor({ state: "visible", timeout: 10000 });
        };
        const assertFieldLabels = async (labels) => {
          for (const label of labels) {
            if ((await page.locator(".slip-form .field-label", { hasText: label }).count()) !== 1) {
              throw new Error(`新建页字段标签未跟随当前模板（缺少「${label}」）`);
            }
          }
        };
        const assertNoWitness = async () => {
          if ((await page.locator(".slip-form .field-label", { hasText: "证明人" }).count()) !== 0) {
            throw new Error("当前模板的新建页不应出现模板专有字段「证明人」");
          }
        };
        const fillAndCreate = async ({ attachments = "2", witness = "", payee = "", beforeSubmit } = {}) => {
          await page.getByPlaceholder("例如：购买财务室办公用品一批（打印纸、文件夹）").fill(DEMO.summary);
          await page.getByPlaceholder("例如：1234.56").fill(DEMO.amount);
          await page.locator('.slip-form input[type="date"]').fill(slipDate);
          await page.getByPlaceholder("例如：张三").fill(DEMO.handler);
          await page.getByPlaceholder("例如：3").fill(attachments);
          if (witness !== "") {
            await page.getByPlaceholder("例如：李四").fill(witness);
          }
          if (payee !== "") {
            await page.getByPlaceholder("例如：李四").fill(payee);
          }
          if (beforeSubmit) {
            await beforeSubmit();
          }
          await page.getByRole("button", { name: "生成并预览" }).click();
          const ratio = await waitCanvasRendered(page, "canvas.pdf-page");
          await assertNoErrorPanel(page);
          return { id: (await page.locator(".preview-id").innerText()).trim(), ratio };
        };
        let totalGap = 0;

        // ① standard-a4-rb：标准版 + 报销人（无证明人、3 签字栏）。
        await templateSelect.selectOption("standard-a4-rb");
        await waitForTemplate(base, "standard-a4-rb");
        step.screenshots.push(
          await capture(page, "顶栏「当前模板」切到「标准粘贴单（报销人）」", { selector: ".template-switch" }),
        );

        await openNewForm();
        await assertNoWitness();
        await assertFieldLabels(["事由", "合计金额", "报销人", "单据及附件共"]);
        await assertSketchSignatureLabels(page, ["报销人：", "复核：", "批准："], "standard-a4-rb");
        step.screenshots.push(
          await capture(page, "按「标准粘贴单（报销人）」渲染的新建页：字段标签与右侧版式示意都随模板变化", { selector: ".form-panel" }),
        );
        const rbCreated = await fillAndCreate({
          attachments: "2",
          // 合计金额栏名与金额行是两行叠放，栏名必须在金额行上方且不相交（填入金额后断言）。
          beforeSubmit: async () => {
            totalGap = await assertTotalCellStacked(page, DEMO.amount);
          },
        });
        await assertCreated(rbCreated.id, "standard-a4-rb", "standard-a4-rb");
        const rbPreviewSub = (await page.locator(".preview-panel .panel-sub").first().innerText()).trim();
        if (!rbPreviewSub.includes("标准粘贴单（报销人）")) {
          throw new Error(`预览页未标明 standard-a4-rb 模板：${rbPreviewSub}`);
        }
        step.screenshots.push(await capture(page, "按标准粘贴单（报销人）建单后的预览渲染", { selector: ".preview-panel" }));

        // ② standard-a4-hw：标准版 + 经办人&证明人（有证明人、4 签字栏）。
        await templateSelect.selectOption("standard-a4-hw");
        await waitForTemplate(base, "standard-a4-hw");
        await openNewForm();
        if ((await page.locator(".slip-form .field-label", { hasText: "证明人" }).count()) !== 1) {
          throw new Error("standard-a4-hw 的新建页应出现模板专有字段「证明人」");
        }
        await assertFieldLabels(["事由", "合计金额", "经办人", "单据及附件共"]);
        await assertSketchSignatureLabels(page, ["经办人：", "证明人：", "复核：", "批准："], "standard-a4-hw");
        step.screenshots.push(
          await capture(page, "按「标准粘贴单（经办人+证明人）」渲染的新建页：出现「证明人」、签字区 4 栏", { selector: ".form-panel" }),
        );
        const hwCreated = await fillAndCreate({ attachments: "2", witness: "李四" });
        await assertCreated(hwCreated.id, "standard-a4-hw", "standard-a4-hw");
        const hwPreviewSub = (await page.locator(".preview-panel .panel-sub").first().innerText()).trim();
        if (!hwPreviewSub.includes("标准粘贴单（经办人+证明人）")) {
          throw new Error(`预览页未标明 standard-a4-hw 模板：${hwPreviewSub}`);
        }
        step.screenshots.push(await capture(page, "按标准粘贴单（经办人+证明人）建单后的预览渲染", { selector: ".preview-panel" }));

        // ③ simple-a4-rb：简明版 + 报销人（无证明人、1 签字栏 + 附单据）。
        await templateSelect.selectOption("simple-a4-rb");
        await waitForTemplate(base, "simple-a4-rb");
        await openNewForm();
        await assertNoWitness();
        await assertFieldLabels(["费用名称", "金额", "报销人", "附单据"]);
        await assertSketchSignatureLabels(page, ["报销人："], "simple-a4-rb");
        const simpleRbSketch = (await page.locator(".form-preview .sketch").textContent()) ?? "";
        if (!simpleRbSketch.includes("附单据")) {
          throw new Error("simple-a4-rb 的签字区应保留「附单据」");
        }
        step.screenshots.push(
          await capture(page, "按「简明粘贴单（报销人）」渲染的新建页：签字区 1 栏并带附单据", { selector: ".form-panel" }),
        );
        const simpleRbCreated = await fillAndCreate({ attachments: "1" });
        await assertCreated(simpleRbCreated.id, "simple-a4-rb", "simple-a4-rb");
        const simpleRbPreviewSub = (await page.locator(".preview-panel .panel-sub").first().innerText()).trim();
        if (!simpleRbPreviewSub.includes("简明粘贴单（报销人）")) {
          throw new Error(`预览页未标明 simple-a4-rb 模板：${simpleRbPreviewSub}`);
        }
        step.screenshots.push(await capture(page, "按简明粘贴单（报销人）建单后的预览渲染", { selector: ".preview-panel" }));

        // ③-b simple-a4-rb-payee：简明版 + 报销人 + 收款方（必填，非签字栏）。
        await templateSelect.selectOption("simple-a4-rb-payee");
        await waitForTemplate(base, "simple-a4-rb-payee");
        await openNewForm();
        await assertNoWitness();
        await assertFieldLabels(["费用名称", "金额", "报销人", "附单据", "收款方"]);
        await assertSketchSignatureLabels(page, ["报销人："], "simple-a4-rb-payee");
        if ((await page.locator(".slip-form .field-label", { hasText: "收款方" }).locator(".required").count()) !== 1) {
          throw new Error("simple-a4-rb-payee 的「收款方」应为必填字段");
        }
        step.screenshots.push(
          await capture(page, "按「简明粘贴单（报销人+收款方）」渲染的新建页：出现必填「收款方」、签字区仍 1 栏", { selector: ".form-panel" }),
        );
        const payeeCreated = await fillAndCreate({
          attachments: "1",
          payee: DEMO.payee,
          beforeSubmit: async () => {
            const payeeSketch = (await page.locator(".form-preview .sketch").textContent()) ?? "";
            if (!payeeSketch.includes(`收款方：${DEMO.payee}`)) {
              throw new Error("simple-a4-rb-payee 的 sketch 未出现「收款方：<值>」");
            }
          },
        });
        await assertCreated(payeeCreated.id, "simple-a4-rb-payee", "simple-a4-rb-payee");
        const payeePreviewSub = (await page.locator(".preview-panel .panel-sub").first().innerText()).trim();
        if (!payeePreviewSub.includes("简明粘贴单（报销人+收款方）")) {
          throw new Error(`预览页未标明 simple-a4-rb-payee 模板：${payeePreviewSub}`);
        }
        step.screenshots.push(await capture(page, "按简明粘贴单（报销人+收款方）建单后的预览渲染", { selector: ".preview-panel" }));

        // ④ 切回默认模板 simple-a4-hw；此前建的所有单子模板保持不变。
        await templateSelect.selectOption(DEFAULT_TEMPLATE);
        await waitForTemplate(base, DEFAULT_TEMPLATE);
        for (const item of createdSlips) {
          const stored = await fetchSlip(base, item.id);
          if (stored.template_id !== item.templateId) {
            throw new Error(`切回默认模板后旧单模板被改动：${item.id} 应为 ${item.templateId}，实际 ${stored.template_id}`);
          }
        }
        step.screenshots.push(
          await capture(page, "顶栏「当前模板」切回「简明粘贴单（经办人+证明人）」", { selector: ".template-switch" }),
        );
        return `当前模板 standard-a4-rb → standard-a4-hw → simple-a4-rb → simple-a4-rb-payee → ${DEFAULT_TEMPLATE} 均已保存到服务端；建单 ${rbCreated.id}（standard-a4-rb，非白占比 ${rbCreated.ratio.toFixed(4)}）、${hwCreated.id}（standard-a4-hw，非白占比 ${hwCreated.ratio.toFixed(4)}）、${simpleRbCreated.id}（simple-a4-rb，非白占比 ${simpleRbCreated.ratio.toFixed(4)}）、${payeeCreated.id}（simple-a4-rb-payee，非白占比 ${payeeCreated.ratio.toFixed(4)}）；合计金额栏名与金额行基线间距 ${totalGap.toFixed(3)}mm；${desktopSlipId} 仍为 ${DEFAULT_TEMPLATE}`;
      },
    );

    // 4 /app 预览。
    await runStep(
      {
        action: "/app 预览（pdf.js canvas 非白）",
        expected: `重新进入预览后 canvas 正常渲染出粘贴单内容（非纯白），无错误面板；该单按它绑定的模板 ${DEFAULT_TEMPLATE} 渲染，当前模板已切回 ${DEFAULT_TEMPLATE}`,
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        if (!desktopSlipId) {
          throw new Error("上一步未创建粘贴单，无法验证预览");
        }
        await reopenSlip(page, desktopSlipId);
        const ratio = await waitCanvasRendered(page, "canvas.pdf-page");
        await assertNoErrorPanel(page);
        const count = await canvasCount(page, "canvas.pdf-page");
        if (count !== 1) {
          throw new Error(`canvas 数量为 ${count}（期望 1）`);
        }
        const current = await fetchCurrentTemplate(base);
        if (current !== DEFAULT_TEMPLATE) {
          throw new Error(`当前模板应为 ${DEFAULT_TEMPLATE}，实际 ${current}`);
        }
        const slip = await fetchSlip(base, desktopSlipId);
        if (slip.template_id !== DEFAULT_TEMPLATE || !slip.template_name.includes("简明粘贴单")) {
          throw new Error(`该单应按 ${DEFAULT_TEMPLATE} 渲染，实际 ${slip.template_id} / ${slip.template_name}`);
        }
        step.screenshots.push(await capture(page, "简明粘贴单（经办人+证明人）模板下的预览渲染", { selector: ".pdf-pages" }));
        return `canvas 正常渲染（非白像素占比 ${ratio.toFixed(4)}，数量 1），单据模板 ${slip.template_id}，当前模板 ${current}`;
      },
    );

    // 5 预印颜色（设置 → PDF 采样 → 恢复默认）。
    await runStep(
      {
        action: "预印颜色（配置生效与恢复）",
        expected: `PUT /api/settings/print-color 把预印色改为 ${CUSTOM_PRINT_COLOR} 后 GET /api/settings/template 返回新色；重新打开预览 PDF，预印框线像素接近 ${CUSTOM_PRINT_COLOR} 且黑色文字仍在；恢复 ${DEFAULT_PRINT_COLOR} 后 GET 与预览像素均恢复默认绿`,
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        if (!desktopSlipId) {
          throw new Error("未创建粘贴单，无法验证预印颜色");
        }
        const settings = await fetchTemplateSettings(base);
        if (settings.color !== DEFAULT_PRINT_COLOR) {
          throw new Error(`初始预印色应为 ${DEFAULT_PRINT_COLOR}，实际 ${settings.color || "未下发"}`);
        }
        const baseline = await waitCanvasInk(
          page,
          "canvas.pdf-page",
          (sample) =>
            sample.greenPixels >= inkPixelThreshold(sample) &&
            sample.darkPixels >= MIN_DARK_TEXT_PIXELS,
        );
        if (!baseline) {
          throw new Error("未找到预览 PDF canvas，无法采样预印色");
        }
        const baselineThreshold = inkPixelThreshold(baseline);
        if (baseline.greenPixels < baselineThreshold) {
          throw new Error(`默认色预览中未采样到足够的预印绿像素（${baseline.greenPixels} < ${baselineThreshold}）`);
        }
        if (baseline.darkPixels < MIN_DARK_TEXT_PIXELS) {
          throw new Error(`默认色预览中未采样到黑色文字像素（${baseline.darkPixels} < ${MIN_DARK_TEXT_PIXELS}）`);
        }
        // 改色后的文字断言以改色前为基线（不同平台字体栅格化差异大），
        // 只要求同量级即可，避免 Linux 上近黑像素核极少导致误判。
        const baselineTextFloor = Math.max(MIN_DARK_TEXT_PIXELS, Math.floor(baseline.darkPixels * 0.5));
        if (baseline.targetPixels >= baselineThreshold) {
          throw new Error(`改色前预览不应出现 ${CUSTOM_PRINT_COLOR} 像素（${baseline.targetPixels}）`);
        }

        await setPrintColor(base, CUSTOM_PRINT_COLOR);
        let changed = null;
        let restored = null;
        try {
          const changedSettings = await fetchTemplateSettings(base);
          if (changedSettings.color !== CUSTOM_PRINT_COLOR) {
            throw new Error(`GET /api/settings/template 的 color 应为 ${CUSTOM_PRINT_COLOR}，实际 ${changedSettings.color}`);
          }
          await reopenSlip(page, desktopSlipId);
          await waitCanvasRendered(page, "canvas.pdf-page");
          changed = await waitCanvasInk(
            page,
            "canvas.pdf-page",
            (sample) =>
              sample.targetPixels >= inkPixelThreshold(sample) && sample.darkPixels >= baselineTextFloor,
          );
          if (!changed) {
            throw new Error("改色后未找到预览 PDF canvas，无法采样预印色");
          }
          const changedThreshold = inkPixelThreshold(changed);
          if (changed.targetPixels < changedThreshold) {
            throw new Error(`改色后预览中 ${CUSTOM_PRINT_COLOR} 预印像素过少（${changed.targetPixels} < ${changedThreshold}）`);
          }
          if (changed.greenPixels >= changed.targetPixels * 0.1) {
            throw new Error(`改色后预览中仍有过多默认绿像素（绿 ${changed.greenPixels} vs 新色 ${changed.targetPixels}）`);
          }
          if (changed.darkPixels < baselineTextFloor) {
            throw new Error(
              `改色后预览中黑色文字像素过少（${changed.darkPixels} < ${baselineTextFloor}，改色前 ${baseline.darkPixels}）`,
            );
          }
          step.screenshots.push(
            await capture(page, `预印色 ${CUSTOM_PRINT_COLOR} 下的 PDF 预览（框线变色、黑色文字仍在）`, { selector: ".pdf-pages" }),
          );
        } finally {
          // 即使上面的断言失败也恢复默认色，避免后续步骤被脏状态干扰。
          await setPrintColor(base, DEFAULT_PRINT_COLOR);
          const restoredSettings = await fetchTemplateSettings(base);
          if (restoredSettings.color !== DEFAULT_PRINT_COLOR) {
            throw new Error(`恢复后 GET /api/settings/template 的 color 应为 ${DEFAULT_PRINT_COLOR}，实际 ${restoredSettings.color}`);
          }
          await reopenSlip(page, desktopSlipId);
          await waitCanvasRendered(page, "canvas.pdf-page");
          restored = await waitCanvasInk(
            page,
            "canvas.pdf-page",
            (sample) =>
              sample.greenPixels >= inkPixelThreshold(sample) && sample.darkPixels >= baselineTextFloor,
          );
          if (!restored) {
            throw new Error("恢复默认色后未找到预览 PDF canvas，无法采样预印色");
          }
          const restoredThreshold = inkPixelThreshold(restored);
          if (restored.greenPixels < restoredThreshold) {
            throw new Error(`恢复默认色后预览中预印绿像素过少（${restored.greenPixels} < ${restoredThreshold}）`);
          }
          if (restored.targetPixels >= restoredThreshold) {
            throw new Error(`恢复默认色后预览不应再有 ${CUSTOM_PRINT_COLOR} 像素（${restored.targetPixels}）`);
          }
          if (restored.darkPixels < baselineTextFloor) {
            throw new Error(
              `恢复默认色后预览中黑色文字像素过少（${restored.darkPixels} < ${baselineTextFloor}，改色前 ${baseline.darkPixels}）`,
            );
          }
          step.screenshots.push(await capture(page, `恢复默认预印色 ${DEFAULT_PRINT_COLOR} 后的 PDF 预览`, { selector: ".pdf-pages" }));
        }
        return `预印色 ${DEFAULT_PRINT_COLOR} → ${CUSTOM_PRINT_COLOR} → ${DEFAULT_PRINT_COLOR}：新色像素 ${baseline.targetPixels}→${changed.targetPixels}→${restored.targetPixels}，默认绿像素 ${baseline.greenPixels}→${changed.greenPixels}→${restored.greenPixels}，黑色文字像素 ${baseline.darkPixels}→${changed.darkPixels}→${restored.darkPixels}`;
      },
    );

    // 6 resize 与返回重进。
    await runStep(
      {
        action: "resize 与返回重进复渲染",
        expected: "窗口 resize 两次后 canvas 均重新渲染且无错误态；返回列表再进入同样正常渲染",
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        if (!desktopSlipId) {
          throw new Error("上一步未创建粘贴单，无法验证 resize");
        }
        for (const [index, size] of [
          { width: 1180, height: 760 },
          { width: 1020, height: 640 },
        ].entries()) {
          await page.evaluate(() => {
            document.querySelectorAll("canvas.pdf-page").forEach((canvas) => {
              canvas.setAttribute("data-acceptance-old", "1");
            });
          });
          await page.setViewportSize(size);
          const ratio = await waitCanvasRendered(page, "canvas.pdf-page:not([data-acceptance-old])");
          await assertNoErrorPanel(page);
          const count = await canvasCount(page, "canvas.pdf-page");
          if (count !== 1) {
            throw new Error(`resize #${index + 1} 后 canvas 数量为 ${count}（期望 1）`);
          }
          step.screenshots.push(
            await capture(page, `resize 到 ${size.width}x${size.height} 后重新渲染（非白像素占比 ${ratio.toFixed(4)}）`, {
              selector: ".pdf-pages",
            }),
          );
        }
        await reopenSlip(page, desktopSlipId);
        const ratio = await waitCanvasRendered(page, "canvas.pdf-page");
        await assertNoErrorPanel(page);
        step.screenshots.push(await capture(page, "返回列表再进入后的全新渲染", { selector: ".pdf-pages" }));
        return `两次 resize 与返回重进均正常渲染（末次非白像素占比 ${ratio.toFixed(4)}）`;
      },
    );

    // 7 版本号、全屏布局与导航结构。
    await runStep(
      {
        action: "版本号、全屏布局与导航结构",
        expected:
          "顶栏 .app-version 可见且文本非空（dev 构建为 dev，允许 v 前缀）；.app-nav 恰 3 个页签（粘贴单列表/模板设置/数据安全），无手机填单/新建粘贴单；列表页 .list-toolbar 含新建粘贴单与手机填单，点手机填单进入 .mobile-entry 后可返回列表；列表行存在常驻 .row-chevron；.list-table-head 表头含 7 列；.list-search 输入单号后仅剩该行；金额排序后首行金额最大；1100×800 / 1150×800 / 1180×800 下 .list-table 无水平溢出，若 .preview-pane 可见则 .row-cell-actions 右边缘 ≤ .preview-pane 左边缘，「打开」按钮可见可点；1200×800 / 1280×800 / 1440×900 下 .list-table 无水平溢出且 .row-cell-actions 右边缘 ≤ .list-main 右边缘；1920×1080 与 2560×1440 下 .app-main 左边缘 x≤24 且宽度 ≥ 视口宽−48，无横向滚动",
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        await page.locator(".app-nav button", { hasText: "粘贴单列表" }).click();
        await page.locator(".list-panel").waitFor({ state: "visible", timeout: 10000 });
        // 上一步把视口缩到 1020×640（窄屏卡片布局），先恢复桌面宽度再核对表头与排序。
        await page.setViewportSize({ width: 1440, height: 960 });
        await delay(150);

        const versionEl = page.locator(".app-version");
        await versionEl.waitFor({ state: "visible", timeout: 10000 });
        const versionText = (await versionEl.innerText()).trim();
        if (versionText === "" || !/^v?\S+$/.test(versionText)) {
          throw new Error(`顶栏 .app-version 文本异常：${JSON.stringify(versionText)}`);
        }

        const navLabels = await page
          .locator(".app-nav button")
          .evaluateAll((buttons) => buttons.map((button) => (button.textContent ?? "").trim()));
        const expectedNav = ["粘贴单列表", "模板设置", "数据安全"];
        if (navLabels.join(",") !== expectedNav.join(",")) {
          throw new Error(`.app-nav 应恰为 ${expectedNav.join(" / ")}，实际 ${navLabels.join(" / ") || "无"}`);
        }

        const toolbar = page.locator(".list-toolbar");
        if ((await toolbar.getByRole("button", { name: "新建粘贴单" }).count()) !== 1) {
          throw new Error("列表页 .list-toolbar 缺少「新建粘贴单」按钮");
        }
        const mobileEntryBtn = toolbar.getByRole("button", { name: "手机填单" });
        if ((await mobileEntryBtn.count()) !== 1) {
          throw new Error("列表页 .list-toolbar 缺少「手机填单」按钮");
        }
        await mobileEntryBtn.click();
        await page.locator(".mobile-entry").waitFor({ state: "visible", timeout: 10000 });
        await page.locator(".mobile-entry").getByRole("button", { name: "返回列表" }).click();
        await page.locator(".list-panel").waitFor({ state: "visible", timeout: 10000 });
        await page.locator(".slip-row").first().waitFor({ state: "visible", timeout: 10000 });

        const chevronCount = await page.locator(".slip-row .row-chevron").count();
        if (chevronCount === 0) {
          throw new Error("列表行缺少常驻查看指示 .row-chevron");
        }

        const tableHead = page.locator(".list-table-head");
        if ((await tableHead.count()) !== 1) {
          throw new Error("列表页缺少表头 .list-table-head");
        }
        const headText = (await tableHead.innerText()).replace(/\s+/g, " ").trim();
        for (const label of ["日期", "事由", "金额", "经办人", "模板", "状态", "操作"]) {
          if (!headText.includes(label)) {
            throw new Error(`列表表头缺少「${label}」列：${headText}`);
          }
        }

        const search = page.locator(".list-search");
        const rowCountBeforeSearch = await page.locator(".slip-row").count();
        if (rowCountBeforeSearch < 2) {
          throw new Error(`搜索/排序断言需要至少 2 张单据，实际 ${rowCountBeforeSearch} 张`);
        }
        await search.fill(seed.id);
        await page.waitForFunction(() => document.querySelectorAll(".slip-row").length === 1, null, { timeout: 5000 });
        const filteredRows = page.locator(".slip-row");
        if (!(await filteredRows.first().innerText()).includes(seed.id)) {
          throw new Error(`按单号 ${seed.id} 搜索后仅剩的行不是该单`);
        }
        await search.fill("");
        await page.waitForFunction(
          (count) => document.querySelectorAll(".slip-row").length === count,
          rowCountBeforeSearch,
          { timeout: 5000 },
        );

        const parseAmounts = (texts) =>
          texts
            .map((text) => text.replace(/[^0-9.-]/g, ""))
            .filter((text) => text !== "")
            .map((text) => Number.parseFloat(text));
        const amounts = parseAmounts(await page.locator(".slip-row .amount-lower").allInnerTexts());
        if (amounts.length < 2) {
          throw new Error(`金额排序断言需要至少 2 张带金额的单据，实际 ${amounts.length} 张`);
        }
        await page.locator(".list-table-head .sort-btn", { hasText: "金额" }).click();
        await delay(100);
        const sortedTexts = await page.locator(".slip-row .amount-lower").allInnerTexts();
        const sortedAmounts = parseAmounts(sortedTexts);
        const maxAmount = Math.max(...amounts);
        if (sortedAmounts[0] !== maxAmount) {
          throw new Error(`按金额排序后首行应为最大金额 ${maxAmount}，实际 ${sortedAmounts[0]}（${sortedTexts.join(" / ")}）`);
        }
        // 恢复默认创建时间倒序，不影响后续步骤的列表形态。
        await page.locator(".list-table-head .sort-btn", { hasText: "创建时间" }).click();
        await delay(100);

        const layoutResults = [];
        for (const size of [
          { width: 1920, height: 1080 },
          { width: 2560, height: 1440 },
        ]) {
          await page.setViewportSize(size);
          await delay(200);
          const box = await page.locator(".app-main").boundingBox();
          if (!box) {
            throw new Error(`${size.width}x${size.height} 下找不到 .app-main`);
          }
          if (box.x > 24 || box.width < size.width - 48) {
            throw new Error(
              `${size.width}x${size.height} 下 .app-main 未铺满：x=${box.x.toFixed(1)}，width=${box.width.toFixed(1)}`,
            );
          }
          const scrollWidth = await page.evaluate(() => document.documentElement.scrollWidth);
          if (scrollWidth > size.width + 1) {
            throw new Error(`${size.width}x${size.height} 下出现横向滚动：scrollWidth=${scrollWidth}`);
          }
          layoutResults.push(`${size.width}x${size.height} x=${Math.round(box.x)} width=${Math.round(box.width)}`);
          step.screenshots.push(await capture(page, `${size.width}x${size.height} 全屏铺满`));
        }
        const breakpointResults = [];
        for (const size of [
          { width: 1100, height: 800 },
          { width: 1150, height: 800 },
          { width: 1180, height: 800 },
        ]) {
          await page.setViewportSize(size);
          await delay(250);
          const tableMetrics = await page.locator(".list-table").evaluate((el) => ({
            scrollWidth: el.scrollWidth,
            clientWidth: el.clientWidth,
          }));
          if (tableMetrics.scrollWidth > tableMetrics.clientWidth + 1) {
            throw new Error(
              `${size.width}×${size.height} 下 .list-table 水平溢出：scrollWidth=${tableMetrics.scrollWidth} > clientWidth=${tableMetrics.clientWidth}`,
            );
          }
          const previewPane = page.locator(".preview-pane");
          if (await previewPane.isVisible().catch(() => false)) {
            const actionsBox = await page.locator(".slip-row .row-cell-actions").first().boundingBox();
            const previewBox = await previewPane.boundingBox();
            if (!actionsBox || !previewBox) {
              throw new Error(`${size.width}×${size.height} 下无法测量行操作区或 .preview-pane`);
            }
            if (actionsBox.x + actionsBox.width > previewBox.x + 0.5) {
              throw new Error(
                `${size.width}×${size.height} 下 .row-cell-actions 与 .preview-pane 重叠：右边缘 ${(actionsBox.x + actionsBox.width).toFixed(1)} > 预览左边缘 ${previewBox.x.toFixed(1)}`,
              );
            }
          }
          const openButton = page.locator(".slip-row .row-open-btn").first();
          if (!(await openButton.isVisible())) {
            throw new Error(`${size.width}×${size.height} 下「打开」按钮不可见`);
          }
          await openButton.click({ trial: true });
          breakpointResults.push(`${size.width}×${size.height} 无溢出`);
          step.screenshots.push(
            await capture(page, `${size.width}×${size.height} 列表断点布局（卡片）`, { selector: ".list-panel" }),
          );
        }
        for (const size of [
          { width: 1200, height: 800 },
          { width: 1280, height: 800 },
          { width: 1440, height: 900 },
        ]) {
          await page.setViewportSize(size);
          await delay(250);
          const tableMetrics = await page.locator(".list-table").evaluate((el) => ({
            scrollWidth: el.scrollWidth,
            clientWidth: el.clientWidth,
          }));
          if (tableMetrics.scrollWidth > tableMetrics.clientWidth + 1) {
            throw new Error(
              `${size.width}×${size.height} 下 .list-table 水平溢出：scrollWidth=${tableMetrics.scrollWidth} > clientWidth=${tableMetrics.clientWidth}`,
            );
          }
          const actionsBox = await page.locator(".slip-row .row-cell-actions").first().boundingBox();
          const mainBox = await page.locator(".list-main").boundingBox();
          if (!actionsBox || !mainBox) {
            throw new Error(`${size.width}×${size.height} 下无法测量行操作区或 .list-main`);
          }
          if (actionsBox.x + actionsBox.width > mainBox.x + mainBox.width + 0.5) {
            throw new Error(
              `${size.width}×${size.height} 下 .row-cell-actions 超出 .list-main：右边缘 ${(actionsBox.x + actionsBox.width).toFixed(1)} > ${(mainBox.x + mainBox.width).toFixed(1)}`,
            );
          }
          breakpointResults.push(`${size.width}×${size.height} 表格完整`);
          step.screenshots.push(
            await capture(page, `${size.width}×${size.height} 列表断点布局（表格）`, { selector: ".list-panel" }),
          );
        }
        await page.setViewportSize({ width: 1440, height: 960 });
        await delay(150);

        return `版本 ${versionText}；导航 ${navLabels.join(" / ")}；工具栏含新建粘贴单与手机填单且可返回；行查看指示 ${chevronCount} 个；表头 7 列、搜索过滤与金额排序通过；${breakpointResults.join("；")}；${layoutResults.join("；")}`;
      },
    );

    // 8 旧 API 全集合删除模拟。
    await runStep(
      {
        action: "旧 API 全集合删除模拟（page + worker realm）",
        expected:
          "删除 Safari 15 缺失 API 全集合后，/app 与 /m 的 PDF 预览仍正常渲染；worker 产物确实经过注入代理（workerChunkServed > 0）",
        player: "main",
      },
      async (step) => {
        if (!desktopSlipId) {
          throw new Error("上一步未创建粘贴单，无法验证旧 API 模拟");
        }
        const proxy = await startProxy(server.port, { patchWorker: true });
        const context = await browser.newContext({ viewport: { width: 1000, height: 700 } });
        try {
          await context.addInitScript(oldApisInitScript);
          const simPage = await context.newPage();
          simPage.on("pageerror", (err) => pageErrors.sim.push(String(err)));
          await simPage.goto(`http://127.0.0.1:${proxy.port}/app/`, { waitUntil: "domcontentloaded" });
          await openSlipPreview(simPage, desktopSlipId);
          const appRatio = await waitCanvasRendered(simPage, "canvas.pdf-page");
          await assertNoErrorPanel(simPage);
          step.screenshots.push(
            await capture(simPage, "/app 在旧 API 删除模拟下的预览渲染", { selector: ".preview-panel" }),
          );

          await simPage.goto(`http://127.0.0.1:${proxy.port}/m/`, { waitUntil: "domcontentloaded" });
          await fillMobileForm(simPage, {
            summary: `旧 API 模拟-${Date.now()}`,
            amount: "88.50",
            handler: "模拟",
          });
          await simPage.getByRole("button", { name: "提交并生成 PDF" }).click();
          await simPage.locator(".slip-result").waitFor({ state: "visible", timeout: 20000 });
          const mobileRatio = await waitCanvasRendered(simPage, ".paper canvas");
          const errorStatus = await simPage.locator(".paper-status.error").count();
          if (errorStatus > 0) {
            const text = await simPage.locator(".paper-status.error").first().innerText();
            throw new Error(`手机预览在旧 API 模拟下出现错误提示：${text.replace(/\s+/g, " ").trim()}`);
          }
          step.screenshots.push(
            await capture(simPage, "/m 在旧 API 删除模拟下的预览渲染", { selector: ".paper" }),
          );

          if (proxy.workerChunkServed === 0) {
            throw new Error("worker 产物未经过注入代理：旧 API 模拟未生效");
          }
          if (pageErrors.sim.length > 0) {
            throw new Error(`旧 API 模拟下出现页面异常：${pageErrors.sim.join(" | ")}`);
          }
          return `/app 非白像素占比 ${appRatio.toFixed(4)}、/m ${mobileRatio.toFixed(4)}；worker 产物注入 ${proxy.workerChunkServed} 次；无页面异常`;
        } finally {
          await context.close();
          await proxy.close();
        }
      },
    );

    // 9 /m 手机页（独立录像）。
    mobileClockStart = Date.now();
    await runStep(
      {
        action: "/m 手机页建单与预览",
        expected:
          "手机页没有任何模板选择控件；表单按当前模板渲染并填写必填信息后提交，进入结果页（单号、生成时间、金额大写）且 PDF 正常渲染；建单响应与列表里的 template_id 等于当前模板；桌面列表停在本页不切换、不操作，10s 内自动出现该新行",
        player: "mobile",
      },
      async (step) => {
        // 桌面页停在列表页：本步同时验证手机建单后桌面列表自动刷新，
        // 等待期间不切页、不点击、不触发任何桌面端交互。
        await page.locator(".app-nav button", { hasText: "粘贴单列表" }).click();
        await page.locator(".list-panel").waitFor({ state: "visible", timeout: 10000 });

        mobileContext = await browser.newContext({
          viewport: MOBILE_VIEWPORT,
          recordVideo: { dir: videoDirMobile, size: MOBILE_VIEWPORT },
        });
        mobilePage = await mobileContext.newPage();
        mobileVideo = mobilePage.video();
        mobilePage.on("pageerror", (err) => pageErrors.mobile.push(String(err)));
        await mobilePage.goto(`${base}/m/`, { waitUntil: "domcontentloaded" });
        await fillMobileForm(mobilePage, {
          summary: "购买打印纸与硒鼓",
          amount: "88.50",
          handler: "李四",
          attachments: "2",
          witness: "王五",
        });

        // 扫码端不能选模板：页面里不应出现任何模板选择控件。
        const templateControls = await mobilePage
          .locator("select, input[type=radio], input[type=checkbox], [data-template-id]")
          .evaluateAll((elements) =>
            elements
              .filter((element) => {
                const text = `${element.textContent ?? ""} ${element.getAttribute("name") ?? ""} ${
                  element.getAttribute("aria-label") ?? ""
                }`;
                return /模板|template/i.test(text);
              })
              .map((element) => element.outerHTML),
          );
        if (templateControls.length > 0) {
          throw new Error(`手机页不应出现模板选择控件：${templateControls.join(" | ")}`);
        }
        const header = (await mobilePage.locator(".app-header").innerText()).replace(/\s+/g, " ").trim();
        if (!header.includes("简明粘贴单")) {
          throw new Error(`手机页未标明当前模板：${header}`);
        }

        step.screenshots.push(
          await capture(mobilePage, "手机页按当前模板填写摘要、金额、日期、经办人、附件数与证明人", { selector: ".slip-form" }),
        );
        // 捕获建单响应：服务端对 source=mobile 强制使用当前模板。
        const [createResp] = await Promise.all([
          mobilePage.waitForResponse(
            (resp) => resp.request().method() === "POST" && resp.url().endsWith("/api/slips"),
          ),
          mobilePage.getByRole("button", { name: "提交并生成 PDF" }).click(),
        ]);
        if (createResp.status() !== 201) {
          throw new Error(`手机建单失败：HTTP ${createResp.status()}`);
        }
        const created = await createResp.json();
        const createdSeenAt = Date.now();
        const current = await fetchCurrentTemplate(base);
        if (current !== DEFAULT_TEMPLATE) {
          throw new Error(`当前模板应为 ${DEFAULT_TEMPLATE}，实际 ${current}`);
        }
        if (created.template_id !== current || created.source !== "mobile") {
          throw new Error(`手机建单应跟随当前模板：template_id=${created.template_id} source=${created.source}（当前 ${current}）`);
        }
        const listed = await fetchSlip(base, created.id);
        if (listed.template_id !== current) {
          throw new Error(`列表里的手机单模板不符：${listed.template_id}（当前 ${current}）`);
        }

        // 桌面列表（SSE 推送 + 300ms debounce）应在 10s 内自动出现新行；
        // 这里只等待 DOM，不对桌面页做任何操作。
        await page.locator(".slip-row", { hasText: created.id }).first().waitFor({ state: "visible", timeout: 10000 });
        const liveElapsedMs = Date.now() - createdSeenAt;
        const liveRowCount = await page.locator(".slip-row", { hasText: created.id }).count();
        if (liveRowCount !== 1) {
          throw new Error(`桌面列表里 ${created.id} 的行数为 ${liveRowCount}（期望恰好 1，事件驱动刷新不应产生重复行）`);
        }
        step.screenshots.push(
          await capture(page, `手机建单后桌面列表自动出现新行 ${created.id}（${liveElapsedMs}ms，未切页、未操作桌面）`, {
            selector: ".list-panel",
          }),
        );

        await mobilePage.locator(".slip-result").waitFor({ state: "visible", timeout: 20000 });
        const ratio = await waitCanvasRendered(mobilePage, ".paper canvas");
        const errorStatus = await mobilePage.locator(".paper-status.error").count();
        if (errorStatus > 0) {
          const text = await mobilePage.locator(".paper-status.error").first().innerText();
          throw new Error(`手机预览出现错误提示：${text.replace(/\s+/g, " ").trim()}`);
        }
        const resultText = (await mobilePage.locator(".success-card").innerText()).replace(/\s+/g, " ").trim();
        if (!resultText.includes(created.id) || !resultText.includes(created.amount_upper)) {
          throw new Error(`手机结果页缺少单号或金额大写：${resultText}`);
        }
        step.screenshots.push(
          await capture(mobilePage, "手机页提交成功：单号、金额大写与粘贴单预览", { selector: ".slip-result" }),
        );
        if (pageErrors.mobile.length > 0) {
          throw new Error(`手机页出现页面异常：${pageErrors.mobile.join(" | ")}`);
        }
        return `手机页无模板选择控件；建单 ${created.id} 的 template_id=${created.template_id}（等于当前模板），预览正常渲染（非白像素占比 ${ratio.toFixed(4)}）；桌面列表 ${liveElapsedMs}ms 自动出现新行（未切页），无页面异常`;
      },
    );

    // 10 手机页跟随模板变更（再填一张 / 提交失败自动重载 / 未声明 extra 丢弃）。
    await runStep(
      {
        action: "/m 手机页跟随模板变更",
        expected:
          "桌面切到 standard-a4-rb 后，「再填一张」按新模板重建表单（无「证明人」）并能按新模板建单；桌面切回 simple-a4-hw 而手机页未刷新时，提交被拒（400 field_required）后自动重载模板、保留已填公共字段、出现「证明人」与提示，补填后可建单；建单请求里模板未声明的 extra key 被丢弃、不落库",
        player: "mobile",
        failurePage: () => mobilePage,
      },
      async (step) => {
        if (!mobilePage) {
          throw new Error("上一步未打开手机页，无法验证模板变更");
        }
        // 手机页跟随模板变更 ①：桌面把当前模板切到 standard-a4-rb，「再填一张」必须按新模板
        // 重建表单（不再出现「证明人」），并能按新模板正常建单。
        const restartButton = mobilePage.getByRole("button", { name: "再填一张" });
        await setCurrentTemplate(base, "standard-a4-rb");
        await restartButton.click();
        await mobilePage.locator(".slip-form").waitFor({ state: "visible", timeout: 20000 });
        const headerRb = (await mobilePage.locator(".app-header").innerText()).replace(/\s+/g, " ").trim();
        if (!headerRb.includes("标准粘贴单（报销人）")) {
          throw new Error(`「再填一张」后页头未跟随新模板：${headerRb}`);
        }
        if ((await mobilePage.locator(mobileExtraFieldId("witness")).count()) !== 0) {
          throw new Error("「再填一张」后仍出现旧模板的「证明人」输入框");
        }
        await fillMobileForm(mobilePage, {
          summary: "购买文件夹与签字笔",
          amount: "36.80",
          handler: "赵六",
          attachments: "1",
        });
        step.screenshots.push(
          await capture(mobilePage, "桌面切到标准粘贴单（报销人）后「再填一张」：表单按新模板渲染，没有「证明人」", { selector: ".slip-form" }),
        );
        const [rbResp] = await Promise.all([
          mobilePage.waitForResponse(
            (resp) => resp.request().method() === "POST" && resp.url().endsWith("/api/slips"),
          ),
          mobilePage.getByRole("button", { name: "提交并生成 PDF" }).click(),
        ]);
        if (rbResp.status() !== 201) {
          throw new Error(`「再填一张」后按新模板建单失败：HTTP ${rbResp.status()}`);
        }
        const rbCreated = await rbResp.json();
        if (rbCreated.template_id !== "standard-a4-rb") {
          throw new Error(`「再填一张」后的单应绑定 standard-a4-rb，实际 ${rbCreated.template_id}`);
        }
        await mobilePage.locator(".slip-result").waitFor({ state: "visible", timeout: 20000 });

        // 手机页跟随模板变更 ②：先让手机页停在 standard-a4-rb 的表单上（此时桌面仍是
        // standard-a4-rb，「再填一张」重载到的也是它），再把桌面切回 simple-a4-hw——
        // 手机页不刷新，提交的就是过期模板的表单。服务端按 simple-a4-hw 拒绝
        // （缺 witness），页面应自动重载模板、保留已填公共字段、出现「证明人」
        // 输入框与一行提示，而不是只显示无从修正的错误。
        await restartButton.click();
        await mobilePage.locator(".slip-form").waitFor({ state: "visible", timeout: 20000 });
        const staleHeader = (await mobilePage.locator(".app-header").innerText()).replace(/\s+/g, " ").trim();
        if (!staleHeader.includes("标准粘贴单（报销人）") || (await mobilePage.locator(mobileExtraFieldId("witness")).count()) !== 0) {
          throw new Error(`切换前手机页应为 standard-a4-rb 的表单（无「证明人」）：${staleHeader}`);
        }
        await setCurrentTemplate(base, DEFAULT_TEMPLATE);
        await fillMobileForm(mobilePage, {
          summary: "购买硒鼓与打印纸",
          amount: "128.00",
          handler: "孙七",
        });
        // fillMobileForm 只在附件数为空时补填（默认 1），这里显式改成 3。
        await mobilePage.fill(MOBILE_FIELD_IDS.attachments, "3");
        const [rejectedResp] = await Promise.all([
          mobilePage.waitForResponse(
            (resp) => resp.request().method() === "POST" && resp.url().endsWith("/api/slips"),
          ),
          mobilePage.getByRole("button", { name: "提交并生成 PDF" }).click(),
        ]);
        if (rejectedResp.status() !== 400) {
          throw new Error(`按过期模板提交应被拒绝（400），实际 HTTP ${rejectedResp.status()}`);
        }
        const rejected = await rejectedResp.json();
        if (rejected.error !== "field_required") {
          throw new Error(`按过期模板提交的错误码应为 field_required，实际 ${rejected.error}`);
        }
        await mobilePage.locator(".form-notice").waitFor({ state: "visible", timeout: 10000 });
        const noticeText = (await mobilePage.locator(".form-notice").innerText()).replace(/\s+/g, " ").trim();
        if (noticeText !== "当前模板已变更，已按新模板更新表单") {
          throw new Error(`模板变更提示不符：${noticeText}`);
        }
        const witnessInput = mobilePage.locator(mobileExtraFieldId("witness"));
        await witnessInput.waitFor({ state: "visible", timeout: 10000 });
        const preserved = {
          summary: await mobilePage.inputValue(MOBILE_FIELD_IDS.summary),
          amount: await mobilePage.inputValue(MOBILE_FIELD_IDS.amount),
          date: await mobilePage.inputValue(MOBILE_FIELD_IDS.date),
          handler: await mobilePage.inputValue(MOBILE_FIELD_IDS.handler),
          attachments: await mobilePage.inputValue(MOBILE_FIELD_IDS.attachments),
        };
        for (const [key, want] of Object.entries({
          summary: "购买硒鼓与打印纸",
          amount: "128.00",
          handler: "孙七",
          attachments: "3",
        })) {
          if (preserved[key] !== want) {
            throw new Error(`重载模板后公共字段 ${key} 未保留：${preserved[key]}（期望 ${want}）`);
          }
        }
        if (!/^\d{4}-\d{2}-\d{2}$/.test(preserved.date)) {
          throw new Error(`重载模板后日期未保留：${preserved.date}`);
        }
        if ((await mobilePage.locator(".form-error").count()) !== 0) {
          throw new Error("重载模板后不应再显示无从修正的提交错误");
        }
        step.screenshots.push(
          await capture(mobilePage, "提交失败后自动重载模板：已填公共字段保留，出现「证明人」与提示", { selector: ".slip-form" }),
        );
        await witnessInput.fill("周八");
        const [retryResp] = await Promise.all([
          mobilePage.waitForResponse(
            (resp) => resp.request().method() === "POST" && resp.url().endsWith("/api/slips"),
          ),
          mobilePage.getByRole("button", { name: "提交并生成 PDF" }).click(),
        ]);
        if (retryResp.status() !== 201) {
          throw new Error(`重载模板后补填证明人再提交失败：HTTP ${retryResp.status()}`);
        }
        const retried = await retryResp.json();
        if (retried.template_id !== DEFAULT_TEMPLATE || retried.extra?.witness !== "周八") {
          throw new Error(`重载模板后建单结果不符：${JSON.stringify(retried)}`);
        }
        await mobilePage.locator(".slip-result").waitFor({ state: "visible", timeout: 20000 });

        // 手机页跟随模板变更 ③：建单请求里模板未声明的 extra key 被丢弃，不落库。
        const undeclaredResp = await fetch(`${base}/api/slips`, {
          method: "POST",
          headers: { "content-type": "application/json" },
          body: JSON.stringify({
            summary: "按旧模板提交的多余字段",
            handler: "吴九",
            source: "mobile",
            amount_cents: 5000,
            attachments: 1,
            extra: { witness: "郑十", future_field: "x" },
          }),
        });
        // 原生 fetch 的 Response.status 是数字属性（Playwright 的 Response 才是方法）。
        if (undeclaredResp.status !== 201) {
          throw new Error(`携带多余 extra key 的建单应成功：HTTP ${undeclaredResp.status}`);
        }
        const undeclared = await undeclaredResp.json();
        if (undeclared.template_id !== DEFAULT_TEMPLATE) {
          throw new Error(`手机建单应跟随当前模板 ${DEFAULT_TEMPLATE}，实际 ${undeclared.template_id}`);
        }
        if (JSON.stringify(undeclared.extra) !== JSON.stringify({ witness: "郑十" })) {
          throw new Error(`未声明的 extra key 应被丢弃，响应 extra = ${JSON.stringify(undeclared.extra)}`);
        }
        const undeclaredStored = await fetchSlip(base, undeclared.id);
        if (JSON.stringify(undeclaredStored.extra) !== JSON.stringify({ witness: "郑十" })) {
          throw new Error(`未声明的 extra key 不应落库，库内 extra = ${JSON.stringify(undeclaredStored.extra)}`);
        }

        if (pageErrors.mobile.length > 0) {
          throw new Error(`手机页出现页面异常：${pageErrors.mobile.join(" | ")}`);
        }
        return `切到 standard-a4-rb 后「再填一张」按新模板重建并建单 ${rbCreated.id}；切回 ${DEFAULT_TEMPLATE} 后提交被拒（400 field_required）→ 自动重载并保留公共字段，补填证明人后建单 ${retried.id}；未声明的 extra key（future_field）未落库；无页面异常`;
      },
    );

    // 11 摘要空白口径。
    await runStep(
      {
        action: "摘要空白口径（桌面/手机/服务端一致）",
        expected:
          "摘要「甲 乙 丙 丁 戊」在桌面新建页与手机页都显示「有效 5 字」并禁用提交，6 个有效字放行；服务端对同一摘要返回 400 summary_too_short",
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        await openBlankDesktopForm();
        await page.getByPlaceholder("例如：张三").fill(DEMO.handler);

        const mobile = await openMobilePage();
        try {
          await mobile.page.goto(`${base}/m/`, { waitUntil: "domcontentloaded" });
          const fillDesktop = async () => {};
          const detail = await assertSummaryWhitespaceRule({ baseUrl: base, page, fillDesktop, mobilePage: mobile.page });
          step.screenshots.push(
            await capture(page, "桌面新建页：摘要「甲 乙 丙 丁 戊」显示「有效 5 字」，提交按钮禁用", {
              selector: ".slip-form",
            }),
          );
          step.screenshots.push(
            await capture(mobile.page, "手机页（420×900）：同一摘要同样显示「有效 5 字」，提交按钮禁用", {
              selector: ".slip-form",
            }),
          );
          return detail;
        } finally {
          await mobile.close();
        }
      },
    );

    // 12 摘要长度上限同源。
    await runStep(
      {
        action: "摘要长度上限同源（桌面/手机/服务端一致）",
        expected:
          "两个模板接口下发的摘要上下限相同；桌面新建页与手机页的计数都读接口值：恰好上限个字时两端提示已达上限并可提交，手机端上限个 emoji 不被输入框提前截断，再多一个码点则计数显示「上限+1/上限」并禁用提交；服务端对上限个字的摘要返回 201，对上限+1 个字返回 400 field_too_long",
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        await openBlankDesktopForm();
        await page.getByPlaceholder("例如：张三").fill(DEMO.handler);

        const mobile = await openMobilePage();
        try {
          await mobile.page.goto(`${base}/m/`, { waitUntil: "domcontentloaded" });
          const fillDesktop = async () => {};
          const detail = await assertSummaryMaxLengthRule({ baseUrl: base, page, fillDesktop, mobilePage: mobile.page });
          step.screenshots.push(
            await capture(page, "桌面新建页：摘要恰好达到接口下发的上限，计数显示「上限/上限」并提示已达上限，可提交", {
              selector: ".slip-form",
            }),
          );
          step.screenshots.push(
            await capture(mobile.page, "手机页（420×900）：摘要比上限多一个码点，计数显示「上限+1/上限」，提交按钮禁用并提示超出上限", {
              selector: ".slip-form",
            }),
          );
          return detail;
        } finally {
          await mobile.close();
        }
      },
    );

    // 13 姓名长度口径。
    await runStep(
      {
        action: "姓名长度口径（桌面/手机/服务端一致）",
        expected:
          "经办人「19 字 + 1 个内部空格 + 1 字」（21 个码点）在手机端被本地拦截并提示「最多 20 个字」且不发 POST /api/slips；「20 字无空格」可提交并建单；桌面端同一输入同样本地拦截；服务端对 21 个码点返回 400 field_too_long",
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        await openBlankDesktopForm();

        const mobile = await openMobilePage();
        try {
          await mobile.page.goto(`${base}/m/`, { waitUntil: "domcontentloaded" });
          // 桌面表单填到「只差姓名」：摘要之外，金额与证明人都要填齐。
          const fillDesktop = async () => {
            await page.getByPlaceholder("例如：购买财务室办公用品一批（打印纸、文件夹）").fill("姓名长度口径-桌面");
            await page.getByPlaceholder("例如：1234.56").fill("1.00");
            const witness = page.getByPlaceholder("例如：李四");
            if ((await witness.count()) > 0) {
              await witness.fill("李四");
            }
          };
          const detail = await assertNameLengthRule({ baseUrl: base, page, fillDesktop, mobilePage: mobile.page });
          step.screenshots.push(
            await capture(mobile.page, "手机页（420×900）：「20 字无空格」的姓名可提交并建单（结果页）", {
              selector: ".slip-result",
            }),
          );
          step.screenshots.push(
            await capture(page, "桌面新建页：含内部空格的 21 码点姓名被本地拦截，提示「最多 20 字（当前 21 字）」", {
              selector: ".slip-form",
            }),
          );
          return detail;
        } finally {
          await mobile.close();
        }
      },
    );

    // 14 保存示例 PDF。
    await runStep(
      {
        action: "保存示例粘贴单 PDF",
        expected: "从服务下载本次创建的粘贴单 PDF，文件以 %PDF- 开头且大小合理；服务端金额大写与输入一致",
        player: "main",
      },
      async (step) => {
        if (!desktopSlipId) {
          throw new Error("未创建粘贴单，无法保存示例 PDF");
        }
        // 上一步把主页面停在了新建页：回到示例单的全屏预览再截图。
        await page.getByRole("button", { name: "取消" }).click();
        await openSlipPreview(page, desktopSlipId);
        const resp = await fetch(`${base}/api/slips/${encodeURIComponent(desktopSlipId)}/pdf`);
        if (!resp.ok) {
          throw new Error(`下载 PDF 失败：HTTP ${resp.status} ${await resp.text()}`);
        }
        const buf = Buffer.from(await resp.arrayBuffer());
        if (buf.subarray(0, 5).toString("latin1") !== "%PDF-") {
          throw new Error("下载内容不是 PDF（缺少 %PDF- 魔数）");
        }
        if (buf.length < 10240) {
          throw new Error(`PDF 过小：${buf.length} 字节`);
        }
        writeFileSync(path.join(outDir, PDF_NAME), buf);
        pdfInfo = { exists: true, sizeBytes: buf.length };
        // 主页面仍停在预览：给报告留下「示例 PDF 对应的预览界面」。
        try {
          step.screenshots.push(
            await capture(page, "示例 PDF 对应的预览界面（与下载文件是同一份服务端数据）", { selector: ".pdf-pages" }),
          );
        } catch {
          // 截图失败不影响 PDF 交付。
        }

        const slipsResp = await fetch(`${base}/api/slips?status=active`);
        if (!slipsResp.ok) {
          throw new Error(`读取粘贴单列表失败：HTTP ${slipsResp.status}`);
        }
        const body = await slipsResp.json();
        const slip = (body.slips ?? []).find((item) => item.id === desktopSlipId);
        if (!slip) {
          throw new Error("列表中找不到刚创建的粘贴单");
        }
        if (slip.amount_upper !== DEMO.amountUpper) {
          throw new Error(`服务端金额大写不符：${slip.amount_upper}`);
        }
        return `已保存 ${PDF_NAME}（${Math.round(buf.length / 1024)} KB），服务端大写「${slip.amount_upper}」`;
      },
    );

    // 15 数据安全（概况 / 导出 / 导入校验）。
    await runStep(
      {
        action: "数据安全（概况/导出/导入校验）",
        expected:
          "「数据安全」页显示数据目录、目录来源、数据库大小与单据数且与 GET /api/data/info 一致；GET /api/data/export 返回 PK 魔数 zip、Content-Disposition 为 zhan-tie-dan-backup-YYYYMMDD-HHmmss.zip，zip 含 manifest.json / zhan-tie-dan.db / config.json 且 manifest.format=zhan-tie-dan-backup-v1；POST /api/data/import 传损坏文件返回 400 invalid_backup",
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        const infoResp = await fetch(`${base}/api/data/info`);
        if (!infoResp.ok) {
          throw new Error(`GET /api/data/info 失败：HTTP ${infoResp.status} ${await infoResp.text()}`);
        }
        const info = await infoResp.json();
        if (typeof info.data_dir !== "string" || info.data_dir === "") {
          throw new Error(`GET /api/data/info 的 data_dir 为空：${JSON.stringify(info)}`);
        }
        if (!["env", "pointer", "default"].includes(info.data_dir_source)) {
          throw new Error(`GET /api/data/info 的 data_dir_source 应为 env/pointer/default，实际 ${JSON.stringify(info.data_dir_source)}`);
        }
        if (info.data_dir_bound !== true) {
          throw new Error(`GET /api/data/info 的 data_dir_bound 应为 true，实际 ${JSON.stringify(info.data_dir_bound)}`);
        }
        if (!Number.isInteger(info.slip_count) || info.slip_count <= 0) {
          throw new Error(`GET /api/data/info 的 slip_count 应大于 0，实际 ${info.slip_count}`);
        }

        await page.locator(".app-nav button", { hasText: "数据安全" }).click();
        await page.locator(".data-safety .data-info").waitFor({ state: "visible", timeout: 10000 });
        const dirPath = (await page.locator(".data-safety .data-dir-path").innerText()).trim();
        if (dirPath !== info.data_dir) {
          throw new Error(`数据安全页的数据目录应为 ${info.data_dir}，实际 ${dirPath}`);
        }
        const dirsResp = await fetch(`${base}/api/data/dirs`);
        if (!dirsResp.ok) {
          throw new Error(`GET /api/data/dirs 失败：HTTP ${dirsResp.status} ${await dirsResp.text()}`);
        }
        const dirsBody = await dirsResp.json();
        if (dirsBody.current !== info.data_dir || !Array.isArray(dirsBody.dirs)) {
          throw new Error(`GET /api/data/dirs 响应不符：${JSON.stringify(dirsBody)}`);
        }
        for (const item of dirsBody.dirs) {
          if (typeof item.path !== "string" || typeof item.name !== "string" || item.name === "" || typeof item.is_default !== "boolean" || typeof item.is_current !== "boolean" || typeof item.in_use !== "boolean") {
            throw new Error(`GET /api/data/dirs 的 dirs 元素不符：${JSON.stringify(item)}`);
          }
        }
        const workdirsResp = await fetch(`${base}/api/workdirs`);
        if (!workdirsResp.ok) {
          throw new Error(`GET /api/workdirs 失败：HTTP ${workdirsResp.status} ${await workdirsResp.text()}`);
        }
        const workdirsBody = await workdirsResp.json();
        if (!Array.isArray(workdirsBody.workdirs) || workdirsBody.workdirs.length === 0) {
          throw new Error(`GET /api/workdirs 的 workdirs 不应为空：${JSON.stringify(workdirsBody)}`);
        }
        if (workdirsBody.chooser_url !== "") {
          throw new Error(`headless 下 GET /api/workdirs 的 chooser_url 应为空串：${JSON.stringify(workdirsBody.chooser_url)}`);
        }
        for (const item of workdirsBody.workdirs) {
          if (typeof item.path !== "string" || typeof item.state !== "string" || typeof item.configured_port !== "number" || typeof item.effective_port !== "number") {
            throw new Error(`GET /api/workdirs 的 workdirs 元素不符：${JSON.stringify(item)}`);
          }
        }
        if (workdirsBody.workdirs[0].state !== "running") {
          throw new Error(`headless 正常监听下 workdir state 应为 running：${JSON.stringify(workdirsBody.workdirs[0])}`);
        }
        if (!(await page.locator(".data-safety .data-dir-manager").isVisible())) {
          throw new Error("数据安全页缺少 .data-dir-manager 数据目录管理区块");
        }
        if (!(await page.locator(".data-safety .data-dir-manager .data-dir-add").count())) {
          throw new Error("数据目录管理缺少 .data-dir-add 添加数据目录… 按钮");
        }
        if (!(await page.locator(".data-safety .workdir-manager .workdir-rename").count())) {
          throw new Error("工作目录管理缺少 .workdir-rename 重命名按钮");
        }
        if (!(await page.locator(".app-header .workdir-switcher").count())) {
          throw new Error("主窗口顶栏缺少 .workdir-switcher 工作目录切换器");
        }
        await page.locator(".app-header .workdir-switcher-button").click();
        if ((await page.locator(".app-header .workdir-switcher-chooser").count()) > 0) {
          throw new Error("headless 下不应显示「返回工作目录选择页」入口");
        }
        await page.locator(".app-header .workdir-switcher-button").click();
        if ((await page.locator(".data-safety .change-data-dir").count()) > 0) {
          throw new Error("数据安全页不应再出现旧的 .change-data-dir 更换数据目录入口");
        }
        const infoText = (await page.locator(".data-safety .data-info").innerText()).replace(/\s+/g, " ").trim();
        if (!infoText.includes("目录来源")) {
          throw new Error(`数据安全页应显示目录来源，实际：${infoText}`);
        }
        const dbText = formatBytesText(info.db_bytes);
        if (!infoText.includes(`数据库大小 ${dbText}`)) {
          throw new Error(`数据安全页应显示数据库大小 ${dbText}，实际：${infoText}`);
        }
        if (!infoText.includes(`${info.slip_count} 有效 · ${info.voided_count} 已作废`)) {
          throw new Error(`数据安全页应显示「${info.slip_count} 有效 · ${info.voided_count} 已作废」，实际：${infoText}`);
        }
        if (!infoText.includes(`v${info.schema_version}`)) {
          throw new Error(`数据安全页应显示 schema 版本 v${info.schema_version}，实际：${infoText}`);
        }
        step.screenshots.push(
          await capture(page, "数据安全页：数据目录、数据库大小与单据数（与 GET /api/data/info 一致）", {
            selector: ".data-safety .data-info",
          }),
        );

        const exportResp = await fetch(`${base}/api/data/export`);
        if (!exportResp.ok) {
          throw new Error(`GET /api/data/export 失败：HTTP ${exportResp.status} ${await exportResp.text()}`);
        }
        const disposition = exportResp.headers.get("content-disposition") ?? "";
        if (!/attachment;\s*filename="?zhan-tie-dan-backup-\d{8}-\d{6}\.zip"?/i.test(disposition)) {
          throw new Error(`导出备份的 Content-Disposition 文件名不符：${disposition}`);
        }
        const zipBuf = Buffer.from(await exportResp.arrayBuffer());
        if (zipBuf.length < 4 || zipBuf.subarray(0, 4).toString("latin1") !== "PK\x03\x04") {
          throw new Error("导出内容不是 zip（缺少 PK\\x03\\x04 魔数）");
        }
        const entries = readZipEntries(zipBuf);
        const names = entries.map((entry) => entry.name);
        for (const required of ["manifest.json", "zhan-tie-dan.db", "config.json"]) {
          if (!names.includes(required)) {
            throw new Error(`导出备份缺少条目 ${required}：${names.join(" / ")}`);
          }
        }
        const manifestEntry = entries.find((entry) => entry.name === "manifest.json");
        const manifest = JSON.parse(readZipEntry(zipBuf, manifestEntry).toString("utf8"));
        if (manifest.format !== "zhan-tie-dan-backup-v1") {
          throw new Error(`manifest.format 应为 zhan-tie-dan-backup-v1，实际 ${JSON.stringify(manifest.format)}`);
        }

        const badBackupPath = path.join(workDir, "invalid-backup.zip");
        writeFileSync(badBackupPath, Buffer.from("this is definitely not a zip file", "utf8"));
        const importResp = await fetch(`${base}/api/data/import`, {
          method: "POST",
          headers: { "content-type": "application/json" },
          body: JSON.stringify({ path: badBackupPath }),
        });
        const importBody = await importResp.json().catch(() => ({}));
        if (importResp.status !== 400 || importBody.error !== "invalid_backup") {
          throw new Error(
            `损坏备份导入应返回 400 invalid_backup，实际 HTTP ${importResp.status} ${JSON.stringify(importBody)}`,
          );
        }
        return `数据概况 data_dir=${info.data_dir}，db=${dbText}，单据 ${info.slip_count} 有效/${info.voided_count} 已作废，schema v${info.schema_version}；导出 zip ${Math.round(zipBuf.length / 1024)} KB，条目 ${names.join(" / ")}，manifest format=${manifest.format}；损坏备份返回 400 invalid_backup`;
      },
    );

    // 16 网络设置与端口风险提示。
    await runStep(
      {
        action: "网络设置与端口风险提示",
        expected:
          "GET /api/app/info 返回 configured_port/effective_port/port_source/port_conflict/lan_available；GET /api/settings/network 200 且端口与 app/info 一致；数据安全页 .network-settings 的 .network-port-current 含端口数字、.network-port-source 显示 env 来源（headless 由 ZTD_HTTP_PORT 指定）；env 覆盖下 .network-port-input 与 .network-port-save 均禁用且 PUT 返回 409 env_override；手机填单页出现 .poster-port（含配置/生效端口）与「修改端口」按钮（env 下禁用）；GET /api/qrcode.png 正常返回 200；构建产物包含「已打印的二维码海报将失效」确认文案",
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        const infoResp = await fetch(`${base}/api/app/info`);
        if (!infoResp.ok) {
          throw new Error(`GET /api/app/info 失败：HTTP ${infoResp.status} ${await infoResp.text()}`);
        }
        const appInfo = await infoResp.json();
        for (const key of ["configured_port", "effective_port"]) {
          if (!Number.isInteger(appInfo[key]) || appInfo[key] < 1024 || appInfo[key] > 65535) {
            throw new Error(`GET /api/app/info 的 ${key} 应为 1024–65535 的整数，实际 ${JSON.stringify(appInfo[key])}`);
          }
        }
        if (!["config", "env"].includes(appInfo.port_source)) {
          throw new Error(`GET /api/app/info 的 port_source 应为 config/env，实际 ${JSON.stringify(appInfo.port_source)}`);
        }
        if (appInfo.port_conflict !== "" || appInfo.lan_available !== true) {
          throw new Error(`headless 正常监听下 port_conflict 应为空且 lan_available=true，实际 ${JSON.stringify(appInfo)}`);
        }
        if (!appInfo.service_state || appInfo.service_state.state !== "running") {
          throw new Error(`GET /api/app/info 的 service_state 应为 running：${JSON.stringify(appInfo.service_state)}`);
        }

        const networkResp = await fetch(`${base}/api/settings/network`);
        if (!networkResp.ok) {
          throw new Error(`GET /api/settings/network 失败：HTTP ${networkResp.status} ${await networkResp.text()}`);
        }
        const network = await networkResp.json();
        if (
          network.port !== appInfo.configured_port ||
          network.effective_port !== appInfo.effective_port ||
          network.port_source !== appInfo.port_source ||
          typeof network.restart_required !== "boolean"
        ) {
          throw new Error(`GET /api/settings/network 与 /api/app/info 不一致：${JSON.stringify(network)} vs ${JSON.stringify(appInfo)}`);
        }

        const envPut = await fetch(`${base}/api/settings/network`, {
          method: "PUT",
          headers: { "content-type": "application/json" },
          body: JSON.stringify({ port: appInfo.configured_port === 65535 ? 65534 : appInfo.configured_port + 1 }),
        });
        const envPutBody = await envPut.json().catch(() => ({}));
        if (envPut.status !== 409 || envPutBody.error !== "env_override") {
          throw new Error(`env 覆盖下 PUT /api/settings/network 应返回 409 env_override，实际 HTTP ${envPut.status} ${JSON.stringify(envPutBody)}`);
        }

        await page.locator(".app-nav button", { hasText: "数据安全" }).click();
        await page.locator(".data-safety .network-settings").waitFor({ state: "visible", timeout: 10000 });
        await page.locator(".data-safety .network-port-current").waitFor({ state: "visible", timeout: 10000 });
        const portCurrentText = (await page.locator(".data-safety .network-port-current").innerText()).replace(/\s+/g, " ").trim();
        for (const port of [appInfo.configured_port, appInfo.effective_port]) {
          if (!portCurrentText.includes(String(port))) {
            throw new Error(`数据安全页 .network-port-current 应包含端口 ${port}：${portCurrentText}`);
          }
        }
        const portSourceText = (await page.locator(".data-safety .network-port-source").innerText()).replace(/\s+/g, " ").trim();
        if (!portSourceText.includes("env") || !portSourceText.includes("ZTD_HTTP_PORT")) {
          throw new Error(`数据安全页 .network-port-source 应显示 env 来源（ZTD_HTTP_PORT）：${portSourceText}`);
        }
        const portInput = page.locator(".data-safety .network-port-input");
        if ((await portInput.count()) !== 1 || !(await portInput.isDisabled())) {
          throw new Error("env 覆盖下数据安全页 .network-port-input 应存在且禁用");
        }
        const portSave = page.locator(".data-safety .network-port-save");
        if ((await portSave.count()) !== 1 || !(await portSave.isDisabled())) {
          throw new Error("env 覆盖下数据安全页 .network-port-save 应存在且禁用");
        }
        step.screenshots.push(
          await capture(page, "数据安全页网络设置：显示配置/生效端口与 env 来源，输入与保存均禁用", {
            selector: ".data-safety .network-settings",
          }),
        );

        await page.locator(".app-nav button", { hasText: "粘贴单列表" }).click();
        await page.locator(".list-panel").waitFor({ state: "visible", timeout: 10000 });
        await page.locator(".list-toolbar").getByRole("button", { name: "手机填单" }).click();
        await page.locator(".mobile-entry").waitFor({ state: "visible", timeout: 10000 });
        const posterPort = page.locator(".mobile-entry .poster-port");
        await posterPort.waitFor({ state: "visible", timeout: 10000 });
        await page.waitForFunction(
          (expected) => (document.querySelector(".mobile-entry .poster-port")?.textContent ?? "").includes(expected),
          String(appInfo.configured_port),
          { timeout: 10000 },
        );
        const posterPortText = (await posterPort.innerText()).replace(/\s+/g, " ").trim();
        for (const port of [appInfo.configured_port, appInfo.effective_port]) {
          if (!posterPortText.includes(String(port))) {
            throw new Error(`手机填单页 .poster-port 应包含端口 ${port}：${posterPortText}`);
          }
        }
        const modifyBtn = page.locator(".mobile-entry").getByRole("button", { name: "修改端口" });
        if ((await modifyBtn.count()) !== 1) {
          throw new Error("手机填单页缺少「修改端口」按钮");
        }
        if (!(await modifyBtn.isDisabled())) {
          throw new Error("env 覆盖下手机填单页「修改端口」按钮应禁用");
        }
        step.screenshots.push(
          await capture(page, "手机填单页海报区：显示 .poster-port 与「修改端口」（env 下禁用）", {
            selector: ".mobile-entry .poster-port-block",
          }),
        );

        const qrResp = await fetch(`${base}/api/qrcode.png`);
        if (qrResp.status !== 200) {
          throw new Error(`正常状态下 GET /api/qrcode.png 应返回 200，实际 HTTP ${qrResp.status} ${await qrResp.text()}`);
        }
        const qrType = qrResp.headers.get("content-type") ?? "";
        if (!qrType.startsWith("image/png")) {
          throw new Error(`GET /api/qrcode.png 的 Content-Type 应为 image/png，实际 ${qrType || "空"}`);
        }
        const qrPort = qrResp.headers.get("x-effective-port");
        if (qrPort !== String(appInfo.effective_port)) {
          throw new Error(`GET /api/qrcode.png 的 X-Effective-Port 应为 ${appInfo.effective_port}，实际 ${qrPort}`);
        }

        const confirmCopy = "已打印的二维码海报将失效";
        const assetsDir = path.join(distDir, "assets");
        if (!existsSync(assetsDir)) {
          throw new Error(`构建产物目录不存在：${assetsDir}`);
        }
        const bundleFiles = readdirSync(assetsDir).filter((name) => name.endsWith(".js"));
        const confirmFound = bundleFiles.some((name) => readFileSync(path.join(assetsDir, name), "utf8").includes(confirmCopy));
        if (!confirmFound) {
          throw new Error(`构建产物中未找到修改端口确认文案「${confirmCopy}」`);
        }

        return `app/info：配置端口 ${appInfo.configured_port}、生效端口 ${appInfo.effective_port}、来源 ${appInfo.port_source}、无冲突；数据安全页端口/来源正确且 env 下输入与保存禁用（PUT 409 env_override）；手机页 .poster-port「${posterPortText}」与「修改端口」存在（禁用）；二维码 200（X-Effective-Port=${qrPort}）；确认文案存在于 ${bundleFiles.length} 个 JS 产物之一`;
      },
    );

    // 17 模板设置空白模板预览。
    await runStep(
      {
        action: "模板设置空白模板预览",
        expected:
          "模板设置页 8 张模板卡片都有「预览」按钮（.template-card-preview，且都不在 .template-card-body 内）；点 simple-a4-hw-payee 的预览打开 .template-preview-dialog（role=dialog aria-modal=true）：标题「模板预览」、模板名「简明粘贴单（经办人+证明人+收款方）」、.template-preview-blank「空白模板（未填数据）」、大尺寸 .template-preview-paper svg（宽 ≥ 800px）且含「收款方：」等预印标签、无示例数据；关闭按钮 / Esc / 点遮罩均可关且不改当前模板与已选模板；改标签覆盖与预印色后重开预览按最新显示",
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        const settingsBefore = await fetchTemplateSettings(base);
        const templateBefore = settingsBefore.template;
        await page.locator(".app-nav button", { hasText: "模板设置" }).click();
        await page.locator(".template-picker").waitFor({ state: "visible", timeout: 10000 });

        const selectedBefore = await page
          .locator(".template-card.is-selected .template-card-body")
          .getAttribute("data-template-id");
        const previewButtons = page.locator(".template-card-preview");
        const previewButtonCount = await previewButtons.count();
        if (previewButtonCount !== TEMPLATE_IDS.length) {
          throw new Error(`.template-card-preview 应恰有 ${TEMPLATE_IDS.length} 个，实际 ${previewButtonCount}`);
        }
        for (const templateId of TEMPLATE_IDS) {
          if ((await page.locator(`.template-card-preview[data-template-id="${templateId}"]`).count()) !== 1) {
            throw new Error(`模板 ${templateId} 的卡片缺少 .template-card-preview 按钮`);
          }
        }
        if ((await page.locator(".template-card-body .template-card-preview").count()) !== 0) {
          throw new Error("「预览」按钮不应嵌在 .template-card-body 按钮内部");
        }
        step.screenshots.push(
          await capture(page, "模板设置页：8 张模板卡片都有「预览」按钮", { selector: ".template-picker" }),
        );

        const payeeButton = page.locator('.template-card-preview[data-template-id="simple-a4-hw-payee"]');
        await payeeButton.click();
        const dialog = page.locator(".template-preview-dialog");
        await dialog.waitFor({ state: "visible", timeout: 5000 });
        if ((await dialog.getAttribute("role")) !== "dialog" || (await dialog.getAttribute("aria-modal")) !== "true") {
          throw new Error(".template-preview-dialog 应为 role=dialog aria-modal=true");
        }
        const dialogText = (await dialog.innerText()).replace(/\s+/g, " ");
        for (const needle of ["模板预览", "简明粘贴单（经办人+证明人+收款方）", "空白模板（未填数据）", "模板 ID：simple-a4-hw-payee"]) {
          if (!dialogText.includes(needle)) {
            throw new Error(`模板预览弹层缺少「${needle}」`);
          }
        }
        const previewTexts = (await page.locator(".template-preview-paper svg text").allTextContents()).map((text) =>
          text.trim(),
        );
        for (const needle of ["收款方：", "证明人：", "经办人："]) {
          if (!previewTexts.some((text) => text.includes(needle))) {
            throw new Error(`模板预览空白版式缺少预印标签「${needle}」`);
          }
        }
        if (previewTexts.some((text) => text.includes(DEMO.summary) || text.includes("张三"))) {
          throw new Error("模板预览不应出现示例数据");
        }
        const svgBox = await page.locator(".template-preview-paper svg").boundingBox();
        if (!svgBox || svgBox.width < 800) {
          throw new Error(`模板预览版式图应为大尺寸（宽 ≥ 800px），实际 ${svgBox ? Math.round(svgBox.width) : "无"}`);
        }
        step.screenshots.push(
          await capture(page, "模板设置空白模板预览弹层：模板名 + 空白模板（未填数据） + 大尺寸空白版式", {
            selector: ".template-preview-dialog",
          }),
        );

        await page.locator(".template-preview-close").click();
        await dialog.waitFor({ state: "hidden", timeout: 5000 });
        await payeeButton.click();
        await dialog.waitFor({ state: "visible", timeout: 5000 });
        await page.keyboard.press("Escape");
        await dialog.waitFor({ state: "hidden", timeout: 5000 });
        await payeeButton.click();
        await dialog.waitFor({ state: "visible", timeout: 5000 });
        await page.locator(".template-preview-overlay").click({ position: { x: 5, y: 5 } });
        await dialog.waitFor({ state: "hidden", timeout: 5000 });

        const settingsAfter = await fetchTemplateSettings(base);
        if (settingsAfter.template !== templateBefore) {
          throw new Error(`点预览改动了当前模板：${templateBefore} → ${settingsAfter.template}`);
        }
        const selectedAfter = await page
          .locator(".template-card.is-selected .template-card-body")
          .getAttribute("data-template-id");
        if (selectedAfter !== selectedBefore) {
          throw new Error(`点预览改动了已选模板：${selectedBefore} → ${selectedAfter}`);
        }

        const putLabels = async (labels) => {
          const resp = await fetch(`${base}/api/settings/template-labels`, {
            method: "PUT",
            headers: { "content-type": "application/json" },
            body: JSON.stringify({ template: "simple-a4-hw-payee", labels }),
          });
          if (!resp.ok) {
            throw new Error(`保存标签覆盖失败：HTTP ${resp.status} ${await resp.text()}`);
          }
        };
        const reopenSettingsAndPreview = async () => {
          await page.reload({ waitUntil: "domcontentloaded" });
          await page.locator(".app-nav button", { hasText: "模板设置" }).click();
          await page.locator(".template-picker").waitFor({ state: "visible", timeout: 10000 });
          await payeeButton.click();
          await dialog.waitFor({ state: "visible", timeout: 5000 });
        };

        await putLabels({ payee: "交款单位" });
        try {
          await reopenSettingsAndPreview();
          const overriddenTexts = (await page.locator(".template-preview-paper svg text").allTextContents()).map((text) =>
            text.trim(),
          );
          if (!overriddenTexts.some((text) => text.includes("交款单位："))) {
            throw new Error("标签覆盖后重开预览未按最新标签显示（缺少「交款单位：」）");
          }
          step.screenshots.push(
            await capture(page, "标签覆盖「收款方」→「交款单位」后重开预览按最新显示", {
              selector: ".template-preview-dialog",
            }),
          );
          await page.locator(".template-preview-close").click();
          await dialog.waitFor({ state: "hidden", timeout: 5000 });
        } finally {
          await putLabels({});
        }

        await setPrintColor(base, CUSTOM_PRINT_COLOR);
        try {
          await reopenSettingsAndPreview();
          const fill = await page.evaluate(() => {
            const el = [...document.querySelectorAll(".template-preview-paper svg text")].find((node) =>
              (node.textContent ?? "").includes("收款方："),
            );
            return el ? el.getAttribute("fill") : null;
          });
          if ((fill ?? "").toUpperCase() !== CUSTOM_PRINT_COLOR) {
            throw new Error(`预印色 ${CUSTOM_PRINT_COLOR} 后重开预览的标签 fill 应为新色，实际 ${fill}`);
          }
          step.screenshots.push(
            await capture(page, `预印色 ${CUSTOM_PRINT_COLOR} 后重开预览按最新颜色显示`, {
              selector: ".template-preview-dialog",
            }),
          );
          await page.locator(".template-preview-close").click();
          await dialog.waitFor({ state: "hidden", timeout: 5000 });
        } finally {
          await setPrintColor(base, DEFAULT_PRINT_COLOR);
        }

        return `8 张模板卡均有 .template-card-preview（${previewButtonCount} 个，非嵌套）；simple-a4-hw-payee 弹层：模板名 +「空白模板（未填数据）」+ 空白版式 svg 宽 ${Math.round(svgBox.width)}px 含「收款方：」「证明人：」「经办人：」等标签、无示例数据；关闭按钮 / Esc / 点遮罩可关且当前模板 ${templateBefore} 与已选模板 ${selectedBefore} 不变；标签覆盖「交款单位」与预印色 ${CUSTOM_PRINT_COLOR} 后重开均按最新显示并已恢复`;
      },
    );

    // 18 同字段模板样式切换（v0.7.13）。
    await runStep(
      {
        action: "同字段模板样式切换",
        expected:
          "API：POST /api/slips 建 simple-a4-hw 单并带 switchable_templates=[standard-a4-hw]；PUT /api/slips/{id}/template {\"template_id\":\"standard-a4-hw\"} → 200，template_id/template_name/fields 换新，summary/handler/amount_cents/amount_upper/slip_date/attachments/extra.witness 逐项不变；切回 simple-a4-hw 成功；切 standard-a4-rb（字段集合不同）→ 409 incompatible_template；作废单切换 → 409 not_active。UI：有效单行有 .row-switch-btn「换样式」；点击弹 .switch-style-dialog（含单号、当前→目标模板名与「字段内容不变」）；取消 / Esc / 点遮罩均无改动；确认后行 .template-tag 变为目标模板名、出现成功提示、右侧预览 PDF 重新渲染（canvas 非白）；作废单行无 .row-switch-btn；防回归：对选中单计数 GET /api/slips/{id}/pdf，派发 window focus（后台列表刷新、单据未变）后 PDF 请求数不增，确认切换模板后必须重新请求 PDF 并按新版式渲染",
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        const postSlip = async (templateId) => {
          const resp = await fetch(`${base}/api/slips`, {
            method: "POST",
            headers: { "content-type": "application/json" },
            body: JSON.stringify({
              summary: "验收演示-换样式测试单",
              handler: DEMO.handler,
              source: "desktop",
              template_id: templateId,
              amount_cents: 123456,
              slip_date: todayISO(),
              attachments: 2,
              extra: { witness: "李四" },
            }),
          });
          if (resp.status !== 201) {
            throw new Error(`建单失败：HTTP ${resp.status} ${await resp.text()}`);
          }
          return resp.json();
        };
        const putTemplate = async (slipId, templateId) => {
          const resp = await fetch(`${base}/api/slips/${slipId}/template`, {
            method: "PUT",
            headers: { "content-type": "application/json" },
            body: JSON.stringify({ template_id: templateId }),
          });
          const body = await resp.json().catch(() => ({}));
          return { status: resp.status, body };
        };
        const getSlip = async (slipId) => {
          const resp = await fetch(`${base}/api/slips/${slipId}`);
          if (!resp.ok) {
            throw new Error(`GET slip ${slipId} 失败：HTTP ${resp.status}`);
          }
          return resp.json();
        };

        const sw = await postSlip("simple-a4-hw");
        if (
          !Array.isArray(sw.switchable_templates) ||
          sw.switchable_templates.length !== 1 ||
          sw.switchable_templates[0]?.id !== "standard-a4-hw"
        ) {
          throw new Error(`建单响应 switchable_templates 应恰为 standard-a4-hw：${JSON.stringify(sw.switchable_templates)}`);
        }
        const picked = (slipBody) => ({
          summary: slipBody.summary,
          handler: slipBody.handler,
          amount_cents: slipBody.amount_cents,
          amount_upper: slipBody.amount_upper,
          slip_date: slipBody.slip_date,
          attachments: slipBody.attachments,
          witness: slipBody.extra?.witness,
        });
        const before = picked(sw);

        const toStd = await putTemplate(sw.id, "standard-a4-hw");
        if (
          toStd.status !== 200 ||
          toStd.body.template_id !== "standard-a4-hw" ||
          toStd.body.template_name !== "标准粘贴单（经办人+证明人）"
        ) {
          throw new Error(`切换到 standard-a4-hw 失败：HTTP ${toStd.status} ${JSON.stringify(toStd.body)}`);
        }
        const after = picked(toStd.body);
        for (const key of Object.keys(before)) {
          if (JSON.stringify(after[key]) !== JSON.stringify(before[key])) {
            throw new Error(`切换后字段 ${key} 变了：${JSON.stringify(before[key])} → ${JSON.stringify(after[key])}`);
          }
        }
        const labelOf = (slipBody, key) => (slipBody.fields ?? []).find((f) => f.key === key)?.label ?? "";
        if (
          labelOf(toStd.body, "summary") !== "事由" ||
          labelOf(toStd.body, "amount") !== "合计金额" ||
          labelOf(toStd.body, "attachments") !== "单据及附件共"
        ) {
          throw new Error(`切换后 fields 未按标准模板标签返回：${JSON.stringify((toStd.body.fields ?? []).map((f) => [f.key, f.label]))}`);
        }
        if (toStd.body.switchable_templates?.[0]?.id !== "simple-a4-hw") {
          throw new Error(`切换后 switchable_templates 应指向 simple-a4-hw：${JSON.stringify(toStd.body.switchable_templates)}`);
        }

        const back = await putTemplate(sw.id, "simple-a4-hw");
        if (back.status !== 200 || back.body.template_id !== "simple-a4-hw") {
          throw new Error(`切回 simple-a4-hw 失败：HTTP ${back.status} ${JSON.stringify(back.body)}`);
        }
        const incompatible = await putTemplate(sw.id, "standard-a4-rb");
        if (incompatible.status !== 409 || incompatible.body.error !== "incompatible_template") {
          throw new Error(
            `切到字段不同的 standard-a4-rb 应 409 incompatible_template，实际 HTTP ${incompatible.status} ${JSON.stringify(incompatible.body)}`,
          );
        }

        const voidSlip = await postSlip("simple-a4-hw");
        const voidResp = await fetch(`${base}/api/slips/${voidSlip.id}/void`, {
          method: "POST",
          headers: { "content-type": "application/json" },
        });
        if (voidResp.status !== 200) {
          throw new Error(`作废测试单失败：HTTP ${voidResp.status} ${await voidResp.text()}`);
        }
        const notActive = await putTemplate(voidSlip.id, "standard-a4-hw");
        if (notActive.status !== 409 || notActive.body.error !== "not_active") {
          throw new Error(
            `作废单切换应 409 not_active，实际 HTTP ${notActive.status} ${JSON.stringify(notActive.body)}`,
          );
        }

        // UI 级：回列表，对有效单行做「换样式」全流程。
        await page.locator(".app-nav button", { hasText: "粘贴单列表" }).click();
        await page.locator(".list-panel").waitFor({ state: "visible", timeout: 10000 });
        const row = page.locator(`.slip-row[data-slip-id="${sw.id}"]`);
        await row.waitFor({ state: "visible", timeout: 10000 });
        const switchBtn = row.locator(".row-switch-btn");
        if ((await switchBtn.count()) !== 1) {
          throw new Error("有效单行缺少 .row-switch-btn「换样式」按钮");
        }
        const initialTag = await row.locator(".template-tag").innerText();
        if (!initialTag.includes("简明粘贴单")) {
          throw new Error(`初始行模板标签不是简明粘贴单：${initialTag}`);
        }
        step.screenshots.push(
          await capture(page, "有效单行出现「换样式」按钮", { selector: `.slip-row[data-slip-id="${sw.id}"]` }),
        );

        const dialog = page.locator(".switch-style-dialog");
        const assertDialogCopy = async () => {
          await dialog.waitFor({ state: "visible", timeout: 5000 });
          const text = (await dialog.innerText()).replace(/\s+/g, " ");
          for (const needle of [sw.id, "简明粘贴单（经办人+证明人）", "标准粘贴单（经办人+证明人）", "字段内容不变"]) {
            if (!text.includes(needle)) {
              throw new Error(`换样式确认弹层缺少「${needle}」：${text}`);
            }
          }
        };

        await switchBtn.click();
        await assertDialogCopy();
        step.screenshots.push(
          await capture(page, "换样式二次确认弹层：当前 → 目标模板名 + 字段内容不变", {
            selector: ".switch-style-dialog",
          }),
        );
        await dialog.getByRole("button", { name: "取消" }).click();
        await dialog.waitFor({ state: "hidden", timeout: 5000 });
        await switchBtn.click();
        await dialog.waitFor({ state: "visible", timeout: 5000 });
        await page.keyboard.press("Escape");
        await dialog.waitFor({ state: "hidden", timeout: 5000 });
        await switchBtn.click();
        await dialog.waitFor({ state: "visible", timeout: 5000 });
        await page.locator(".switch-style-overlay").click({ position: { x: 5, y: 5 } });
        await dialog.waitFor({ state: "hidden", timeout: 5000 });
        if ((await getSlip(sw.id)).template_id !== "simple-a4-hw") {
          throw new Error("取消 / Esc / 点遮罩改动了单据数据");
        }
        if ((await row.locator(".template-tag").innerText()) !== initialTag) {
          throw new Error("取消 / Esc / 点遮罩后行模板标签发生了改动");
        }

        // 确认切换：行模板标签换新、成功提示、右侧预览 PDF 重新渲染。
        // 同步做 F-1 防回归：对选中单计数 GET /api/slips/{id}/pdf 与后台列表请求；
        // 选中后派发 window focus 触发列表刷新（单据未变）时 PDF 请求数不得增加
        // （预览不卸载重取）；确认切换模板（template_id/updated_at 变化）后必须
        // 重新拉取 PDF 并按新版式渲染。
        const pdfPath = `/api/slips/${encodeURIComponent(sw.id)}/pdf`;
        let pdfRequests = 0;
        let listRequests = 0;
        const countRequests = (req) => {
          if (req.method() !== "GET") {
            return;
          }
          const pathname = new URL(req.url()).pathname;
          if (pathname === pdfPath) {
            pdfRequests += 1;
          } else if (pathname === "/api/slips") {
            listRequests += 1;
          }
        };
        page.on("request", countRequests);
        let ratioBefore = -1;
        let ratioAfter = -1;
        let pdfFocusBefore = 0;
        let pdfFocusAfter = 0;
        let pdfSwitchBefore = 0;
        let pdfSwitchAfter = 0;
        try {
          await row.locator(".row-cell-summary").click();
          ratioBefore = await waitCanvasRendered(page, ".preview-pane canvas.pdf-page");
          pdfFocusBefore = pdfRequests;
          const listBeforeFocus = listRequests;
          await page.evaluate(() => {
            window.dispatchEvent(new Event("focus"));
          });
          const focusDeadline = Date.now() + 5000;
          while (listRequests <= listBeforeFocus && Date.now() < focusDeadline) {
            await delay(50);
          }
          if (listRequests <= listBeforeFocus) {
            throw new Error("派发 window focus 后未观察到后台列表刷新（GET /api/slips）");
          }
          await delay(300);
          pdfFocusAfter = pdfRequests;
          if (pdfFocusAfter !== pdfFocusBefore) {
            throw new Error(
              `窗口聚焦后列表刷新（单据未变）不应重新请求 PDF：focus 前 ${pdfFocusBefore} 次，focus 后 ${pdfFocusAfter} 次`,
            );
          }

          pdfSwitchBefore = pdfRequests;
          await switchBtn.click();
          await assertDialogCopy();
          await dialog.getByRole("button", { name: "确认切换" }).click();
          await dialog.waitFor({ state: "hidden", timeout: 10000 });
          await page.waitForFunction(
            (id) => {
              const el = document.querySelector(`.slip-row[data-slip-id="${id}"] .template-tag`);
              return el && (el.textContent ?? "").includes("标准粘贴单（经办人+证明人）");
            },
            sw.id,
            { timeout: 10000 },
          );
          const noticeText = await page.locator(".list-notice").innerText();
          if (!noticeText.includes("切换为") || !noticeText.includes("标准粘贴单（经办人+证明人）")) {
            throw new Error(`切换成功提示不符：${noticeText}`);
          }
          const switched = await getSlip(sw.id);
          if (switched.template_id !== "standard-a4-hw" || switched.extra?.witness !== "李四") {
            throw new Error(`切换后服务端数据不符：${JSON.stringify(switched)}`);
          }
          await row.locator(".row-cell-summary").click();
          ratioAfter = await waitCanvasRendered(page, ".preview-pane canvas.pdf-page");
          pdfSwitchAfter = pdfRequests;
          if (pdfSwitchAfter <= pdfSwitchBefore) {
            throw new Error(
              `切换模板后预览应重新拉取 PDF：切换前累计 ${pdfSwitchBefore} 次，切换后累计 ${pdfSwitchAfter} 次`,
            );
          }
          const newTag = await row.locator(".template-tag").innerText();
          if (!newTag.includes("标准粘贴单（经办人+证明人）")) {
            throw new Error(`切换后行模板标签未更新：${newTag}`);
          }
        } finally {
          page.off("request", countRequests);
        }
        step.screenshots.push(
          await capture(page, "确认切换后：行模板标签换新 + 成功提示 + 右侧预览为新版式", {
            selector: ".list-panel",
          }),
        );

        // 作废单行没有「换样式」按钮。
        await page.locator(".filter-tab", { hasText: "已作废" }).click();
        const voidRow = page.locator(`.slip-row[data-slip-id="${voidSlip.id}"]`);
        await voidRow.waitFor({ state: "visible", timeout: 10000 });
        if ((await voidRow.locator(".row-switch-btn").count()) !== 0) {
          throw new Error("作废单行不应显示 .row-switch-btn");
        }
        step.screenshots.push(
          await capture(page, "作废单行没有「换样式」按钮", { selector: `.slip-row[data-slip-id="${voidSlip.id}"]` }),
        );
        await page.locator(".filter-tab", { hasText: "有效" }).click();
        await page.locator(".list-panel").waitFor({ state: "visible", timeout: 5000 });
        await delay(200);

        return `API：simple-a4-hw→standard-a4-hw 200（template_name/fields 换新，summary/handler/amount_cents/amount_upper/slip_date/attachments/extra.witness 不变，switchable_templates 指向 simple-a4-hw）；切回 200；standard-a4-rb 409 incompatible_template；作废单 409 not_active。UI：有效单 .row-switch-btn → .switch-style-dialog（单号 + 两模板名 + 字段内容不变）；取消/Esc/点遮罩无改动；确认后行 .template-tag 变为标准模板名、.list-notice 提示成功、预览 canvas 非白（切换前 ${ratioBefore.toFixed(3)} → 切换后 ${ratioAfter.toFixed(3)}）；作废单行无 .row-switch-btn；防回归：window focus 后台列表刷新（单据未变）前后 PDF 请求 ${pdfFocusBefore}→${pdfFocusAfter} 次（不增），切换模板前后 ${pdfSwitchBefore}→${pdfSwitchAfter} 次（必须重取）`;
      },
    );

    // 19 每模板四边边距（v0.7.13）。
    await runStep(
      {
        action: "每模板四边边距",
        expected:
          "API：GET /api/settings/template 的 8 模板 margins = default_margins（simple-a4-hw top=30、standard-a4-hw top=36 等）且顶层 margin_limits 含 simple/standard 的 min/max/min_form_width/min_form_height；PUT /api/settings/template-margins simple-a4-hw {left:20,right:16,top:34,bottom:30} → 200 且返回 margins 等于提交值、default_margins 不变，GET 生效、其它模板仍默认；越界（top=10）→ 400 invalid_margins 中文原因；未知模板 → 400 invalid_template。UI：模板设置页选中 simple-a4-hw，.margin-row 4 个 number 输入当前值 20/16/34/30；卡片与空白预览 sketch 外框 x=20,y=34,宽 261,高 146；上边距填 10 → 错误文案且保存禁用；恢复默认 → margins 回 {12,12,30,26}、输入与 sketch 外框回现状（x=12,y=30,宽 273,高 154）；再填合法值点「保存边距」→ 200、出现成功提示、sketch 外框随新边距变化；新建表单右侧示意同步使用当前模板边距",
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        const putMargins = async (templateId, margins) => {
          const resp = await fetch(`${base}/api/settings/template-margins`, {
            method: "PUT",
            headers: { "content-type": "application/json" },
            body: JSON.stringify({ template: templateId, margins }),
          });
          const body = await resp.json().catch(() => ({}));
          return { status: resp.status, body };
        };
        const sameMargins = (a, b) =>
          !!a && !!b && a.left === b.left && a.right === b.right && a.top === b.top && a.bottom === b.bottom;
        const sameRect = (r, want) =>
          !!r &&
          Math.abs(r.x - want.x) < 0.01 &&
          Math.abs(r.y - want.y) < 0.01 &&
          Math.abs(r.width - want.width) < 0.01 &&
          Math.abs(r.height - want.height) < 0.01;
        const waitMargins = async (templateId, want, timeoutMs = 10000) => {
          const deadline = Date.now() + timeoutMs;
          let last = null;
          while (Date.now() < deadline) {
            const s = await fetchTemplateSettings(base);
            last = s.templates.find((t) => t.id === templateId)?.margins ?? null;
            if (sameMargins(last, want)) {
              return;
            }
            await delay(120);
          }
          throw new Error(`${templateId} 的 margins 未在超时内变为 ${JSON.stringify(want)}（当前 ${JSON.stringify(last)}）`);
        };
        const custom = { left: 20, right: 16, top: 34, bottom: 30 };
        const defaults = { left: 12, right: 12, top: 30, bottom: 26 };
        const standardDefaults = { left: 12, right: 12, top: 36, bottom: 26 };

        // API 级：默认值、margin_limits。
        const s0 = await fetchTemplateSettings(base);
        if (!Array.isArray(s0.templates) || s0.templates.length !== TEMPLATE_IDS.length) {
          throw new Error(`templates 数应为 ${TEMPLATE_IDS.length}，实际 ${s0.templates?.length}`);
        }
        for (const tmpl of s0.templates) {
          if (!sameMargins(tmpl.margins, tmpl.default_margins)) {
            throw new Error(
              `${tmpl.id} 的 margins 应等于 default_margins：${JSON.stringify(tmpl.margins)} vs ${JSON.stringify(tmpl.default_margins)}`,
            );
          }
        }
        const simpleTmpl0 = s0.templates.find((t) => t.id === "simple-a4-hw");
        const standardTmpl0 = s0.templates.find((t) => t.id === "standard-a4-hw");
        if (!sameMargins(simpleTmpl0?.margins, defaults) || !sameMargins(standardTmpl0?.margins, standardDefaults)) {
          throw new Error(
            `默认边距不符：simple=${JSON.stringify(simpleTmpl0?.margins)} standard=${JSON.stringify(standardTmpl0?.margins)}`,
          );
        }
        const limS = s0.margin_limits?.simple;
        const limT = s0.margin_limits?.standard;
        if (
          !limS ||
          !limT ||
          limS.min_form_width !== 200 ||
          limS.min_form_height !== 60 ||
          limT.min_form_width !== 220 ||
          limT.min_form_height !== 60 ||
          limS.min.top !== 22 ||
          limT.min.top !== 30 ||
          limS.max.left !== 60 ||
          limT.max.left !== 50 ||
          !sameMargins(limS.min, { left: 0, right: 0, top: 22, bottom: 12 }) ||
          !sameMargins(limT.max, { left: 50, right: 50, top: 120, bottom: 120 })
        ) {
          throw new Error(`margin_limits 不符：${JSON.stringify(s0.margin_limits)}`);
        }

        const put = await putMargins("simple-a4-hw", custom);
        if (put.status !== 200 || put.body.id !== "simple-a4-hw" || !sameMargins(put.body.margins, custom)) {
          throw new Error(`PUT template-margins 应 200 且 margins 更新：HTTP ${put.status} ${JSON.stringify(put.body)}`);
        }
        if (!sameMargins(put.body.default_margins, defaults)) {
          throw new Error(`default_margins 不应改变：${JSON.stringify(put.body.default_margins)}`);
        }
        const s1 = await fetchTemplateSettings(base);
        const simple1 = s1.templates.find((t) => t.id === "simple-a4-hw");
        const standard1 = s1.templates.find((t) => t.id === "standard-a4-hw");
        const rb1 = s1.templates.find((t) => t.id === "simple-a4-rb");
        if (!sameMargins(simple1?.margins, custom)) {
          throw new Error(`GET 未生效：${JSON.stringify(simple1?.margins)}`);
        }
        if (!sameMargins(standard1?.margins, standardDefaults) || !sameMargins(rb1?.margins, defaults)) {
          throw new Error("改 simple-a4-hw 影响了其它模板");
        }
        const badTop = await putMargins("simple-a4-hw", { left: 12, right: 12, top: 10, bottom: 26 });
        if (badTop.status !== 400 || badTop.body.error !== "invalid_margins" || !String(badTop.body.detail ?? "").includes("上边距")) {
          throw new Error(`越界边距应 400 invalid_margins（detail 含上边距）：HTTP ${badTop.status} ${JSON.stringify(badTop.body)}`);
        }
        const unknown = await putMargins("no-such-template", custom);
        if (unknown.status !== 400 || unknown.body.error !== "invalid_template") {
          throw new Error(`未知模板应 400 invalid_template：HTTP ${unknown.status} ${JSON.stringify(unknown.body)}`);
        }

        // UI 级：模板设置页选中 simple-a4-hw。
        const originalCurrent = (await fetchTemplateSettings(base)).template;
        await page.locator(".app-nav button", { hasText: "模板设置" }).click();
        await page.locator(".template-picker").waitFor({ state: "visible", timeout: 10000 });
        await page.locator('.template-card-body[data-template-id="simple-a4-hw"]').click();
        await page.locator(".margin-settings").waitFor({ state: "visible", timeout: 5000 });
        const inputs = page.locator(".margin-settings .margin-row input");
        if ((await inputs.count()) !== 4) {
          throw new Error(`.margin-row 应有 4 个输入，实际 ${await inputs.count()}`);
        }
        const readInputs = async () => {
          const values = [];
          for (let i = 0; i < 4; i += 1) {
            values.push(Number(await inputs.nth(i).inputValue()));
          }
          return values;
        };
        const readSketchRect = (selector) =>
          page.evaluate((sel) => {
            const svg = document.querySelector(sel);
            const r = svg?.querySelector("rect");
            if (!r) {
              return null;
            }
            return {
              x: Number(r.getAttribute("x")),
              y: Number(r.getAttribute("y")),
              width: Number(r.getAttribute("width")),
              height: Number(r.getAttribute("height")),
            };
          }, selector);
        const cardSelector = '.template-card-body[data-template-id="simple-a4-hw"] .sketch';

        const values = await readInputs();
        if (JSON.stringify(values) !== JSON.stringify([20, 16, 34, 30])) {
          throw new Error(`边距输入框当前值应为 20/16/34/30，实际 ${JSON.stringify(values)}`);
        }
        const wantCustomRect = { x: 20, y: 34, width: 261, height: 146 };
        const cardRect = await readSketchRect(cardSelector);
        if (!sameRect(cardRect, wantCustomRect)) {
          throw new Error(`模板卡 sketch 外框应随边距变为 x=20,y=34,宽 261,高 146，实际 ${JSON.stringify(cardRect)}`);
        }
        await page.locator('.template-card-preview[data-template-id="simple-a4-hw"]').click();
        await page.locator(".template-preview-dialog").waitFor({ state: "visible", timeout: 5000 });
        const previewRect = await readSketchRect(".template-preview-paper .sketch");
        if (!sameRect(previewRect, wantCustomRect)) {
          throw new Error(`空白预览 sketch 外框应随边距变化，实际 ${JSON.stringify(previewRect)}`);
        }
        await page.locator(".template-preview-close").click();
        await page.locator(".template-preview-dialog").waitFor({ state: "hidden", timeout: 5000 });
        step.screenshots.push(
          await capture(page, "模板设置：simple-a4-hw 边距 20/16/34/30，卡片 sketch 外框随边距变化", {
            selector: ".settings-layout",
          }),
        );

        // 越界输入：上边距 10 → 错误文案 + 保存禁用。
        const topInput = page.locator('.margin-row input[aria-label="上边距（mm）"]');
        await topInput.fill("10");
        await page.locator(".margin-settings .field-error").first().waitFor({ state: "visible", timeout: 3000 });
        const errText = await page.locator(".margin-settings .field-error").first().innerText();
        if (!errText.includes("上边距")) {
          throw new Error(`越界错误文案应提到上边距：${errText}`);
        }
        const saveBtn = page.locator(".margin-settings .btn-primary");
        if (!(await saveBtn.isDisabled())) {
          throw new Error("边距越界时「保存边距」应禁用");
        }
        step.screenshots.push(
          await capture(page, "边距越界（上边距 10mm）：错误文案 + 保存禁用", { selector: ".margin-settings" }),
        );

        // 恢复默认 → 200，margins 回默认，输入与 sketch 外框回现状。
        await page.locator(".margin-settings button", { hasText: "恢复默认" }).click();
        await waitMargins("simple-a4-hw", defaults);
        await delay(200);
        const valuesDefault = await readInputs();
        if (JSON.stringify(valuesDefault) !== JSON.stringify([12, 12, 30, 26])) {
          throw new Error(`恢复默认后输入框应为 12/12/30/26，实际 ${JSON.stringify(valuesDefault)}`);
        }
        const cardRectDefault = await readSketchRect(cardSelector);
        if (!sameRect(cardRectDefault, { x: 12, y: 30, width: 273, height: 154 })) {
          throw new Error(`恢复默认后 sketch 外框应回到 x=12,y=30,宽 273,高 154，实际 ${JSON.stringify(cardRectDefault)}`);
        }

        // 再填合法值并用「保存边距」提交。
        await inputs.nth(0).fill("20");
        await inputs.nth(1).fill("16");
        await inputs.nth(2).fill("34");
        await inputs.nth(3).fill("30");
        if (await saveBtn.isDisabled()) {
          throw new Error("合法边距且已改动时「保存边距」应可点");
        }
        await saveBtn.click();
        await waitMargins("simple-a4-hw", custom);
        await delay(200);
        const marginNotice = await page.locator(".settings-panel .list-notice").innerText();
        if (!marginNotice.includes("边距已保存")) {
          throw new Error(`保存边距后应出现成功提示：${marginNotice}`);
        }
        const cardRectSaved = await readSketchRect(cardSelector);
        if (!sameRect(cardRectSaved, wantCustomRect)) {
          throw new Error(`保存后 sketch 外框未随边距变化：${JSON.stringify(cardRectSaved)}`);
        }
        step.screenshots.push(
          await capture(page, "保存合法边距后：成功提示 + 卡片 sketch 随新边距变化", { selector: ".margin-settings" }),
        );

        // 新建表单右侧示意同步使用当前模板（simple-a4-hw）的边距。
        await setCurrentTemplate(base, "simple-a4-hw");
        await page.reload({ waitUntil: "domcontentloaded" });
        await page.locator(".list-panel").waitFor({ state: "visible", timeout: 20000 });
        await page.locator(".list-toolbar").getByRole("button", { name: "新建粘贴单" }).click();
        await page.locator(".slip-form").waitFor({ state: "visible", timeout: 10000 });
        await page.locator(".form-preview .sketch").waitFor({ state: "visible", timeout: 10000 });
        const formRect = await readSketchRect(".form-preview .sketch");
        if (!sameRect(formRect, wantCustomRect)) {
          throw new Error(`新建表单 sketch 外框应使用当前模板边距（x=20,y=34,宽 261,高 146），实际 ${JSON.stringify(formRect)}`);
        }
        step.screenshots.push(
          await capture(page, "新建表单右侧示意 sketch 外框随当前模板边距变化", { selector: ".form-preview" }),
        );

        // 收尾：恢复默认边距、恢复原当前模板与列表页。
        await putMargins("simple-a4-hw", defaults);
        await setCurrentTemplate(base, originalCurrent);
        await page.locator(".app-nav button", { hasText: "粘贴单列表" }).click();
        await page.locator(".list-panel").waitFor({ state: "visible", timeout: 10000 });

        return `API：8 模板 margins=default_margins（simple top=30、standard top=36）；margin_limits simple/standard 正确；PUT simple-a4-hw {20,16,34,30} → 200 生效且其它模板不变；越界 top=10 → 400 invalid_margins（含「上边距」）；未知模板 400 invalid_template。UI：.margin-row 4 输入=20/16/34/30；卡片与空白预览 sketch 外框 x=20,y=34,w=261,h=146；上边距 10 →「${errText}」且保存禁用；恢复默认 → 输入 12/12/30/26、外框 x=12,y=30,w=273,h=154；再点保存 →「${marginNotice}」生效；新建表单示意外框同步；已恢复默认边距与原当前模板 ${originalCurrent}`;
      },
    );

    // 20 云端跳转二维码（v0.7.15）。
    await runStep(
      {
        action: "云端跳转二维码",
        expected:
          "GET /api/settings/network 的 cloud_redirect 默认 false、cloud_redirect_base_url 默认空；未填服务地址时 PUT cloud_redirect:true → 400 cloud_redirect_base_url_required；PUT cloud_redirect_base_url=https://ztd.example.com → 200；默认 GET /api/qrcode.png 的 X-Mobile-URL 仍为 http://<lan-ip>:<port>/m；PUT /api/settings/network {\"cloud_redirect\":true} → 200 cloud_redirect=true 且 cloud_redirect_url=https://ztd.example.com/r/<token>，X-Mobile-URL 等于该 URL、X-Mobile-URLs 首位该 URL 且含 IP 候选；数据安全页有 .cloud-redirect-base-url-input 与 .cloud-redirect-toggle，手机填单页有 .cloud-redirect-toggle；PUT {\"cloud_redirect\":false} → X-Mobile-URL 回到原样",
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        const networkResp = await fetch(`${base}/api/settings/network`);
        if (!networkResp.ok) {
          throw new Error(`GET /api/settings/network 失败：HTTP ${networkResp.status} ${await networkResp.text()}`);
        }
        const network = await networkResp.json();
        if (network.cloud_redirect !== false) {
          throw new Error(`GET /api/settings/network 的 cloud_redirect 默认应为 false，实际 ${JSON.stringify(network.cloud_redirect)}`);
        }
        const effectivePort = network.effective_port;
        if (network.cloud_redirect_base_url !== "") {
          throw new Error(`GET /api/settings/network 的 cloud_redirect_base_url 默认应为空，实际 ${JSON.stringify(network.cloud_redirect_base_url)}`);
        }

        const noBaseResp = await fetch(`${base}/api/settings/network`, {
          method: "PUT",
          headers: { "content-type": "application/json" },
          body: JSON.stringify({ cloud_redirect: true }),
        });
        const noBaseBody = await noBaseResp.json().catch(() => ({}));
        if (noBaseResp.status !== 400 || noBaseBody.error !== "cloud_redirect_base_url_required") {
          throw new Error(`未填服务地址时 PUT cloud_redirect:true 应 400 cloud_redirect_base_url_required，实际 HTTP ${noBaseResp.status} ${JSON.stringify(noBaseBody)}`);
        }
        const baseResp = await fetch(`${base}/api/settings/network`, {
          method: "PUT",
          headers: { "content-type": "application/json" },
          body: JSON.stringify({ cloud_redirect_base_url: "https://ztd.example.com" }),
        });
        const baseBody = await baseResp.json().catch(() => ({}));
        if (baseResp.status !== 200 || baseBody.cloud_redirect_base_url !== "https://ztd.example.com") {
          throw new Error(`PUT cloud_redirect_base_url 应 200 并回显，实际 HTTP ${baseResp.status} ${JSON.stringify(baseBody)}`);
        }

        const qrBefore = await fetch(`${base}/api/qrcode.png`);
        if (qrBefore.status !== 200) {
          throw new Error(`默认 GET /api/qrcode.png 应 200，实际 ${qrBefore.status}`);
        }
        const beforeUrl = qrBefore.headers.get("x-mobile-url") ?? "";
        if (beforeUrl === "" || !beforeUrl.endsWith(`:${effectivePort}/m`)) {
          throw new Error(`默认 X-Mobile-URL 应为 http://<lan-ip>:${effectivePort}/m，实际 ${beforeUrl}`);
        }

        const onResp = await fetch(`${base}/api/settings/network`, {
          method: "PUT",
          headers: { "content-type": "application/json" },
          body: JSON.stringify({ cloud_redirect: true }),
        });
        const onBody = await onResp.json().catch(() => ({}));
        if (onResp.status !== 200 || onBody.cloud_redirect !== true || typeof onBody.cloud_redirect_url !== "string" || !onBody.cloud_redirect_url.includes("/r/")) {
          throw new Error(`PUT cloud_redirect:true 应 200 cloud_redirect=true 且带 cloud_redirect_url，实际 HTTP ${onResp.status} ${JSON.stringify(onBody)}`);
        }
        const cloudUrl = onBody.cloud_redirect_url;
        const qrOn = await fetch(`${base}/api/qrcode.png`);
        if (qrOn.status !== 200) {
          throw new Error(`cloud_redirect 开启后 GET /api/qrcode.png 应 200，实际 ${qrOn.status}`);
        }
        const onUrl = qrOn.headers.get("x-mobile-url") ?? "";
        if (onUrl !== cloudUrl) {
          throw new Error(`cloud_redirect 开启后 X-Mobile-URL = ${onUrl}，want ${cloudUrl}`);
        }
        const urls = (qrOn.headers.get("x-mobile-urls") ?? "")
          .split(",")
          .map((item) => item.trim())
          .filter(Boolean);
        if (urls[0] !== cloudUrl || urls.length < 2 || !urls.slice(1).some((u) => u.endsWith(`:${effectivePort}/m`))) {
          throw new Error(`cloud_redirect 开启后 X-Mobile-URLs 应以云端 URL 为首并含 IP 候选：${JSON.stringify(urls)}`);
        }

        await page.locator(".app-nav button", { hasText: "数据安全" }).click();
        await page.locator(".data-safety .network-settings").waitFor({ state: "visible", timeout: 10000 });
        if ((await page.locator(".data-safety .cloud-redirect-toggle").count()) !== 1) {
          throw new Error("数据安全页缺少 .cloud-redirect-toggle 开关");
        }
        if ((await page.locator(".data-safety .cloud-redirect-input").count()) !== 1) {
          throw new Error("数据安全页缺少 .cloud-redirect-input 开关");
        }
        if ((await page.locator(".data-safety .cloud-redirect-base-url-input").count()) !== 1) {
          throw new Error("数据安全页缺少 .cloud-redirect-base-url-input 输入框");
        }
        await page.waitForFunction(
          () => document.querySelector(".data-safety .cloud-redirect-base-url-input")?.value === "https://ztd.example.com",
          undefined,
          { timeout: 5000 },
        );
        step.screenshots.push(
          await capture(page, "数据安全页网络设置：云端跳转二维码开关（已开启）", {
            selector: ".data-safety .network-settings",
          }),
        );

        // 轮询同步期间不得重置用户正在编辑的端口；无上报错误时不显示错误提示。
        // CI 验收在 ZTD_HTTP_PORT env 覆盖下运行，端口输入框禁用，因此按实际状态分支校验。
        const portInput = page.locator(".data-safety .network-port-input");
        if (await portInput.isDisabled()) {
          await page.waitForTimeout(11000);
          if ((await portInput.inputValue()) !== String(effectivePort)) {
            throw new Error(`轮询后端口输入框值异常：期望 ${effectivePort}，实际 ${await portInput.inputValue()}`);
          }
        } else {
          const typedPort = String(effectivePort === 6680 ? 6681 : 6680);
          await portInput.fill(typedPort);
          await page.waitForTimeout(11000);
          if ((await portInput.inputValue()) !== typedPort) {
            throw new Error(`轮询后端口输入框被重置：期望 ${typedPort}，实际 ${await portInput.inputValue()}`);
          }
          await portInput.fill(String(effectivePort));
        }
        const errorShownWhenOn = (await page.locator(".data-safety .cloud-redirect-error").count()) > 0;

        await page.locator(".app-nav button", { hasText: "粘贴单列表" }).click();
        await page.locator(".list-panel").waitFor({ state: "visible", timeout: 10000 });
        await page.locator(".list-toolbar").getByRole("button", { name: "手机填单" }).click();
        await page.locator(".mobile-entry").waitFor({ state: "visible", timeout: 10000 });
        if ((await page.locator(".mobile-entry .cloud-redirect-toggle").count()) !== 1) {
          throw new Error("手机填单页缺少 .cloud-redirect-toggle 开关");
        }
        step.screenshots.push(
          await capture(page, "手机填单页海报区：云端跳转二维码开关", {
            selector: ".mobile-entry .poster-port-block",
          }),
        );

        const offResp = await fetch(`${base}/api/settings/network`, {
          method: "PUT",
          headers: { "content-type": "application/json" },
          body: JSON.stringify({ cloud_redirect: false }),
        });
        const offBody = await offResp.json().catch(() => ({}));
        if (offResp.status !== 200 || offBody.cloud_redirect !== false) {
          throw new Error(`PUT cloud_redirect:false 应 200 cloud_redirect=false，实际 HTTP ${offResp.status} ${JSON.stringify(offBody)}`);
        }
        // F-1 回归：重进数据安全页后输入框仍回显已保存的服务地址（即使同值轮询也不清空）。
        await page.locator(".app-nav button", { hasText: "数据安全" }).click();
        await page.locator(".data-safety .network-settings").waitFor({ state: "visible", timeout: 10000 });
        await page.waitForFunction(
          () => document.querySelector(".data-safety .cloud-redirect-base-url-input")?.value === "https://ztd.example.com",
          undefined,
          { timeout: 5000 },
        );
        await page.locator(".app-nav button", { hasText: "粘贴单列表" }).click();
        await page.locator(".list-panel").waitFor({ state: "visible", timeout: 10000 });
        await page.locator(".app-nav button", { hasText: "数据安全" }).click();
        await page.locator(".data-safety .network-settings").waitFor({ state: "visible", timeout: 10000 });
        await page.waitForFunction(
          () => document.querySelector(".data-safety .cloud-redirect-base-url-input")?.value === "https://ztd.example.com",
          undefined,
          { timeout: 5000 },
        );
        await page.waitForTimeout(11000);
        if ((await page.locator(".data-safety .cloud-redirect-error").count()) !== 0) {
          throw new Error("cloud_redirect 关闭后 .cloud-redirect-error 应消失");
        }
        const qrOff = await fetch(`${base}/api/qrcode.png`);
        if ((qrOff.headers.get("x-mobile-url") ?? "") !== beforeUrl) {
          throw new Error(`cloud_redirect 关闭后 X-Mobile-URL 应回到 ${beforeUrl}，实际 ${qrOff.headers.get("x-mobile-url")}`);
        }
        const clearResp = await fetch(`${base}/api/settings/network`, {
          method: "PUT",
          headers: { "content-type": "application/json" },
          body: JSON.stringify({ cloud_redirect_base_url: "" }),
        });
        const clearBody = await clearResp.json().catch(() => ({}));
        if (clearResp.status !== 200 || clearBody.cloud_redirect_base_url !== "") {
          throw new Error(`清空 cloud_redirect_base_url 应 200 且为空，实际 HTTP ${clearResp.status} ${JSON.stringify(clearBody)}`);
        }

        return `cloud_redirect 默认 false、cloud_redirect_base_url 默认空（未填时开启被 400 拒）；设置 cloud_redirect_base_url=https://ztd.example.com 后开 → cloud_redirect_url=${cloudUrl}，X-Mobile-URL 等于该 URL，X-Mobile-URLs 含 ${urls.length - 1} 个 IP 候选；数据安全页有 .cloud-redirect-base-url-input 与 .cloud-redirect-toggle，手机填单页有 .cloud-redirect-toggle（失败提示显示=${errorShownWhenOn}，关闭后消失）；关 → 回原样`;
      },
    );

    // 收尾：关闭上下文并落盘两段录像。
    if (mobileContext) {
      await mobileContext.close().catch(() => undefined);
      mobileContext = null;
      if (mobileVideo) {
        await mobileVideo.saveAs(path.join(outDir, MOBILE_VIDEO_NAME)).catch((err) => {
          console.error(`手机侧录像保存失败：${errorSummary(err)}`);
        });
        mobileVideo = null;
      }
    }
    if (mainContext) {
      await mainContext.close().catch(() => undefined);
      mainContext = null;
      if (mainVideo) {
        await mainVideo.saveAs(path.join(outDir, MAIN_VIDEO_NAME)).catch((err) => {
          console.error(`验收过程录像保存失败：${errorSummary(err)}`);
        });
        mainVideo = null;
      }
    }
  } finally {
    if (mobileContext) {
      await mobileContext.close().catch(() => undefined);
    }
    if (mainContext) {
      await mainContext.close().catch(() => undefined);
    }
    if (browser) {
      await browser.close().catch(() => undefined);
    }
    await stopServer(server);
    if (KEEP_TMP) {
      console.log(`-- 临时目录保留：${workDir}`);
    } else {
      rmSync(workDir, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 });
    }
  }

  // 时间轴换算：步骤开始时间 → 相对各自录像起点的秒数。
  for (const step of steps) {
    if (step.player === "main" && mainClockStart > 0) {
      step.seekSeconds = Math.max(0, (step.startedAtMs - mainClockStart) / 1000);
    } else if (step.player === "mobile" && mobileClockStart > 0) {
      step.seekSeconds = Math.max(0, (step.startedAtMs - mobileClockStart) / 1000);
    }
  }

  const videoExists = (name) => existsSync(path.join(outDir, name)) && statSync(path.join(outDir, name)).size > 0;
  const videos = {
    main: { exists: videoExists(MAIN_VIDEO_NAME) },
    mobile: { exists: videoExists(MOBILE_VIDEO_NAME) },
  };

  const passedCount = steps.filter((step) => step.verdict === "通过").length;
  const failedCount = steps.length - passedCount;
  const { version, commit } = gitInfo();

  const selfCheckIssues = [];
  if (!videos.main.exists) {
    selfCheckIssues.push(`${MAIN_VIDEO_NAME} 缺失或为空`);
  }
  if (!videos.mobile.exists) {
    selfCheckIssues.push(`${MOBILE_VIDEO_NAME} 缺失或为空`);
  }
  if (!pdfInfo.exists) {
    selfCheckIssues.push(`${PDF_NAME} 未生成`);
  }
  for (const step of steps) {
    if (step.player && step.screenshots.length === 0) {
      selfCheckIssues.push(`步骤「${step.action}」没有过程截图`);
    }
    if (step.screenshots.some((shot) => !shot.png)) {
      selfCheckIssues.push(`步骤「${step.action}」有截图采集失败`);
    }
  }

  const reportModel = {
    meta: {
      title: "粘贴单业务验收报告",
      lede: `业务验收（${options.browser}）：在真实 -headless 服务与 go:embed 打包产物上走完整业务路径，逐项记录判定、过程截图与录像时间点。`,
      version,
      commit: commit === "unknown" ? commit : commit.slice(0, 12),
      os: osLabel(),
      browser: browserLabel,
      startedAt,
    },
    steps: steps.map((step) => ({
      action: step.action,
      expected: step.expected,
      actual: step.actual,
      verdict: step.verdict,
      screenshots: step.screenshots,
      videoPlayer: step.player,
      seekSeconds: step.seekSeconds,
    })),
    videos,
    artifact: { name: PDF_NAME, exists: pdfInfo.exists, sizeBytes: pdfInfo.sizeBytes },
    selfCheck: { issues: selfCheckIssues },
    passedCount,
    failedCount,
  };
  // 先渲染草稿再检测外部引用：正则只匹配 src/href 属性里的 http(s) 地址，
  // 正文错误文本中的 http://127.0.0.1 不算外部资源引用。发现外部引用时把
  // 问题补进自检并重渲染，确保报告页「报告自检」区块与退出码一致。
  const draftReportHtml = renderAcceptanceReportHtml(reportModel);
  const hasExternalRefs = /\b(?:src|href)\s*=\s*["']https?:\/\/[^"']*["']/i.test(draftReportHtml);
  let reportHtml = draftReportHtml;
  if (hasExternalRefs) {
    selfCheckIssues.push("报告包含外部资源引用（应为离线自包含）");
    reportHtml = renderAcceptanceReportHtml(reportModel);
  }
  writeFileSync(path.join(outDir, REPORT_NAME), reportHtml, "utf8");

  // 教程：只引用业务步骤，不出现测试元信息。
  const stepByAction = (prefix) => steps.find((step) => step.action.startsWith(prefix));
  const framesOf = (prefix, limit = 3) => (stepByAction(prefix)?.screenshots ?? []).slice(0, limit);
  const seekOf = (prefix) => {
    const step = stepByAction(prefix);
    return step && step.seekSeconds !== null ? step.seekSeconds : null;
  };
  const tutorialSections = TUTORIAL_SECTIONS.map((section) => {
    let frames = [];
    let seekSeconds = null;
    if (section.key === "install") {
      frames = framesOf("启动与首页");
      seekSeconds = seekOf("启动与首页");
    } else if (section.key === "template") {
      frames = framesOf("模板切换");
      seekSeconds = seekOf("模板切换");
    } else if (section.key === "create") {
      frames = framesOf("新建粘贴单");
      seekSeconds = seekOf("新建粘贴单");
    } else if (section.key === "preview") {
      // 只取业务截图：resize 复渲染是测试项，它的截图题注带像素占比，不进教程。
      frames = [...framesOf("/app 预览", 1), ...framesOf("保存示例粘贴单 PDF", 1)];
      seekSeconds = seekOf("/app 预览");
    } else if (section.key === "mobile") {
      frames = framesOf("/m 手机页建单与预览");
      // 手机侧录像不在教程包内（教程包只带主录像），手机步骤不做主录像跳转。
    }
    return {
      seq: section.seq,
      title: section.title,
      do: section.do,
      see: section.see,
      note: section.note,
      frames,
      seekSeconds,
    };
  });
  writeFileSync(
    path.join(outDir, TUTORIAL_NAME),
    renderTutorialHtml({
      title: "粘贴单使用教程：从建单到打印",
      lead: "跟着 5 步走一遍完整流程：安装启动、选模板、填单（金额自动大写）、预览与打印/另存、手机扫码填单。",
      version,
      sections: tutorialSections,
    }),
    "utf8",
  );

  const results = steps.map((step) => ({
    name: step.action,
    ok: step.verdict === "通过",
    detail: step.actual,
  }));
  // 三处来源的页面异常并成一张合集：最后一步统一判定，退出码也只看这张合集
  // （各步自己的判定照旧保留）。步骤 11–13 另开的 /m 页此前只采集不判定，
  // 靠这里兜住，否则那三步手机页上的未捕获异常会被漏放。
  const pageErrorSources = [
    ["主流程", pageErrors.main],
    ["旧 API 模拟", pageErrors.sim],
    ["/m 手机页", pageErrors.mobile],
  ];
  const allPageErrors = pageErrorSources.flatMap(([label, errors]) => errors.map((text) => `${label}：${text}`));
  const pageErrorCounts = pageErrorSources.map(([label, errors]) => `${label} ${errors.length} 条`).join(" / ");
  results.push({
    name: "全程无页面异常（pageerror）",
    ok: allPageErrors.length === 0,
    detail:
      allPageErrors.length === 0
        ? `主流程 / 旧 API 模拟 / /m 均无 pageerror（${pageErrorCounts}）`
        : `${pageErrorCounts}；${allPageErrors.join(" | ")}`,
  });
  printResults(results);
  console.log(`\n-- 报告：${path.join(outDir, REPORT_NAME)}`);
  console.log(`-- 教程：${path.join(outDir, TUTORIAL_NAME)}`);
  console.log(`-- 录像：${MAIN_VIDEO_NAME} / ${MOBILE_VIDEO_NAME}`);
  if (selfCheckIssues.length > 0) {
    console.log("\n== 报告自检 ==");
    for (const issue of selfCheckIssues) {
      console.log(`WARN  ${issue}`);
    }
  }
  const ok =
    failedCount === 0 &&
    videos.main.exists &&
    videos.mobile.exists &&
    pdfInfo.exists &&
    !hasExternalRefs &&
    allPageErrors.length === 0;
  if (ok) {
    console.log(`\n全部通过（${passedCount}/${steps.length} 步）。`);
  } else {
    process.exitCode = 1;
    if (failedCount > 0) {
      console.error(`\n有 ${failedCount} 个步骤未通过。`);
    }
    if (allPageErrors.length > 0) {
      console.error(`主流程 / 旧 API 模拟 / /m 共出现 ${allPageErrors.length} 个页面异常（pageerror）。`);
    }
    if (!videos.main.exists || !videos.mobile.exists || !pdfInfo.exists) {
      console.error("验收交付件缺失（录像或示例 PDF），详见上方报告自检。");
    }
  }
}

main().catch((err) => {
  console.error(`验收失败：${err && err.stack ? err.stack : err}`);
  process.exitCode = 1;
});
