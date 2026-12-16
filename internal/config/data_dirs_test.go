package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func readPointerFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

func dataDirsFileForTest(t *testing.T, cfgDir string) string {
	t.Helper()
	return filepath.Join(cfgDir, "ZhanTieDan", DataDirsFileName)
}

// TestListDataDirBindingsPointerFallback 验证 data-dirs.json 不存在时回退旧
// zhan-tie-dan.data-dir 指针，并作为唯一 default 项。
func TestListDataDirBindingsPointerFallback(t *testing.T) {
	cfgDir := withUserConfigDir(t)
	withExecutable(t, t.TempDir())
	t.Setenv("ZTD_DATA_DIR", "")
	target := t.TempDir()
	writePointerFile(t, userPointerFilePath(cfgDir), target+"\n")

	bindings, err := ListDataDirBindings()
	if err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 1 || bindings[0].Path != target || !bindings[0].IsDefault {
		t.Fatalf("bindings = %+v, want single default %q", bindings, target)
	}
}

// TestDataDirRegistryCRUD 覆盖注册表 Add/List/SetDefault/Remove 与原子写结构。
func TestDataDirRegistryCRUD(t *testing.T) {
	cfgDir := withUserConfigDir(t)
	withExecutable(t, t.TempDir())
	t.Setenv("ZTD_DATA_DIR", "")

	if bindings, err := ListDataDirBindings(); err != nil || len(bindings) != 0 {
		t.Fatalf("empty registry = %+v, %v", bindings, err)
	}

	dirA := t.TempDir()
	dirB := t.TempDir()
	if err := AddDataDirBinding(dirA); err != nil {
		t.Fatal(err)
	}
	if err := AddDataDirBinding(dirB); err != nil {
		t.Fatal(err)
	}
	// 同一条路径的另一种写法应被规范化去重。
	if err := AddDataDirBinding(dirA + string(filepath.Separator)); err != nil {
		t.Fatal(err)
	}
	bindings, err := ListDataDirBindings()
	if err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 2 {
		t.Fatalf("bindings len = %d, want 2: %+v", len(bindings), bindings)
	}
	if bindings[0].IsDefault || bindings[1].IsDefault {
		t.Fatalf("no default expected before SetDefaultDataDir: %+v", bindings)
	}

	// 注册表 JSON 形状：version=2、default、dirs 的元素为 {path,name}。
	raw, err := os.ReadFile(dataDirsFileForTest(t, cfgDir))
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["version"] != float64(2) {
		t.Fatalf("version = %v, want 2", decoded["version"])
	}
	dirs, ok := decoded["dirs"].([]any)
	if !ok || len(dirs) != 2 {
		t.Fatalf("dirs = %v, want 2 items", decoded["dirs"])
	}
	first, ok := dirs[0].(map[string]any)
	if !ok || first["name"] == "" || first["path"] == "" {
		t.Fatalf("dirs[0] = %v, want {path,name}", dirs[0])
	}

	if err := SetDefaultDataDir(dirB); err != nil {
		t.Fatal(err)
	}
	bindings, err = ListDataDirBindings()
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bindings {
		if (b.Path == dirB) != b.IsDefault {
			t.Fatalf("IsDefault mismatch: %+v", b)
		}
	}
	if got := readPointerFile(t, userPointerFilePath(cfgDir)); got != dirB {
		t.Fatalf("pointer file = %q, want %q", got, dirB)
	}

	// 移除绑定不删数据文件。
	if err := os.WriteFile(filepath.Join(dirA, "keep.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RemoveDataDirBinding(dirA); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dirA, "keep.txt")); err != nil {
		t.Fatalf("RemoveDataDirBinding deleted a file: %v", err)
	}
	bindings, err = ListDataDirBindings()
	if err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 1 || bindings[0].Path != dirB {
		t.Fatalf("after remove = %+v", bindings)
	}
}

// TestDataDirRegistryDedupeSymlink 验证 symlink 同一目录按规范化口径去重。
func TestDataDirRegistryDedupeSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink privileges vary on Windows")
	}
	withUserConfigDir(t)
	withExecutable(t, t.TempDir())
	t.Setenv("ZTD_DATA_DIR", "")
	dir := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if err := AddDataDirBinding(dir); err != nil {
		t.Fatal(err)
	}
	if err := AddDataDirBinding(link); err != nil {
		t.Fatal(err)
	}
	bindings, err := ListDataDirBindings()
	if err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 1 {
		t.Fatalf("symlink duplicate not deduped: %+v", bindings)
	}
}

