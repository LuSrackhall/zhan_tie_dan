import { readFileSync } from "node:fs";

/**
 * 三端验收的 HTML 渲染：业务验收报告与粘贴单使用教程。
 *
 * - 业务验收报告：自包含单文件（截图 base64 内嵌），离线可打开；录像为
 *   同目录相对引用（验收过程录像.webm / 手机侧录像.webm）。结构：总分与
 *   运行信息 → 怎么看这份报告 → 两段录像 → 报告自检 → 各业务步骤（预期 /
 *   实际 / 截图 / 按开始时间跳转录像）→ 示例 PDF。
 * - 粘贴单使用教程：面向最终用户（安装启动 / 选模板 / 填单 / 预览与打印、
 *   手机扫码），三段式文案 + 截图内嵌 + 演示录像章节跳转；不渲染任何测试
 *   元信息（步骤判定、旧 API 模拟、报告自检都不进入教程）。
 *
 * 报告与教程共用同一批截图与时间轴：脚本在步骤开始时记录相对录像起点的
 * 秒数，教程只引用业务步骤。
 */

/** 交付文件名单源：scripts/acceptance-files.json（打包脚本 scripts/package-acceptance.py 共用）。 */
const DELIVERY_FILES = JSON.parse(
  readFileSync(new URL("../../../scripts/acceptance-files.json", import.meta.url), "utf8"),
);

export const REPORT_NAME = DELIVERY_FILES.report;
export const TUTORIAL_NAME = DELIVERY_FILES.tutorial;
export const MAIN_VIDEO_NAME = DELIVERY_FILES.mainVideo;
export const MOBILE_VIDEO_NAME = DELIVERY_FILES.mobileVideo;
export const PDF_NAME = DELIVERY_FILES.pdf;

const CIRCLED = "①②③④⑤⑥⑦⑧⑨⑩⑪⑫⑬⑭⑮⑯⑰⑱⑲⑳";

