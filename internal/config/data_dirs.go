package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DataDirsFileName 是用户配置目录下的多数据目录注册表文件名。
const DataDirsFileName = "data-dirs.json"

// DataDirBinding 是数据目录注册表中的一个绑定项。
type DataDirBinding struct {
	// Path 是数据目录的绝对路径。
	Path string
	// IsDefault 报告它是否为默认数据目录（无参数启动时使用）。
	IsDefault bool
}

// dataDirsFile 是 data-dirs.json 的磁盘格式。
type dataDirsFile struct {
	Version int      `json:"version"`
	Default string   `json:"default"`
	Dirs    []string `json:"dirs"`
}

// dataDirsFilePath 返回 os.UserConfigDir()/ZhanTieDan/data-dirs.json 的路径。
func dataDirsFilePath() (string, bool) {
	cfgDir, err := userConfigDir()
	if err != nil || cfgDir == "" {
		return "", false
	}
	return filepath.Join(cfgDir, "ZhanTieDan", DataDirsFileName), true
}

// readDataDirsFile 读取 data-dirs.json。exists=false 表示文件不存在（调用方
// 回退旧 zhan-tie-dan.data-dir 指针）。
func readDataDirsFile(path string) (dataDirsFile, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return dataDirsFile{Version: 1, Dirs: []string{}}, false, nil
	}
	if err != nil {
		return dataDirsFile{}, false, fmt.Errorf("读取数据目录注册表 %s：%w", path, err)
	}
	var f dataDirsFile
	if err := json.Unmarshal(data, &f); err != nil {
		return dataDirsFile{}, false, fmt.Errorf("解析数据目录注册表 %s：%w", path, err)
	}
	if f.Version == 0 {
		f.Version = 1
	}
	if f.Dirs == nil {
		f.Dirs = []string{}
	}
	return f, true, nil
}

// writeDataDirsFile 原子写 data-dirs.json（CreateTemp + rename，0600）。
func writeDataDirsFile(path string, f dataDirsFile) error {
	f.Version = 1
	if f.Dirs == nil {
		f.Dirs = []string{}
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化数据目录注册表失败：%w", err)
	}
	data = append(data, '\n')
	parent := filepath.Dir(path)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return fmt.Errorf("创建数据目录注册表目录 %s：%w", parent, err)
	}
	tmp, err := os.CreateTemp(parent, ".data-dirs-*")
	if err != nil {
		return fmt.Errorf("创建数据目录注册表临时文件失败：%w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpPath)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("写入数据目录注册表失败：%w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return fmt.Errorf("设置数据目录注册表权限失败：%w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("关闭数据目录注册表失败：%w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("替换数据目录注册表 %s 失败：%w", path, err)
	}
	return nil
}

// userPointerDir 返回用户级 zhan-tie-dan.data-dir 指针文件当前指向的目录；
// 没有或读不到时返回空串。
func userPointerDir() string {
	path, ok := userPointerPath()
	if !ok {
		return ""
	}
	dir, ok := dataDirFromPointerFile(path)
	if !ok {
		return ""
	}
	return dir
}

// seedDataDirsFile 构造一个以旧用户级指针为唯一默认项的空注册表（老用户
// 无缝纳入）。没有旧指针时返回空注册表。
func seedDataDirsFile() dataDirsFile {
	f := dataDirsFile{Version: 1, Dirs: []string{}}
	if dir := userPointerDir(); dir != "" {
		f.Default = dir
		f.Dirs = append(f.Dirs, dir)
	}
	return f
}

// containsDataDir 按 DataDirFingerprint 的规范化口径判断 dirs 是否已包含 path。
func containsDataDir(dirs []string, path string) bool {
	fp := DataDirFingerprint(path)
	for _, dir := range dirs {
		if DataDirFingerprint(dir) == fp {
			return true
		}
	}
	return false
}

// ListDataDirBindings 返回全部数据目录绑定。文件不存在时回退旧
// zhan-tie-dan.data-dir 指针（存在则作为唯一 default 项）；文件与旧指针
// 并存时合并去重。按规范化路径（DataDirFingerprint）去重。
func ListDataDirBindings() ([]DataDirBinding, error) {
	path, ok := dataDirsFilePath()
	if !ok {
		return []DataDirBinding{}, nil
	}
	f, exists, err := readDataDirsFile(path)
	if err != nil {
		return nil, err
	}

	pointerDir := userPointerDir()
	effectiveDefault := strings.TrimSpace(f.Default)
	if !exists {
		if pointerDir == "" {
			return []DataDirBinding{}, nil
		}
		return []DataDirBinding{{Path: pointerDir, IsDefault: true}}, nil
	}
	if effectiveDefault == "" {
		effectiveDefault = pointerDir
	}

	out := make([]DataDirBinding, 0, len(f.Dirs)+2)
	seen := make(map[string]bool)
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		fp := DataDirFingerprint(p)
		if seen[fp] {
			return
		}
		seen[fp] = true
		out = append(out, DataDirBinding{Path: p})
	}
	for _, p := range f.Dirs {
		add(p)
	}
	add(effectiveDefault)
	add(pointerDir)
	for i := range out {
		out[i].IsDefault = effectiveDefault != "" && DataDirFingerprint(out[i].Path) == DataDirFingerprint(effectiveDefault)
	}
	return out, nil
}

