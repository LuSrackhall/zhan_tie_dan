package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
)

// legacyV0712MDNSConfig 是 v0.7.12 写过「使用 mDNS 主机名」开关的用户
// config.json（http.mdns: true）。
const legacyV0712MDNSConfig = `{
  "//": "http.port：本机 HTTP 服务端口（桌面界面、API 与手机入口共用），修改后重启应用生效；http.mdns：是否用 mDNS 主机名（zhan-tie-dan.local）生成手机入口地址，默认 false，每个工作目录独立；print.template：当前模板；print.color：预印墨色（#RRGGBB，默认 #3F7F6E）。",
  "http": {"port": 6680, "mdns": true},
  "print": {"template": "simple-a4-hw", "color": "#3F7F6E"}
}`

// withLegacyV0712MDNSConfig 在测试数据目录写入 v0.7.12 风格 config.json，
// 并用 config.LoadDir 的加载结果重建服务器配置与设置（模拟升级后首次启动）。
func withLegacyV0712MDNSConfig(t *testing.T) func(*Options) {
	return func(o *Options) {
		path := filepath.Join(o.Config.DataDir, config.FileName)
		if err := os.WriteFile(path, []byte(legacyV0712MDNSConfig), 0o600); err != nil {
			t.Fatalf("写入旧版 config.json：%v", err)
		}
		cfg, err := config.LoadDir(o.Config.DataDir)
		if err != nil {
			t.Fatalf("v0.7.12 风格 config.json（含 http.mdns:true）应能正常加载：%v", err)
		}
		o.Config = cfg
		o.Settings = config.NewSettings(cfg)
	}
}

// decodeNetworkSetting 解析 GET/PUT /api/settings/network 响应。
func decodeNetworkSetting(t *testing.T, body []byte) networkSettingJSON {
	t.Helper()
	var got networkSettingJSON
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode network setting body %q: %v", body, err)
	}
	return got
}

// TestNetworkSettingGet 覆盖 GET /api/settings/network 的默认响应。
func TestNetworkSettingGet(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodGet, "/api/settings/network", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got := decodeNetworkSetting(t, rec.Body.Bytes())
	want := networkSettingJSON{Port: 6680, EffectivePort: 6680, PortSource: "config", RestartRequired: false}
	if got != want {
		t.Fatalf("body = %+v, want %+v", got, want)
	}

	// 管理类接口：局域网来源必须拒绝。
	rec = env.do(newRequest(http.MethodGet, "/api/settings/network", "", lanAddr))
	wantError(t, rec, http.StatusForbidden, "loopback_required")
}

