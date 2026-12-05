#!/usr/bin/env node
/**
 * 发布前 headless 冒烟（评审 O-2）：在无头 Chromium 里对真实服务与打包产物做
 * 一轮回归，覆盖：
 *
 *  1. 产物静态检查：internal/webassets/dist 下全部 JS 的 `static{` 计数为 0
 *     （旧 WebKit 不认 ES2022 class static block，构建目标必须完成降级）；
 *  2. 桌面 /app 预览：建单 → 打开预览，canvas 实际渲染出内容（非纯白）；
 *  3. resize 复渲染（F-2 回归）：resize → 连续两次 resize → 返回列表再进入，
 *     canvas 均正常且不出现错误态；
 *  4. 旧 API 删除模拟（F-1 回归）：page realm 与 worker realm 前置删除
 *     Safari 15 缺失 API 全集合（Promise.try / Promise.withResolvers /
 *     structuredClone / Object.hasOwn / Array.at / Array.findLast /
 *     DecompressionStream / OffscreenCanvas），/app 与 /m 预览仍须渲染。
 *     worker realm 的删除由脚本内置反向代理在 worker 产物响应前注入，
 *     页面用 Playwright init script 删除。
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
 */
import { spawn } from "node:child_process";
import { createServer as createNetServer } from "node:net";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync } from "node:fs";
import { homedir, tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { createRequire } from "node:module";
import http from "node:http";

const require = createRequire(import.meta.url);
const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const frontendDir = path.resolve(scriptDir, "..");
const repoRoot = path.resolve(frontendDir, "..");
const distDir = path.join(repoRoot, "internal", "webassets", "dist");

/** Safari 15 缺失 API 全集合：页面 realm 的删除（Playwright init script）。 */
function oldApisInitScript() {
  delete Promise.try;
  delete Promise.withResolvers;
  delete window.structuredClone;
  delete Object.hasOwn;
  delete Array.prototype.at;
  delete Array.prototype.findLast;
  delete window.DecompressionStream;
  delete window.OffscreenCanvas;
}

/** Safari 15 缺失 API 全集合：worker realm 的删除（代理注入到 worker 产物首部）。 */
const OLD_APIS_WORKER_PREAMBLE = `/* headless 冒烟：模拟 Safari 15 的 worker realm（删除缺失 API 全集合） */
delete self.Promise.try;
delete self.Promise.withResolvers;
delete self.structuredClone;
delete self.Object.hasOwn;
delete self.Array.prototype.at;
delete self.Array.prototype.findLast;
delete self.DecompressionStream;
delete self.OffscreenCanvas;
`;

const EXPECT_FAILURE = process.env.SMOKE_EXPECT_OLD_API_FAILURE === "1";
const KEEP_TMP = process.env.SMOKE_KEEP === "1";

const results = [];
function record(name, ok, detail = "") {
  results.push({ name, ok, detail });
  console.log(`${ok ? "PASS" : "FAIL"}  ${name}${detail ? ` — ${detail}` : ""}`);
}

const delay = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

function run(command, args, options = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, { stdio: "inherit", ...options });
    child.on("error", reject);
    child.on("exit", (code) => {
      if (code === 0) {
        resolve();
      } else {
        reject(new Error(`${[command, ...args].join(" ")} 退出码 ${code}`));
      }
    });
  });
}

/** 递归收集目录下的 .js 文件。 */
function collectJsFiles(dir) {
  const out = [];
  for (const name of readdirSync(dir)) {
    const full = path.join(dir, name);
    const st = statSync(full);
    if (st.isDirectory()) {
      out.push(...collectJsFiles(full));
    } else if (name.endsWith(".js")) {
      out.push(full);
    }
  }
  return out;
}

