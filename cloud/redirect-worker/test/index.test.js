import test from "node:test";
import assert from "node:assert/strict";

import worker, { isPrivateIPv4, isValidPort, isValidToken } from "../src/index.js";

const TOKEN = "abcdefghijklmnopqrstuvwxyz";

class FakeKV {
  constructor() {
    this.store = new Map();
    this.puts = [];
  }
  async get(key) {
    return this.store.has(key) ? this.store.get(key) : null;
  }
  async put(key, value, options) {
    this.store.set(key, value);
    this.puts.push({ key, value, options });
  }
}

function envWithKV() {
  return { REDIRECT_KV: new FakeKV() };
}

function reportRequest(token, body) {
  return new Request(`https://worker.test/report/${token}`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify(body),
  });
}

test("GET /healthz 返回 200 ok", async () => {
  const res = await worker.fetch(new Request("https://worker.test/healthz"), envWithKV());
  assert.equal(res.status, 200);
  assert.equal(await res.text(), "ok");
});

test("POST /report/<token> → 204 写入 KV，GET /r/<token> → 302", async () => {
  const env = envWithKV();
  const res = await worker.fetch(reportRequest(TOKEN, { ip: "192.168.1.5", port: 6680 }), env);
  assert.equal(res.status, 204);
  assert.equal(env.REDIRECT_KV.puts.length, 1);
  const put = env.REDIRECT_KV.puts[0];
  assert.equal(put.key, "t:" + TOKEN);
  assert.equal(put.options.expirationTtl, 604800);
  const record = JSON.parse(put.value);
  assert.equal(record.ip, "192.168.1.5");
  assert.equal(record.port, 6680);
  assert.equal(typeof record.updated_at, "number");

  const redirect = await worker.fetch(new Request(`https://worker.test/r/${TOKEN}`), env);
  assert.equal(redirect.status, 302);
  assert.equal(redirect.headers.get("location"), "http://192.168.1.5:6680/m");
  assert.equal(redirect.headers.get("cache-control"), "no-store");
});

test("非法 token / ip / port / JSON → 400", async () => {
  const env = envWithKV();
  for (const token of ["BAD", "A".repeat(26), "a".repeat(25), "a".repeat(27)]) {
    const res = await worker.fetch(reportRequest(token, { ip: "192.168.1.5", port: 6680 }), env);
    assert.equal(res.status, 400, `token ${token}`);
  }
  for (const body of [
    { ip: "8.8.8.8", port: 6680 },
    { ip: "127.0.0.1", port: 6680 },
    { ip: "192.168.1.5", port: 0 },
    { ip: "192.168.1.5", port: 65536 },
    { ip: "192.168.1.5", port: "6680" },
    { ip: "not-an-ip", port: 6680 },
  ]) {
    const res = await worker.fetch(reportRequest(TOKEN, body), env);
    assert.equal(res.status, 400, JSON.stringify(body));
  }
  const badJson = new Request(`https://worker.test/report/${TOKEN}`, { method: "POST", body: "{" });
  assert.equal((await worker.fetch(badJson, env)).status, 400);
});

test("KV 非法记录 → 404 说明页且无 Location", async () => {
  for (const record of [
    { ip: "8.8.8.8", port: 80 },
    { ip: "evil.example", port: 80 },
    { ip: "192.168.1.5", port: 0 },
  ]) {
    const env = envWithKV();
    await env.REDIRECT_KV.put("t:" + TOKEN, JSON.stringify(record));
    const res = await worker.fetch(new Request(`https://worker.test/r/${TOKEN}`), env);
    assert.equal(res.status, 404, JSON.stringify(record));
    assert.equal(res.headers.get("location"), null, JSON.stringify(record));
  }
});

test("未知/过期 token → 404 说明页", async () => {
  const env = envWithKV();
  const res = await worker.fetch(new Request(`https://worker.test/r/${TOKEN}`), env);
  assert.equal(res.status, 404);
  const html = await res.text();
  assert.match(html, /该二维码未登记或已过期/);
});

test("isPrivateIPv4 边界", () => {
  for (const ip of ["10.0.0.1", "10.255.255.255", "172.16.0.1", "172.31.255.254", "192.168.0.1"]) {
    assert.equal(isPrivateIPv4(ip), true, ip);
  }
  for (const ip of ["172.15.0.1", "172.32.0.1", "192.169.0.1", "8.8.8.8", "127.0.0.1", "1.2.3", "01.2.3.4"]) {
    assert.equal(isPrivateIPv4(ip), false, ip);
  }
});

test("isValidToken / isValidPort", () => {
  assert.equal(isValidToken(TOKEN), true);
  assert.equal(isValidToken("short"), false);
  assert.equal(isValidPort(1), true);
  assert.equal(isValidPort(65535), true);
  assert.equal(isValidPort(0), false);
  assert.equal(isValidPort(65536), false);
});
