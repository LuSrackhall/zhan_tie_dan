package datafs

import (
	"archive/zip"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/store"

	_ "modernc.org/sqlite"
)

// renameFile 允许测试注入重命名失败。
var renameFile = os.Rename

// removeAll 允许测试注入目录清理失败。
var removeAll = os.RemoveAll

// StageImport 校验备份 zip 并把内容写入 <dataDir>/.import-staging/。
// 校验在任何写入数据目录当前数据之前完成；成功后重启应用生效。
func StageImport(dataDir, zipPath string) error {
	if PendingImport(dataDir) {
		return ErrImportStaged
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("创建数据目录 %s：%w", dataDir, err)
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w：备份文件不存在：%s", ErrInvalidBackup, zipPath)
		}
		return fmt.Errorf("%w：无法打开备份文件：%v", ErrInvalidBackup, err)
	}
	defer zr.Close()

	tmpDir, err := os.MkdirTemp(dataDir, ".import-staging-tmp-*")
	if err != nil {
		return fmt.Errorf("创建导入暂存临时目录失败：%w", err)
	}
	keepTmp := false
	defer func() {
		if !keepTmp {
			os.RemoveAll(tmpDir)
		}
	}()

	seen := make(map[string]bool, 3)
	haveManifest, haveDB := false, false
	for _, file := range zr.File {
		name := file.Name
		entry, ok := stagingEntryName(name)
		if !ok {
			return fmt.Errorf("%w：包含不允许的条目 %q", ErrInvalidBackup, name)
		}
		if seen[entry] {
			return fmt.Errorf("%w：重复条目 %q", ErrInvalidBackup, name)
		}
		seen[entry] = true
		if file.FileInfo().IsDir() || !file.FileInfo().Mode().IsRegular() {
			return fmt.Errorf("%w：条目 %q 不是普通文件", ErrInvalidBackup, name)
		}
		if file.UncompressedSize64 > uint64(MaxEntryBytes) {
			return fmt.Errorf("%w：条目 %q 超过 512MB", ErrInvalidBackup, name)
		}
		if err := extractZipEntry(file, filepath.Join(tmpDir, filepath.FromSlash(entry))); err != nil {
			return err
		}
		switch entry {
		case ManifestFileName:
			haveManifest = true
		case store.DBFileName:
			haveDB = true
		}
	}
	if !haveManifest {
		return fmt.Errorf("%w：缺少 manifest.json", ErrInvalidBackup)
	}
	if !haveDB {
		return fmt.Errorf("%w：缺少 zhan-tie-dan.db", ErrInvalidBackup)
	}

	manifestData, err := os.ReadFile(filepath.Join(tmpDir, ManifestFileName))
	if err != nil {
		return fmt.Errorf("%w：读取 manifest.json 失败：%v", ErrInvalidBackup, err)
	}
	var manifest Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return fmt.Errorf("%w：manifest.json 解析失败：%v", ErrInvalidBackup, err)
	}
	if manifest.Format != BackupFormat {
		return fmt.Errorf("%w：不支持的备份格式 %q", ErrInvalidBackup, manifest.Format)
	}
	if manifest.AppSchemaVersion > store.SchemaVersion() {
		return fmt.Errorf("%w：备份 schema 版本 %d 高于当前支持 %d",
			ErrBackupTooNew, manifest.AppSchemaVersion, store.SchemaVersion())
	}
	version, err := checkDatabase(filepath.Join(tmpDir, store.DBFileName))
	if err != nil {
		return err
	}
	if version > store.SchemaVersion() {
		return fmt.Errorf("%w：备份数据库版本 %d 高于当前支持 %d", ErrBackupTooNew, version, store.SchemaVersion())
	}
	if cfgPath := filepath.Join(tmpDir, config.FileName); fileExists(cfgPath) {
		if err := config.ValidateFile(cfgPath); err != nil {
			return fmt.Errorf("%w：config.json 校验失败：%v", ErrInvalidBackup, err)
		}
	}

	staging := filepath.Join(dataDir, StagingDirName)
	if err := renameFile(tmpDir, staging); err != nil {
		if PendingImport(dataDir) {
			return ErrImportStaged
		}
		return fmt.Errorf("写入导入暂存失败：%w", err)
	}
	keepTmp = true
	return nil
}

