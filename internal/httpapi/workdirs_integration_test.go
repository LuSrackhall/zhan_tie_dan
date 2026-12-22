package httpapi_test

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/httpapi"
	"github.com/LuSrackhall/zhan_tie_dan/internal/worksvc"
)

func integrationFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func integrationWriteConfig(t *testing.T, dir string, port int) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, config.FileName), []byte(fmt.Sprintf(`{"http":{"port":%d}}`, port)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func integrationRequest(h http.Handler, method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:5000"
	req.Host = "127.0.0.1:6680"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestWorkdirsManagerHTTPIntegration 走真实 worksvc.Manager（非 fake）验证
// /api/workdirs 与 /api/workdirs/service/restart 的端到端 JSON 契约。
func TestWorkdirsManagerHTTPIntegration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("AppData", home)
	t.Setenv("LOCALAPPDATA", home)
	t.Setenv("ZTD_HTTP_PORT", "")

	dirA, dirB := t.TempDir(), t.TempDir()
	portA, portB := integrationFreePort(t), integrationFreePort(t)
	integrationWriteConfig(t, dirA, portA)
	integrationWriteConfig(t, dirB, portB)
	if err := config.AddDataDirBinding(dirA, "甲"); err != nil {
		t.Fatal(err)
	}
	if err := config.AddDataDirBinding(dirB, "乙"); err != nil {
		t.Fatal(err)
	}

	m := worksvc.NewManager()
	defer m.StopAll()
	if err := m.StartAll(); err != nil {
		t.Fatal(err)
	}
	m.SetControlShellURL("http://127.0.0.1:54321")
	srv := httpapi.New(httpapi.Options{
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Config:         config.Config{DataDir: dirA, HTTP: config.HTTP{Port: portA}},
		ConfiguredPort: portA,
		EffectivePort:  portA,
		Workdirs:       m,
	})
	h := srv.Handler()

	rec := integrationRequest(h, http.MethodGet, "/api/workdirs", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/workdirs = %d, %s", rec.Code, rec.Body.String())
	}
	var listing struct {
		Active     string `json:"active"`
		ChooserURL string `json:"chooser_url"`
		Workdirs   []struct {
			Path          string `json:"path"`
			State         string `json:"state"`
			EffectivePort int    `json:"effective_port"`
		} `json:"workdirs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listing); err != nil {
		t.Fatal(err)
	}
	if len(listing.Workdirs) != 2 || listing.Active != dirA {
		t.Fatalf("listing = %s", rec.Body.String())
	}
	if want := "http://127.0.0.1:54321/?workdir=" + url.QueryEscape(dirA); listing.ChooserURL != want {
		t.Fatalf("chooser_url = %q, want %q", listing.ChooserURL, want)
	}
	for _, wd := range listing.Workdirs {
		if wd.State != "running" || wd.EffectivePort == 0 {
			t.Fatalf("workdir = %+v", wd)
		}
	}

	newPort := integrationFreePort(t)
	integrationWriteConfig(t, dirA, newPort)
	rec = integrationRequest(h, http.MethodPost, "/api/workdirs/service/restart", fmt.Sprintf(`{"path":%q}`, dirA))
	if rec.Code != http.StatusOK {
		t.Fatalf("restart = %d, %s", rec.Code, rec.Body.String())
	}
	var restarted struct {
		State         string `json:"state"`
		EffectivePort int    `json:"effective_port"`
		DesktopURL    string `json:"desktop_url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &restarted); err != nil {
		t.Fatal(err)
	}
	if restarted.State != "running" || restarted.EffectivePort != newPort || restarted.DesktopURL != fmt.Sprintf("http://127.0.0.1:%d/app/", newPort) {
		t.Fatalf("restart body = %s", rec.Body.String())
	}
}

// TestWorkdirsManagerHTTPIntegrationAutoPort 走真实 worksvc.Manager 验证
// POST /api/workdirs/auto-port 能把 port_conflict_workdir 的目录恢复为 running。
func TestWorkdirsManagerHTTPIntegrationAutoPort(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("AppData", home)
	t.Setenv("LOCALAPPDATA", home)
	t.Setenv("ZTD_HTTP_PORT", "")

	dirA, dirB := t.TempDir(), t.TempDir()
	port := integrationFreePort(t)
	integrationWriteConfig(t, dirA, port)
	integrationWriteConfig(t, dirB, port)
	if err := config.AddDataDirBinding(dirA, "甲"); err != nil {
		t.Fatal(err)
	}
	if err := config.AddDataDirBinding(dirB, "乙"); err != nil {
		t.Fatal(err)
	}
	m := worksvc.NewManager()
	defer m.StopAll()
	if err := m.StartAll(); err != nil {
		t.Fatal(err)
	}
	srv := httpapi.New(httpapi.Options{
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Config:         config.Config{DataDir: dirA, HTTP: config.HTTP{Port: port}},
		ConfiguredPort: port,
		EffectivePort:  port,
		Workdirs:       m,
	})
	h := srv.Handler()
	rec := integrationRequest(h, http.MethodPost, "/api/workdirs/auto-port", fmt.Sprintf(`{"path":%q}`, dirA))
	if rec.Code != http.StatusOK {
		t.Fatalf("auto-port = %d, %s", rec.Code, rec.Body.String())
	}
	var body struct {
		State          string `json:"state"`
		ConfiguredPort int    `json:"configured_port"`
		DesktopURL     string `json:"desktop_url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.State != "running" || body.ConfiguredPort == port || body.DesktopURL != fmt.Sprintf("http://127.0.0.1:%d/app/", body.ConfiguredPort) {
		t.Fatalf("auto-port body = %s", rec.Body.String())
	}
}