export function escapeHtml(value) {
  return String(value)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

export function stepNumber(index) {
  return CIRCLED[index] ?? `(${index + 1})`;
}

export function formatClock(seconds) {
  const total = Math.max(0, Math.round(seconds));
  const minutes = Math.floor(total / 60);
  return `${String(minutes).padStart(2, "0")}:${String(total % 60).padStart(2, "0")}`;
}

function formatTime(when) {
  return when.toLocaleString("zh-CN", { hour12: false });
}

function renderFrames(frames, labelPrefix) {
  if (frames.length === 0) {
    return "";
  }
  const figures = frames
    .map((frame, index) => {
      const number = stepNumber(index);
      const text = String(frame.caption ?? "").replace(/^[①②③④⑤⑥⑦⑧⑨⑩⑪⑫⑬⑭⑮⑯⑰⑱⑲⑳]+\s*/, "");
      const caption = `${number} ${escapeHtml(text)}`;
      if (!frame.png) {
        return (
          `<figure class="frame missing">` +
          `<figcaption>${caption}<br>` +
          `<span class="frame-warning">截图采集失败：${escapeHtml(frame.warning ?? "未知原因")}</span>` +
          `</figcaption></figure>`
        );
      }
      return (
        `<figure class="frame">` +
        `<img alt="${escapeHtml(`${labelPrefix} ${number} ${text}`)}" ` +
        `src="data:image/png;base64,${frame.png.toString("base64")}">` +
        `<figcaption>${caption}</figcaption></figure>`
      );
    })
    .join("");
  return `<div class="frames">${figures}</div>`;
}

function seekButton(player, seconds) {
  return (
    `<span class="video-seek" data-player="${player}" data-start="${seconds.toFixed(1)}">` +
    `▶ 看本步过程（约 ${formatClock(seconds)}）</span>`
  );
}

function videoPanel(player, title, videoName, exists, hint) {
  const id = `process-video-${player}`;
  const playerHtml = exists
    ? `<video id="${id}" controls preload="metadata" src="${escapeHtml(encodeURI(videoName))}"></video>` +
      `<p class="hint">${escapeHtml(hint)}</p>`
    : `<p class="hint">本次运行没有交付该录像（文件缺失）；截图与其余步骤不受影响。</p>`;
  return (
    `<section class="panel video-panel">` +
    `<h2>${escapeHtml(title)}</h2>` +
    playerHtml +
    `</section>`
  );
}

/* ------------------------------- 业务验收报告 ------------------------------ */

export function renderAcceptanceReportHtml(model) {
  const { meta } = model;
  const total = model.steps.length;
  const passed = model.passedCount;
  const failed = model.failedCount;
  const score = total === 0 ? 0 : Math.round((passed / total) * 100);
  const verdict = failed === 0 ? "全部步骤通过" : `有 ${failed} 个步骤未通过`;
  const summaryClass = failed === 0 ? "pass" : "fail";
  const quality =
    model.selfCheck.issues.length === 0
      ? `<p class="quality-ok">报告自检通过：全部业务步骤均有截图与判定，两段录像与示例 PDF 均已生成。</p>`
      : `<ul>${model.selfCheck.issues.map((issue) => `<li>${escapeHtml(issue)}</li>`).join("")}</ul>`;
  const stepsHtml = model.steps
    .map((step, index) => {
      const badge = step.verdict === "通过" ? "pass" : "fail";
      const seek =
        step.videoPlayer !== null && step.seekSeconds !== null
          ? seekButton(step.videoPlayer, step.seekSeconds)
          : "";
      return (
        `<section class="step ${badge}">` +
        `<header><span class="seq">${index + 1}</span>` +
        `<h2>${escapeHtml(step.action)}</h2>` +
        seek +
        `<span class="badge ${badge}">${escapeHtml(step.verdict)}</span></header>` +
        `<dl><dt>预期结果</dt><dd>${escapeHtml(step.expected)}</dd>` +
        `<dt>实际结果</dt><dd>${escapeHtml(step.actual)}</dd></dl>` +
        renderFrames(step.screenshots, step.action) +
        `</section>`
      );
    })
    .join("");
  const artifact = model.artifact.exists
    ? `<section class="artifact"><h2>示例粘贴单 PDF</h2>` +
      `<p><a href="${escapeHtml(encodeURI(model.artifact.name))}" download>下载示例粘贴单 PDF：${escapeHtml(model.artifact.name)}</a>` +
      `（${Math.round(model.artifact.sizeBytes / 1024)} KB，由本次运行的服务真实生成，含金额大写，按该单绑定的模板渲染）</p></section>`
    : `<section class="artifact"><h2>示例粘贴单 PDF</h2><p class="frame-warning">本次运行未生成示例 PDF。</p></section>`;

  return `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${escapeHtml(meta.title)}</title>
<style>
  :root { color-scheme: light; }
  * { box-sizing: border-box; }
  body { margin: 0; background: #f2f5f3; color: #1f2328;
    font: 16px/1.7 -apple-system, "PingFang SC", "Microsoft YaHei", "Noto Sans CJK SC", sans-serif; }
  main { max-width: 1040px; margin: 0 auto; padding: 28px 18px 60px; }
  h1 { font-size: 26px; margin: 0 0 6px; }
  h2 { font-size: 20px; margin: 0 0 10px; }
  .lede { color: #5f6670; margin: 0 0 18px; }
  .panel { background: #fff; border-radius: 14px; padding: 18px 20px; box-shadow: 0 8px 24px rgba(22,34,28,.08); margin-bottom: 18px; }
  .verdict { font-size: 20px; font-weight: 700; margin: 0 0 6px; }
  .verdict.pass { color: #1f6f4a; }
  .verdict.fail { color: #b4342c; }
  .disclaimer { border-left: 4px solid #d9a400; background: #fff8e6; padding: 10px 14px; border-radius: 8px; }
  table.meta { width: 100%; border-collapse: collapse; font-size: 14.5px; }
  table.meta th { text-align: left; color: #5f6670; font-weight: 500; width: 110px; padding: 3px 10px 3px 0; }
  table.meta td { padding: 3px 0; word-break: break-all; }
  .howto ul, .quality ul, .artifact ul { margin: 6px 0 0; padding-left: 22px; }
  .howto li { margin: 2px 0; }
  .quality-ok { color: #1f6f4a; margin: 0; }
  .video-panel video { width: 100%; max-height: 70vh; border-radius: 10px; background: #000; display: block; }
  .hint { color: #5b665f; font-size: 13.5px; margin: 8px 0 0; }
  .step { background: #fff; border-radius: 14px; padding: 16px 20px 6px; margin-bottom: 16px; box-shadow: 0 6px 18px rgba(22,34,28,.06); border-top: 4px solid #cfd6d1; }
  .step.pass { border-top-color: #1f6f4a; }
  .step.fail { border-top-color: #b4342c; }
  .step header { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
  .step h2 { font-size: 18px; margin: 0; flex: 1 1 340px; }
  .seq { display: inline-flex; width: 28px; height: 28px; border-radius: 50%; background: #eef1ef; color: #3d4642; align-items: center; justify-content: center; font-weight: 700; font-size: 14px; }
  .badge { font-size: 13px; padding: 3px 10px; border-radius: 999px; white-space: nowrap; }
  .badge.pass { background: #e3f1e9; color: #1f6f4a; }
  .badge.fail { background: #fbe7e5; color: #b4342c; }
  .video-seek { display: none; align-items: center; gap: 4px; font-size: 13px; color: #1f6f4a; background: #e3f1e9; border: 1px solid #b9d9c7; border-radius: 999px; padding: 3px 10px; cursor: pointer; }
  body[data-main-video="1"] .video-seek[data-player="main"] { display: inline-flex; }
  body[data-mobile-video="1"] .video-seek[data-player="mobile"] { display: inline-flex; }
  dl { display: grid; grid-template-columns: 90px 1fr; gap: 4px 12px; margin: 12px 0; }
  dt { color: #5f6670; font-size: 14px; }
  dd { margin: 0; }
  .frames { display: grid; gap: 14px; margin: 10px 0 14px; }
  figure.frame { margin: 0; }
  figure.frame img { width: 100%; height: auto; border: 1px solid #e2e7e4; border-radius: 8px; display: block; cursor: zoom-in; background: #fff; }
  figcaption { color: #46504b; font-size: 14.5px; padding: 6px 2px 0; }
  .frame.missing { background: #fff5f4; border: 1px dashed #e8bfbc; border-radius: 8px; padding: 10px 14px; }
  .frame-warning { color: #b4342c; font-size: 13.5px; }
  .artifact { background: #fff; border-radius: 14px; padding: 18px 20px; box-shadow: 0 8px 24px rgba(22,34,28,.08); margin-bottom: 18px; }
  .artifact a { color: #1f6f4a; font-weight: 700; }
  footer { color: #7d857f; font-size: 13px; text-align: center; padding-top: 10px; }
  #lightbox { position: fixed; inset: 0; background: rgba(12,16,14,.84); display: flex; align-items: center; justify-content: center; padding: 24px; z-index: 50; cursor: zoom-out; }
  #lightbox[hidden] { display: none; }
  #lightbox img { max-width: 96vw; max-height: 92vh; border-radius: 6px; background: #fff; box-shadow: 0 20px 60px rgba(0,0,0,.5); }
  @media (max-width: 640px) { dl { grid-template-columns: 1fr; } dt { margin-top: 6px; } }
</style>
</head>
<body data-main-video="${model.videos.main.exists ? "1" : "0"}" data-mobile-video="${model.videos.mobile.exists ? "1" : "0"}">
<main>
  <h1>${escapeHtml(meta.title)}</h1>
  <p class="lede">${escapeHtml(meta.lede)}</p>
  <section class="panel">
    <p class="verdict ${summaryClass}">${escapeHtml(verdict)}（共 ${total} 步：通过 ${passed} 步，得分 ${score} 分）</p>
    <div class="disclaimer">本报告由当前版本在真实运行的服务上自动生成：示例数据（摘要、经办人、金额）均为虚构，仅用于演示与验证。</div>
  </section>
  <section class="panel howto">
    <h2>怎么看这份报告</h2>
    <ul>
      <li>每一步按顺序展示：业务动作 → 预期结果 → 实际结果 → 过程截图 → 判定；截图点击可放大。</li>
      <li>「验收过程录像」是桌面端完整操作过程，「手机侧录像」是手机页面的独立录像。</li>
      <li>每步标题旁的「▶ 看本步过程」会跳到对应录像中该步开始的位置（误差约 1–3 秒）。</li>
      <li>最后一步保存的示例 PDF 与预览使用同一份服务端数据，可直接打开核对版式与金额大写。</li>
    </ul>
  </section>
  ${videoPanel("main", "验收过程录像", MAIN_VIDEO_NAME, model.videos.main.exists, "桌面端完整操作过程已录制。点击每一步标题旁的「▶ 看本步过程」，录像会跳到该步开始的位置播放。")}
  ${videoPanel("mobile", "手机侧录像", MOBILE_VIDEO_NAME, model.videos.mobile.exists, "手机页面（/m）的完整建单与预览过程已独立录制；手机扫码步骤的「看本步过程」跳转到这段录像。")}
  <section class="panel quality ${model.selfCheck.issues.length === 0 ? "pass" : "fail"}">
    <h2>报告自检</h2>
    ${model.selfCheck.issues.length === 0 ? "" : `<p class="fail-note">以下问题只影响报告呈现，不改变业务判定：</p>`}
    ${quality}
  </section>
  <section class="panel">
    <table class="meta">
      <tr><th>版本</th><td>${escapeHtml(meta.version)}</td></tr>
      <tr><th>提交</th><td>${escapeHtml(meta.commit)}</td></tr>
      <tr><th>运行环境</th><td>${escapeHtml(meta.os)}</td></tr>
      <tr><th>浏览器</th><td>${escapeHtml(meta.browser)}</td></tr>
      <tr><th>开始时间</th><td>${escapeHtml(formatTime(meta.startedAt))}</td></tr>
      <tr><th>测试形态</th><td>发布形态 -headless 服务 + go:embed 界面，离线运行</td></tr>
    </table>
  </section>
  ${stepsHtml}
  ${artifact}
  <footer>由粘贴单三端验收脚本自动生成 · 截图已内嵌，报告可离线打开；录像为同目录相对引用</footer>
</main>
<div id="lightbox" hidden><img id="lightbox-img" alt="放大查看"></div>
<script>
(function () {
  var videos = {
    main: document.getElementById("process-video-main"),
    mobile: document.getElementById("process-video-mobile")
  };
  function mark(player, ok) {
    document.body.setAttribute("data-" + player + "-video", ok ? "1" : "0");
  }
  for (var key in videos) {
    (function (player, video) {
      if (!video) { return; }
      video.addEventListener("loadedmetadata", function () { mark(player, true); });
      video.addEventListener("error", function () { video.style.display = "none"; mark(player, false); });
      if (video.readyState >= 1) { mark(player, true); }
    })(key, videos[key]);
  }
  var buttons = document.querySelectorAll(".video-seek");
  for (var i = 0; i < buttons.length; i += 1) {
    buttons[i].addEventListener("click", function () {
      var video = videos[this.getAttribute("data-player")];
      if (!video) { return; }
      var start = Number(this.getAttribute("data-start") || "0");
      video.currentTime = Math.max(0, start);
      var played = video.play();
      if (played && played.catch) { played.catch(function () {}); }
      video.scrollIntoView({ behavior: "smooth", block: "center" });
    });
  }
  var lightbox = document.getElementById("lightbox");
  var lightboxImg = document.getElementById("lightbox-img");
  if (lightbox && lightboxImg) {
    var figures = document.querySelectorAll("figure.frame img");
    for (var j = 0; j < figures.length; j += 1) {
      figures[j].addEventListener("click", function () {
        lightboxImg.src = this.src;
        lightboxImg.alt = this.alt;
        lightbox.hidden = false;
      });
    }
    lightbox.addEventListener("click", function () { lightbox.hidden = true; });
    document.addEventListener("keydown", function (event) {
      if (event.key === "Escape") { lightbox.hidden = true; }
    });
  }
})();
</script>
</body>
</html>
`;
}

/* ------------------------------- 使用教程 HTML ------------------------------ */

function renderTri(section) {
  const items = (lines, tag) =>
    lines.length === 0
      ? ""
      : `<${tag}>${lines.map((line) => `<li>${escapeHtml(line)}</li>`).join("")}</${tag}>`;
  return (
    `<div class="tri">` +
    `<div class="tri-col do"><h3>你要做什么</h3>${items(section.do, "ol")}</div>` +
    `<div class="tri-col see"><h3>你会看到什么</h3>${items(section.see, "ul")}</div>` +
    `<div class="tri-col note"><h3>注意什么</h3>${items(section.note, "ul")}</div>` +
    `</div>`
  );
}

function renderTutorialSection(section, index) {
  const seek =
    section.seekSeconds !== null && section.seekSeconds > 1
      ? `<span class="video-seek" data-start="${section.seekSeconds.toFixed(1)}">` +
        `▶ 看本步视频（${formatClock(section.seekSeconds)}）</span>`
      : "";
  return (
    `<section class="tut-step" id="s${index}">` +
    `<header><span class="seq">${escapeHtml(section.seq)}</span>` +
    `<h2>${escapeHtml(section.title)}</h2>${seek}</header>` +
    renderTri(section) +
    renderFrames(section.frames, section.title) +
    `</section>`
  );
}

export function renderTutorialHtml(model) {
  const toc = model.sections
    .map(
      (section, index) =>
        // 序号由 <ol> 自动编号（1. 2. …），这里只放标题，避免「1. 1.」重复。
        `<li><a href="#s${index}">${escapeHtml(section.title)}</a></li>`,
    )
    .join("");
  return `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${escapeHtml(model.title)}</title>
<style>
  :root { color-scheme: light; }
  * { box-sizing: border-box; }
  body { margin: 0; background: #f2f5f3; color: #1f2328;
    font: 16px/1.75 -apple-system, "PingFang SC", "Microsoft YaHei", "Noto Sans CJK SC", sans-serif; }
  main { max-width: 1040px; margin: 0 auto; padding: 28px 18px 60px; }
  h1 { font-size: 30px; margin: 0 0 12px; }
  h2 { font-size: 19px; margin: 0 0 6px; }
  h3 { font-size: 14px; margin: 0 0 6px; }
  .tut-cover { background: linear-gradient(160deg, #123c2b, #1f6f4a); color: #fff;
    border-radius: 16px; padding: 34px 30px; margin-bottom: 18px; }
  .tut-kicker { opacity: .85; letter-spacing: .12em; font-size: 13px; margin: 0 0 10px; }
  .tut-cover h1 { color: #fff; }
  .tut-lead { font-size: 16px; line-height: 1.8; margin: 0 0 14px; max-width: 52em; }
  .tut-meta { font-size: 13px; line-height: 1.7; opacity: .82; margin: 0; }
  .panel { background: #fff; border-radius: 14px; padding: 18px 20px;
    box-shadow: 0 8px 24px rgba(22,34,28,.08); margin-bottom: 18px; }
  .tut-toc ol { columns: 2; column-gap: 28px; line-height: 2; padding-left: 1.2em; margin: 6px 0 0; }
  .tut-toc a { color: #1f6f4a; text-decoration: none; }
  .video-panel video { width: 100%; max-height: 70vh; border-radius: 10px; background: #000; display: block; }
  .video-speed { margin: 8px 0 4px; font-size: 13px; color: #3d4642; }
  .video-speed button { margin-left: 6px; padding: 4px 12px; border: 1px solid #cfd6d1;
    border-radius: 999px; background: #fff; color: #3d4642; cursor: pointer; font-size: 13px; }
  .video-speed button.active { background: #1f6f4a; border-color: #1f6f4a; color: #fff; }
  .hint { color: #5b665f; font-size: 13.5px; margin: 8px 0 0; }
  .tut-step { background: #fff; border-radius: 14px; padding: 20px 22px 10px;
    margin-bottom: 16px; box-shadow: 0 6px 18px rgba(22,34,28,.06); border-top: 4px solid #1f6f4a; }
  .tut-step header { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
  .tut-step h2 { flex: 1 1 320px; }
  .tut-step .seq { display: inline-flex; min-width: 28px; height: 28px; padding: 0 8px;
    border-radius: 14px; background: #e3f1e9; color: #1f6f4a; align-items: center;
    justify-content: center; font-weight: 700; font-size: 13px; }
  .video-seek { display: none; align-items: center; gap: 4px; font-size: 13px;
    color: #1f6f4a; background: #e3f1e9; border: 1px solid #b9d9c7; border-radius: 999px;
    padding: 3px 10px; cursor: pointer; }
  body[data-video="1"] .video-seek { display: inline-flex; }
  .tri { display: grid; grid-template-columns: 1fr 1fr 1fr; gap: 14px; margin: 14px 0 6px; }
  .tri-col { border-radius: 10px; padding: 12px 14px; font-size: 14px; line-height: 1.75; }
  .tri-col ol, .tri-col ul { margin: 0; padding-left: 1.2em; }
  .tri-col.do { background: #f2f7f4; }
  .tri-col.do h3 { color: #1f6f4a; }
  .tri-col.see { background: #f4f6fb; }
  .tri-col.see h3 { color: #2c4a8a; }
  .tri-col.note { background: #fdf6ec; }
  .tri-col.note h3 { color: #8a5a00; }
  .frames { display: grid; gap: 14px; margin: 10px 0 14px; }
  figure.frame { margin: 0; }
  figure.frame img { width: 100%; height: auto; border: 1px solid #e2e7e4; border-radius: 8px;
    display: block; cursor: zoom-in; background: #fff; }
  figcaption { color: #46504b; font-size: 14.5px; padding: 6px 2px 0; }
  .frame.missing { background: #fff5f4; border: 1px dashed #e8bfbc; border-radius: 8px; padding: 10px 14px; }
  .frame-warning { color: #b4342c; font-size: 13.5px; }
  .tut-end { border-top-color: #cfd6d1; }
  .pdf-link { color: #1f6f4a; font-weight: 700; }
  footer { color: #7d857f; font-size: 13px; text-align: center; padding-top: 10px; }
  #lightbox { position: fixed; inset: 0; background: rgba(12,16,14,.84); display: flex;
    align-items: center; justify-content: center; padding: 24px; z-index: 50; cursor: zoom-out; }
  #lightbox[hidden] { display: none; }
  #lightbox img { max-width: 96vw; max-height: 92vh; border-radius: 6px; background: #fff;
    box-shadow: 0 20px 60px rgba(0,0,0,.5); }
  @media (max-width: 900px) { .tri { grid-template-columns: 1fr; } }
</style>
</head>
<body data-video="0">
<main>
  <section class="tut-cover">
    <p class="tut-kicker">粘贴单 · 用户教程</p>
    <h1>${escapeHtml(model.title)}</h1>
    <p class="tut-lead">${escapeHtml(model.lead)}</p>
    <p class="tut-meta">粘贴单版本 ${escapeHtml(model.version)} · 演示数据均为虚构（张三、办公用品采购等），仅用于说明操作。</p>
  </section>
  <section class="panel tut-toc">
    <h2>目录</h2>
    <ol>${toc}</ol>
  </section>
  <section class="panel video-panel">
    <h2>演示录像</h2>
    <video id="process-video" controls preload="metadata" src="${escapeHtml(encodeURI(MAIN_VIDEO_NAME))}"></video>
    <p id="tutorial-video-missing" class="hint" hidden>本次运行没有录制过程视频；截图与逐步讲解不受影响，仍可完整阅读整个流程。</p>
    <div class="video-speed">播放速度：
      <button type="button" data-rate="0.35">0.35×</button>
      <button type="button" data-rate="0.5">0.5×</button>
      <button type="button" data-rate="0.75">0.75×</button>
      <button type="button" data-rate="1" class="active">1× 原速</button>
    </div>
    <p class="hint">演示录像为当前版本的真实运行过程，可按需调整播放速度；每一步标题旁的「看本步视频」会跳到该步开始的位置。</p>
  </section>
  ${model.sections.map((section, index) => renderTutorialSection(section, index)).join("")}
  <section class="tut-step tut-end">
    <h2>完成</h2>
    <p>走完这 ${model.sections.length} 步，你就完成了一张粘贴单的建单、预览与打印。下一张只需从「新建粘贴单」开始；手机扫码填单与电脑端共用同一份数据。</p>
    <p><a class="pdf-link" href="${escapeHtml(encodeURI(PDF_NAME))}" download>打开本示例粘贴单 PDF（${escapeHtml(PDF_NAME)}）</a></p>
  </section>
  <footer>由粘贴单三端验收脚本自动生成 · 截图已内嵌，教程可离线打开；演示录像为同目录相对引用</footer>
</main>
<div id="lightbox" hidden><img id="lightbox-img" alt="放大查看"></div>
<script>
(function () {
  var video = document.getElementById("process-video");
  var videoMissing = document.getElementById("tutorial-video-missing");
  function videoReady() { document.body.setAttribute("data-video", "1"); }
  function videoFailed() {
    if (video) { video.style.display = "none"; }
    if (videoMissing) { videoMissing.hidden = false; }
    document.body.setAttribute("data-video", "0");
  }
  if (video) {
    video.addEventListener("loadedmetadata", videoReady);
    video.addEventListener("error", videoFailed);
    if (video.readyState >= 1) { videoReady(); }
  } else {
    videoFailed();
  }
  var buttons = document.querySelectorAll(".video-seek");
  for (var i = 0; i < buttons.length; i += 1) {
    buttons[i].addEventListener("click", function () {
      if (!video) { return; }
      var start = Number(this.getAttribute("data-start") || "0");
      video.currentTime = Math.max(0, start);
      var played = video.play();
      if (played && played.catch) { played.catch(function () {}); }
      video.scrollIntoView({ behavior: "smooth", block: "center" });
    });
  }
  var speedButtons = document.querySelectorAll(".video-speed button");
  function applyRate(rate) {
    if (video) { video.playbackRate = rate; }
    for (var j = 0; j < speedButtons.length; j += 1) {
      speedButtons[j].classList.toggle(
        "active",
        String(rate) === speedButtons[j].getAttribute("data-rate"),
      );
    }
  }
  if (video) {
    applyRate(1);
    for (var k = 0; k < speedButtons.length; k += 1) {
      speedButtons[k].addEventListener("click", function () {
        applyRate(Number(this.getAttribute("data-rate")));
      });
    }
  }
  var lightbox = document.getElementById("lightbox");
  var lightboxImg = document.getElementById("lightbox-img");
  if (lightbox && lightboxImg) {
    var figures = document.querySelectorAll("figure.frame img");
    for (var m = 0; m < figures.length; m += 1) {
      figures[m].addEventListener("click", function () {
        lightboxImg.src = this.src;
        lightboxImg.alt = this.alt;
        lightbox.hidden = false;
      });
    }
    lightbox.addEventListener("click", function () { lightbox.hidden = true; });
    document.addEventListener("keydown", function (event) {
      if (event.key === "Escape") { lightbox.hidden = true; }
    });
  }
})();
</script>
</body>
</html>
`;
}
