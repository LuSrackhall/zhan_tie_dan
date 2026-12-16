package instance

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
)

func TestUniqueIDStableAndDistinct(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()
	if got := UniqueID(dirA); got != UniqueID(dirA) {
		t.Fatalf("UniqueID(%q) not stable: %q", dirA, got)
	}
	if got := UniqueID(dirA); !strings.HasPrefix(got, UniqueIDPrefix) {
		t.Fatalf("UniqueID = %q, want prefix %q", got, UniqueIDPrefix)
	}
	if got := UniqueID(dirA); got != UniqueIDPrefix+config.DataDirFingerprint(dirA) {
		t.Fatalf("UniqueID = %q, want prefix + DataDirFingerprint", got)
	}
	if UniqueID(dirA) == UniqueID(dirB) {
		t.Fatal("different directories must have different UniqueID")
	}
}

func TestUniqueIDSymlinkSame(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink privileges vary on Windows")
	}
	dir := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if UniqueID(dir) != UniqueID(link) {
		t.Fatalf("symlinked dir UniqueID differs: %q vs %q", UniqueID(dir), UniqueID(link))
	}
}

func TestInUseAndAcquire(t *testing.T) {
	dir := t.TempDir()
	if InUse(dir) {
		t.Fatal("InUse = true on fresh dir, want false")
	}
	release, err := Acquire(dir)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	if !InUse(dir) {
		t.Fatal("InUse = false while lock held, want true")
	}
	if _, err := Acquire(dir); err == nil {
		t.Fatal("second Acquire should fail while held")
	}
	release()
	if InUse(dir) {
		t.Fatal("InUse = true after release, want false")
	}
	release2, err := Acquire(dir)
	if err != nil {
		t.Fatalf("Acquire after release: %v", err)
	}
	release2()
}

func TestInUseMissingDir(t *testing.T) {
	if InUse(filepath.Join(t.TempDir(), "missing")) {
		t.Fatal("InUse on missing dir = true, want false")
	}
}
