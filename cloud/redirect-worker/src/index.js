// 云端跳转二维码 Worker（Cloudflare Workers 模块语法，无第三方依赖）。
//
// 保存 token → 当前 LAN 地址的映射：
//   POST /report/<token>  App 上报 {ip, port}，写 KV（TTL 7 天）
//   GET  /r/<token>       读 KV → 302 http://<ip>:<port>/m
//   GET  /healthz         健康检查
// 未知/过期 token → 404 说明页。

const TOKEN_PATTERN = /^[a-z2-7]{26}$/;
const KV_PREFIX = "t:";
const KV_TTL_SECONDS = 604800; // 7 天

const NOT_FOUND_PAGE = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>二维码未登记或已过期</title>
</head>
<body>
<h1>二维码未登记或已过期</h1>
<p>该二维码未登记或已过期，请确认电脑上的凭证助手正在运行并已联网。</p>
</body>
</html>`;

export function isValidToken(token) {
  return typeof token === "string" && TOKEN_PATTERN.test(token);
}

export function isPrivateIPv4(ip) {
  if (typeof ip !== "string") return false;
  const parts = ip.split(".");
  if (parts.length !== 4) return false;
  const nums = [];
  for (const part of parts) {
    if (!/^(0|[1-9]\d{0,2})$/.test(part)) return false;
    const n = Number(part);
    if (!Number.isInteger(n) || n < 0 || n > 255) return false;
    nums.push(n);
  }
  const [a, b] = nums;
  if (a === 10) return true;
  if (a === 172 && b >= 16 && b <= 31) return true;
  if (a === 192 && b === 168) return true;
  return false;
}

export function isValidPort(port) {
  return Number.isInteger(port) && port >= 1 && port <= 65535;
}

function jsonResponse(body, status) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json; charset=utf-8" },
  });
}

function notFoundPage() {
  return new Response(NOT_FOUND_PAGE, {
    status: 404,
    headers: { "content-type": "text/html; charset=utf-8", "cache-control": "no-store" },
  });
}

async function handleReport(token, request, env) {
  if (!isValidToken(token)) {
    return jsonResponse({ error: "invalid_token" }, 400);
  }
  let body;
  try {
    body = await request.json();
  } catch {
    return jsonResponse({ error: "invalid_json" }, 400);
  }
  if (body === null || typeof body !== "object") {
    return jsonResponse({ error: "invalid_json" }, 400);
  }
  const { ip, port } = body;
  if (!isPrivateIPv4(ip)) {
    return jsonResponse({ error: "invalid_ip" }, 400);
  }
  if (!isValidPort(port)) {
    return jsonResponse({ error: "invalid_port" }, 400);
  }
  await env.REDIRECT_KV.put(
    KV_PREFIX + token,
    JSON.stringify({ ip, port, updated_at: Date.now() }),
    { expirationTtl: KV_TTL_SECONDS },
  );
  return new Response(null, { status: 204 });
}

async function handleRedirect(token, env) {
  const raw = isValidToken(token) ? await env.REDIRECT_KV.get(KV_PREFIX + token) : null;
  if (!raw) {
    return notFoundPage();
  }
  let record;
  try {
    record = JSON.parse(raw);
  } catch {
    return notFoundPage();
  }
  if (!record || !isPrivateIPv4(record.ip) || !isValidPort(record.port)) {
    return notFoundPage();
  }
  return new Response(null, {
    status: 302,
    headers: {
      Location: `http://${record.ip}:${record.port}/m`,
      "Cache-Control": "no-store",
    },
  });
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    if (url.pathname === "/healthz" && request.method === "GET") {
      return new Response("ok", { status: 200, headers: { "content-type": "text/plain; charset=utf-8" } });
    }
    const reportMatch = url.pathname.match(/^\/report\/([^/]+)$/);
    if (reportMatch && request.method === "POST") {
      return handleReport(reportMatch[1], request, env);
    }
    const redirectMatch = url.pathname.match(/^\/r\/([^/]+)$/);
    if (redirectMatch && request.method === "GET") {
      return handleRedirect(redirectMatch[1], env);
    }
    return new Response("Not Found", { status: 404 });
  },
};
