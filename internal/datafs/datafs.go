// Package datafs 负责数据目录的文件级操作：SQLite 一致性快照、备份 zip、
// 导入包校验与暂存、启动时应用暂存以及更换数据目录的校验。
package datafs

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
)

const (
	// ManifestFileName 是备份 zip 内的清单文件名。
	ManifestFileName = "manifest.json"
	// BackupFormat 是备份清单的 format 标识。
	BackupFormat = "zhan-tie-dan-backup-v1"
	// StagingDirName 是数据目录下的导入暂存目录名。
	StagingDirName = ".import-staging"
	// StagingCompleteMarker 是暂存目录内的完成标记：数据文件替换完成后写入，
	// 用于下次启动识别「已应用但清理失败」的暂存残留。
	StagingCompleteMarker = ".complete"
	// BackupDirName 是数据目录下的自动备份目录名。
	BackupDirName = "backups"
	// FontsDirName 是数据目录下的自定义字体目录名。
	FontsDirName = "fonts"
	// MaxEntryBytes 是导入包单个文件的大小上限（512MB）。
	MaxEntryBytes int64 = 512 << 20
	// KeepAutoBackups 是自动备份（导入前备份）的保留数量。
	KeepAutoBackups = 5
)

// 数据文件操作的哨兵错误；HTTP 层据此映射错误码。
var (
	// ErrInvalidBackup 表示备份文件结构或内容不合法。
	ErrInvalidBackup = errors.New("备份文件无效")
	// ErrBackupTooNew 表示备份的 schema 版本高于当前程序支持。
	ErrBackupTooNew = errors.New("备份文件版本过新")
	// ErrImportStaged 表示数据目录已有待应用的导入暂存。
	ErrImportStaged = errors.New("已有待应用的导入")
	// ErrInvalidPath 表示目标数据目录不合法。
	ErrInvalidPath = errors.New("数据目录无效")
	// ErrNotWritable 表示目标数据目录或其父目录不可写。
	ErrNotWritable = errors.New("数据目录不可写")
	// ErrInvalidConfig 表示目标目录中的配置无法解析或校验失败。
	ErrInvalidConfig = errors.New("数据目录中的配置无效")
	// ErrInvalidDatabase 表示目标目录中的数据库无法读取。
	ErrInvalidDatabase = errors.New("数据目录中的数据库无效")
	// ErrDatabaseTooNew 表示目标目录中的数据库版本高于当前程序支持。
	ErrDatabaseTooNew = errors.New("数据库版本过新")
)

// Manifest 是备份 zip 内 manifest.json 的结构。
type Manifest struct {
	Format           string    `json:"format"`
	AppSchemaVersion int       `json:"app_schema_version"`
	AppVersion       string    `json:"app_version"`
	ExportedAt       time.Time `json:"exported_at"`
	SlipCount        int       `json:"slip_count"`
	Template         string    `json:"template"`
	// FontCount 是备份内自定义字体文件数（fonts/ 目录，无字体时为 0）。
	FontCount int `json:"font_count"`
}

// BackupDir 返回数据目录下的备份目录路径。
func BackupDir(dataDir string) string {
	return filepath.Join(dataDir, BackupDirName)
}

// PendingImport 报告数据目录是否存在非空的导入暂存。
func PendingImport(dataDir string) bool {
	entries, err := os.ReadDir(filepath.Join(dataDir, StagingDirName))
	return err == nil && len(entries) > 0
}

// LastBackupAt 返回最近一次自动导入前备份的修改时间；没有备份时 ok=false。
func LastBackupAt(dataDir string) (time.Time, bool) {
	var latest time.Time
	found := false
	entries, err := os.ReadDir(BackupDir(dataDir))
	if err != nil {
		return time.Time{}, false
	}
	for _, entry := range entries {
		if entry.IsDir() || !isAutoBackupName(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if !found || info.ModTime().After(latest) {
			latest = info.ModTime()
			found = true
		}
	}
	return latest, found
}

// isAutoBackupName 判断文件名是否为本程序生成的自动备份。
func isAutoBackupName(name string) bool {
	return strings.HasPrefix(name, "pre-import-") && strings.HasSuffix(name, ".zip")
}

// readConfigTemplate 尽力从当前 config.json 读取模板 ID，供备份清单使用。
func readConfigTemplate(dataDir string) string {
	data, err := os.ReadFile(filepath.Join(dataDir, config.FileName))
	if err != nil {
		return ""
	}
	var doc struct {
		Print struct {
			Template string `json:"template"`
		} `json:"print"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return ""
	}
	return doc.Print.Template
}

// fileExists 报告 path 是否存在且为普通文件。
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// copyFile 复制普通文件到 dest（dest 不存在）。
func copyFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("打开 %s：%w", src, err)
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("创建 %s：%w", dest, err)
	}
	if _, err := out.ReadFrom(in); err != nil {
		out.Close()
		os.Remove(dest)
		return fmt.Errorf("复制 %s：%w", src, err)
	}
	if err := out.Close(); err != nil {
		os.Remove(dest)
		return fmt.Errorf("关闭 %s：%w", dest, err)
	}
	return nil
}

// copyTree 递归复制 srcDir 下的普通文件到 destDir，返回复制的文件数。
// 符号链接与其他非常规文件会被跳过。
func copyTree(srcDir, destDir string) (int, error) {
	count := 0
	err := filepath.WalkDir(srcDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		dest := filepath.Join(destDir, rel)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := copyFile(path, dest); err != nil {
			return err
		}
		count++
		return nil
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}
