#!/usr/bin/env node
/**
 * 发布前 headless 冒烟：在无头 Chromium 里对真实服务与打包产物做
 * 一轮回归，覆盖：
 *
 *  1. 产物静态检查：internal/webassets/dist 下全部 JS 的 `static{` 计数为 0
 *     （旧 WebKit 不认 ES2022 class static block，构建目标必须完成降级）；
 *  2. 模板注册表与 8 个变体：默认模板 simple-a4-hw，下拉恰有 8 项
 *     （simple-a4-hw,simple-a4-rb,standard-a4-hw,standard-a4-rb,
 *     simple-a4-hw-payee,simple-a4-rb-payee,standard-a4-hw-payee,standard-a4-rb-payee，顺序固定），
 *     逐一断言证明人字段、收款方字段与签字栏数（简明 hw 2 栏 / rb 1 栏，标准 hw 4 栏 / rb 3 栏）；
 *  3. 桌面 /app 预览：打开一张粘贴单的全屏预览，canvas 实际渲染出内容（非纯白）；
 *  4. resize 复渲染：resize → 连续两次 resize → 返回列表再进入，
 *     canvas 均正常且不出现错误态；
 *  5. 旧 API 删除模拟：page realm 与 worker realm 前置删除
 *     Safari 15 缺失 API 全集合（Promise.try / Promise.withResolvers /
 *     structuredClone / Object.hasOwn / Array.at / Array.findLast /
 *     DecompressionStream / OffscreenCanvas），/app 与 /m 预览仍须渲染。
 *     worker realm 的删除由脚本内置反向代理在 worker 产物响应前注入，
 *     页面用 Playwright init script 删除。
 *  6. 摘要空白口径：「甲 乙 丙 丁 戊」在桌面与手机端都显示
 *     「有效 5 字」并禁用提交，6 个有效字放行；服务端对同一摘要返回
 *     400 summary_too_short。
 *  7. 摘要长度上限同源：上限由服务端接口下发，桌面端 121 个字被拦截，手机端
 *     按码点计数（121 个字计数显示 121/120、提交禁用），恰好 120 个字两端提示
 *     已达上限并可提交；服务端对 121 个字返回 400 field_too_long。
 *  8. 姓名长度口径：经办人「19 字 + 1 个内部空格 + 1 字」在手机端被本地拦截并
 *     提示「最多 20 个字」、不发 POST，「20 字无空格」可建单；桌面端同一输入
 *     同样拦截；服务端对 21 个码点返回 400 field_too_long。
 *  9. 数据安全：GET /api/data/info 基本断言——数据目录为绝对路径、数据库大小与
 *     合计占用大于 0、单据数 ≥ 1、schema 版本 ≥ 4、备份目录非空、无待应用导入。
 * 10. SSE 事件流：GET /api/slips/events 返回 text/event-stream 并先收到连接
 *     注释；随后建单推送 slips-changed 事件（含新单 id 与 action=created）。
 * 11. 网络设置：GET /api/app/info 含 configured_port/effective_port/port_source/
 *     port_conflict/lan_available；GET /api/settings/network 返回 200 且与
 *     app/info 一致（headless 由 ZTD_HTTP_PORT 指定，来源为 env）。
 * 12. 模板设置空白模板预览：每张模板卡片有「预览」按钮（8 个），点开弹层显示
 *     模板名、「空白模板（未填数据）」与大尺寸空白版式；关闭按钮 / Esc / 点遮罩
 *     均可关，且不改当前模板。
 * 13. 标准粘贴单版式微调：4 个标准版模板金额行仅「亿」左与「分」右两条竖线
 *     （中间 10 条单位竖线消失），带收款方模板的收款方距日期 ≥10mm。
 *
 * 播种的粘贴单与手机表单都按「当前模板」（默认 simple-a4-hw）填齐必填项：金额、
 * 附件数与模板专有字段「证明人」缺一不可，摘要至少 6 个有效字。
 *
 * 另有对照模式 SMOKE_EXPECT_OLD_API_FAILURE=1：只跑旧 API 删除模拟并期望
 * 预览失败——用于验证模拟本身有效（例如对 7d723ce 这类现代 pdf.js 构建
 * 应必然失败）。对照模式不构建前端、不做产物静态检查（对照树可能不是本仓库
 * 构建，使用其既有 dist），且在给出「应失败」结论前断言 worker realm 注入
 * 确实生效（workerChunkServed > 0）。
 *
 * 运行方式（在本文件上级 frontend 目录）：
 *   npm run smoke:headless
 * 或直接：node scripts/smoke-headless.mjs
 *
 * 依赖与环境变量：
 * - Go 1.26+（脚本会用当前工作树构建 -headless 服务二进制并嵌入最新 dist）；
 * - 脚本默认先跑 `npm run build`（SKIP_FRONTEND_BUILD=1 跳过，需自行保证
 *   dist 是最新构建），产物 `static{` 静态检查在其后进行——干净 clone
 *   首跑不会在构建前失败，校验的也总是本次（或显式跳过构建时既有的）产物；
 * - playwright-core：优先 PLAYWRIGHT_CORE_PATH，其次本目录/仓库
 *   node_modules；
 * - Chromium：优先 SMOKE_CHROMIUM（可执行文件路径），否则自动搜索
 *   ~/Library/Caches/ms-playwright（macOS）、~/.cache/ms-playwright（Linux）、
 *   %LOCALAPPDATA%\ms-playwright（Windows）的 chromium-*，再回退系统 Chrome；
 * - SMOKE_KEEP=1 保留临时目录（数据目录/日志）便于排查。
 *
 * 跨平台约定：Windows 下 npm 等 .cmd 垫片通过 npm.cmd 启动、go build 产物
 * 带 .exe 后缀、Playwright 浏览器缓存位于 %LOCALAPPDATA%——
 * CI 的 windows-latest 冒烟 job 与 macOS/Linux 执行的是同一份脚本。
 *
 * 共享底座在 scripts/lib/headless-common.mjs（与 acceptance-headless.mjs
 * 共用服务构建/启动、反向代理、浏览器解析与 canvas 断言）。
 */
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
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

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const frontendDir = path.resolve(scriptDir, "..");
const repoRoot = path.resolve(frontendDir, "..");
const distDir = path.join(repoRoot, "internal", "webassets", "dist");