/** 检查 1：全部 JS 产物 `static{` 计数为 0。 */
function checkStaticBlocks() {
  if (!existsSync(distDir)) {
    throw new Error(`未找到 ${distDir}：请先执行 npm run build`);
  }
  const files = collectJsFiles(distDir);
  if (files.length === 0) {
    throw new Error(`${distDir} 下没有 JS 产物：请先执行 npm run build`);
  }
  let total = 0;
  const rows = [];
  for (const file of files) {
    const count = (readFileSync(file, "utf8").match(/static\s*\{/g) || []).length;
    total += count;
    rows.push(`${path.relative(repoRoot, file)}: ${count}`);
  }
  record("static{ 计数为 0", total === 0, `${files.length} 个 JS 产物；${rows.join("，")}`);
}

function freePort() {
  return new Promise((resolve, reject) => {
    const server = createNetServer();
    server.on("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const port = server.address().port;
      server.close(() => resolve(port));
    });
  });
}

/** 构建 Go 服务二进制（go:embed 会把当前 dist 打进二进制）。 */
async function buildServerBinary(workDir) {
  if (process.env.SMOKE_BIN) {
    return process.env.SMOKE_BIN;
  }
  const bin = path.join(workDir, process.platform === "win32" ? "zhan-tie-dan-smoke.exe" : "zhan-tie-dan-smoke");
  await run("go", ["build", "-o", bin, "./cmd/zhan-tie-dan"], { cwd: repoRoot });
  return bin;
}

