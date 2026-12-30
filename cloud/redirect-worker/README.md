# zhan-tie-dan-redirect（云端跳转二维码 Worker）

「凭证助手」的云端跳转二维码公共服务：保存 `token → 当前 LAN 地址` 的映射，
手机扫固定链接 `https://<worker>/r/<token>` → 302 到电脑当前的
`http://<ip>:<port>/m`。所有用户/机构共用同一实例；每工作目录一个随机 token，
多机构天然不冲突。**业务数据不经过 Worker，只做 302 跳转。**

## API 契约

| 方法与路径 | 说明 |
|---|---|
| `GET /healthz` | 200 `ok` |
| `POST /report/<token>` | 请求体 JSON `{ "ip": "192.168.1.5", "port": 6680 }`。校验 token 为 26 位小写 base32（`^[a-z2-7]{26}$`）、ip 为私有 IPv4（10/8、172.16/12、192.168/16）、port 1–65535；通过 → `KV.put("t:"+token, JSON.stringify({ip,port,updated_at:Date.now()}), {expirationTtl:604800})` → 204。非法 → 400。 |
| `GET /r/<token>` | 读 `KV.get("t:"+token)` → 302，`Location: http://<ip>:<port>/m`，`Cache-Control: no-store`。未知/过期 token → 404 说明页（「该二维码未登记或已过期，请确认电脑上的凭证助手正在运行并已联网」）。 |

KV 记录 TTL 7 天（604800 秒）；App 启动、LAN IP 变化、端口变化时立即上报，并有
30 分钟心跳保活。

## 部署（由项目方执行，需要 Cloudflare 账号）

```bash
cd cloud/redirect-worker
npx wrangler login
npx wrangler kv namespace create REDIRECT_KV
# 把输出里的 id 填进 wrangler.toml 的 [[kv_namespaces]] id
npx wrangler deploy
```

部署成功后记录 `https://zhan-tie-dan-redirect.<你的子域>.workers.dev` 域名，
填到 App 的 `internal/cloudredir/cloudredir.go` 的 `BaseURL` 常量（代码集中一处）。

本地开发/验证（不需要账号）：

```bash
npx wrangler dev          # 本地起 Worker（wrangler.toml 里的 KV 用本地模拟）
npm test                  # Node 内置 test runner 的单元测试（mock KV）
```

## 免费额度

Cloudflare 免费额度：Workers 10 万请求/天、KV 1,000 写/天。上报按
「启动 + 变化 + 低频心跳」设计，3 家机构远够用。