const EXPECT_FAILURE = process.env.SMOKE_EXPECT_OLD_API_FAILURE === "1";
const KEEP_TMP = process.env.SMOKE_KEEP === "1";

/** 内置模板 ID（顺序即下拉框顺序）与各变体的证明人字段/签字栏期望。 */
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
const TEMPLATE_NAMES = [
  "简明粘贴单（经办人+证明人）",
  "简明粘贴单（报销人）",
  "标准粘贴单（经办人+证明人）",
  "标准粘贴单（报销人）",
  "简明粘贴单（经办人+证明人+收款方）",
  "简明粘贴单（报销人+收款方）",
  "标准粘贴单（经办人+证明人+收款方）",
  "标准粘贴单（报销人+收款方）",
];
const TEMPLATE_VARIANTS = {
  "simple-a4-hw": { witness: true, payee: false, signatureLabels: ["经办人：", "证明人："] },
  "simple-a4-rb": { witness: false, payee: false, signatureLabels: ["报销人："] },
  "standard-a4-hw": { witness: true, payee: false, signatureLabels: ["经办人：", "证明人：", "复核：", "批准："] },
  "standard-a4-rb": { witness: false, payee: false, signatureLabels: ["报销人：", "复核：", "批准："] },
  "simple-a4-hw-payee": { witness: true, payee: true, signatureLabels: ["经办人：", "证明人："] },
  "simple-a4-rb-payee": { witness: false, payee: true, signatureLabels: ["报销人："] },
  "standard-a4-hw-payee": { witness: true, payee: true, signatureLabels: ["经办人：", "证明人：", "复核：", "批准："] },
  "standard-a4-rb-payee": { witness: false, payee: true, signatureLabels: ["报销人：", "复核：", "批准："] },
};

const results = [];
function record(name, ok, detail = "") {
  results.push({ name, ok, detail });
  console.log(`${ok ? "PASS" : "FAIL"}  ${name}${detail ? ` — ${detail}` : ""}`);
}

async function fetchTemplateSettings(baseUrl) {
  const resp = await fetch(`${baseUrl}/api/settings/template`);
  if (!resp.ok) {
    throw new Error(`读取模板设置失败：HTTP ${resp.status}`);
  }
  return resp.json();
}

async function waitForTemplate(baseUrl, templateId, timeoutMs = 10000) {
  const deadline = Date.now() + timeoutMs;
  let last = "";
  while (Date.now() < deadline) {
    last = (await fetchTemplateSettings(baseUrl)).template ?? "";
    if (last === templateId) {
      return;
    }
    await delay(120);
  }
  throw new Error(`当前模板未在超时内变为 ${templateId}（当前 ${last || "未下发"}）`);
}

async function setCurrentTemplate(baseUrl, templateId) {
  const resp = await fetch(`${baseUrl}/api/settings/template`, {
    method: "PUT",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ template: templateId }),
  });
  if (!resp.ok) {
    throw new Error(`切换当前模板到 ${templateId} 失败：HTTP ${resp.status} ${await resp.text()}`);
  }
  await waitForTemplate(baseUrl, templateId);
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

/**
 * 模板注册表与 8 个变体：接口与下拉框都恰有 8 个模板（顺序固定），默认
 * simple-a4-hw；逐模板打开新建页，断言「证明人」「收款方」字段有无与签字栏数差异。
 */