/** 启动 -headless 服务并等待 /healthz；返回 { child, port, log, stop }。 */
async function startServer(bin, workDir) {
  const preferredPort = await freePort();
  const dataDir = path.join(workDir, "data");
  const tempDir = path.join(workDir, "tmp");
  mkdirSync(dataDir, { recursive: true });
  mkdirSync(tempDir, { recursive: true });
  const child = spawn(bin, ["-headless"], {
    env: {
      ...process.env,
      ZTD_HTTP_PORT: String(preferredPort),
      ZTD_DATA_DIR: dataDir,
      // 临时目录沙箱：Unix 读 TMPDIR；Windows 上 Go 的 os.TempDir 读
      // TMP/TEMP/USERPROFILE（忽略 TMPDIR），三个变量都指向同一沙箱目录（F4）。
      TMPDIR: tempDir,
      TMP: tempDir,
      TEMP: tempDir,
    },
    stdio: ["ignore", "pipe", "pipe"],
  });
  let log = "";
  child.stdout.on("data", (chunk) => (log += chunk.toString()));
  child.stderr.on("data", (chunk) => (log += chunk.toString()));
  child.on("exit", (code) => {
    log += `\n[server exited with code ${code}]`;
  });

  const deadline = Date.now() + 20000;
  let port = preferredPort;
  while (Date.now() < deadline) {
    // 端口被占用时服务会向后顺延；以启动日志里的实际地址为准。
    const match = log.match(/http:\/\/127\.0\.0\.1:(\d+)\/app\//);
    if (match) {
      port = Number(match[1]);
    }
    try {
      const resp = await fetch(`http://127.0.0.1:${port}/healthz`);
      if (resp.ok) {
        return { child, port, log: () => log };
      }
    } catch {
      // 服务尚未就绪，继续等待。
    }
    await delay(150);
  }
  throw new Error(`服务未在超时内就绪；日志：\n${log}`);
}

function stopServer(server) {
  if (!server || server.child.exitCode !== null) {
    return Promise.resolve();
  }
  const child = server.child;
  return new Promise((resolve) => {
    const finish = () => {
      clearTimeout(timer);
      resolve();
    };
    const forceKill = () => {
      if (process.platform === "win32") {
        // Windows 上 child.kill 是 TerminateProcess 的映射；遇顽固进程用
        // taskkill /T 连子进程树一起清理，保证临时目录可删除。
        const killer = spawn("taskkill", ["/pid", String(child.pid), "/T", "/F"], { stdio: "ignore" });
        killer.on("exit", resolve);
        killer.on("error", () => resolve());
      } else {
        child.kill("SIGKILL");
        resolve();
      }
    };
    const timer = setTimeout(forceKill, 5000);
    child.once("exit", finish);
    child.kill("SIGTERM");
  });
}

/**
 * 反向代理：把浏览器请求转发给本机服务；patchWorker 为 true 时，在 pdf.js
 * worker 产物响应首部注入 Safari 15 缺失 API 删除（模拟旧 WebKit 的 worker realm）。
 * 用代理而不是 Playwright route 拦截，确保模块 worker 的脚本请求也经过修改。
 */
function startProxy(backendPort, { patchWorker }) {
  const state = { backendPort, patchWorker, workerChunkServed: 0 };
  const server = http.createServer((req, res) => {
    // 浏览器在收尾阶段直接断开连接时，向已关闭 socket 的写入会以 error 事件
    // 形式出现；冒烟代理忽略它，避免 teardown 竞态变成未捕获异常（F2）。
    res.on("error", () => {});
    // 代理上游请求禁用 keep-alive（F2）：浏览器关闭/服务被 kill 时，池化的
    // 空闲上游连接会收到 RST，error 事件若落在已完成响应上会二次 writeHead
    // 崩溃（ERR_HTTP_HEADERS_SENT）。agent:false + Connection: close 双保险。
    const upstream = http.request(
      {
        host: "127.0.0.1",
        port: state.backendPort,
        path: req.url,
        method: req.method,
        headers: { ...req.headers, connection: "close" },
        agent: false,
      },
      (up) => {
        const headers = { ...up.headers };
        const contentType = String(up.headers["content-type"] || "");
        const cleanPath = String(req.url || "").split("?")[0];
        const isWorkerChunk = /\/assets\/pdfjs-worker-entry-[\w-]+\.js$/.test(cleanPath);
        up.on("error", () => res.destroy());
        if (state.patchWorker && isWorkerChunk && contentType.includes("javascript")) {
          const chunks = [];
          up.on("data", (chunk) => chunks.push(chunk));
          up.on("end", () => {
            const body = Buffer.concat([Buffer.from(OLD_APIS_WORKER_PREAMBLE), Buffer.concat(chunks)]);
            headers["content-length"] = String(body.length);
            delete headers["content-encoding"];
            delete headers["transfer-encoding"];
            state.workerChunkServed += 1;
            res.writeHead(up.statusCode || 200, headers);
            res.end(body);
          });
        } else {
          res.writeHead(up.statusCode || 200, headers);
          up.pipe(res);
        }
      },
    );
    upstream.on("error", (err) => {
      // 响应已开始/完成（或连接已销毁）时禁止二次 writeHead（F2）：收尾竞态下
      // 上游 RST 的 error 会落在已完成响应上，只能销毁连接。
      if (res.headersSent || res.writableEnded || res.destroyed) {
        res.destroy();
        return;
      }
      res.writeHead(502, { "content-type": "text/plain; charset=utf-8" });
      res.end(`反向代理失败：${err.message}`);
    });
    req.on("error", () => upstream.destroy());
    req.pipe(upstream);
  });
  return new Promise((resolve) => {
    server.listen(0, "127.0.0.1", () => {
      state.port = server.address().port;
      state.close = () => new Promise((done) => server.close(done));
      resolve(state);
    });
  });
}

function resolvePlaywrightCore() {
  const candidates = [];
  if (process.env.PLAYWRIGHT_CORE_PATH) {
    candidates.push(process.env.PLAYWRIGHT_CORE_PATH);
  }
  candidates.push(path.join(frontendDir, "node_modules", "playwright-core"));
  candidates.push(path.join(repoRoot, "node_modules", "playwright-core"));
  const errors = [];
  for (const candidate of candidates) {
    try {
      return require(candidate);
    } catch (err) {
      errors.push(`${candidate}: ${err.code || err.message}`);
    }
  }
  throw new Error(
    "未找到 playwright-core。请安装（npm i -D playwright-core）或设置 PLAYWRIGHT_CORE_PATH。尝试过：\n" +
      errors.join("\n"),
  );
}

function resolveChromium() {
  if (process.env.SMOKE_CHROMIUM) {
    return process.env.SMOKE_CHROMIUM;
  }
  const cacheRoots = [
    path.join(homedir(), "Library", "Caches", "ms-playwright"), // macOS
    path.join(homedir(), ".cache", "ms-playwright"), // Linux
    // Windows：playwright-core install 把浏览器装到 %LOCALAPPDATA%\ms-playwright。
    path.join(process.env.LOCALAPPDATA || path.join(homedir(), "AppData", "Local"), "ms-playwright"),
  ];
  const innerPaths = [
    // Chrome for Testing 布局（playwright ≥1.49 安装到 chromium-<rev>/）：
    // mac / linux / win 三平台的实际解包路径。
    path.join("chrome-mac-arm64", "Google Chrome for Testing.app", "Contents", "MacOS", "Google Chrome for Testing"),
    path.join("chrome-mac-x64", "Google Chrome for Testing.app", "Contents", "MacOS", "Google Chrome for Testing"),
    path.join("chrome-linux64", "chrome"),
    path.join("chrome-linux-arm64", "chrome"),
    path.join("chrome-win64", "chrome.exe"),
    // 旧版 playwright（<1.49）的 chromium 构建布局。
    path.join("chrome-linux", "chrome"),
    path.join("chrome-win", "chrome.exe"),
  ];
  for (const root of cacheRoots) {
    if (!existsSync(root)) {
      continue;
    }
    const dirs = readdirSync(root)
      .filter((name) => /^chromium-\d+$/.test(name))
      .sort((a, b) => Number(b.split("-")[1]) - Number(a.split("-")[1]));
    for (const dir of dirs) {
      for (const inner of innerPaths) {
        const candidate = path.join(root, dir, inner);
        if (existsSync(candidate)) {
          return candidate;
        }
      }
    }
  }
  const systemChromeCandidates = [
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", // macOS
    path.join(process.env.ProgramFiles || "C:\\Program Files", "Google", "Chrome", "Application", "chrome.exe"), // Windows
  ];
  for (const candidate of systemChromeCandidates) {
    if (existsSync(candidate)) {
      return candidate;
    }
  }
  throw new Error("未找到 Chromium。请设置 SMOKE_CHROMIUM 指向可执行文件。");
}

/** 等待 selector 匹配的 canvas 渲染出非纯白内容；返回非白像素占比。 */
async function waitCanvasRendered(page, selector, timeoutMs = 20000) {
  const deadline = Date.now() + timeoutMs;
  let ratio = -1;
  while (Date.now() < deadline) {
    ratio = await page.evaluate((sel) => {
      const canvas = document.querySelector(sel);
      if (!(canvas instanceof HTMLCanvasElement) || !canvas.width || !canvas.height) {
        return -1;
      }
      const context = canvas.getContext("2d");
      if (!context) {
        return -2;
      }
      let data;
      try {
        data = context.getImageData(0, 0, canvas.width, canvas.height).data;
      } catch {
        return -3;
      }
      const total = data.length / 4;
      const threshold = Math.max(32, Math.floor(total * 0.002));
      let nonWhite = 0;
      for (let i = 0; i < data.length; i += 4) {
        if (data[i] < 245 || data[i + 1] < 245 || data[i + 2] < 245) {
          nonWhite += 1;
          if (nonWhite > threshold) {
            return nonWhite / total;
          }
        }
      }
      return nonWhite / total;
    }, selector);
    if (ratio > 0.002) {
      return ratio;
    }
    await delay(120);
  }
  throw new Error(`canvas 未正常渲染（${selector}，非白像素占比 ${ratio}）`);
}

async function canvasCount(page, selector) {
  return page.locator(selector).count();
}

async function assertNoErrorPanel(page) {
  const count = await page.locator(".state-panel.is-error").count();
  if (count > 0) {
    const text = await page.locator(".state-panel.is-error").first().innerText();
    throw new Error(`出现错误态面板：${text.replace(/\s+/g, " ").trim()}`);
  }
}

/** 桌面 /app：建单行 → 预览渲染 → resize x2 → 返回列表再进入。 */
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
    const row = page.locator(".slip-row", { hasText: slipId }).first();
    await row.waitFor({ state: "visible", timeout: 20000 });
    await row.click();

    const ratio = await waitCanvasRendered(page, "canvas.pdf-page");
    await assertNoErrorPanel(page);
    if (simulateOldApis) {
      record(`${label} 预览渲染（旧 API 模拟）`, true, `非白像素占比 ${ratio.toFixed(4)}`);
      const errorNote = pageErrors.length > 0 ? `；pageerror: ${pageErrors.join(" | ")}` : "";
      record(`${label} 无页面异常（旧 API 模拟）`, pageErrors.length === 0, errorNote.replace(/^；/, "") || "无 pageerror");
      return;
    }

    record(`${label} 预览渲染`, true, `非白像素占比 ${ratio.toFixed(4)}`);

    // F-2 回归：resize 后重新渲染（先给现有 canvas 打标记，等待新 canvas）。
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
    await page.locator(".slip-row", { hasText: slipId }).first().waitFor({ state: "visible", timeout: 10000 });
    await page.locator(".slip-row", { hasText: slipId }).first().click();
    const reenterRatio = await waitCanvasRendered(page, "canvas.pdf-page");
    await assertNoErrorPanel(page);
    record(`${label} 返回列表再进入复渲染`, true, `非白像素占比 ${reenterRatio.toFixed(4)}`);

    record(`${label} 无页面异常`, pageErrors.length === 0, pageErrors.join(" | ") || "无 pageerror");
  } finally {
    await context.close();
  }
}

