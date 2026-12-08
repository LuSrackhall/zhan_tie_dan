/**
 * 无头浏览器验收脚本的共享底座（smoke-headless.mjs 与
 * acceptance-headless.mjs 共用）：构建并启动 -headless 服务、反向代理注入
 * worker realm 旧 API 删除、浏览器/playwright-core 解析、canvas 渲染断言。
 *
 * 本文件只放两端都要用的原语；冒烟与验收各自的业务流程留在各自脚本里。
 * 跨平台约定与冒烟脚本一致：Windows 下 npm 等 .cmd 垫片经 shell 启动、
 * go build 产物带 .exe 后缀、Playwright 浏览器缓存位于 %LOCALAPPDATA%。
 */
import { spawn } from "node:child_process";
import { createServer as createNetServer } from "node:net";
import { existsSync, mkdirSync, readdirSync, readFileSync, statSync } from "node:fs";
import { homedir } from "node:os";
import path from "node:path";
import { createRequire } from "node:module";
import http from "node:http";

/** Safari 15 缺失 API 全集合：页面 realm 的删除（Playwright init script）。 */
export function oldApisInitScript() {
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
export const OLD_APIS_WORKER_PREAMBLE = `/* headless 冒烟：模拟 Safari 15 的 worker realm（删除缺失 API 全集合） */
delete self.Promise.try;
delete self.Promise.withResolvers;
delete self.structuredClone;
delete self.Object.hasOwn;
delete self.Array.prototype.at;
delete self.Array.prototype.findLast;
delete self.DecompressionStream;
delete self.OffscreenCanvas;
`;

export const delay = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

export function run(command, args, options = {}) {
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

/**
 * 执行 npm 子命令。Windows 的 npm 是 .cmd 垫片：Node ≥18.20.2/≥20.12.2 起
 * 禁止直接 spawn .cmd（CVE-2024-27980 加固，会报 EINVAL），必须经 shell
 * 启动。用单命令字符串 + 空 args，避免 shell:true 携带 args 触发
 * DEP0190 弃用告警（F5）。
 */
export function runNpm(args, { cwd }) {
  if (process.platform === "win32") {
    return run(`npm.cmd ${args.join(" ")}`, [], { cwd, shell: true });
  }
  return run("npm", args, { cwd });
}

/** 递归收集目录下的 .js 文件。 */
export function collectJsFiles(dir) {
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

/**
 * 检查 1：全部 JS 产物 `static{` 计数为 0。返回 { files, total, rows }；
 * 目录缺失/为空时抛错（调用方据此记录失败）。
 */
export function checkStaticBlocks(distDir, repoRoot) {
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
  return { files: files.length, total, rows };
}

export function freePort() {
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
export async function buildServerBinary({ repoRoot, workDir }) {
  if (process.env.SMOKE_BIN) {
    return process.env.SMOKE_BIN;
  }
  const bin = path.join(workDir, process.platform === "win32" ? "zhan-tie-dan-smoke.exe" : "zhan-tie-dan-smoke");
  await run("go", ["build", "-o", bin, "./cmd/zhan-tie-dan"], { cwd: repoRoot });
  return bin;
}

/** 启动 -headless 服务并等待 /healthz；返回 { child, port, log, stop }。 */
export async function startServer(bin, workDir) {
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

export function stopServer(server) {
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
export function startProxy(backendPort, { patchWorker }) {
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

export function resolvePlaywrightCore(frontendDir, repoRoot) {
  const require = createRequire(import.meta.url);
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

/** Playwright 浏览器缓存根目录（三平台）。 */
export function playwrightCacheRoots() {
  return [
    path.join(homedir(), "Library", "Caches", "ms-playwright"), // macOS
    path.join(homedir(), ".cache", "ms-playwright"), // Linux
    // Windows：playwright-core install 把浏览器装到 %LOCALAPPDATA%\ms-playwright。
    path.join(process.env.LOCALAPPDATA || path.join(homedir(), "AppData", "Local"), "ms-playwright"),
  ];
}

export function resolveChromium() {
  if (process.env.SMOKE_CHROMIUM) {
    return process.env.SMOKE_CHROMIUM;
  }
  const cacheRoots = playwrightCacheRoots();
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
export async function waitCanvasRendered(page, selector, timeoutMs = 20000) {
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

export async function canvasCount(page, selector) {
  return page.locator(selector).count();
}

export async function assertNoErrorPanel(page) {
  const count = await page.locator(".state-panel.is-error").count();
  if (count > 0) {
    const text = await page.locator(".state-panel.is-error").first().innerText();
    throw new Error(`出现错误态面板：${text.replace(/\s+/g, " ").trim()}`);
  }
}

/**
 * 在桌面列表里打开某张粘贴单的全屏预览页（.preview-panel）。
 *
 * 列表是主从布局：点击行只选中该行并把预览画到右侧（宽屏）或直接进入全屏
 * （窄屏），「打开」按钮才进入全屏预览页。脚本一律走「打开」，这样断言的
 * 画布是全屏预览页里的那一份，与视口宽度无关。
 */
export async function openSlipPreview(page, slipId) {
  const row = page.locator(".slip-row", { hasText: slipId }).first();
  await row.waitFor({ state: "visible", timeout: 20000 });
  await row.getByRole("button", { name: /^(打开|查看)$/ }).click();
  await page.locator(".preview-panel").waitFor({ state: "visible", timeout: 10000 });
}

/**
 * 手机表单（/m）的字段 ID：公共字段用固定 ID（验收脚本依赖），模板专有字段
 * 是 field-<key>。与 frontend/src/mobile/components/SlipForm.vue 的 fieldId 一致。
 */
export const MOBILE_FIELD_IDS = {
  summary: "#summary",
  amount: "#amount",
  date: "#slip-date",
  handler: "#handler",
  attachments: "#attachments",
};

/** 手机表单里模板专有字段（证明人等）的控件 ID。 */
export function mobileExtraFieldId(key) {
  return `#field-${key}`;
}

/**
 * 按当前模板填写手机表单并等提交按钮可用。表单由 GET /api/template/current
 * 的字段定义驱动：标签、模板专有字段与附件数单位都随模板变化，因此这里按
 * 字段 key 填值而不是按文案定位。
 *
 * - 日期：字段带默认值（今天），只在为空时补填；
 * - 附件数：默认 1（步进器），只在为空时补填；
 * - 模板专有字段：当前模板有就填（如 simple-a4-hw 的 witness「证明人」）；
 * - 提交按钮在摘要有效字数不足 6 个字时禁用，等它可用即表示表单已填完整。
 */
export async function fillMobileForm(page, { summary, amount, handler, attachments = "1", witness = "李四" }) {
  await page.locator(".slip-form").waitFor({ state: "visible", timeout: 20000 });
  await page.fill(MOBILE_FIELD_IDS.summary, summary);
  await page.fill(MOBILE_FIELD_IDS.amount, amount);
  await page.fill(MOBILE_FIELD_IDS.handler, handler);
  if (!(await page.inputValue(MOBILE_FIELD_IDS.date))) {
    await page.fill(MOBILE_FIELD_IDS.date, new Date().toISOString().slice(0, 10));
  }
  if (!(await page.inputValue(MOBILE_FIELD_IDS.attachments))) {
    await page.fill(MOBILE_FIELD_IDS.attachments, attachments);
  }
  const witnessInput = page.locator(mobileExtraFieldId("witness"));
  if ((await witnessInput.count()) > 0) {
    await witnessInput.fill(witness);
  }
  const submit = page.getByRole("button", { name: "提交并生成 PDF" });
  await page.waitForFunction(
    () => {
      const button = [...document.querySelectorAll("button[type=submit]")].find((item) =>
        item.textContent?.includes("提交并生成 PDF"),
      );
      return Boolean(button) && !button.disabled;
    },
    null,
    { timeout: 10000 },
  );
  return submit;
}
/**
 * 摘要空白口径：摘要有效字数的空白口径必须与服务端 slip.EffectiveRunes 一致。
 *
 * 「甲 乙 丙 丁 戊」含 4 个半角空格，有效 5 字：
 *  - 桌面新建页显示「有效 5 字」并禁用「生成并预览」；
 *  - 手机页显示「有效 5 字」并禁用「提交并生成 PDF」；
 *  - 服务端对同一摘要返回 400 summary_too_short；
 *  - 对照：「甲乙丙丁戊己」6 个有效字，两端都放行。
 *
 * 修复前桌面端的空白字符类漏了 U+0020，同一摘要桌面显示 9 字并放行。
 * 调用方传入 fillDesktop(page) 负责把表单填到「只差摘要」的状态（不同页面
 * 的字段与控件不同），本函数只负责摘要这一项。
 */
export const F1_SHORT_SUMMARY = "甲 乙 丙 丁 戊";
export const F1_OK_SUMMARY = "甲乙丙丁戊己";

export async function assertSummaryWhitespaceRule({ baseUrl, page, fillDesktop, mobilePage }) {
  const detail = [];
  const desktopSubmit = page.getByRole("button", { name: "生成并预览" });
  const mobileSubmit = mobilePage.getByRole("button", { name: "提交并生成 PDF" });
  const mobileCounter = mobilePage.locator(".summary-counter");

  // 桌面：5 个有效字 → 计数 5、按钮禁用。
  await page.locator(".slip-form").waitFor({ state: "visible", timeout: 10000 });
  await fillDesktop();
  const desktopSummary = page.getByPlaceholder("例如：购买财务室办公用品一批（打印纸、文件夹）");
  await desktopSummary.fill(F1_SHORT_SUMMARY);
  const desktopCounter = page.locator(".slip-form .counter", { hasText: "有效" }).first();
  await desktopCounter.waitFor({ state: "visible", timeout: 5000 });
  const desktopText = (await desktopCounter.innerText()).replace(/\s+/g, " ").trim();
  if (desktopText !== "有效 5 字") {
    throw new Error(`桌面摘要「${F1_SHORT_SUMMARY}」的计数应为「有效 5 字」，实际「${desktopText}」`);
  }
  if (!(await desktopSubmit.isDisabled())) {
    throw new Error(`桌面摘要「${F1_SHORT_SUMMARY}」只有 5 个有效字，「生成并预览」应被禁用`);
  }
  detail.push(`桌面「有效 5 字」且提交按钮禁用`);

  // 桌面：6 个有效字 → 计数 6、按钮恢复可用。
  await desktopSummary.fill(F1_OK_SUMMARY);
  const okText = (await desktopCounter.innerText()).replace(/\s+/g, " ").trim();
  if (okText !== "有效 6 字") {
    throw new Error(`桌面摘要「${F1_OK_SUMMARY}」的计数应为「有效 6 字」，实际「${okText}」`);
  }
  if (await desktopSubmit.isDisabled()) {
    throw new Error(`桌面摘要「${F1_OK_SUMMARY}」有 6 个有效字，「生成并预览」不应被禁用`);
  }
  detail.push(`桌面「有效 6 字」可提交`);

  // 手机：同一摘要同样 5 字并禁用；6 字放行。
  await mobilePage.locator(".slip-form").waitFor({ state: "visible", timeout: 20000 });
  const mobileSummary = mobilePage.locator(MOBILE_FIELD_IDS.summary);
  await mobileSummary.fill(F1_SHORT_SUMMARY);
  const shortText = (await mobileCounter.innerText()).replace(/\s+/g, " ").trim();
  if (!shortText.startsWith("有效 5 字")) {
    throw new Error(`手机摘要「${F1_SHORT_SUMMARY}」的计数应以「有效 5 字」开头，实际「${shortText}」`);
  }
  if (!(await mobileSubmit.isDisabled())) {
    throw new Error(`手机摘要「${F1_SHORT_SUMMARY}」只有 5 个有效字，「提交并生成 PDF」应被禁用`);
  }
  await mobileSummary.fill(F1_OK_SUMMARY);
  const mobileOkText = (await mobileCounter.innerText()).replace(/\s+/g, " ").trim();
  if (mobileOkText !== "有效 6 字") {
    throw new Error(`手机摘要「${F1_OK_SUMMARY}」的计数应为「有效 6 字」，实际「${mobileOkText}」`);
  }
  if (await mobileSubmit.isDisabled()) {
    throw new Error(`手机摘要「${F1_OK_SUMMARY}」有 6 个有效字，「提交并生成 PDF」不应被禁用`);
  }
  detail.push(`手机「有效 5 字」禁用、「有效 6 字」可提交`);

  // 服务端：同一摘要必须是 400 summary_too_short（两端口径一致的唯一权威）。
  const post = (summary) =>
    fetch(`${baseUrl}/api/slips`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        summary,
        handler: "空白口径",
        source: "desktop",
        amount_cents: 100,
        slip_date: new Date().toISOString().slice(0, 10),
        attachments: 1,
        extra: { witness: "李四" },
      }),
    });
  const shortResp = await post(F1_SHORT_SUMMARY);
  const shortBody = await shortResp.json().catch(() => ({}));
  if (shortResp.status !== 400 || shortBody.error !== "summary_too_short") {
    throw new Error(
      `服务端应拒绝「${F1_SHORT_SUMMARY}」并返回 400 summary_too_short，实际 HTTP ${shortResp.status} ${JSON.stringify(shortBody)}`,
    );
  }
  const okResp = await post(F1_OK_SUMMARY);
  if (okResp.status !== 201) {
    throw new Error(`服务端应接受「${F1_OK_SUMMARY}」（6 个有效字），实际 HTTP ${okResp.status} ${await okResp.text()}`);
  }
  detail.push(`服务端 400 summary_too_short / 201 对照通过`);
  return detail.join("；");
}
/**
 * 摘要长度上限同源：摘要长度上限只有一个来源——服务端 slip.SummaryMaxRunes，由
 * GET /api/settings/template（桌面端）与 GET /api/template/current（手机端）
 * 下发，两端表单的计数、提示与提交校验都读接口值。
 *
 * - 两个接口下发的 summary_min_runes / summary_max_runes 相同，且与建单校验一致：
 *   上限个数的摘要服务端返回 201，多一个字返回 400 field_too_long；
 * - 桌面新建页与手机页的计数都显示「n/上限」（上限取自接口，不是写死的 100/120）；
 * - 桌面端 121 个字被拦截并提示「最多 120 字」；手机端不再靠输入框 maxlength 提前截断
 *   （它按 UTF-16 码元计，120 个 emoji 会被截成 60 个码点），而是按码点计数：上限个
 *   emoji 计数显示「上限/上限」且可提交，再多一个 emoji 计数显示「上限+1/上限」并禁用提交；
 * - 恰好 120 个字时两端都提示已达上限，且可提交。
 *
 * 修复前桌面端写死 100、手机端写死 120、服务端不设上限：101–120 字的摘要手机能
 * 提交、桌面被拦。调用方传入 fillDesktop(page) 把桌面表单填到「只差摘要」。
 */
export async function assertSummaryMaxLengthRule({ baseUrl, page, fillDesktop, mobilePage }) {
  const detail = [];

  // 接口下发的上下限：两端同源。
  const [settingResp, currentResp] = await Promise.all([
    fetch(`${baseUrl}/api/settings/template`),
    fetch(`${baseUrl}/api/template/current`),
  ]);
  if (!settingResp.ok || !currentResp.ok) {
    throw new Error(`读取摘要上下限失败：HTTP ${settingResp.status} / ${currentResp.status}`);
  }
  const setting = await settingResp.json();
  const current = await currentResp.json();
  const min = setting.summary_min_runes;
  const max = setting.summary_max_runes;
  if (!Number.isInteger(min) || !Number.isInteger(max) || min !== current.summary_min_runes || max !== current.summary_max_runes) {
    throw new Error(
      `两个模板接口下发的摘要上下限应相同且为整数：settings=${min}/${max} current=${current.summary_min_runes}/${current.summary_max_runes}`,
    );
  }
  detail.push(`接口下发上下限 ${min}/${max}`);

  const atMax = "摘".repeat(max);
  const overMax = "摘".repeat(max + 1);
  const post = (summary) =>
    fetch(`${baseUrl}/api/slips`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        summary,
        handler: "上限口径",
        source: "desktop",
        amount_cents: 100,
        slip_date: new Date().toISOString().slice(0, 10),
        attachments: 1,
        extra: { witness: "李四" },
      }),
    });

  // 服务端：上限是接口下发的那个数（120 通过、121 拒绝）。
  const okResp = await post(atMax);
  if (okResp.status !== 201) {
    throw new Error(`服务端应接受 ${max} 个字的摘要，实际 HTTP ${okResp.status} ${await okResp.text()}`);
  }
  const overResp = await post(overMax);
  const overBody = await overResp.json().catch(() => ({}));
  if (overResp.status !== 400 || overBody.error !== "field_too_long") {
    throw new Error(
      `服务端应拒绝 ${max + 1} 个字并返回 400 field_too_long，实际 HTTP ${overResp.status} ${JSON.stringify(overBody)}`,
    );
  }
  if (typeof overBody.detail !== "string" || !overBody.detail.includes(`最多 ${max} 个字`)) {
    throw new Error(`400 的 detail 应说明「最多 ${max} 个字」，实际 ${JSON.stringify(overBody.detail)}`);
  }
  detail.push(`服务端 ${max} 字 201 / ${max + 1} 字 400 field_too_long`);

  // 桌面：计数与上限来自接口；121 字被拦截；120 字提示已达上限并可提交。
  await page.locator(".slip-form").waitFor({ state: "visible", timeout: 10000 });
  await fillDesktop();
  const desktopSummary = page.getByPlaceholder("例如：购买财务室办公用品一批（打印纸、文件夹）");
  const desktopLimit = page.locator(".slip-form .counter", { hasText: `/${max}` }).first();
  await desktopLimit.waitFor({ state: "visible", timeout: 5000 });
  const desktopSubmit = page.getByRole("button", { name: "生成并预览" });

  await desktopSummary.fill(overMax);
  const overText = (await desktopLimit.innerText()).replace(/\s+/g, " ").trim();
  if (overText !== `${max + 1}/${max}`) {
    throw new Error(`桌面摘要 ${max + 1} 个字的计数应为「${max + 1}/${max}」，实际「${overText}」`);
  }
  if (!(await desktopSubmit.isDisabled())) {
    throw new Error(`桌面摘要 ${max + 1} 个字超出上限，「生成并预览」应被禁用`);
  }
  const overHint = page.locator(".slip-form .field-warn", { hasText: `最多 ${max} 字` });
  await overHint.waitFor({ state: "visible", timeout: 5000 });
  detail.push(`桌面「${max + 1}/${max}」禁用并提示「最多 ${max} 字」`);

  await desktopSummary.fill(atMax);
  const atText = (await desktopLimit.innerText()).replace(/\s+/g, " ").trim();
  if (atText !== `${max}/${max}`) {
    throw new Error(`桌面摘要 ${max} 个字的计数应为「${max}/${max}」，实际「${atText}」`);
  }
  if (await desktopSubmit.isDisabled()) {
    throw new Error(`桌面摘要恰好 ${max} 个字，「生成并预览」不应被禁用`);
  }
  await page.locator(".slip-form .field-tip", { hasText: `已达 ${max} 字上限` }).waitFor({ state: "visible", timeout: 5000 });
  detail.push(`桌面「${max}/${max}」提示已达上限且可提交`);

  // 手机：计数同样读接口值；输入框不再有 maxlength，上限按码点（rune）计：上限个 emoji
  // 走真实键盘输入路径也不会被提前截断，计数如实显示并可提交；再多一个 emoji 则计数
  // 超限、禁用提交并提示。emoji 是 2 个 UTF-16 码元、1 个码点，只有按码点计才对得上。
  await mobilePage.locator(".slip-form").waitFor({ state: "visible", timeout: 20000 });
  const mobileSummary = mobilePage.locator(MOBILE_FIELD_IDS.summary);
  const mobileLimit = mobilePage.locator(".summary-limit");
  await mobileLimit.waitFor({ state: "visible", timeout: 5000 });
  const mobileSubmit = mobilePage.getByRole("button", { name: "提交并生成 PDF" });

  if ((await mobileSummary.getAttribute("maxlength")) !== null) {
    throw new Error("手机摘要输入框不应再有 maxlength 属性（它按 UTF-16 码元计，会提前截断 emoji）");
  }
  await mobileSummary.pressSequentially("😀".repeat(max));
  const typedValue = await mobileSummary.inputValue();
  if ([...typedValue].length !== max) {
    throw new Error(`手机摘要输入框应保留全部 ${max} 个 emoji，实际只剩 ${[...typedValue].length} 个码点`);
  }
  const mobileAtText = (await mobileLimit.innerText()).replace(/\s+/g, " ").trim();
  if (mobileAtText !== `${max}/${max}`) {
    throw new Error(`手机摘要 ${max} 个 emoji 的计数应为「${max}/${max}」，实际「${mobileAtText}」`);
  }
  if (await mobileSubmit.isDisabled()) {
    throw new Error(`手机摘要恰好 ${max} 个 emoji，「提交并生成 PDF」不应被禁用`);
  }
  await mobilePage.locator(".field-tip", { hasText: `已达 ${max} 字上限` }).waitFor({ state: "visible", timeout: 5000 });

  // 再多一个 emoji：计数如实显示上限 + 1，禁用提交并提示「最多 max 个字」。
  await mobileSummary.pressSequentially("😀");
  const overValue = await mobileSummary.inputValue();
  if ([...overValue].length !== max + 1) {
    throw new Error(`再输入一个 emoji 后应保留 ${max + 1} 个码点，实际 ${[...overValue].length} 个`);
  }
  const mobileOverText = (await mobileLimit.innerText()).replace(/\s+/g, " ").trim();
  if (mobileOverText !== `${max + 1}/${max}`) {
    throw new Error(`手机摘要 ${max + 1} 个 emoji 的计数应为「${max + 1}/${max}」，实际「${mobileOverText}」`);
  }
  if (!(await mobileSubmit.isDisabled())) {
    throw new Error(`手机摘要 ${max + 1} 个 emoji 超出上限，「提交并生成 PDF」应被禁用`);
  }
  await mobilePage.locator(".field-tip.is-error", { hasText: `最多 ${max} 个字` }).waitFor({ state: "visible", timeout: 5000 });
  detail.push(`手机 ${max} 个 emoji 不被截断、「${max}/${max}」提示已达上限且可提交、再多一个「${max + 1}/${max}」禁用并提示「最多 ${max} 个字」`);
  return detail.join("；");
}

/**
 * 姓名类字段长度口径：经办人与模板专有字段（证明人等）的上限按码点计、内部空白
 * 也算字，与服务端 Normalize（只去首尾空白）后 utf8.RuneCountInString 同一个数；
 * 上限由接口下发的 name_max_runes 给出。
 *
 * 「19 字 + 1 个半角空格 + 1 字」是 21 个码点、20 个非空白字符：
 *  - 手机端必须在本地拦截并显示「最多 20 个字」，且不发 POST /api/slips；
 *  - 服务端对同一姓名返回 400 field_too_long（两端同口径）；
 *  - 对照「20 字无空格」两端都放行并能建单。
 *
 * 修复前手机端用 effectiveRunes（忽略所有空白）计数，同一姓名在手机端可提交、
 * 到服务端才被拒。桌面端一直用 runeLength，行为不变。
 * 调用方传入 fillDesktop(page) 把桌面表单填到「只差姓名」。
 */
export async function assertNameLengthRule({ baseUrl, page, fillDesktop, mobilePage }) {
  const detail = [];

  const [settingResp, currentResp] = await Promise.all([
    fetch(`${baseUrl}/api/settings/template`),
    fetch(`${baseUrl}/api/template/current`),
  ]);
  if (!settingResp.ok || !currentResp.ok) {
    throw new Error(`读取姓名上限失败：HTTP ${settingResp.status} / ${currentResp.status}`);
  }
  const setting = await settingResp.json();
  const current = await currentResp.json();
  const max = setting.name_max_runes;
  if (!Number.isInteger(max) || max !== current.name_max_runes) {
    throw new Error(
      `两个模板接口下发的姓名上限应相同且为整数：settings=${max} current=${current.name_max_runes}`,
    );
  }
  detail.push(`接口下发姓名上限 ${max}`);

  const atMax = "张".repeat(max);
  const innerSpace = `${"张".repeat(max - 1)} ${"张"}`;
  const post = (handler) =>
    fetch(`${baseUrl}/api/slips`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        summary: "姓名长度口径",
        handler,
        source: "mobile",
        amount_cents: 100,
        slip_date: new Date().toISOString().slice(0, 10),
        attachments: 1,
        extra: { witness: "李四" },
      }),
    });

  // 服务端：上限个码点通过，内部空白也算字，多一个码点就 400 field_too_long。
  const okResp = await post(atMax);
  if (okResp.status !== 201) {
    throw new Error(`服务端应接受 ${max} 个字的姓名，实际 HTTP ${okResp.status} ${await okResp.text()}`);
  }
  const overResp = await post(innerSpace);
  const overBody = await overResp.json().catch(() => ({}));
  if (overResp.status !== 400 || overBody.error !== "field_too_long") {
    throw new Error(
      `服务端应拒绝「${innerSpace}」并返回 400 field_too_long，实际 HTTP ${overResp.status} ${JSON.stringify(overBody)}`,
    );
  }
  detail.push(`服务端 ${max} 字 201 / ${max + 1} 码点（含内部空格）400 field_too_long`);

  // 手机端：先填「20 字无空格」确认按钮可用，再换成含内部空格的 21 码点姓名——
  // 必须本地拦截、提示「最多 20 个字」且不发 POST；换回「20 字无空格」可以建单。
  await mobilePage.locator(".slip-form").waitFor({ state: "visible", timeout: 20000 });
  await mobilePage.fill(MOBILE_FIELD_IDS.summary, "姓名长度口径-手机");
  await mobilePage.fill(MOBILE_FIELD_IDS.amount, "1.00");
  const witnessInput = mobilePage.locator(mobileExtraFieldId("witness"));
  if ((await witnessInput.count()) > 0) {
    await witnessInput.fill("李四");
  }
  const mobileHandler = mobilePage.locator(MOBILE_FIELD_IDS.handler);
  const mobileSubmit = mobilePage.getByRole("button", { name: "提交并生成 PDF" });
  const mobileHandlerTip = mobilePage.locator(".field", { has: mobileHandler }).locator(".field-tip.is-error");
  await mobileHandler.fill(atMax);
  if (await mobileSubmit.isDisabled()) {
    throw new Error(`手机端恰好 ${max} 个字的姓名，「提交并生成 PDF」不应被禁用`);
  }

  const isSlipPost = (request) =>
    request.method() === "POST" && new URL(request.url()).pathname === "/api/slips";
  let postCount = 0;
  const countPost = (request) => {
    if (isSlipPost(request)) {
      postCount += 1;
    }
  };
  mobilePage.on("request", countPost);
  try {
    await mobileHandler.fill(innerSpace);
    // 姓名超限不改按钮禁用态（按钮只随摘要与提交中状态变化），点击提交时才拦截。
    await mobileSubmit.click();
    await mobileHandlerTip.waitFor({ state: "visible", timeout: 5000 });
    const tipText = (await mobileHandlerTip.innerText()).replace(/\s+/g, " ").trim();
    if (tipText !== `最多 ${max} 个字`) {
      throw new Error(`手机端姓名超限的提示应为「最多 ${max} 个字」，实际「${tipText}」`);
    }
    await mobilePage.waitForTimeout(300);
    if (postCount !== 0) {
      throw new Error(`手机端姓名超限应在本地拦截，实际发出了 ${postCount} 个 POST /api/slips 请求`);
    }
  } finally {
    mobilePage.off("request", countPost);
  }
  detail.push(`手机「${max + 1} 码点含内部空格」本地拦截并提示「最多 ${max} 个字」、未发 POST`);

  // 对照：换成「20 字无空格」后可以提交并建单。
  const posts = [];
  const collectPost = (request) => {
    if (isSlipPost(request)) {
      posts.push(request);
    }
  };
  mobilePage.on("request", collectPost);
  try {
    await mobileHandler.fill(atMax);
    await mobileSubmit.click();
    await mobilePage.locator(".slip-result").waitFor({ state: "visible", timeout: 20000 });
  } finally {
    mobilePage.off("request", collectPost);
  }
  if (posts.length !== 1) {
    throw new Error(`手机端「${max} 字无空格」应发出 1 个 POST /api/slips，实际 ${posts.length} 个`);
  }
  detail.push(`手机「${max} 字无空格」可提交并建单`);

  // 桌面端：同一含内部空格的姓名本地拦截（既有行为，不应因本次修复改变）。
  // 只点这一下提交：它必然被 validate 拦下，不会建单，桌面页仍停在表单。
  await page.locator(".slip-form").waitFor({ state: "visible", timeout: 10000 });
  await fillDesktop();
  const desktopHandler = page.getByPlaceholder("例如：张三");
  const desktopHandlerError = page.locator("label.field", { has: desktopHandler }).locator(".field-error");
  await desktopHandler.fill(innerSpace);
  await page.getByRole("button", { name: "生成并预览" }).click();
  await desktopHandlerError.waitFor({ state: "visible", timeout: 5000 });
  const desktopText = (await desktopHandlerError.innerText()).replace(/\s+/g, " ").trim();
  if (!desktopText.includes(`最多 ${max} 字（当前 ${max + 1} 字）`)) {
    throw new Error(`桌面端姓名超限的提示应说明「最多 ${max} 字（当前 ${max + 1} 字）」，实际「${desktopText}」`);
  }
  detail.push(`桌面「${max + 1} 码点含内部空格」本地拦截并提示「最多 ${max} 字（当前 ${max + 1} 字）」`);

  return detail.join("；");
}

/** 打印结果清单并设置退出码（冒烟与验收共用同一输出习惯）。 */
export function printResults(results) {
  console.log("\n== 结果 ==");
  for (const item of results) {
    console.log(`${item.ok ? "PASS" : "FAIL"}  ${item.name}${item.detail ? ` — ${item.detail}` : ""}`);
  }
}