async function checkTemplateVariants(browser, baseUrl) {
  const settings = await fetchTemplateSettings(baseUrl);
  const ids = (settings.templates ?? []).map((template) => template.id);
  if (ids.join(",") !== TEMPLATE_IDS.join(",")) {
    throw new Error(`内置模板应恰为 ${TEMPLATE_IDS.join(",")}（顺序固定），实际 ${ids.join(",") || "无"}`);
  }
  const names = (settings.templates ?? []).map((template) => template.name);
  if (names.join(",") !== TEMPLATE_NAMES.join(",")) {
    throw new Error(`内置模板显示名不符：${names.join(" / ") || "无"}`);
  }
  if (settings.template !== "simple-a4-hw") {
    throw new Error(`默认模板应为 simple-a4-hw，实际 ${settings.template}`);
  }
  record("模板注册表 8 项且顺序正确", true, ids.join(","));
  record("模板显示名 8 项正确", true, names.join(" / "));
  record("默认模板 simple-a4-hw", true, settings.template);

  const context = await browser.newContext({ viewport: { width: 1000, height: 700 } });
  const page = await context.newPage();
  const pageErrors = [];
  page.on("pageerror", (err) => pageErrors.push(String(err)));
  try {
    await page.goto(`${baseUrl}/app/`, { waitUntil: "domcontentloaded" });
    const select = page.locator(".template-switch");
    await select.waitFor({ state: "visible", timeout: 20000 });
    const optionIds = await select.locator("option").evaluateAll((options) =>
      options.map((option) => option.getAttribute("data-template-id")),
    );
    if (optionIds.join(",") !== TEMPLATE_IDS.join(",")) {
      throw new Error(`模板下拉框选项应为 ${TEMPLATE_IDS.join(",")}，实际 ${optionIds.join(",") || "无"}`);
    }
    record("模板下拉框 8 项且顺序正确", true, optionIds.join(","));

    const navLabels = await page
      .locator(".app-nav button")
      .evaluateAll((buttons) => buttons.map((button) => (button.textContent ?? "").trim()));
    if (navLabels.join(",") !== "粘贴单列表,模板设置,数据安全") {
      throw new Error(`顶栏 .app-nav 应恰为 3 页签（粘贴单列表/模板设置/数据安全），实际 ${navLabels.join(" / ") || "无"}`);
    }
    record("顶栏恰 3 页签（粘贴单列表/模板设置/数据安全）", true, navLabels.join(" / "));
    await page.locator(".app-version").waitFor({ state: "visible", timeout: 10000 });
    const versionText = (await page.locator(".app-version").innerText()).trim();
    if (versionText === "") {
      throw new Error("顶栏 .app-version 版本号为空");
    }
    record(".app-version 版本号非空", true, versionText);

    for (const templateId of TEMPLATE_IDS) {
      const variant = TEMPLATE_VARIANTS[templateId];
      await select.selectOption(templateId);
      await waitForTemplate(baseUrl, templateId);
      await page.locator(".app-nav button", { hasText: "粘贴单列表" }).click();
      await page.locator(".list-panel").waitFor({ state: "visible", timeout: 10000 });
      await page.locator(".list-toolbar").getByRole("button", { name: "新建粘贴单" }).click();
      await page.locator(".slip-form").waitFor({ state: "visible", timeout: 10000 });
      const witnessCount = await page.locator(".slip-form .field-label", { hasText: "证明人" }).count();
      if (variant.witness !== (witnessCount === 1)) {
        throw new Error(`模板 ${templateId} 的「证明人」字段应${variant.witness ? "存在" : "不存在"}，实际 ${witnessCount} 个`);
      }
      const payeeCount = await page.locator(".slip-form .field-label", { hasText: "收款方" }).count();
      if (variant.payee !== (payeeCount === 1)) {
        throw new Error(`模板 ${templateId} 的「收款方」字段应${variant.payee ? "存在" : "不存在"}，实际 ${payeeCount} 个`);
      }
      const labels = await sketchSignatureLabels(page);
      if (!labels || labels.join(",") !== variant.signatureLabels.join(",")) {
        throw new Error(
          `模板 ${templateId} 的签字栏应 ${variant.signatureLabels.length} 栏（${variant.signatureLabels.join(" / ")}），实际 ${
            labels ? `${labels.length} 栏（${labels.join(" / ") || "无"}）` : "未找到版式示意"
          }`,
        );
      }
      record(
        `模板 ${templateId}：证明人字段${variant.witness ? "有" : "无"}、收款方字段${variant.payee ? "有" : "无"}、签字栏 ${variant.signatureLabels.length} 栏`,
        true,
        labels.join(" / "),
      );
    }

    await setCurrentTemplate(baseUrl, "simple-a4-hw");
    record("模板变体检查后恢复默认 simple-a4-hw", true);
    record("模板变体检查无页面异常", pageErrors.length === 0, pageErrors.join(" | ") || "无 pageerror");
  } finally {
    await context.close();
  }
}

/**
 * 标准粘贴单版式微调：金额行只保留「亿」左与「分」右两条竖线，中间 10 条
 * 单位竖线消失；收款方离开日期 ≥10mm。
 */
async function checkStandardLayoutTweaks(browser, baseUrl) {
  const context = await browser.newContext({ viewport: { width: 1000, height: 700 } });
  const page = await context.newPage();
  const pageErrors = [];
  page.on("pageerror", (err) => pageErrors.push(String(err)));
  try {
    await page.goto(`${baseUrl}/app/`, { waitUntil: "domcontentloaded" });
    const select = page.locator(".template-switch");
    await select.waitFor({ state: "visible", timeout: 20000 });
    for (const templateId of ["standard-a4-rb", "standard-a4-hw", "standard-a4-hw-payee", "standard-a4-rb-payee"]) {
      await select.selectOption(templateId);
      await waitForTemplate(baseUrl, templateId);
      await page.locator(".app-nav button", { hasText: "粘贴单列表" }).click();
      await page.locator(".list-panel").waitFor({ state: "visible", timeout: 10000 });
      await page.locator(".list-toolbar").getByRole("button", { name: "新建粘贴单" }).click();
      await page.locator(".slip-form").waitFor({ state: "visible", timeout: 10000 });
      const c = { amountH: 20, labelW: 30, totalW: 62 };
      const layout = await page.evaluate((c) => {
        const svg = document.querySelector(".form-preview .sketch");
        if (!svg) return null;
        const num = (el, name) => Number(el.getAttribute(name));
        const texts = [...svg.querySelectorAll("text")];
        const find = (t) => texts.find((el) => (el.textContent ?? "").trim() === t);
        const form = svg.querySelector("rect");
        const formX = num(form, "x");
        const formW = num(form, "width");
        const formBottom = num(form, "y") + num(form, "height");
        const amountTop = formBottom - c.amountH;
        const amountVerticals = [...svg.querySelectorAll("line")]
          .filter((el) => num(el, "x1") === num(el, "x2"))
          .map((el) => ({ x1: num(el, "x1"), y1: Math.min(num(el, "y1"), num(el, "y2")), y2: Math.max(num(el, "y1"), num(el, "y2")) }))
          .filter((ln) => ln.y1 >= amountTop - 0.001 && ln.y2 <= formBottom + 0.001 && ln.x1 >= formX && ln.x1 <= formX + formW);
        const dateEnd = find("日");
        const payee = texts.find((el) => (el.textContent ?? "").trim() === "收款方：");
        return {
          formX,
          formW,
          amountVerticals: amountVerticals.map((ln) => ln.x1),
          dateEndX: dateEnd ? num(dateEnd, "x") : null,
          payeeX: payee ? num(payee, "x") : null,
        };
      }, c);
      if (!layout) {
        throw new Error(`模板 ${templateId} 未找到 sketch 版式图`);
      }
      const wantXs = [layout.formX + c.labelW, layout.formX + layout.formW - c.totalW];
      if (layout.amountVerticals.join(",") !== wantXs.join(",")) {
        throw new Error(`模板 ${templateId} 金额行竖线应仅为「亿」左与「分」右两条，实际 ${layout.amountVerticals.join(",")}（期望 ${wantXs.join(",")}）`);
      }
      if (templateId.endsWith("-payee")) {
        if (layout.payeeX === null || layout.dateEndX === null || layout.payeeX - layout.dateEndX < 10) {
          throw new Error(`模板 ${templateId} 收款方应距日期 ≥10mm：payeeX=${layout.payeeX} dateEndX=${layout.dateEndX}`);
        }
      }
      record(
        `模板 ${templateId}：金额行仅「亿」左与「分」右两条竖线${templateId.endsWith("-payee") ? `、收款方距日期 ${(layout.payeeX - layout.dateEndX).toFixed(1)}mm` : ""}`,
        true,
      );
    }
    await setCurrentTemplate(baseUrl, "simple-a4-hw");
    record("标准版版式微调检查无页面异常", pageErrors.length === 0, pageErrors.join(" | ") || "无 pageerror");
  } finally {
    await context.close();
  }
}