/** 手机 /m：填表提交 → 预览 canvas 渲染。 */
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
    await page.fill("#summary", `headless 冒烟-${Date.now()}`);
    await page.fill("#amount", "88.50");
    await page.fill("#handler", "冒烟");
    await page.getByRole("button", { name: "提交并生成 PDF" }).click();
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
    const row = page.locator(".slip-row").first();
    await row.waitFor({ state: "visible", timeout: 20000 });
    await row.click();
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
    // 给出「应失败」结论前，先确认模拟确实注入到了 worker realm（评审 O-4）。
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
    // 构建先于静态检查（评审 O-4）：干净 clone 首跑要先构建出 dist 才能检查，
    // 且只有构建后才能保证校验的是本次产物而非旧 dist。对照模式两者都跳过
    // ——对照树可能不是本仓库构建，使用其既有 dist。
    if (!EXPECT_FAILURE) {
      if (process.env.SKIP_FRONTEND_BUILD !== "1") {
        console.log("-- npm run build（frontend）");
        if (process.platform === "win32") {
          // Windows 的 npm 是 .cmd 垫片：Node ≥18.20.2/≥20.12.2 起禁止直接
          // spawn .cmd（CVE-2024-27980 加固，会报 EINVAL），必须经 shell 启动。
          // 用单命令字符串 + 空 args，避免 shell:true 携带 args 触发
          // DEP0190 弃用告警（F5）。
          await run("npm.cmd run build", [], { cwd: frontendDir, shell: true });
        } else {
          await run("npm", ["run", "build"], { cwd: frontendDir });
        }
      }
      checkStaticBlocks();
    }

    console.log("-- go build（嵌入 dist 的 -headless 服务）");
    const bin = await buildServerBinary(workDir);
    server = await startServer(bin, workDir);
    console.log(`-- 服务已就绪：http://127.0.0.1:${server.port}`);

    // 播种一张桌面粘贴单（列表默认只看有效单）。
    const seedResp = await fetch(`http://127.0.0.1:${server.port}/api/slips`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        summary: "headless 冒烟-桌面",
        handler: "冒烟",
        source: "desktop",
        amount_cents: 123456,
        slip_date: "2026-12-04",
      }),
    });
    if (seedResp.status !== 201) {
      throw new Error(`播种粘贴单失败：HTTP ${seedResp.status} ${await seedResp.text()}`);
    }
    const seedSlip = await seedResp.json();

    const { chromium } = resolvePlaywrightCore();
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
  console.log("\n== 结果 ==");
  for (const item of results) {
    console.log(`${item.ok ? "PASS" : "FAIL"}  ${item.name}${item.detail ? ` — ${item.detail}` : ""}`);
  }
  if (!ok) {
    process.exitCode = 1;
  } else {
    console.log("全部通过。");
  }
}

main().catch((err) => {
  console.error(`冒烟失败：${err && err.stack ? err.stack : err}`);
  console.log("\n== 结果 ==");
  for (const item of results) {
    console.log(`${item.ok ? "PASS" : "FAIL"}  ${item.name}${item.detail ? ` — ${item.detail}` : ""}`);
  }
  process.exitCode = 1;
});
