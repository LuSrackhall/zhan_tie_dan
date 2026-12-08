#!/usr/bin/env node
/**
 * 发布前 headless 冒烟：在无头 Chromium 里对真实服务与打包产物做
 * 一轮回归，覆盖：
 *
 *  1. 产物静态检查：internal/webassets/dist 下全部 JS 的 `static{` 计数为 0
 *     （旧 WebKit 不认 ES2022 class static block，构建目标必须完成降级）；
 *  2. 桌面 /app 预览：打开一张粘贴单的全屏预览，canvas 实际渲染出内容（非纯白）；
 *  3. resize 复渲染：resize → 连续两次 resize → 返回列表再进入，
 *     canvas 均正常且不出现错误态；
 *  4. 旧 API 删除模拟：page realm 与 worker realm 前置删除
 *     Safari 15 缺失 API 全集合（Promise.try / Promise.withResolvers /
 *     structuredClone / Object.hasOwn / Array.at / Array.findLast /
 *     DecompressionStream / OffscreenCanvas），/app 与 /m 预览仍须渲染。
 *     worker realm 的删除由脚本内置反向代理在 worker 产物响应前注入，
 *     页面用 Playwright init script 删除。
 *  5. 摘要空白口径：「甲 乙 丙 丁 戊」在桌面与手机端都显示
 *     「有效 5 字」并禁用提交，6 个有效字放行；服务端对同一摘要返回
 *     400 summary_too_short。
 *  6. 摘要长度上限同源：上限由服务端接口下发，桌面端 121 个字被拦截，手机端
 *     按码点计数（121 个字计数显示 121/120、提交禁用），恰好 120 个字两端提示
 *     已达上限并可提交；服务端对 121 个字返回 400 field_too_long。
 *  7. 姓名长度口径：经办人「19 字 + 1 个内部空格 + 1 字」在手机端被本地拦截并
 *     提示「最多 20 个字」、不发 POST，「20 字无空格」可建单；桌面端同一输入
 *     同样拦截；服务端对 21 个码点返回 400 field_too_long。
 *
 * 播种的粘贴单与手机表单都按「当前模板」（默认 photo-a4）填齐必填项：金额、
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

const results = [];
function record(name, ok, detail = "") {
  results.push({ name, ok, detail });
  console.log(`${ok ? "PASS" : "FAIL"}  ${name}${detail ? ` — ${detail}` : ""}`);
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
    await page.locator(".app-nav button", { hasText: "新建粘贴单" }).click();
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
    await page.locator(".app-nav button", { hasText: "新建粘贴单" }).click();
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
    await page.locator(".app-nav button", { hasText: "新建粘贴单" }).click();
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

    // 播种一张桌面粘贴单（列表默认只看有效单）。当前模板默认是 photo-a4：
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

    // 1-3：桌面正常流程（预览渲染 + resize + 返回重进）。
    await checkDesktopFlow(browser, baseUrl, seedSlip.id, {
      simulateOldApis: false,
      label: "/app",
    });

    // 4：旧 API 删除模拟 —— /app 与 /m 都必须正常渲染。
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

    // 5：摘要空白口径——桌面/手机/服务端三方一致。
    await checkSummaryWhitespace(browser, baseUrl);
    // 6：摘要长度上限同源——桌面/手机/服务端读同一个接口值。
    await checkSummaryMaxLength(browser, baseUrl);
    // 7：姓名长度口径——手机端按码点计数，内部空白也算字。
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