/**
 * 模板设置：每张模板卡片有「预览」按钮（8 个）→ 打开空白模板预览弹层
 * （模板名、空白徽标、大尺寸空白版式）→ 关闭按钮 / Esc / 点遮罩都能关，且不改当前模板。
 */
async function checkTemplatePreview(browser, baseUrl) {
  const context = await browser.newContext({ viewport: { width: 1000, height: 700 } });
  const page = await context.newPage();
  const pageErrors = [];
  page.on("pageerror", (err) => pageErrors.push(String(err)));
  try {
    const before = await fetchTemplateSettings(baseUrl);
    await page.goto(`${baseUrl}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator(".app-nav button", { hasText: "模板设置" }).click();
    await page.locator(".template-picker").waitFor({ state: "visible", timeout: 20000 });

    const previewButtons = page.locator(".template-card-preview");
    if ((await previewButtons.count()) !== TEMPLATE_IDS.length) {
      throw new Error(`.template-card-preview 应恰有 ${TEMPLATE_IDS.length} 个，实际 ${await previewButtons.count()}`);
    }
    for (const templateId of TEMPLATE_IDS) {
      if ((await page.locator(`.template-card-preview[data-template-id="${templateId}"]`).count()) !== 1) {
        throw new Error(`模板 ${templateId} 的卡片缺少 .template-card-preview 按钮`);
      }
    }
    if ((await page.locator(".template-card-body .template-card-preview").count()) !== 0) {
      throw new Error("「预览」按钮不应嵌在 .template-card-body 按钮内部");
    }
    record("模板设置 8 张模板卡都有「预览」按钮", true, `共 ${await previewButtons.count()} 个`);

    const selectedBefore = await page
      .locator(".template-card.is-selected .template-card-body")
      .getAttribute("data-template-id");
    const payeeButton = page.locator('.template-card-preview[data-template-id="simple-a4-hw-payee"]');
    await payeeButton.click();
    const dialog = page.locator(".template-preview-dialog");
    await dialog.waitFor({ state: "visible", timeout: 10000 });
    if ((await dialog.getAttribute("role")) !== "dialog" || (await dialog.getAttribute("aria-modal")) !== "true") {
      throw new Error(".template-preview-dialog 应为 role=dialog aria-modal=true");
    }
    const dialogText = (await dialog.innerText()).replace(/\s+/g, " ");
    for (const needle of ["模板预览", TEMPLATE_NAMES[4], "空白模板（未填数据）", "模板 ID：simple-a4-hw-payee"]) {
      if (!dialogText.includes(needle)) {
        throw new Error(`模板预览弹层缺少「${needle}」：${dialogText.slice(0, 300)}`);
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
    if (previewTexts.some((text) => text.includes("张三") || text.includes("冒烟"))) {
      throw new Error("模板预览不应出现示例数据");
    }
    const svgBox = await page.locator(".template-preview-paper svg").boundingBox();
    if (!svgBox || svgBox.width < 800) {
      throw new Error(`模板预览版式图应为大尺寸（宽 ≥ 800px），实际 ${svgBox ? Math.round(svgBox.width) : "无"}`);
    }
    record("模板预览弹层：模板名 + 空白徽标 + 大尺寸空白版式", true, `svg 宽 ${Math.round(svgBox.width)}px`);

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
    record("模板预览：关闭按钮 / Esc / 点遮罩均可关闭", true);

    const after = await fetchTemplateSettings(baseUrl);
    const selectedAfter = await page
      .locator(".template-card.is-selected .template-card-body")
      .getAttribute("data-template-id");
    if (after.template !== before.template) {
      throw new Error(`点预览改动了当前模板：${before.template} → ${after.template}`);
    }
    if (selectedAfter !== selectedBefore) {
      throw new Error(`点预览改动了已选模板：${selectedBefore} → ${selectedAfter}`);
    }
    record("模板预览不改当前模板与已选模板", true, `当前模板 ${after.template}`);
    record("模板预览检查无页面异常", pageErrors.length === 0, pageErrors.join(" | ") || "无 pageerror");
  } finally {
    await context.close();
  }
}

/** 桌面 /app：打开全屏预览 → resize x2 → 返回列表再进入。 */
async function checkDesktopFlow(browser, baseUrl, slipId, { simulateOldApis, label }) {
  const context = await browser.newContext({ viewport: { width: 1000, height: 700 } });
  if (simulateOldApis) {
    await context.addInitScript(oldApisInitScript);
  }
  const page = await context.newPage();
  const pageErrors = [];
  page.on("pageerror", (err) => pageErrors.push(String(err)));
  try {
    await page.goto(`${baseUrl}/app/`, { waitUntil: "domcontentloaded" });
    await openSlipPreview(page, slipId);

    const ratio = await waitCanvasRendered(page, "canvas.pdf-page");
    await assertNoErrorPanel(page);
    if (simulateOldApis) {
      record(`${label} 预览渲染（旧 API 模拟）`, true, `非白像素占比 ${ratio.toFixed(4)}`);
      const errorNote = pageErrors.length > 0 ? `；pageerror: ${pageErrors.join(" | ")}` : "";
      record(`${label} 无页面异常（旧 API 模拟）`, pageErrors.length === 0, errorNote.replace(/^；/, "") || "无 pageerror");
      return;
    }

    record(`${label} 预览渲染`, true, `非白像素占比 ${ratio.toFixed(4)}`);

    // resize 复渲染：resize 后重新渲染（先给现有 canvas 打标记，等待新 canvas）。
    for (const [index, size] of [
      { width: 1180, height: 760 },
      { width: 1020, height: 640 },
    ].entries()) {
      await page.evaluate(() => {
        document.querySelectorAll("canvas.pdf-page").forEach((canvas) => {
          canvas.setAttribute("data-smoke-old", "1");
        });
      });
      await page.setViewportSize(size);
      const resizeRatio = await waitCanvasRendered(page, "canvas.pdf-page:not([data-smoke-old])");
      await assertNoErrorPanel(page);
      const count = await canvasCount(page, "canvas.pdf-page");
      if (count !== 1) {
        throw new Error(`resize #${index + 1} 后 canvas 数量为 ${count}（期望 1）`);
      }
      record(
        `${label} resize #${index + 1} 复渲染`,
        true,
        `视口 ${size.width}x${size.height}，非白像素占比 ${resizeRatio.toFixed(4)}`,
      );
    }

    // 返回列表再进入：全新挂载也必须正常渲染。
    await page.getByRole("button", { name: "返回列表" }).click();
    await openSlipPreview(page, slipId);
    const reenterRatio = await waitCanvasRendered(page, "canvas.pdf-page");
    await assertNoErrorPanel(page);
    record(`${label} 返回列表再进入复渲染`, true, `非白像素占比 ${reenterRatio.toFixed(4)}`);

    record(`${label} 无页面异常`, pageErrors.length === 0, pageErrors.join(" | ") || "无 pageerror");
  } finally {
    await context.close();
  }
}

