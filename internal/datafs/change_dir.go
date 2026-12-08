package datafs

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/store"

	_ "modernc.org/sqlite"
)

// ValidateChangeDir 校验「更换数据目录」的目标路径并返回规范化的绝对路径：
// 目录不存在视为新建（后续启动初始化），存在但不是目录则拒绝；目标目录
// （或最近已存在父目录）不可写时拒绝；目录内已有 config.json 时按 Load
// 同一套规则校验；已有 zhan-tie-dan.db 时要求 user_version 不高于当前支持
// 版本且通过完整性检查。
func ValidateChangeDir(target string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", fmt.Errorf("%w：目录不能为空", ErrInvalidPath)
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return "", fmt.Errorf("%w：%v", ErrInvalidPath, err)
	}
	info, err := os.Stat(abs)
	switch {
	case err == nil:
		if !info.IsDir() {
			return "", fmt.Errorf("%w：路径不是目录：%s", ErrInvalidPath, abs)
		}
		if err := checkWritable(abs); err != nil {
			return "", err
		}
	case errors.Is(err, os.ErrNotExist):
		// 不存在 = 新建数据集；检查最近已存在父目录可写。
		parent, err := nearestExistingDir(abs)
		if err != nil {
			return "", err
		}
		if err := checkWritable(parent); err != nil {
			return "", err
		}
	default:
		return "", fmt.Errorf("%w：%v", ErrInvalidPath, err)
	}
	cfgPath := filepath.Join(abs, config.FileName)
	if _, err := os.Stat(cfgPath); err == nil {
		if err := config.ValidateFile(cfgPath); err != nil {
			return "", fmt.Errorf("%w：%v", ErrInvalidConfig, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%w：%v", ErrInvalidPath, err)
	}
	dbPath := filepath.Join(abs, store.DBFileName)
	if _, err := os.Stat(dbPath); err == nil {
		if err := validateDatabase(dbPath); err != nil {
			return "", err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%w：%v", ErrInvalidPath, err)
	}
	return abs, nil
}

// checkWritable 通过在目录内创建并删除临时探针文件确认可写。
func checkWritable(dir string) error {
	probe, err := os.CreateTemp(dir, ".zhan-tie-dan-write-probe-*")
	if err != nil {
		return fmt.Errorf("%w：%s（%v）", ErrNotWritable, dir, err)
	}
	name := probe.Name()
	if err := probe.Close(); err != nil {
		os.Remove(name)
		return fmt.Errorf("%w：%s（%v）", ErrNotWritable, dir, err)
	}
	if err := os.Remove(name); err != nil {
		return fmt.Errorf("%w：%s（%v）", ErrNotWritable, dir, err)
	}
	return nil
}

// nearestExistingDir 沿父目录向上查找 path 最近已存在的目录。
func nearestExistingDir(path string) (string, error) {
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		info, err := os.Stat(dir)
		switch {
		case err == nil:
			if !info.IsDir() {
				return "", fmt.Errorf("%w：路径中的 %s 不是目录", ErrInvalidPath, dir)
			}
			return dir, nil
		case errors.Is(err, os.ErrNotExist):
			if filepath.Dir(dir) == dir {
				return "", fmt.Errorf("%w：找不到已存在的父目录", ErrInvalidPath)
			}
		default:
			return "", fmt.Errorf("%w：%v", ErrInvalidPath, err)
		}
	}
}

// validateDatabase 检查目标数据库的 schema 版本与完整性。
func validateDatabase(path string) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return fmt.Errorf("%w：打开数据库失败：%v", ErrInvalidDatabase, err)
	}
	defer db.Close()
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("%w：读取数据库版本失败：%v", ErrInvalidDatabase, err)
	}
	if version > store.SchemaVersion() {
		return fmt.Errorf("%w：数据库 schema 版本 %d 高于当前支持 %d",
			ErrDatabaseTooNew, version, store.SchemaVersion())
	}
	var result string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil {
		return fmt.Errorf("%w：数据库完整性检查失败：%v", ErrInvalidDatabase, err)
	}
	if result != "ok" {
		return fmt.Errorf("%w：数据库完整性检查未通过：%s", ErrInvalidDatabase, result)
	}
	return nil
}
