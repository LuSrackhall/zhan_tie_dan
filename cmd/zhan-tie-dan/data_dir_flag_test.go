package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveDataDirFlag(t *testing.T) {
	if got, err := resolveDataDirFlag("  "); err != nil || got != "" {
		t.Fatalf("empty flag = %q, %v; want empty nil", got, err)
	}

	dir := t.TempDir()
	got, err := resolveDataDirFlag(dir)
	if err != nil {
		t.Fatalf("valid dir: %v", err)
	}
	if got != dir {
		t.Fatalf("resolveDataDirFlag(%q) = %q", dir, got)
	}

	if _, err := resolveDataDirFlag("relative/data"); err == nil || !strings.Contains(err.Error(), "绝对路径") {
		t.Fatalf("relative flag should be rejected, err = %v", err)
	}

	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveDataDirFlag(file); err == nil {
		t.Fatal("file path should be rejected by ValidateChangeDir")
	}
}