/**
 * 手机 /m：按当前模板填表提交 → 结果页 canvas 渲染。
 * 表单由当前模板的字段定义驱动（标签、模板专有字段、附件数单位都随模板），
 * 这里按字段 key 填值：填完必填项后提交，结果页应显示「提交成功」与单号。
 */
async function checkMobileFlow(browser, baseUrl, { simulateOldApis, label }) {
  const context = await browser.newContext({ viewport: { width: 420, height: 900 } });
  if (simulateOldApis) {
    await context.addInitScript(oldApisInitScript);
  }
  const page = await context.newPage();
  const pageErrors = [];
  page.on("pageerror", (err) => pageErrors.push(String(err)));
  try {
    await page.goto(`${baseUrl}/m/`, { waitUntil: "domcontentloaded" });
    await fillMobileForm(page, {
      summary: `headless 冒烟-${Date.now()}`,
      amount: "88.50",
      handler: "冒烟",
    });
    await page.getByRole("button", { name: "提交并生成 PDF" }).click();
    await page.locator(".slip-result").waitFor({ state: "visible", timeout: 20000 });
    const ratio = await waitCanvasRendered(page, ".paper canvas");
    const errorStatus = await page.locator(".paper-status.error").count();
    if (errorStatus > 0) {
      const text = await page.locator(".paper-status.error").first().innerText();
      throw new Error(`手机预览出现错误提示：${text.replace(/\s+/g, " ").trim()}`);
    }
    record(`${label} 预览渲染`, true, `非白像素占比 ${ratio.toFixed(4)}`);
    record(`${label} 无页面异常`, pageErrors.length === 0, pageErrors.join(" | ") || "无 pageerror");
  } finally {
    await context.close();
  }
}

/**
 * 摘要空白口径：摘要「甲 乙 丙 丁 戊」在桌面与手机端都必须是「有效 5 字」并禁用
 * 提交，6 个有效字放行；服务端对同一摘要返回 400 summary_too_short。
 */
