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
	for _, body := range []string{`{"port":1023}`, `{"port":65536}`, `{"port":0}`, `{}`} {
		rec := env.do(newJSONPut("/api/settings/network", body, loopbackAddr))
		wantError(t, rec, http.StatusBadRequest, "invalid_port")
	}
	if _, err := os.Stat(env.configPath); !os.IsNotExist(err) {
		t.Fatalf("非法端口不应写配置文件，stat err = %v", err)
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
