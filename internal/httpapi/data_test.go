package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/datafs"
	"github.com/LuSrackhall/zhan_tie_dan/internal/slip"
	"github.com/LuSrackhall/zhan_tie_dan/internal/store"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
	"github.com/LuSrackhall/zhan_tie_dan/internal/version"
	"github.com/LuSrackhall/zhan_tie_dan/internal/workstate"
)

// sourceBackup 构造一个含单张粘贴单与 config.json 的备份 zip，返回路径。
func sourceBackup(t *testing.T, summary string) string {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	amount := int64(123456)
	attachments := 1
	if _, err := st.CreateSlip(context.Background(), slip.Draft{
		TemplateID:  template.SimpleA4HW,
		Summary:     summary,
		Handler:     "张三",
		Source:      slip.SourceDesktop,
		AmountCents: &amount,
		Attachments: &attachments,
		Extra:       map[string]string{template.FieldWitness: "李四"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	cfgData := fmt.Sprintf(`{"http":{"port":6680},"print":{"template":%q}}`, template.SimpleA4HW)
	if err := os.WriteFile(filepath.Join(dir, config.FileName), []byte(cfgData), 0o600); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(t.TempDir(), "backup.zip")
	if err := datafs.WriteBackupFile(datafs.BackupOptions{DataDir: dir, Now: time.Now()}, zipPath); err != nil {
		t.Fatal(err)
	}
	return zipPath
}

// zipEntries 生成任意条目 zip，用于构造非法备份包。
func zipEntries(t *testing.T, entries map[string][]byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "custom.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, data := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// postJSON 构造带 JSON 体的管理类 POST。
func postJSON(target, body, remote string) *http.Request {
	req := newRequest(http.MethodPost, target, body, remote)
	req.Header.Set("Content-Type", "application/json")
	return req
}

func TestDataInfo(t *testing.T) {
	originalVersion := version.Version
	version.Version = "v0.7.1-test"
	t.Cleanup(func() { version.Version = originalVersion })

	env := newTestEnv(t)
	env.createSlip("有效粘贴单据", "张三", "desktop", loopbackAddr)
	voided := env.createSlip("已作废粘贴单", "李四", "desktop", loopbackAddr)
	rec := env.do(newAdminPost("/api/slips/"+voided.ID+"/void", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("void status = %d, body = %s", rec.Code, rec.Body.String())
	}

	dir := filepath.Dir(env.configPath)
	if err := os.WriteFile(env.configPath, []byte(`{"print":{"template":"simple-a4-hw"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fontsDir := filepath.Join(dir, "fonts")
	if err := os.MkdirAll(fontsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fontsDir, "font.ttf"), []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}

	rec = env.do(newRequest(http.MethodGet, "/api/data/info", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var info dataInfoJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if info.DataDir != dir {
		t.Fatalf("data_dir = %q, want %q", info.DataDir, dir)
	}
	if info.DataDirSource != config.DataDirSourceDefault {
		t.Fatalf("data_dir_source = %q, want %q", info.DataDirSource, config.DataDirSourceDefault)
	}
	if info.DataDirBound {
		t.Fatal("data_dir_bound = true, want false for default source")
	}
	if info.SlipCount != 1 || info.VoidedCount != 1 {
		t.Fatalf("counts = %d/%d, want 1/1", info.SlipCount, info.VoidedCount)
	}
	if info.SchemaVersion != store.SchemaVersion() {
		t.Fatalf("schema_version = %d, want %d", info.SchemaVersion, store.SchemaVersion())
	}
	if info.AppVersion != "v0.7.1-test" {
		t.Fatalf("app_version = %q, want v0.7.1-test", info.AppVersion)
	}
	if info.DBBytes <= 0 || info.ConfigBytes <= 0 || info.FontsBytes != 10 {
		t.Fatalf("sizes = db %d, config %d, fonts %d", info.DBBytes, info.ConfigBytes, info.FontsBytes)
	}
	if info.TotalBytes != info.DBBytes+info.ConfigBytes+info.FontsBytes {
		t.Fatalf("total_bytes = %d, want sum", info.TotalBytes)
	}
	if info.BackupDir != filepath.Join(dir, datafs.BackupDirName) {
		t.Fatalf("backup_dir = %q", info.BackupDir)
	}
	if info.LastBackupAt != "" || info.PendingImport {
		t.Fatalf("last_backup_at = %q, pending = %v, want empty/false", info.LastBackupAt, info.PendingImport)
	}
}

func TestDataExport(t *testing.T) {
	env := newTestEnv(t)
	env.createSlip("导出备份粘贴单", "张三", "desktop", loopbackAddr)

	rec := env.do(newRequest(http.MethodGet, "/api/data/export", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/zip" {
		t.Fatalf("content-type = %q", got)
	}
	disposition := rec.Header().Get("Content-Disposition")
	if !strings.Contains(disposition, "attachment") || !strings.Contains(disposition, "zhan-tie-dan-backup-") || !strings.Contains(disposition, ".zip") {
		t.Fatalf("content-disposition = %q", disposition)
	}

	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("zip: %v", err)
	}
	names := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		names[f.Name] = data
	}
	var manifest datafs.Manifest
	if err := json.Unmarshal(names[datafs.ManifestFileName], &manifest); err != nil {
		t.Fatalf("manifest: %v", err)
	}
	if manifest.Format != datafs.BackupFormat || manifest.SlipCount != 1 {
		t.Fatalf("manifest = %+v", manifest)
	}
	if _, ok := names[store.DBFileName]; !ok {
		t.Fatal("备份缺少数据库")
	}
}

func TestDataImportAndPending(t *testing.T) {
	env := newTestEnv(t)
	zipPath := sourceBackup(t, "导入成功数据单")

	rec := env.do(postJSON("/api/data/import", fmt.Sprintf(`{"path":%q}`, zipPath), loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Staged          bool `json:"staged"`
		RestartRequired bool `json:"restart_required"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Staged || !body.RestartRequired {
		t.Fatalf("body = %+v", body)
	}

	rec = env.do(newRequest(http.MethodGet, "/api/data/info", "", loopbackAddr))
	var info dataInfoJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if !info.PendingImport {
		t.Fatal("pending_import = false, want true")
	}

	// 已有暂存时再次导入 → 409。
	rec = env.do(postJSON("/api/data/import", fmt.Sprintf(`{"path":%q}`, zipPath), loopbackAddr))
	wantError(t, rec, http.StatusConflict, "import_staged")
}

func TestDataImportRejectsCorruptBackup(t *testing.T) {
	env := newTestEnv(t)
	zipPath := zipEntries(t, map[string][]byte{
		datafs.ManifestFileName: []byte(`{"format":"other"}`),
		store.DBFileName:        []byte("garbage"),
	})
	rec := env.do(postJSON("/api/data/import", fmt.Sprintf(`{"path":%q}`, zipPath), loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_backup")
}

func TestDataImportRejectsTooNew(t *testing.T) {
	env := newTestEnv(t)
	// 用真实数据库字节与过新的 manifest 组装备份包。
	zipPath := sourceBackup(t, "版本过新数据单")
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		entries[f.Name] = data
	}
	zr.Close()
	manifest := datafs.Manifest{
		Format:           datafs.BackupFormat,
		AppSchemaVersion: store.SchemaVersion() + 1,
		ExportedAt:       time.Now(),
		SlipCount:        1,
		Template:         template.SimpleA4HW,
	}
	manifestData, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	entries[datafs.ManifestFileName] = manifestData
	zipPath = zipEntries(t, entries)

	rec := env.do(postJSON("/api/data/import", fmt.Sprintf(`{"path":%q}`, zipPath), loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "backup_too_new")
}

func TestDataChangeDir(t *testing.T) {
	var wrote string
	env := newTestEnv(t, func(o *Options) {
		o.DataDirPointer = func(dir string) error {
			wrote = dir
			return nil
		}
	})
	target := filepath.Join(t.TempDir(), "new-data")
	rec := env.do(postJSON("/api/data/change-dir", fmt.Sprintf(`{"path":%q}`, target), loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["restart_required"] != true || wrote != target {
		t.Fatalf("body = %v, wrote = %q", body, wrote)
	}
}

func TestDataInfoDataDirBound(t *testing.T) {
	env := newTestEnv(t, func(o *Options) { o.Config.DataDirSource = config.DataDirSourceEnv })
	rec := env.do(newRequest(http.MethodGet, "/api/data/info", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var info dataInfoJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if !info.DataDirBound {
		t.Fatal("data_dir_bound = false, want true for env source")
	}
}

func TestDataChangeDirRejectsInUse(t *testing.T) {
	var wrote bool
	env := newTestEnv(t, func(o *Options) {
		o.DataDirPointer = func(string) error { wrote = true; return nil }
	})
	target := t.TempDir()
	env.srv.workdirs = &fakeWorkdirs{states: []workstate.ServiceState{{Path: target, State: workstate.StateRunning}}}
	rec := env.do(postJSON("/api/data/change-dir", fmt.Sprintf(`{"path":%q}`, target), loopbackAddr))
	wantError(t, rec, http.StatusConflict, "data_dir_in_use")
	if wrote {
		t.Fatal("占用时不应写入数据目录指针")
	}
}

func TestDataChangeDirRejectsInvalid(t *testing.T) {
	var wrote bool
	env := newTestEnv(t, func(o *Options) {
		o.DataDirPointer = func(string) error {
			wrote = true
			return nil
		}
	})
	filePath := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(filePath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := env.do(postJSON("/api/data/change-dir", fmt.Sprintf(`{"path":%q}`, filePath), loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_path")

	invalidConfig := t.TempDir()
	if err := os.WriteFile(filepath.Join(invalidConfig, config.FileName),
		[]byte(`{"print":{"template":"no-such-template"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rec = env.do(postJSON("/api/data/change-dir", fmt.Sprintf(`{"path":%q}`, invalidConfig), loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_config")

	corruptDB := t.TempDir()
	if err := os.WriteFile(filepath.Join(corruptDB, store.DBFileName),
		[]byte("this is not a sqlite database"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec = env.do(postJSON("/api/data/change-dir", fmt.Sprintf(`{"path":%q}`, corruptDB), loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_database")

	tooNew := t.TempDir()
	st, err := store.Open(tooNew)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(tooNew, store.DBFileName))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", store.SchemaVersion()+1)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	rec = env.do(postJSON("/api/data/change-dir", fmt.Sprintf(`{"path":%q}`, tooNew), loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "database_too_new")

	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		readOnly := t.TempDir()
		t.Cleanup(func() { _ = os.Chmod(readOnly, 0o755) })
		if err := os.Chmod(readOnly, 0o555); err != nil {
			t.Fatal(err)
		}
		rec = env.do(postJSON("/api/data/change-dir", fmt.Sprintf(`{"path":%q}`, readOnly), loopbackAddr))
		wantError(t, rec, http.StatusBadRequest, "not_writable")
	}
	if wrote {
		t.Fatal("校验失败时不应写入数据目录指针")
	}
}

func TestDataChangeDirRejectsEnvOverride(t *testing.T) {
	var wrote bool
	env := newTestEnv(t, func(o *Options) {
		o.Config.DataDirSource = config.DataDirSourceEnv
		o.DataDirPointer = func(string) error {
			wrote = true
			return nil
		}
	})
	target := filepath.Join(t.TempDir(), "new-data")
	rec := env.do(postJSON("/api/data/change-dir", fmt.Sprintf(`{"path":%q}`, target), loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "env_override")
	if wrote {
		t.Fatal("环境变量覆盖时不应写入数据目录指针")
	}

	// 服务器配置未记录来源时，进程环境变量仍然优先。
	t.Setenv("ZTD_DATA_DIR", t.TempDir())
	env2 := newTestEnv(t, func(o *Options) {
		o.DataDirPointer = func(string) error {
			wrote = true
			return nil
		}
	})
	rec = env2.do(postJSON("/api/data/change-dir", fmt.Sprintf(`{"path":%q}`, target), loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "env_override")
	if wrote {
		t.Fatal("ZTD_DATA_DIR 生效时不应写入数据目录指针")
	}
}

func TestDataEndpointsAdminOnly(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodGet, "/api/data/info", "", lanAddr))
	wantError(t, rec, http.StatusForbidden, "loopback_required")
}

func TestDataDesktopBridges(t *testing.T) {
	fake := &fakeDesktop{
		canSave:        true,
		backupSaved:    true,
		pickDirPath:    "/tmp/selected",
		pickDirOK:      true,
		pickImportPath: "/tmp/backup.zip",
		pickImportOK:   true,
	}
	env := newTestEnv(t, func(o *Options) { o.Desktop = fake })

	backupBytes := []byte("PK\x03\x04fakezip")
	req := newRequest(http.MethodPost, "/api/data/save-backup?filename=my-backup.zip", string(backupBytes), loopbackAddr)
	req.Header.Set("Content-Type", "application/zip")
	rec := env.do(req)
	if rec.Code != http.StatusOK {
		t.Fatalf("save-backup status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var saveBody map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &saveBody); err != nil {
		t.Fatal(err)
	}
	if saveBody["saved"] != true {
		t.Fatalf("save body = %v", saveBody)
	}
	if fake.backupName != "my-backup.zip" || !bytes.Equal(fake.backupData, backupBytes) {
		t.Fatalf("SaveBackup call = %q, %q", fake.backupName, fake.backupData)
	}

	rec = env.do(postJSON("/api/data/pick-directory", `{"title":"选择数据目录"}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("pick-directory status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if fake.pickDirTitle != "选择数据目录" {
		t.Fatalf("pick title = %q", fake.pickDirTitle)
	}
	var pickBody map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &pickBody); err != nil {
		t.Fatal(err)
	}
	if pickBody["path"] != "/tmp/selected" || pickBody["ok"] != true {
		t.Fatalf("pick body = %v", pickBody)
	}

	rec = env.do(newAdminPost("/api/data/pick-import-file", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("pick-import-file status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &pickBody); err != nil {
		t.Fatal(err)
	}
	if pickBody["path"] != "/tmp/backup.zip" || pickBody["ok"] != true {
		t.Fatalf("pick import body = %v", pickBody)
	}
}

// crossSiteRequest 构造带跨站浏览器头的请求（不设置 Content-Type），
// 模拟恶意网页用 no-cors fetch 或 HTML 表单发起的简单请求。
func crossSiteRequest(method, target, body string) *http.Request {
	req := newRequest(method, target, body, loopbackAddr)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("Origin", "https://evil.example")
	return req
}

// TestDataPostRejectsCrossSiteNoContentType 覆盖 F-1：四个数据接口对无
// Content-Type 的跨站简单请求必须 415（save-backup 按其自身 MIME 规则），
// 且不产生任何状态变化——数据目录指针不变、导入不暂存、桌面动作不触发。
func TestDataPostRejectsCrossSiteNoContentType(t *testing.T) {
	var wrote string
	fake := &fakeDesktop{canSave: true, pickDirPath: "/tmp/selected", pickDirOK: true}
	env := newTestEnv(t, func(o *Options) {
		o.Desktop = fake
		o.DataDirPointer = func(dir string) error {
			wrote = dir
			return nil
		}
	})

	cases := []struct {
		name   string
		target string
		body   string
		code   string
	}{
		{"import", "/api/data/import", `{"path":"/tmp/backup.zip"}`, "json_required"},
		{"change-dir", "/api/data/change-dir", `{"path":"/tmp/new-data"}`, "json_required"},
		{"pick-directory", "/api/data/pick-directory", `{"title":"选择数据目录"}`, "json_required"},
		{"save-backup", "/api/data/save-backup?filename=x.zip", "PK\x03\x04", "zip_required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := env.do(crossSiteRequest(http.MethodPost, tc.target, tc.body))
			wantError(t, rec, http.StatusUnsupportedMediaType, tc.code)
		})
	}
	if wrote != "" {
		t.Fatalf("数据目录指针被改写：%q", wrote)
	}
	if fake.backupName != "" || fake.backupData != nil || fake.pickDirTitle != "" {
		t.Fatalf("桌面动作被触发：save=%q pick=%q", fake.backupName, fake.pickDirTitle)
	}
	if datafs.PendingImport(env.srv.cfg.DataDir) {
		t.Fatal("导入暂存不应被创建")
	}
}

// TestAdminDataPostRejectsCrossSiteOrigin 覆盖跨站防护：即使 Content-Type
// 合法，携带跨站 Origin/Sec-Fetch-Site 的管理类请求也必须 403；同源
// Origin 与无浏览器头的本机调用不受影响。
func TestAdminDataPostRejectsCrossSiteOrigin(t *testing.T) {
	var wrote string
	env := newTestEnv(t, func(o *Options) {
		o.DataDirPointer = func(dir string) error {
			wrote = dir
			return nil
		}
	})
	target := filepath.Join(t.TempDir(), "new-data")

	req := postJSON("/api/data/change-dir", fmt.Sprintf(`{"path":%q}`, target), loopbackAddr)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("Origin", "https://evil.example")
	wantError(t, env.do(req), http.StatusForbidden, "cross_site_forbidden")
	if wrote != "" {
		t.Fatalf("数据目录指针被改写：%q", wrote)
	}

	req = postJSON("/api/data/change-dir", fmt.Sprintf(`{"path":%q}`, target), loopbackAddr)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Origin", "http://127.0.0.1:6680")
	if rec := env.do(req); rec.Code != http.StatusOK {
		t.Fatalf("同源请求 status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if wrote != target {
		t.Fatalf("wrote = %q, want %q", wrote, target)
	}
}

func TestDataDesktopBridgesUnavailable(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodPost, "/api/data/save-backup?filename=x.zip", "PK\x03\x04", loopbackAddr))
	wantError(t, rec, http.StatusUnsupportedMediaType, "zip_required")

	req := newRequest(http.MethodPost, "/api/data/save-backup?filename=x.zip", "PK\x03\x04", loopbackAddr)
	req.Header.Set("Content-Type", "application/zip")
	rec = env.do(req)
	wantError(t, rec, http.StatusServiceUnavailable, "desktop_unavailable")

	rec = env.do(postJSON("/api/data/pick-directory", `{}`, loopbackAddr))
	wantError(t, rec, http.StatusServiceUnavailable, "desktop_unavailable")

	rec = env.do(newAdminPost("/api/data/pick-import-file", loopbackAddr))
	wantError(t, rec, http.StatusServiceUnavailable, "desktop_unavailable")
}