async function checkSummaryWhitespace(browser, baseUrl) {
  const context = await browser.newContext({ viewport: { width: 1000, height: 700 } });
  try {
    const page = await context.newPage();
    const pageErrors = [];
    page.on("pageerror", (err) => pageErrors.push(String(err)));
    await page.goto(`${baseUrl}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator(".list-toolbar").getByRole("button", { name: "新建粘贴单" }).click();
    await page.locator(".slip-form").waitFor({ state: "visible", timeout: 20000 });
    // 摘要之外只需填经办人：按钮的禁用只取决于摘要有效字数与长度。
    await page.getByPlaceholder("例如：张三").fill("冒烟");

    const mobilePage = await context.newPage();
    mobilePage.on("pageerror", (err) => pageErrors.push(String(err)));
    await mobilePage.goto(`${baseUrl}/m/`, { waitUntil: "domcontentloaded" });

    const detail = await assertSummaryWhitespaceRule({
      baseUrl,
      page,
      fillDesktop: async () => {},
      mobilePage,
    });
    record("摘要空白口径（桌面/手机/服务端一致）", true, detail);
    record("摘要空白口径无页面异常", pageErrors.length === 0, pageErrors.join(" | ") || "无 pageerror");
  } finally {
    await context.close();
  }
}

/**
 * 摘要长度上限同源：摘要长度上限来自服务端接口；桌面端 121 个字被拦截，手机端
 * 按码点计数（121 个字禁用提交），恰好 120 个字两端提示已达上限并可提交；
 * 服务端 120 通过、121 拒绝。
 */
async function checkSummaryMaxLength(browser, baseUrl) {
  const context = await browser.newContext({ viewport: { width: 1000, height: 700 } });
  try {
    const page = await context.newPage();
    const pageErrors = [];
    page.on("pageerror", (err) => pageErrors.push(String(err)));
    await page.goto(`${baseUrl}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator(".list-toolbar").getByRole("button", { name: "新建粘贴单" }).click();
    await page.locator(".slip-form").waitFor({ state: "visible", timeout: 20000 });
    // 摘要之外只需填经办人：按钮的禁用只取决于摘要有效字数与长度。
    await page.getByPlaceholder("例如：张三").fill("冒烟");

    const mobilePage = await context.newPage();
    mobilePage.on("pageerror", (err) => pageErrors.push(String(err)));
    await mobilePage.goto(`${baseUrl}/m/`, { waitUntil: "domcontentloaded" });

    const detail = await assertSummaryMaxLengthRule({
      baseUrl,
      page,
      fillDesktop: async () => {},
      mobilePage,
    });
    record("摘要长度上限（桌面/手机/服务端同源）", true, detail);
    record("摘要长度上限无页面异常", pageErrors.length === 0, pageErrors.join(" | ") || "无 pageerror");
  } finally {
    await context.close();
  }
}

/**
 * 姓名长度口径：经办人「19 字 + 1 个内部空格 + 1 字」在手机端被本地拦截并提示
 * 「最多 20 个字」、不发 POST，「20 字无空格」可建单；桌面端同一输入同样拦截；
 * 服务端对 21 个码点返回 400 field_too_long。
 */
async function checkNameLength(browser, baseUrl) {
  const context = await browser.newContext({ viewport: { width: 1000, height: 700 } });
  try {
    const page = await context.newPage();
    const pageErrors = [];
    page.on("pageerror", (err) => pageErrors.push(String(err)));
    await page.goto(`${baseUrl}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator(".list-toolbar").getByRole("button", { name: "新建粘贴单" }).click();
    await page.locator(".slip-form").waitFor({ state: "visible", timeout: 20000 });

    const mobilePage = await context.newPage();
    mobilePage.on("pageerror", (err) => pageErrors.push(String(err)));
    await mobilePage.goto(`${baseUrl}/m/`, { waitUntil: "domcontentloaded" });

    const detail = await assertNameLengthRule({
      baseUrl,
      page,
      // 桌面表单填到「只差姓名」：摘要之外，金额、附件数与证明人都要填齐。
      fillDesktop: async () => {
        await page
          .getByPlaceholder("例如：购买财务室办公用品一批（打印纸、文件夹）")
          .fill("姓名长度口径-桌面");
        await page.getByPlaceholder("例如：1234.56").fill("1.00");
        const witness = page.getByPlaceholder("例如：李四");
        if ((await witness.count()) > 0) {
          await witness.fill("李四");
        }
      },
      mobilePage,
    });
    record("姓名长度口径（桌面/手机/服务端一致）", true, detail);
    record("姓名长度口径无页面异常", pageErrors.length === 0, pageErrors.join(" | ") || "无 pageerror");
  } finally {
    await context.close();
  }
}

/**
 * 数据安全：GET /api/data/info 基本断言——数据目录为绝对路径、来源为
 * env/pointer/default、数据库大小与合计占用大于 0、单据数 ≥ 1、schema
 * 版本 ≥ 4、备份目录非空、无待应用导入。
 */
/**
 * SSE 事件流最小检查：GET /api/slips/events 必须是 text/event-stream，
 * 连接后先收到 ": connected" 注释；随后建一张手机单，流里应推送
 * event: slips-changed 且 data 含该单 id 与 action=created。
 */
async function checkSlipEvents(baseUrl) {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 10000);
  try {
    const res = await fetch(`${baseUrl}/api/slips/events`, { signal: controller.signal });
    if (res.status !== 200) {
      throw new Error(`SSE 端点状态码应为 200，实际 ${res.status}`);
    }
    const contentType = res.headers.get("content-type") ?? "";
    if (!contentType.startsWith("text/event-stream")) {
      throw new Error(`SSE 端点 Content-Type 应为 text/event-stream，实际 ${contentType || "空"}`);
    }
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    const readUntil = async (marker) => {
      let buffer = "";
      for (;;) {
        const { value, done } = await reader.read();
        if (done) {
          throw new Error(`SSE 流在出现 ${marker} 之前结束`);
        }
        buffer += decoder.decode(value, { stream: true });
        if (buffer.includes(marker)) {
          return buffer;
        }
      }
    };

    await readUntil(": connected");
    const slipResp = await fetch(`${baseUrl}/api/slips`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        summary: `SSE 冒烟-${Date.now()}`,
        handler: "冒烟",
        source: "mobile",
        amount_cents: 8800,
        attachments: 1,
        extra: { witness: "冒烟证明人" },
      }),
    });
    if (slipResp.status !== 201) {
      throw new Error(`SSE 检查建单失败：HTTP ${slipResp.status} ${await slipResp.text()}`);
    }
    const created = await slipResp.json();
    const eventText = await readUntil(`"id":"${created.id}"`);
    if (!eventText.includes("event: slips-changed")) {
      throw new Error(`SSE 建单后未收到 slips-changed 事件：${eventText}`);
    }
    if (!eventText.includes('"action":"created"')) {
      throw new Error(`SSE 建单事件 action 应为 created：${eventText}`);
    }
    await reader.cancel().catch(() => undefined);
    record("SSE 事件流 headers/连接/建单推送", true, `content-type=${contentType}；事件含 ${created.id} action=created`);
  } finally {
    clearTimeout(timer);
    controller.abort();
  }
}

async function checkDataInfo(baseUrl) {
  const resp = await fetch(`${baseUrl}/api/data/info`);
  if (!resp.ok) {
    throw new Error(`GET /api/data/info 失败：HTTP ${resp.status} ${await resp.text()}`);
  }
  const info = await resp.json();
  if (typeof info.data_dir !== "string" || !path.isAbsolute(info.data_dir)) {
    throw new Error(`GET /api/data/info 的 data_dir 应为绝对路径，实际 ${JSON.stringify(info.data_dir)}`);
  }
  if (!["env", "pointer", "default"].includes(info.data_dir_source)) {
    throw new Error(`GET /api/data/info 的 data_dir_source 应为 env/pointer/default，实际 ${JSON.stringify(info.data_dir_source)}`);
  }
  if (info.data_dir_bound !== true) {
    throw new Error(`GET /api/data/info 的 data_dir_bound 应为 true，实际 ${JSON.stringify(info.data_dir_bound)}`);
  }
  if (!Number.isInteger(info.db_bytes) || info.db_bytes <= 0) {
    throw new Error(`GET /api/data/info 的 db_bytes 应大于 0，实际 ${info.db_bytes}`);
  }
  if (!Number.isInteger(info.total_bytes) || info.total_bytes < info.db_bytes) {
    throw new Error(`GET /api/data/info 的 total_bytes 应不小于 db_bytes，实际 ${info.total_bytes} vs ${info.db_bytes}`);
  }
  if (!Number.isInteger(info.slip_count) || info.slip_count < 1) {
    throw new Error(`GET /api/data/info 的 slip_count 应至少为 1（已播种），实际 ${info.slip_count}`);
  }
  if (!Number.isInteger(info.schema_version) || info.schema_version < 4) {
    throw new Error(`GET /api/data/info 的 schema_version 应至少为 4，实际 ${info.schema_version}`);
  }
  if (typeof info.backup_dir !== "string" || info.backup_dir === "") {
    throw new Error(`GET /api/data/info 的 backup_dir 不应为空：${JSON.stringify(info.backup_dir)}`);
  }
  if (info.pending_import !== false) {
    throw new Error(`GET /api/data/info 的 pending_import 应为 false，实际 ${info.pending_import}`);
  }
  record(
    "GET /api/data/info 基本断言",
    true,
    `data_dir=${info.data_dir}（来源 ${info.data_dir_source}）；db_bytes=${info.db_bytes}；total_bytes=${info.total_bytes}；slip_count=${info.slip_count}；schema=v${info.schema_version}`,
  );
}

/**
 * 网络设置：GET /api/app/info 端口字段与 GET /api/settings/network 200。
 * headless 服务由 ZTD_HTTP_PORT 指定端口，port_source 应为 env；两者端口字段
 * 必须一致（配置端口默认等于 env 端口，发生顺延时 effective_port 为实际端口）。
 */
async function checkNetworkSettings(baseUrl) {
  const infoResp = await fetch(`${baseUrl}/api/app/info`);
  if (!infoResp.ok) {
    throw new Error(`GET /api/app/info 失败：HTTP ${infoResp.status} ${await infoResp.text()}`);
  }
  const info = await infoResp.json();
  for (const key of ["configured_port", "effective_port"]) {
    if (!Number.isInteger(info[key]) || info[key] < 1024 || info[key] > 65535) {
      throw new Error(`GET /api/app/info 的 ${key} 应为 1024–65535 的整数，实际 ${JSON.stringify(info[key])}`);
    }
  }
  if (info.port_source !== "env") {
    throw new Error(`headless 由 ZTD_HTTP_PORT 指定端口，port_source 应为 env，实际 ${JSON.stringify(info.port_source)}`);
  }
  if (info.port_conflict !== "" || info.lan_available !== true) {
    throw new Error(`headless 正常监听下 port_conflict 应为空且 lan_available=true：${JSON.stringify(info)}`);
  }
  const networkResp = await fetch(`${baseUrl}/api/settings/network`);
  if (!networkResp.ok) {
    throw new Error(`GET /api/settings/network 失败：HTTP ${networkResp.status} ${await networkResp.text()}`);
  }
  const network = await networkResp.json();
  if (
    network.port !== info.configured_port ||
    network.effective_port !== info.effective_port ||
    network.port_source !== info.port_source ||
    typeof network.restart_required !== "boolean"
  ) {
    throw new Error(`GET /api/settings/network 与 /api/app/info 不一致：${JSON.stringify(network)} vs ${JSON.stringify(info)}`);
  }
  record(
    "网络设置（app/info 端口字段 + settings/network 200）",
    true,
    `configured_port=${info.configured_port}；effective_port=${info.effective_port}；port_source=${info.port_source}；port_conflict=${info.port_conflict || "空"}；lan_available=${info.lan_available}；restart_required=${network.restart_required}`,
  );
}

/**
 * 对照模式：旧 API 删除模拟下预览「必须失败」（验证模拟本身有效）。
 * 若 canvas 在删除全集合后仍渲染成功，说明模拟没有生效或构建已自带降级。
 */
async function checkExpectedFailure(browser, baseUrl) {
  const proxy = await startProxy(new URL(baseUrl).port, { patchWorker: true });
  const context = await browser.newContext({ viewport: { width: 1000, height: 700 } });
  await context.addInitScript(oldApisInitScript);
  const page = await context.newPage();
  const pageErrors = [];
  page.on("pageerror", (err) => pageErrors.push(String(err)));
  try {
    await page.goto(`http://127.0.0.1:${proxy.port}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator(".slip-row").first().waitFor({ state: "visible", timeout: 20000 });
    await page.locator(".slip-row").first().getByRole("button", { name: "打开" }).click();
    let rendered = false;
    try {
      await waitCanvasRendered(page, "canvas.pdf-page", 8000);
      rendered = true;
    } catch {
      rendered = false;
    }
    if (rendered) {
      record("旧 API 模拟应导致预览失败", false, "预览仍然渲染成功——模拟未生效或该构建自带降级");
      return false;
    }
    // 给出「应失败」结论前，先确认模拟确实注入到了 worker realm。
    if (proxy.workerChunkServed === 0) {
      record("worker realm 注入生效", false, "worker 产物未经过注入代理：旧 API 模拟未生效，不能据此断定「应失败」成立");
      return false;
    }
    record("worker realm 注入生效", true, `拦截并注入 ${proxy.workerChunkServed} 次 worker 产物`);
    record(
      "旧 API 模拟应导致预览失败",
      true,
      pageErrors.length > 0 ? `pageerror: ${pageErrors.join(" | ")}` : "canvas 未渲染（超时）",
    );
    return true;
  } finally {
    await context.close();
    await proxy.close();
  }
}

async function main() {
  console.log(`== 粘贴单 headless 冒烟${EXPECT_FAILURE ? "（对照模式：期望旧 API 模拟失败）" : ""} ==`);

  const workDir = mkdtempSync(path.join(tmpdir(), "ztd-smoke-"));
  let server = null;
  let browser = null;
  try {
    // 构建先于静态检查：干净 clone 首跑要先构建出 dist 才能检查，
    // 且只有构建后才能保证校验的是本次产物而非旧 dist。对照模式两者都跳过
    // ——对照树可能不是本仓库构建，使用其既有 dist。
    if (!EXPECT_FAILURE) {
      if (process.env.SKIP_FRONTEND_BUILD !== "1") {
        console.log("-- npm run build（frontend）");
        await runNpm(["run", "build"], { cwd: frontendDir });
      }
      const check = checkStaticBlocks(distDir, repoRoot);
      record("static{ 计数为 0", check.total === 0, `${check.files} 个 JS 产物；${check.rows.join("，")}`);
    }

    console.log("-- go build（嵌入 dist 的 -headless 服务）");
    const bin = await buildServerBinary({ repoRoot, workDir });
    server = await startServer(bin, workDir);
    console.log(`-- 服务已就绪：http://127.0.0.1:${server.port}`);

    // 播种一张桌面粘贴单（列表默认只看有效单）。当前模板默认是 simple-a4-hw：
    // 金额、附件数与模板专有字段「证明人」都是必填，摘要至少 6 个有效字。
    const seedResp = await fetch(`http://127.0.0.1:${server.port}/api/slips`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        summary: "headless 冒烟-桌面",
        handler: "冒烟",
        source: "desktop",
        amount_cents: 123456,
        slip_date: "2026-12-04",
        attachments: 2,
        extra: { witness: "冒烟证明人" },
      }),
    });
    if (seedResp.status !== 201) {
      throw new Error(`播种粘贴单失败：HTTP ${seedResp.status} ${await seedResp.text()}`);
    }
    const seedSlip = await seedResp.json();

    const { chromium } = resolvePlaywrightCore(frontendDir, repoRoot);
    const executablePath = resolveChromium();
    console.log(`-- Chromium：${executablePath}`);
    browser = await chromium.launch({ executablePath, headless: true });
    const baseUrl = `http://127.0.0.1:${server.port}`;

    if (EXPECT_FAILURE) {
      const failed = await checkExpectedFailure(browser, baseUrl);
      finish(failed);
      return;
    }

    // 数据安全：GET /api/data/info 基本断言（播种后单据数至少为 1）。
    await checkDataInfo(baseUrl);

    // 网络设置：app/info 端口字段与 settings/network 200（headless 为 env 来源）。
    await checkNetworkSettings(baseUrl);

    // SSE：桌面列表实时刷新依赖的变更事件流最小检查。
    await checkSlipEvents(baseUrl);

    // 2：模板注册表与 8 个变体（证明人/收款方字段与签字栏差异）。
    await checkTemplateVariants(browser, baseUrl);

    // 2a：标准粘贴单版式微调（金额行仅两端竖线 + 收款方离开日期）。
    await checkStandardLayoutTweaks(browser, baseUrl);

    // 2b：模板设置空白模板预览（8 个预览按钮 → 弹层 → 关闭，不改当前模板）。
    await checkTemplatePreview(browser, baseUrl);

    // 3-4：桌面正常流程（预览渲染 + resize + 返回重进）。
    await checkDesktopFlow(browser, baseUrl, seedSlip.id, {
      simulateOldApis: false,
      label: "/app",
    });

    // 5：旧 API 删除模拟 —— /app 与 /m 都必须正常渲染。
    const proxy = await startProxy(server.port, { patchWorker: true });
    try {
      const patchedBase = `http://127.0.0.1:${proxy.port}`;
      await checkDesktopFlow(browser, patchedBase, seedSlip.id, {
        simulateOldApis: true,
        label: "/app",
      });
      await checkMobileFlow(browser, patchedBase, {
        simulateOldApis: true,
        label: "/m",
      });
      if (proxy.workerChunkServed === 0) {
        throw new Error("worker 产物未经过注入代理：旧 API 模拟未生效");
      }
      record("worker realm 注入生效", true, `拦截并注入 ${proxy.workerChunkServed} 次 worker 产物`);
    } finally {
      await proxy.close();
    }

    // 6：摘要空白口径——桌面/手机/服务端三方一致。
    await checkSummaryWhitespace(browser, baseUrl);
    // 7：摘要长度上限同源——桌面/手机/服务端读同一个接口值。
    await checkSummaryMaxLength(browser, baseUrl);
    // 8：姓名长度口径——手机端按码点计数，内部空白也算字。
    await checkNameLength(browser, baseUrl);

    finish(results.every((item) => item.ok));
  } finally {
    if (browser) {
      await browser.close().catch(() => undefined);
    }
    await stopServer(server);
    if (KEEP_TMP) {
      console.log(`-- 临时目录保留：${workDir}`);
    } else {
      // Windows 上刚退出的进程可能短暂占住文件句柄，重试几次再放弃。
      rmSync(workDir, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 });
    }
  }
}

function finish(ok) {
  printResults(results);
  if (!ok) {
    process.exitCode = 1;
  } else {
    console.log("全部通过。");
  }
}

main().catch((err) => {
  console.error(`冒烟失败：${err && err.stack ? err.stack : err}`);
  printResults(results);
  process.exitCode = 1;
});