// stagingEntryName 校验备份条目名并返回暂存目录内的规范相对路径。
// 允许 manifest.json、zhan-tie-dan.db、config.json 与 fonts/ 下的普通文件。
func stagingEntryName(name string) (string, bool) {
	switch name {
	case ManifestFileName, store.DBFileName, config.FileName:
		return name, true
	}
	prefix := FontsDirName + "/"
	if !strings.HasPrefix(name, prefix) {
		return "", false
	}
	rel := strings.TrimPrefix(name, prefix)
	if rel == "" || strings.HasSuffix(rel, "/") || strings.Contains(rel, "\\") || strings.Contains(rel, ":") {
		return "", false
	}
	clean := path.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
		return "", false
	}
	return FontsDirName + "/" + clean, true
}

// extractZipEntry 解压单个 zip 条目到 dest，并强制实际写入量不超过上限。
func extractZipEntry(file *zip.File, dest string) error {
	rc, err := file.Open()
	if err != nil {
		return fmt.Errorf("%w：读取条目 %q 失败：%v", ErrInvalidBackup, file.Name, err)
	}
	defer rc.Close()
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("创建导入暂存目录失败：%w", err)
	}
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("写入导入暂存失败：%w", err)
	}
	defer out.Close()
	n, err := io.Copy(out, io.LimitReader(rc, MaxEntryBytes+1))
	if err != nil {
		return fmt.Errorf("%w：解压条目 %q 失败：%v", ErrInvalidBackup, file.Name, err)
	}
	if n > MaxEntryBytes {
		return fmt.Errorf("%w：条目 %q 超过 512MB", ErrInvalidBackup, file.Name)
	}
	return nil
}

// checkDatabase 对备份内的数据库副本执行完整性检查并返回 user_version。
func checkDatabase(path string) (int, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return 0, fmt.Errorf("%w：打开备份数据库失败：%v", ErrInvalidBackup, err)
	}
	defer db.Close()
	rows, err := db.Query("PRAGMA integrity_check")
	if err != nil {
		return 0, fmt.Errorf("%w：数据库完整性检查失败：%v", ErrInvalidBackup, err)
	}
	var problems []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			rows.Close()
			return 0, fmt.Errorf("%w：数据库完整性检查失败：%v", ErrInvalidBackup, err)
		}
		if line != "ok" {
			problems = append(problems, line)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("%w：数据库完整性检查失败：%v", ErrInvalidBackup, err)
	}
	rows.Close()
	if len(problems) > 0 {
		return 0, fmt.Errorf("%w：数据库完整性检查未通过（%s）", ErrInvalidBackup, strings.Join(problems, "；"))
	}
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return 0, fmt.Errorf("%w：读取备份数据库版本失败：%v", ErrInvalidBackup, err)
	}
	return version, nil
}

