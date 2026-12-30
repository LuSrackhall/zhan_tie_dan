package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"
)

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
	want := networkSettingJSON{Port: 6680, EffectivePort: 6680, PortSource: "config", RestartRequired: false, MDNS: false}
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

// TestNetworkSettingPutEmptyRequest 覆盖 port 与 mdns 都缺省的请求：400 invalid_request。
func TestNetworkSettingPutEmptyRequest(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newJSONPut("/api/settings/network", `{}`, loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_request")
}

// TestNetworkSettingPutMDNS 覆盖 mDNS 开关：GET 默认 false，PUT {"mdns":true}
// → 200 且 mdns=true 并写入 config.json，再 PUT {"mdns":false} 回 false；
// 响应同时带 mdns_active/mdns_error。
func TestNetworkSettingPutMDNS(t *testing.T) {
	active := false
	errMsg := ""
	var env *testEnv
	env = newTestEnv(t, func(o *Options) {
		o.MDNSStatus = func() (bool, string) { return active, errMsg }
		// 模拟 worksvc 回调：保存 mdns 后同步广播启停。
		o.OnNetworkSettingChanged = func() { active = env.srv.settings.MDNS() }
	})
	rec := env.do(newRequest(http.MethodGet, "/api/settings/network", "", loopbackAddr))
	if got := decodeNetworkSetting(t, rec.Body.Bytes()); got.MDNS || got.MDNSActive || got.MDNSError != "" {
		t.Fatalf("GET 默认 mdns 应为 false 且广播未运行：%+v", got)
	}

	rec = env.do(newJSONPut("/api/settings/network", `{"mdns":true}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got := decodeNetworkSetting(t, rec.Body.Bytes())
	if !got.MDNS || !got.MDNSActive || got.MDNSError != "" {
		t.Fatalf("PUT mdns:true 响应 = %+v, want mdns=true mdns_active=true mdns_error=\"\"", got)
	}
	if !env.srv.settings.MDNS() {
		t.Fatal("settings.MDNS() 应为 true")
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
	if httpDoc == nil || httpDoc["mdns"] != true {
		t.Fatalf("config http.mdns = %v, want true", doc["http"])
	}

	rec = env.do(newJSONPut("/api/settings/network", `{"mdns":false}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := decodeNetworkSetting(t, rec.Body.Bytes()); got.MDNS || got.MDNSActive || got.MDNSError != "" {
		t.Fatalf("PUT mdns:false 响应 = %+v, want mdns=false mdns_active=false mdns_error=\"\"", got)
	}
	if env.srv.settings.MDNS() {
		t.Fatal("settings.MDNS() 应为 false")
	}
}

// TestNetworkSettingMDNSStartFailureFields 覆盖 F-3：广播启动失败时
// GET/PUT /api/settings/network 返回 mdns_active=false 与 mdns_error 原因。
func TestNetworkSettingMDNSStartFailureFields(t *testing.T) {
	const reason = "mDNS 广播启动失败：bind udp4 0.0.0.0:5353: address already in use"
	env := newTestEnv(t, func(o *Options) {
		o.MDNSStatus = func() (bool, string) { return false, reason }
		o.OnNetworkSettingChanged = func() {}
	})
	rec := env.do(newJSONPut("/api/settings/network", `{"mdns":true}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got := decodeNetworkSetting(t, rec.Body.Bytes())
	if !got.MDNS || got.MDNSActive || got.MDNSError != reason {
		t.Fatalf("PUT 响应 = %+v, want mdns=true mdns_active=false mdns_error=%q", got, reason)
	}
	rec = env.do(newRequest(http.MethodGet, "/api/settings/network", "", loopbackAddr))
	got = decodeNetworkSetting(t, rec.Body.Bytes())
	if !got.MDNS || got.MDNSActive || got.MDNSError != reason {
		t.Fatalf("GET 响应 = %+v, want mdns=true mdns_active=false mdns_error=%q", got, reason)
	}
}

// TestNetworkSettingPutMDNSOnlyEnvOverrideAllowed 覆盖 env 只锁端口：只改
// mdns 的请求在 ZTD_HTTP_PORT 覆盖下仍成功；带 port 的仍 409 env_override。
func TestNetworkSettingPutMDNSOnlyEnvOverrideAllowed(t *testing.T) {
	env := newTestEnv(t, func(o *Options) { o.PortSource = "env" })
	rec := env.do(newJSONPut("/api/settings/network", `{"mdns":true}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("只改 mdns 应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	if got := decodeNetworkSetting(t, rec.Body.Bytes()); !got.MDNS {
		t.Fatal("mdns 应为 true")
	}
	rec = env.do(newJSONPut("/api/settings/network", `{"port":6700,"mdns":true}`, loopbackAddr))
	wantError(t, rec, http.StatusConflict, "env_override")
}

// TestNetworkSettingPutCallsOnNetworkSettingChanged 覆盖保存成功后的回调。
func TestNetworkSettingPutCallsOnNetworkSettingChanged(t *testing.T) {
	calls := 0
	env := newTestEnv(t, func(o *Options) { o.OnNetworkSettingChanged = func() { calls++ } })
	rec := env.do(newJSONPut("/api/settings/network", `{"mdns":true}`, loopbackAddr))
	if rec.Code != http.StatusOK || calls != 1 {
		t.Fatalf("mdns 保存后回调 calls=%d, status=%d", calls, rec.Code)
	}
	rec = env.do(newJSONPut("/api/settings/network", `{"port":6700}`, loopbackAddr))
	if rec.Code != http.StatusOK || calls != 2 {
		t.Fatalf("port 保存后回调 calls=%d, status=%d", calls, rec.Code)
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
