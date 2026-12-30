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
