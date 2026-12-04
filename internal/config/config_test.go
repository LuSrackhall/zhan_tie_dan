package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// loadIn 在临时数据目录下执行 Load；返回配置与错误。
func loadIn(t *testing.T, dir string) (Config, error) {
	t.Helper()
	t.Setenv("ZTD_DATA_DIR", dir)
	t.Setenv("ZTD_HTTP_PORT", "")
	return Load()
}

func TestLoadCreatesDefaultFileAndUsesDefaults(t *testing.T) {
	dir := t.TempDir()
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Port != DefaultHTTPPort {
		t.Fatalf("port = %d, want %d", cfg.HTTP.Port, DefaultHTTPPort)
	}
	if cfg.DataDir != dir {
		t.Fatalf("data dir = %q, want %q", cfg.DataDir, dir)
	}
	if want := filepath.Join(dir, FileName); cfg.FilePath != want {
		t.Fatalf("config file = %q, want %q", cfg.FilePath, want)
	}
	info, err := os.Stat(cfg.FilePath)
	if err != nil {
		t.Fatalf("default config file not created: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("config permissions = %o, want 600", info.Mode().Perm())
	}
}

func TestLoadUsesFilePort(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(`{"http":{"port":9000}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadIn(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Port != 9000 {
		t.Fatalf("port = %d, want 9000", cfg.HTTP.Port)
	}
}

func TestEnvOverridesFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(`{"http":{"port":9000}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZTD_DATA_DIR", dir)
	t.Setenv("ZTD_HTTP_PORT", "9100")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Port != 9100 {
		t.Fatalf("port = %d, want 9100", cfg.HTTP.Port)
	}
}

func TestLoadRejectsInvalidFilePort(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(`{"http":{"port":70000}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadIn(t, dir); err == nil {
		t.Fatal("expected error for invalid file port")
	}
}

func TestLoadRejectsBrokenFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadIn(t, dir); err == nil {
		t.Fatal("expected error for malformed config file")
	}
}

func TestLoadRejectsInvalidEnvPort(t *testing.T) {
	t.Setenv("ZTD_DATA_DIR", t.TempDir())
	t.Setenv("ZTD_HTTP_PORT", "abc")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for invalid env port")
	}
}