// TestResolveDataDirDataDirsDefault 验证 data-dirs.json 的 default 在
// userPointerPath 之前兜底，ZTD_DATA_DIR 仍最高。
func TestResolveDataDirDataDirsDefault(t *testing.T) {
	cfgDir := withUserConfigDir(t)
	withExecutable(t, t.TempDir())
	t.Setenv("ZTD_DATA_DIR", "")

	dirDefault := t.TempDir()
	dirPointer := t.TempDir()
	if err := SetDefaultDataDir(dirDefault); err != nil {
		t.Fatal(err)
	}
	writePointerFile(t, userPointerFilePath(cfgDir), dirPointer+"\n")

	got, source, err := resolveDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if got != dirDefault || source != DataDirSourcePointer {
		t.Fatalf("resolveDataDir = %q/%q, want data-dirs default %q/pointer", got, source, dirDefault)
	}

	envDir := t.TempDir()
	t.Setenv("ZTD_DATA_DIR", envDir)
	if got, source, _ := resolveDataDir(); got != envDir || source != DataDirSourceEnv {
		t.Fatalf("ZTD_DATA_DIR should win: %q/%q", got, source)
	}
}

// TestDataDirOverride 验证 --data-dir 显式覆盖优先于 ZTD_DATA_DIR 且视为已绑定。
func TestDataDirOverride(t *testing.T) {
	t.Setenv("ZTD_DATA_DIR", t.TempDir())
	override := t.TempDir()
	SetDataDirOverride(override)
	t.Cleanup(func() { SetDataDirOverride("") })

	got, source, err := resolveDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if got != override || source != DataDirSourcePointer {
		t.Fatalf("override resolve = %q/%q, want %q/pointer", got, source, override)
	}
	st, err := GetDataDirState()
	if err != nil || !st.Bound {
		t.Fatalf("override state = %+v, %v; want bound", st, err)
	}
	SetDataDirOverride("")
	if got, _, _ := resolveDataDir(); got == override {
		t.Fatal("clearing override should restore ZTD_DATA_DIR")
	}
}

// TestDataDirBindingNameAndRename 验证工作目录名称的默认值、重命名与校验。
func TestDataDirBindingNameAndRename(t *testing.T) {
	withUserConfigDir(t)
	withExecutable(t, t.TempDir())
	t.Setenv("ZTD_DATA_DIR", "")
	dir := filepath.Join(t.TempDir(), "报表目录")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := AddDataDirBinding(dir, "  年度报表  "); err != nil {
		t.Fatal(err)
	}
	bindings, err := ListDataDirBindings()
	if err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 1 || bindings[0].Name != "年度报表" {
		t.Fatalf("named binding = %+v", bindings)
	}

	if err := RenameDataDirBinding(dir, "新名字"); err != nil {
		t.Fatal(err)
	}
	bindings, _ = ListDataDirBindings()
	if bindings[0].Name != "新名字" {
		t.Fatalf("renamed binding = %+v", bindings)
	}

	if err := AddDataDirBinding(dir, "   "); !errors.Is(err, ErrInvalidDataDirName) {
		t.Fatalf("blank name err = %v, want ErrInvalidDataDirName", err)
	}
	if err := AddDataDirBinding(dir, strings.Repeat("长", MaxDataDirNameRunes+1)); !errors.Is(err, ErrInvalidDataDirName) {
		t.Fatalf("long name err = %v, want ErrInvalidDataDirName", err)
	}

	defaultDir := t.TempDir()
	if err := AddDataDirBinding(defaultDir); err != nil {
		t.Fatal(err)
	}
	bindings, _ = ListDataDirBindings()
	foundDefaultName := false
	for _, b := range bindings {
		if b.Path == defaultDir && b.Name == filepath.Base(defaultDir) {
			foundDefaultName = true
		}
	}
	if !foundDefaultName {
		t.Fatalf("default name not derived from folder: %+v", bindings)
	}
}

// TestDataDirRegistryReadsV1Layout 验证 v1 字符串数组格式仍可读取并派生名称。
func TestDataDirRegistryReadsV1Layout(t *testing.T) {
	cfgDir := withUserConfigDir(t)
	withExecutable(t, t.TempDir())
	t.Setenv("ZTD_DATA_DIR", "")
	dir := t.TempDir()
	path := dataDirsFileForTest(t, cfgDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"version":1,"default":"`+dir+`","dirs":["`+dir+`"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	bindings, err := ListDataDirBindings()
	if err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 1 || bindings[0].Path != dir || bindings[0].Name != filepath.Base(dir) || !bindings[0].IsDefault {
		t.Fatalf("v1 bindings = %+v", bindings)
	}
}
