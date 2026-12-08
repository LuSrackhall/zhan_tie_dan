package datafs

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/LuSrackhall/zhan_tie_dan/internal/store"

	_ "modernc.org/sqlite"
)

// ValidateChangeDir 校验「更换数据目录」的目标路径并返回规范化的绝对路径：
// 目录不存在视为新建（后续启动初始化），存在但不是目录则拒绝；目录内已有
// zhan-tie-dan.db 时按接管处理，要求 user_version 不高于当前支持版本。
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
	case errors.Is(err, os.ErrNotExist):
		// 不存在 = 新建数据集，允许。
	default:
		return "", fmt.Errorf("%w：%v", ErrInvalidPath, err)
	}
	dbPath := filepath.Join(abs, store.DBFileName)
	if _, err := os.Stat(dbPath); err == nil {
		version, err := databaseVersion(dbPath)
		if err != nil {
			return "", err
		}
		if version > store.SchemaVersion() {
			return "", fmt.Errorf("%w：数据库 schema 版本 %d 高于当前支持 %d",
				ErrDatabaseTooNew, version, store.SchemaVersion())
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%w：%v", ErrInvalidPath, err)
	}
	return abs, nil
}

// databaseVersion 读取指定数据库的 user_version。
func databaseVersion(path string) (int, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return 0, fmt.Errorf("%w：打开数据库失败：%v", ErrInvalidDatabase, err)
	}
	defer db.Close()
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return 0, fmt.Errorf("%w：读取数据库版本失败：%v", ErrInvalidDatabase, err)
	}
	return version, nil
}