// ApplyPendingImport 在应用启动时应用 <dataDir>/.import-staging/：
// 先把当前数据库、配置与自定义字体备份到 <dataDir>/backups/pre-import-<ts>.zip，
// 再替换当前文件；替换失败时回滚并保留备份。返回是否实际应用了导入。
func ApplyPendingImport(dataDir string, now time.Time) (bool, error) {
	cleanupStaleImportDirs(dataDir)
	staging := filepath.Join(dataDir, StagingDirName)
	entries, err := os.ReadDir(staging)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("读取导入暂存 %s：%w", staging, err)
	}
	if len(entries) == 0 {
		if err := removeAll(staging); err != nil {
			slog.Warn("清理空的导入暂存目录失败，将在下次启动重试", "path", staging, "error", err)
		}
		return false, nil
	}
	if !fileExists(filepath.Join(staging, store.DBFileName)) {
		// 数据文件已替换完成、只剩 manifest 等清理残留：有完成标记，或
		// 当前数据目录已有可用数据库，都按已完成导入处理并无条件清理。
		if fileExists(filepath.Join(staging, StagingCompleteMarker)) ||
			usableDatabase(filepath.Join(dataDir, store.DBFileName)) {
			if err := removeAll(staging); err != nil {
				slog.Warn("清理已完成导入的暂存残留失败，将在下次启动重试", "path", staging, "error", err)
			}
			return false, nil
		}
		return false, fmt.Errorf("导入暂存缺少数据库文件，无法应用")
	}
	if err := os.MkdirAll(BackupDir(dataDir), 0o755); err != nil {
		return false, fmt.Errorf("创建备份目录失败：%w", err)
	}
	backupPath := nextBackupPath(BackupDir(dataDir), now)
	if err := WriteBackupFile(BackupOptions{DataDir: dataDir, Now: now}, backupPath); err != nil {
		return false, fmt.Errorf("创建导入前备份失败：%w", err)
	}
	if err := replaceWithStaging(dataDir, staging); err != nil {
		return false, fmt.Errorf("应用导入失败（原数据未变，备份见 %s）：%w", backupPath, err)
	}
	// 清理失败不影响本次导入结果；下次启动会再尝试清理。
	_ = PruneAutoBackups(dataDir, KeepAutoBackups)
	return true, nil
}

// usableDatabase 报告 path 是否存在且能通过 SQLite 完整性检查。
func usableDatabase(path string) bool {
	if !fileExists(path) {
		return false
	}
	_, err := checkDatabase(path)
	return err == nil
}

// cleanupStaleImportDirs 清理上次崩溃或清理失败遗留的导入工作目录。
func cleanupStaleImportDirs(dataDir string) {
	for _, pattern := range []string{
		filepath.Join(dataDir, ".import-rollback-*"),
		filepath.Join(dataDir, ".import-staging-tmp-*"),
	} {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			continue
		}
		for _, dir := range matches {
			if err := removeAll(dir); err != nil {
				slog.Warn("清理导入临时目录失败，将在下次启动重试", "path", dir, "error", err)
			}
		}
	}
}