// TestNetworkSettingPut 覆盖 PUT 保存端口：返回新端口与重启提示，并写入 config.json。
func TestNetworkSettingPut(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newJSONPut("/api/settings/network", `{"port":6700}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got := decodeNetworkSetting(t, rec.Body.Bytes())
	want := networkSettingJSON{Port: 6700, EffectivePort: 6680, PortSource: "config", RestartRequired: true}
	if got != want {
		t.Fatalf("body = %+v, want %+v", got, want)
	}
	if env.srv.settings.Port() != 6700 {
		t.Fatalf("settings port = %d, want 6700", env.srv.settings.Port())
	}

	data, err := os.ReadFile(env.configPath)
	if err != nil {
		t.Fatalf("config file not written: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("config file invalid: %v\n%s", err, data)
	}
	httpDoc, _ := doc["http"].(map[string]any)
	if httpDoc == nil || httpDoc["port"] != float64(6700) {
		t.Fatalf("config http.port = %v, want 6700", doc["http"])
	}
}

// TestNetworkSettingPutSamePort 覆盖保存当前生效端口时 restart_required=false。
func TestNetworkSettingPutSamePort(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newJSONPut("/api/settings/network", `{"port":6680}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := decodeNetworkSetting(t, rec.Body.Bytes()); got.RestartRequired {
		t.Fatalf("restart_required = true, want false for port == effective_port")
	}
}

// TestNetworkSettingPutInvalidPort 覆盖非法端口：400 invalid_port 且不写文件。
func TestNetworkSettingPutInvalidPort(t *testing.T) {
	env := newTestEnv(t)
	for _, body := range []string{`{"port":1023}`, `{"port":65536}`, `{"port":0}`} {
		rec := env.do(newJSONPut("/api/settings/network", body, loopbackAddr))
		wantError(t, rec, http.StatusBadRequest, "invalid_port")
	}
	if _, err := os.Stat(env.configPath); !os.IsNotExist(err) {
		t.Fatalf("非法端口不应写配置文件，stat err = %v", err)
	}
}

// TestNetworkSettingPutEmptyRequest 覆盖 port 与 cloud_redirect 都缺省的请求：400 invalid_request。
func TestNetworkSettingPutEmptyRequest(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newJSONPut("/api/settings/network", `{}`, loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_request")
}

// TestNetworkSettingPutCloudRedirect 覆盖云端跳转二维码开关：GET 默认 false，
// PUT {"cloud_redirect":true} → 200 且带 cloud_redirect_url，token 已生成并
// 持久化，再 PUT {"cloud_redirect":false} 回 false。
func TestNetworkSettingPutCloudRedirect(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodGet, "/api/settings/network", "", loopbackAddr))
	if got := decodeNetworkSetting(t, rec.Body.Bytes()); got.CloudRedirect {
		t.Fatal("GET 默认 cloud_redirect 应为 false")
	}
	if got := decodeNetworkSetting(t, rec.Body.Bytes()); got.CloudRedirectBaseURL != "" {
		t.Fatal("GET 默认 cloud_redirect_base_url 应为空")
	}

	rec = env.do(newJSONPut("/api/settings/network", `{"cloud_redirect_base_url":"https://ztd.example.com"}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT cloud_redirect_base_url status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := decodeNetworkSetting(t, rec.Body.Bytes()); got.CloudRedirectBaseURL != "https://ztd.example.com" {
		t.Fatalf("cloud_redirect_base_url = %q", got.CloudRedirectBaseURL)
	}
	rec = env.do(newJSONPut("/api/settings/network", `{"cloud_redirect":true}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got := decodeNetworkSetting(t, rec.Body.Bytes())
	if !got.CloudRedirect || got.CloudRedirectURL == "" {
		t.Fatalf("PUT cloud_redirect:true 后响应 = %+v", got)
	}
	if !env.srv.settings.CloudRedirect() || env.srv.settings.CloudToken() == "" {
		t.Fatal("settings.CloudRedirect/CloudToken 应为 true/非空")
	}
	data, err := os.ReadFile(env.configPath)
	if err != nil {
		t.Fatalf("config file not written: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	httpDoc, _ := doc["http"].(map[string]any)
	if httpDoc == nil || httpDoc["cloud_redirect"] != true || httpDoc["cloud_token"] == "" {
		t.Fatalf("config http 段 = %v, want cloud_redirect true + cloud_token", doc["http"])
	}

	rec = env.do(newJSONPut("/api/settings/network", `{"cloud_redirect":false}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := decodeNetworkSetting(t, rec.Body.Bytes()); got.CloudRedirect {
		t.Fatalf("PUT cloud_redirect:false 后响应 cloud_redirect = true: %+v", got)
	}
	if env.srv.settings.CloudRedirect() {
		t.Fatal("settings.CloudRedirect() 应为 false")
	}
}

// TestNetworkSettingPutCloudRedirectNeedsBaseURL 覆盖：未填云端跳转服务地址
// 时 PUT cloud_redirect:true 被 400 拒绝；非法地址 400；裸域名自动补 https。
func TestNetworkSettingPutCloudRedirectNeedsBaseURL(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newJSONPut("/api/settings/network", `{"cloud_redirect":true}`, loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "cloud_redirect_base_url_required")

	rec = env.do(newJSONPut("/api/settings/network", `{"cloud_redirect_base_url":"http://ztd.example.com"}`, loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_cloud_redirect_base_url")

	rec = env.do(newJSONPut("/api/settings/network", `{"cloud_redirect_base_url":"ztd.example.com"}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("裸域名应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	if got := decodeNetworkSetting(t, rec.Body.Bytes()); got.CloudRedirectBaseURL != "https://ztd.example.com" {
		t.Fatalf("cloud_redirect_base_url = %q, want 规范化 https://ztd.example.com", got.CloudRedirectBaseURL)
	}
	rec = env.do(newJSONPut("/api/settings/network", `{"cloud_redirect":true}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("配置地址后 cloud_redirect:true 应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	if got := decodeNetworkSetting(t, rec.Body.Bytes()); got.CloudRedirectURL != "https://ztd.example.com/r/"+env.srv.settings.CloudToken() {
		t.Fatalf("cloud_redirect_url = %q", got.CloudRedirectURL)
	}
	// 开启时清空地址 → 200 且开关自动关闭。
	rec = env.do(newJSONPut("/api/settings/network", `{"cloud_redirect_base_url":""}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("开启时清空地址应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	got := decodeNetworkSetting(t, rec.Body.Bytes())
	if got.CloudRedirect || got.CloudRedirectBaseURL != "" || got.CloudRedirectURL != "" {
		t.Fatalf("清空地址后状态应关闭且无 URL：%+v", got)
	}
	// 多字段 PUT 校验失败不得部分写盘 port。
	before := env.srv.settings.Port()
	rec = env.do(newJSONPut("/api/settings/network", `{"port":6789,"cloud_redirect_base_url":"http://bad"}`, loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_cloud_redirect_base_url")
	if gotPort := env.srv.settings.Port(); gotPort != before {
		t.Fatalf("失败的多字段 PUT 不应改动端口：got %d want %d", gotPort, before)
	}
	rec = env.do(newJSONPut("/api/settings/network", `{"port":6789,"cloud_redirect":true}`, loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "cloud_redirect_base_url_required")
	if gotPort := env.srv.settings.Port(); gotPort != before {
		t.Fatalf("失败的多字段 PUT 不应改动端口：got %d want %d", gotPort, before)
	}
}

// TestNetworkSettingPutCloudRedirectOnlyEnvOverrideAllowed 覆盖 env 只锁端口：
// 只改 cloud_redirect 的请求在 ZTD_HTTP_PORT 覆盖下仍成功；带 port 的仍 409。
func TestNetworkSettingPutCloudRedirectOnlyEnvOverrideAllowed(t *testing.T) {
	env := newTestEnv(t, func(o *Options) { o.PortSource = "env" })
	if err := env.srv.settings.SetCloudRedirectBaseURL("https://ztd.example.com"); err != nil {
		t.Fatal(err)
	}
	rec := env.do(newJSONPut("/api/settings/network", `{"cloud_redirect":true}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("只改 cloud_redirect 应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	if got := decodeNetworkSetting(t, rec.Body.Bytes()); !got.CloudRedirect {
		t.Fatal("cloud_redirect 应为 true")
	}
	rec = env.do(newJSONPut("/api/settings/network", `{"port":6700,"cloud_redirect":true}`, loopbackAddr))
	wantError(t, rec, http.StatusConflict, "env_override")
}

// TestNetworkSettingPutCallsOnNetworkSettingChanged 覆盖保存成功后的回调。
func TestNetworkSettingPutCallsOnNetworkSettingChanged(t *testing.T) {
	calls := 0
	env := newTestEnv(t, func(o *Options) { o.OnNetworkSettingChanged = func() { calls++ } })
	if err := env.srv.settings.SetCloudRedirectBaseURL("https://ztd.example.com"); err != nil {
		t.Fatal(err)
	}
	rec := env.do(newJSONPut("/api/settings/network", `{"cloud_redirect":true}`, loopbackAddr))
	if rec.Code != http.StatusOK || calls != 1 {
		t.Fatalf("cloud_redirect 保存后回调 calls=%d, status=%d", calls, rec.Code)
	}
	rec = env.do(newJSONPut("/api/settings/network", `{"port":6700}`, loopbackAddr))
	if rec.Code != http.StatusOK || calls != 2 {
		t.Fatalf("port 保存后回调 calls=%d, status=%d", calls, rec.Code)
	}
}

// TestNetworkSettingCloudRedirectError 覆盖 cloud_redirect_error 字段：开启时
// 返回回调给出的错误文本，关闭时不返回。
func TestNetworkSettingCloudRedirectError(t *testing.T) {
	env := newTestEnv(t, func(o *Options) {
		o.CloudRedirectError = func() string { return "云端上报失败：HTTP 500" }
	})
	if err := env.srv.settings.SetCloudRedirectBaseURL("https://ztd.example.com"); err != nil {
		t.Fatal(err)
	}
	rec := env.do(newJSONPut("/api/settings/network", `{"cloud_redirect":true}`, loopbackAddr))
	got := decodeNetworkSetting(t, rec.Body.Bytes())
	if got.CloudRedirectError != "云端上报失败：HTTP 500" {
		t.Fatalf("cloud_redirect_error = %q", got.CloudRedirectError)
	}
	rec = env.do(newJSONPut("/api/settings/network", `{"cloud_redirect":false}`, loopbackAddr))
	if got := decodeNetworkSetting(t, rec.Body.Bytes()); got.CloudRedirectError != "" {
		t.Fatalf("关闭后 cloud_redirect_error = %q, want empty", got.CloudRedirectError)
	}
}

// TestNetworkSettingPutEnvOverride 覆盖环境变量指定端口：409 env_override，
// 不写文件，且 GET 显示 port_source=env。
func TestNetworkSettingPutEnvOverride(t *testing.T) {
	env := newTestEnv(t, func(o *Options) {
		o.PortSource = "env"
	})
	rec := env.do(newRequest(http.MethodGet, "/api/settings/network", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := decodeNetworkSetting(t, rec.Body.Bytes()); got.PortSource != "env" {
		t.Fatalf("port_source = %q, want env", got.PortSource)
	}
	rec = env.do(newJSONPut("/api/settings/network", `{"port":6700}`, loopbackAddr))
	wantError(t, rec, http.StatusConflict, "env_override")
	if _, err := os.Stat(env.configPath); !os.IsNotExist(err) {
		t.Fatalf("env 覆盖时不应写配置文件，stat err = %v", err)
	}
}

// TestNetworkSettingPutRequiresJSON 覆盖 Content-Type 守卫：缺类型 415，坏 JSON 400。
func TestNetworkSettingPutRequiresJSON(t *testing.T) {
	env := newTestEnv(t)
	req := newRequest(http.MethodPut, "/api/settings/network", `{"port":6700}`, loopbackAddr)
	rec := env.do(req)
	wantError(t, rec, http.StatusUnsupportedMediaType, "json_required")

	rec = env.do(newJSONPut("/api/settings/network", `{`, loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_json")
}

// TestNetworkSettingPutLoopbackOnly 覆盖管理守卫：局域网来源的 PUT 被拒绝。
func TestNetworkSettingPutLoopbackOnly(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newJSONPut("/api/settings/network", `{"port":6700}`, lanAddr))
	wantError(t, rec, http.StatusForbidden, "loopback_required")
}

// TestNetworkSettingLegacyV0712MDNSConfig 锁定向后兼容：v0.7.12 写过 mDNS
// 开关的 config.json（http.mdns: true）在 v0.7.14 移除 mDNS 后仍能正常
// 启动；/api/settings/network 不再返回 mdns* 字段，旧配置上的设置写回照常。
func TestNetworkSettingLegacyV0712MDNSConfig(t *testing.T) {
	env := newTestEnv(t, withLegacyV0712MDNSConfig(t))
	rec := env.do(newRequest(http.MethodGet, "/api/settings/network", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got := decodeNetworkSetting(t, rec.Body.Bytes())
	want := networkSettingJSON{Port: 6680, EffectivePort: 6680, PortSource: "config", RestartRequired: false}
	if got != want {
		t.Fatalf("body = %+v, want %+v", got, want)
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode raw body: %v", err)
	}
	for _, key := range []string{"mdns", "mdns_active", "mdns_error"} {
		if _, ok := raw[key]; ok {
			t.Fatalf("/api/settings/network 不应再返回 %s 字段：%s", key, rec.Body.String())
		}
	}

	rec = env.do(newJSONPut("/api/settings/network", `{"port":6700}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := decodeNetworkSetting(t, rec.Body.Bytes()); !got.RestartRequired || got.Port != 6700 {
		t.Fatalf("PUT body = %+v, want port 6700 restart_required=true", got)
	}
	reloaded, err := config.LoadDir(env.srv.cfg.DataDir)
	if err != nil {
		t.Fatalf("保存端口后重新加载 config.json：%v", err)
	}
	if reloaded.HTTP.Port != 6700 {
		t.Fatalf("reloaded port = %d, want 6700", reloaded.HTTP.Port)
	}
}
