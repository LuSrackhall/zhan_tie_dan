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
 *   3 样式切换（green-a4 / classic-a4，经服务端设置接口确认）
 *   4 /app 预览（pdf.js canvas 非白）
 *   5 resize 与返回重进复渲染
 *   6 旧 API 全集合删除模拟（page + worker realm，含 workerChunkServed 断言）
 *   7 /m 手机页建单与预览
 *   8 保存示例 PDF（%PDF- 魔数 + 服务端金额大写核对）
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
import { existsSync, mkdirSync, mkdtempSync, rmSync, statSync, writeFileSync } from "node:fs";
import os, { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import {
  assertNoErrorPanel,
  buildServerBinary,
  canvasCount,
  checkStaticBlocks,
  delay,
  oldApisInitScript,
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

/** 验收用的演示数据（虚构）。 */
const DEMO = {
  summary: "购买财务室办公用品一批（打印纸、文件夹）",
  amount: "1234.56",
  amountUpper: "壹仟贰佰叁拾肆元伍角陆分",
  handler: "张三",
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

async function fetchPrintStyle(base) {
  const resp = await fetch(`${base}/api/settings/print-style`);
  if (!resp.ok) {
    throw new Error(`读取打印样式失败：HTTP ${resp.status}`);
  }
  const body = await resp.json();
  return body.style;
}

async function waitForPrintStyle(base, style, timeoutMs = 10000) {
  const deadline = Date.now() + timeoutMs;
  let last = "";
  while (Date.now() < deadline) {
    last = await fetchPrintStyle(base);
    if (last === style) {
      return;
    }
    await delay(120);
  }
  throw new Error(`打印样式未在超时内变为 ${style}（当前 ${last}）`);
}

async function reopenSlip(page, slipId) {
  await page.getByRole("button", { name: "返回列表" }).click();
  const row = page.locator(".slip-row", { hasText: slipId }).first();
  await row.waitFor({ state: "visible", timeout: 10000 });
  await row.click();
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
    }),
  });
  if (resp.status !== 201) {
    throw new Error(`播种粘贴单失败：HTTP ${resp.status} ${await resp.text()}`);
  }
  return resp.json();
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
  let mainClockStart = 0;
  let mobileClockStart = 0;
  let browserLabel = options.browser;
  let desktopSlipId = "";
  let pdfInfo = { exists: false, sizeBytes: 0 };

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

    // 1 启动与首页。
    await runStep(
      {
        action: "启动与首页",
        expected: "打开 /app/ 后列表页正常加载，可见已存在的粘贴单与顶部工具栏（新建 / 手机填单 / 打印样式）",
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        await page.goto(`${base}/app/`, { waitUntil: "domcontentloaded" });
        await page.locator(".slip-row", { hasText: seed.id }).first().waitFor({ state: "visible", timeout: 20000 });
        const title = (await page.locator(".app-header h1").innerText()).trim();
        if (!title.includes("原始凭证粘贴单")) {
          throw new Error(`首页标题异常：${title}`);
        }
        step.screenshots.push(await capture(page, "打开应用后的粘贴单列表页", { selector: ".list-panel" }));
        return `列表页加载成功，标题「${title}」，可见历史记录 ${seed.id}`;
      },
    );

    // 2 新建粘贴单（金额/日期 + 大写断言）。
    const slipDate = todayISO();
    await runStep(
      {
        action: "新建粘贴单（金额/日期与大写）",
        expected: `填写摘要、金额 ${DEMO.amount}、日期与经办人后，金额下方实时显示大写「${DEMO.amountUpper}」；提交进入预览并渲染 PDF`,
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        await page.locator(".app-nav button", { hasText: "新建粘贴单" }).click();
        await page.locator(".form-panel").waitFor({ state: "visible", timeout: 10000 });
        await page.getByPlaceholder("例如：购买财务室办公用品一批（打印纸、文件夹）").fill(DEMO.summary);
        await page.getByPlaceholder("例如：1234.56").fill(DEMO.amount);
        await page.locator('.slip-form input[type="date"]').fill(slipDate);
        await page.getByPlaceholder("例如：张三").fill(DEMO.handler);
        const tip = page.locator(".slip-form .field-tip", { hasText: "大写：" }).first();
        await tip.waitFor({ state: "visible", timeout: 5000 });
        const tipText = (await tip.innerText()).trim();
        if (!tipText.includes(DEMO.amountUpper)) {
          throw new Error(`金额大写预览不符：${tipText}（期望包含 ${DEMO.amountUpper}）`);
        }
        step.screenshots.push(
          await capture(page, "填写摘要、金额、日期与经办人；金额下方实时显示人民币大写", { selector: ".slip-form" }),
        );
        await page.getByRole("button", { name: "生成并预览" }).click();
        const ratio = await waitCanvasRendered(page, "canvas.pdf-page");
        await assertNoErrorPanel(page);
        desktopSlipId = (await page.locator(".preview-id").innerText()).trim();
        step.screenshots.push(await capture(page, "提交后进入预览页，PDF 已渲染", { selector: ".preview-panel" }));
        return `建单成功（${desktopSlipId}），大写自动生成「${DEMO.amountUpper}」，预览非白像素占比 ${ratio.toFixed(4)}`;
      },
    );

    // 3 样式切换。
    await runStep(
      {
        action: "样式切换（green-a4 / classic-a4）",
        expected: "打印样式下拉框切换白底黑框 A4 与绿印 A4，均保存到服务端；重新进入预览后按新样式渲染",
        player: "main",
        failurePage: () => page,
      },
      async (step) => {
        if (!desktopSlipId) {
          throw new Error("上一步未创建粘贴单，无法验证样式切换");
        }
        await page.selectOption(".print-style-select", "classic-a4");
        await waitForPrintStyle(base, "classic-a4");
        await reopenSlip(page, desktopSlipId);
        const classicRatio = await waitCanvasRendered(page, "canvas.pdf-page");
        await assertNoErrorPanel(page);
        step.screenshots.push(
          await capture(page, "「白底黑框 A4」样式下的预览渲染", { selector: ".preview-panel" }),
        );
        await page.selectOption(".print-style-select", "green-a4");
        await waitForPrintStyle(base, "green-a4");
        step.screenshots.push(
          await capture(page, "右上角打印样式下拉框切回「绿印 A4（默认）」", { selector: ".print-style" }),
        );
        return `classic-a4 与 green-a4 均已保存到服务端；classic 预览非白像素占比 ${classicRatio.toFixed(4)}`;
      },
    );

    // 4 /app 预览。
    await runStep(
      {
        action: "/app 预览（pdf.js canvas 非白）",
        expected: "重新进入预览后 canvas 正常渲染出粘贴单内容（非纯白），无错误面板，当前样式为 green-a4",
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
        const style = await fetchPrintStyle(base);
        if (style !== "green-a4") {
          throw new Error(`当前样式应为 green-a4，实际 ${style}`);
        }
        step.screenshots.push(await capture(page, "绿印 A4（默认样式）下的预览渲染", { selector: ".pdf-pages" }));
        return `canvas 正常渲染（非白像素占比 ${ratio.toFixed(4)}，数量 1），样式 ${style}`;
      },
    );

    // 5 resize 与返回重进。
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

    // 6 旧 API 全集合删除模拟。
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
          await simPage.goto(`http://127.0.0.1:${proxy.port}/app/`, { waitUntil: "domcontentloaded" });
          const row = simPage.locator(".slip-row", { hasText: desktopSlipId }).first();
          await row.waitFor({ state: "visible", timeout: 20000 });
          await row.click();
          const appRatio = await waitCanvasRendered(simPage, "canvas.pdf-page");
          await assertNoErrorPanel(simPage);
          step.screenshots.push(
            await capture(simPage, "/app 在旧 API 删除模拟下的预览渲染", { selector: ".preview-panel" }),
          );

          await simPage.goto(`http://127.0.0.1:${proxy.port}/m/`, { waitUntil: "domcontentloaded" });
          await simPage.fill("#summary", `旧 API 模拟-${Date.now()}`);
          await simPage.fill("#amount", "88.50");
          await simPage.fill("#handler", "模拟");
          await simPage.getByRole("button", { name: "提交并生成 PDF" }).click();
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
          return `/app 非白像素占比 ${appRatio.toFixed(4)}、/m ${mobileRatio.toFixed(4)}；worker 产物注入 ${proxy.workerChunkServed} 次`;
        } finally {
          await context.close();
          await proxy.close();
        }
      },
    );

    // 7 /m 手机页（独立录像）。
    mobileClockStart = Date.now();
    await runStep(
      {
        action: "/m 手机页建单与预览",
        expected: "手机页填写四项必填信息并提交后，进入预览页且 PDF 正常渲染，无错误提示",
        player: "mobile",
      },
      async (step) => {
        mobileContext = await browser.newContext({
          viewport: { width: 420, height: 900 },
          recordVideo: { dir: videoDirMobile, size: { width: 420, height: 900 } },
        });
        const mobilePage = await mobileContext.newPage();
        mobileVideo = mobilePage.video();
        await mobilePage.goto(`${base}/m/`, { waitUntil: "domcontentloaded" });
        await mobilePage.fill("#summary", "购买打印纸与硒鼓");
        await mobilePage.fill("#amount", "88.50");
        await mobilePage.locator("#slip-date").fill(slipDate);
        await mobilePage.fill("#handler", "李四");
        step.screenshots.push(
          await capture(mobilePage, "手机页填写摘要、金额、日期与经办人", { selector: ".slip-form" }),
        );
        await mobilePage.getByRole("button", { name: "提交并生成 PDF" }).click();
        const ratio = await waitCanvasRendered(mobilePage, ".paper canvas");
        const errorStatus = await mobilePage.locator(".paper-status.error").count();
        if (errorStatus > 0) {
          const text = await mobilePage.locator(".paper-status.error").first().innerText();
          throw new Error(`手机预览出现错误提示：${text.replace(/\s+/g, " ").trim()}`);
        }
        step.screenshots.push(
          await capture(mobilePage, "手机页提交后的粘贴单预览", { selector: ".slip-preview" }),
        );
        return `手机页建单成功，预览正常渲染（非白像素占比 ${ratio.toFixed(4)}）`;
      },
    );

    // 8 保存示例 PDF。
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

  const reportHtml = renderAcceptanceReportHtml({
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
  });
  const hasExternalRefs = /https?:\/\//.test(reportHtml);
  if (hasExternalRefs) {
    selfCheckIssues.push("报告包含外部资源引用（应为离线自包含）");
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
    } else if (section.key === "create") {
      frames = framesOf("新建粘贴单");
      seekSeconds = seekOf("新建粘贴单");
    } else if (section.key === "preview") {
      frames = [...framesOf("resize 与返回重进", 2), ...framesOf("/app 预览", 1)].slice(0, 3);
      seekSeconds = seekOf("/app 预览");
    } else if (section.key === "style") {
      frames = framesOf("样式切换");
      seekSeconds = seekOf("样式切换");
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
      lead: "跟着 5 步走一遍完整流程：安装启动、建单（金额与日期自动大写）、预览与打印、样式切换、手机扫码填单。",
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
    failedCount === 0 && videos.main.exists && videos.mobile.exists && pdfInfo.exists && !hasExternalRefs;
  if (ok) {
    console.log(`\n全部通过（${passedCount}/${steps.length} 步）。`);
  } else {
    process.exitCode = 1;
    if (failedCount > 0) {
      console.error(`\n有 ${failedCount} 个步骤未通过。`);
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