// AddDataDirBinding 把一个数据目录加入注册表（按规范化路径去重，已存在则
// 幂等无副作用）。文件不存在时先用旧用户级指针作为默认项播种。
func AddDataDirBinding(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("数据目录不能为空")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("解析数据目录路径失败：%w", err)
	}
	file, ok := dataDirsFilePath()
	if !ok {
		return errors.New("无法定位用户配置目录，不能写数据目录注册表")
	}
	f, exists, err := readDataDirsFile(file)
	if err != nil {
		return err
	}
	if !exists {
		f = seedDataDirsFile()
	}
	if !containsDataDir(f.Dirs, abs) {
		f.Dirs = append(f.Dirs, abs)
	}
	return writeDataDirsFile(file, f)
}

// RemoveDataDirBinding 从注册表移除一个数据目录绑定（只删绑定，不删数据
// 文件）。被移除的项若是默认项，同时清空默认项并移除指向它的旧指针文件。
func RemoveDataDirBinding(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("数据目录不能为空")
	}
	file, ok := dataDirsFilePath()
	if !ok {
		return errors.New("无法定位用户配置目录，不能写数据目录注册表")
	}
	f, exists, err := readDataDirsFile(file)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	fp := DataDirFingerprint(path)
	kept := make([]string, 0, len(f.Dirs))
	for _, dir := range f.Dirs {
		if DataDirFingerprint(dir) != fp {
			kept = append(kept, dir)
		}
	}
	f.Dirs = kept
	if f.Default != "" && DataDirFingerprint(f.Default) == fp {
		f.Default = ""
		if p, ok := userPointerPath(); ok {
			if dir, ok := dataDirFromPointerFile(p); ok && DataDirFingerprint(dir) == fp {
				_ = os.Remove(p)
			}
		}
	}
	return writeDataDirsFile(file, f)
}

// SetDefaultDataDir 把 path 设为默认数据目录：写入 data-dirs.json 的 default
// （必要时加入 dirs 列表），并同步写旧用户级指针文件，保证老逻辑与无参数
// 启动仍认它。
func SetDefaultDataDir(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("数据目录不能为空")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("解析数据目录路径失败：%w", err)
	}
	file, ok := dataDirsFilePath()
	if !ok {
		return errors.New("无法定位用户配置目录，不能写数据目录注册表")
	}
	f, exists, err := readDataDirsFile(file)
	if err != nil {
		return err
	}
	if !exists {
		f = seedDataDirsFile()
	}
	if !containsDataDir(f.Dirs, abs) {
		f.Dirs = append(f.Dirs, abs)
	}
	f.Default = abs
	if err := writeDataDirsFile(file, f); err != nil {
		return err
	}
	return WriteDataDirPointer(abs)
}

// dataDirsDefault 返回 data-dirs.json 里配置的默认数据目录（供
// resolveDataDir 在 userPointerPath 之前兜底）。无文件或 default 为空时
// 返回 ok=false。
func dataDirsDefault() (string, bool) {
	path, ok := dataDirsFilePath()
	if !ok {
		return "", false
	}
	f, exists, err := readDataDirsFile(path)
	if err != nil || !exists {
		return "", false
	}
	def := strings.TrimSpace(f.Default)
	if def == "" {
		return "", false
	}
	return def, true
}