// replaceWithStaging 把当前数据文件移到回滚目录，再移入暂存文件；
// 备份包不含 config.json 时保留当前设置不动；fonts/ 与现有字体合并覆盖同名。
// 任一步失败都恢复原文件。数据文件替换完成后写 .complete 标记，成功后删除
// 回滚目录与暂存目录；清理失败降级为 warning，下次启动重试。
func replaceWithStaging(dataDir, staging string) error {
	rollbackDir, err := os.MkdirTemp(dataDir, ".import-rollback-*")
	if err != nil {
		return fmt.Errorf("创建回滚目录失败：%w", err)
	}
	aside := []string{}
	asideFonts := []string{}
	movedIn := []string{}
	movedFonts := []string{}
	restore := func() {
		for i := len(movedFonts) - 1; i >= 0; i-- {
			os.Remove(filepath.Join(dataDir, FontsDirName, filepath.FromSlash(movedFonts[i])))
		}
		for i := len(asideFonts) - 1; i >= 0; i-- {
			rel := filepath.FromSlash(asideFonts[i])
			dst := filepath.Join(dataDir, FontsDirName, rel)
			_ = os.MkdirAll(filepath.Dir(dst), 0o755)
			_ = renameFile(filepath.Join(rollbackDir, FontsDirName, rel), dst)
		}
		for i := len(aside) - 1; i >= 0; i-- {
			name := aside[i]
			_ = renameFile(filepath.Join(rollbackDir, name), filepath.Join(dataDir, name))
		}
		_ = removeAll(rollbackDir)
	}

	stagedFonts, err := listStagedFonts(staging)
	if err != nil {
		_ = removeAll(rollbackDir)
		return err
	}

	// 只有备份包提供 config.json 时才替换当前设置；否则保留当前设置。
	names := []string{store.DBFileName, store.DBFileName + "-wal", store.DBFileName + "-shm"}
	if fileExists(filepath.Join(staging, config.FileName)) {
		names = append(names, config.FileName)
	}
	for _, name := range names {
		src := filepath.Join(dataDir, name)
		if _, err := os.Stat(src); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			restore()
			return err
		}
		if err := renameFile(src, filepath.Join(rollbackDir, name)); err != nil {
			restore()
			return fmt.Errorf("暂存当前文件 %s 失败：%w", name, err)
		}
		aside = append(aside, name)
	}

	for _, name := range []string{store.DBFileName, config.FileName} {
		src := filepath.Join(staging, name)
		if _, err := os.Stat(src); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			removeMovedIn(dataDir, movedIn)
			restore()
			return err
		}
		if err := renameFile(src, filepath.Join(dataDir, name)); err != nil {
			removeMovedIn(dataDir, movedIn)
			restore()
			return fmt.Errorf("应用暂存文件 %s 失败：%w", name, err)
		}
		movedIn = append(movedIn, name)
	}

	for _, rel := range stagedFonts {
		src := filepath.Join(staging, FontsDirName, rel)
		dst := filepath.Join(dataDir, FontsDirName, rel)
		if info, err := os.Stat(dst); err == nil {
			if !info.Mode().IsRegular() {
				removeMovedIn(dataDir, movedIn)
				restore()
				return fmt.Errorf("字体目标 %s 不是普通文件", dst)
			}
			rollback := filepath.Join(rollbackDir, FontsDirName, rel)
			if err := os.MkdirAll(filepath.Dir(rollback), 0o755); err != nil {
				removeMovedIn(dataDir, movedIn)
				restore()
				return err
			}
			if err := renameFile(dst, rollback); err != nil {
				removeMovedIn(dataDir, movedIn)
				restore()
				return fmt.Errorf("暂存当前字体 %s 失败：%w", rel, err)
			}
			asideFonts = append(asideFonts, rel)
		} else if !errors.Is(err, os.ErrNotExist) {
			removeMovedIn(dataDir, movedIn)
			restore()
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			removeMovedIn(dataDir, movedIn)
			restore()
			return err
		}
		if err := renameFile(src, dst); err != nil {
			removeMovedIn(dataDir, movedIn)
			restore()
			return fmt.Errorf("应用暂存字体 %s 失败：%w", rel, err)
		}
		movedFonts = append(movedFonts, rel)
	}

	// 数据文件替换完成：写下完成标记，供崩溃后下次启动识别残留。
	if err := os.WriteFile(filepath.Join(staging, StagingCompleteMarker), []byte("complete\n"), 0o600); err != nil {
		slog.Warn("写入导入完成标记失败", "path", staging, "error", err)
	}
	if err := removeAll(rollbackDir); err != nil {
		slog.Warn("清理导入回滚目录失败，将在下次启动重试", "path", rollbackDir, "error", err)
	}
	if err := removeAll(staging); err != nil {
		slog.Warn("清理导入暂存目录失败，将在下次启动重试", "path", staging, "error", err)
	}
	return nil
}

// listStagedFonts 列出暂存 fonts/ 下的全部普通文件（相对路径）。
func listStagedFonts(staging string) ([]string, error) {
	root := filepath.Join(staging, FontsDirName)
	var files []string
	err := filepath.WalkDir(root, func(p string, entry os.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		files = append(files, rel)
		return nil
	})
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取暂存字体失败：%w", err)
	}
	return files, nil
}

// removeMovedIn 删除已移入数据目录的暂存文件（回滚用）。
func removeMovedIn(dataDir string, names []string) {
	for _, name := range names {
		os.Remove(filepath.Join(dataDir, name))
	}
}
