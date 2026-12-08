package datafs

import (
	"archive/zip"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/store"
	"github.com/LuSrackhall/zhan_tie_dan/internal/version"

	_ "modernc.org/sqlite"
)

// BackupOptions 是生成备份的参数；DataDir 必须存在。
type BackupOptions struct {
	DataDir string
	// Template 是写入 manifest 的当前模板；空时尝试从 config.json 读取。
	Template string
	// Now 是备份时间；零值取当前时间。
	Now time.Time
}

// Backup 是已准备好的备份：数据库快照、配置副本与自定义字体已落在临时目录，
// WriteZip 负责输出 zip 并可由 HTTP 层在设置响应头后流式写出。
type Backup struct {
	dir          string
	snapshotPath string
	configPath   string
	fontsDir     string
	fontCount    int
	manifest     Manifest
	now          time.Time
}

// PrepareBackup 为 dataDir 生成一致性备份快照；调用方必须在使用后 Close。
func PrepareBackup(opts BackupOptions) (*Backup, error) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	tmpDir, err := os.MkdirTemp("", "zhan-tie-dan-backup-*")
	if err != nil {
		return nil, fmt.Errorf("创建备份临时目录失败：%w", err)
	}
	cleanup := func() { os.RemoveAll(tmpDir) }

	b := &Backup{dir: tmpDir, now: now}
	dbPath := filepath.Join(opts.DataDir, store.DBFileName)
	if _, err := os.Stat(dbPath); err == nil {
		b.snapshotPath = filepath.Join(tmpDir, store.DBFileName)
		if err := Snapshot(dbPath, b.snapshotPath); err != nil {
			cleanup()
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		cleanup()
		return nil, fmt.Errorf("读取数据库 %s：%w", dbPath, err)
	}

	configSrc := filepath.Join(opts.DataDir, config.FileName)
	if _, err := os.Stat(configSrc); err == nil {
		b.configPath = filepath.Join(tmpDir, config.FileName)
		if err := copyFile(configSrc, b.configPath); err != nil {
			cleanup()
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		cleanup()
		return nil, fmt.Errorf("读取配置文件 %s：%w", configSrc, err)
	}

	fontsSrc := filepath.Join(opts.DataDir, FontsDirName)
	if info, err := os.Stat(fontsSrc); err == nil {
		if !info.IsDir() {
			cleanup()
			return nil, fmt.Errorf("字体路径 %s 不是目录", fontsSrc)
		}
		b.fontsDir = filepath.Join(tmpDir, FontsDirName)
		n, err := copyTree(fontsSrc, b.fontsDir)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("复制自定义字体失败：%w", err)
		}
		b.fontCount = n
	} else if !errors.Is(err, os.ErrNotExist) {
		cleanup()
		return nil, fmt.Errorf("读取字体目录 %s：%w", fontsSrc, err)
	}

	slipCount := 0
	if b.snapshotPath != "" {
		n, err := countSlips(b.snapshotPath)
		if err != nil {
			cleanup()
			return nil, err
		}
		slipCount = n
	}
	tmpl := opts.Template
	if tmpl == "" {
		tmpl = readConfigTemplate(opts.DataDir)
	}
	b.manifest = Manifest{
		Format:           BackupFormat,
		AppSchemaVersion: store.SchemaVersion(),
		AppVersion:       version.Display(),
		ExportedAt:       now.UTC(),
		SlipCount:        slipCount,
		Template:         tmpl,
		FontCount:        b.fontCount,
	}
	return b, nil
}

// WriteZip 把备份写成 zip：manifest.json、zhan-tie-dan.db（如有）、
// config.json（如有）与 fonts/（自定义字体，如有）。
func (b *Backup) WriteZip(w io.Writer) error {
	zw := zip.NewWriter(w)
	manifestData, err := json.MarshalIndent(b.manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("编码备份清单失败：%w", err)
	}
	manifestData = append(manifestData, '\n')
	if err := writeZipBytes(zw, ManifestFileName, manifestData, b.now); err != nil {
		return err
	}
	if b.snapshotPath != "" {
		if err := writeZipFile(zw, store.DBFileName, b.snapshotPath, b.now); err != nil {
			return err
		}
	}
	if b.configPath != "" {
		if err := writeZipFile(zw, config.FileName, b.configPath, b.now); err != nil {
			return err
		}
	}
	if b.fontsDir != "" {
		if err := writeZipTree(zw, FontsDirName, b.fontsDir, b.now); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("完成备份 zip 失败：%w", err)
	}
	return nil
}

// Close 清理备份使用的临时目录。
func (b *Backup) Close() error {
	if b.dir == "" {
		return nil
	}
	err := os.RemoveAll(b.dir)
	b.dir = ""
	return err
}

// writeZipBytes 向 zip 写入一段内存数据。
func writeZipBytes(zw *zip.Writer, name string, data []byte, mod time.Time) error {
	header := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: mod}
	header.SetMode(0o600)
	w, err := zw.CreateHeader(header)
	if err != nil {
		return fmt.Errorf("创建 zip 条目 %s 失败：%w", name, err)
	}
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("写入 zip 条目 %s 失败：%w", name, err)
	}
	return nil
}

// writeZipFile 把磁盘文件写入 zip。
func writeZipFile(zw *zip.Writer, name, path string, mod time.Time) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("打开备份内容 %s：%w", path, err)
	}
	defer f.Close()
	header := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: mod}
	header.SetMode(0o600)
	w, err := zw.CreateHeader(header)
	if err != nil {
		return fmt.Errorf("创建 zip 条目 %s 失败：%w", name, err)
	}
	if _, err := io.Copy(w, f); err != nil {
		return fmt.Errorf("写入 zip 条目 %s 失败：%w", name, err)
	}
	return nil
}

// writeZipTree 把 srcDir 下的普通文件递归写入 zip，条目名以 prefix 开头。
func writeZipTree(zw *zip.Writer, prefix, srcDir string, mod time.Time) error {
	return filepath.WalkDir(srcDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("读取备份目录 %s：%w", srcDir, err)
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
		name := prefix + "/" + filepath.ToSlash(rel)
		return writeZipFile(zw, name, path, mod)
	})
}

// Snapshot 使用 VACUUM INTO 把 dbPath 的一致性快照写到 destPath。
// 目标文件必须不存在（不存在时创建）。
func Snapshot(dbPath, destPath string) error {
	if err := os.Remove(destPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("清理旧快照 %s：%w", destPath, err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return fmt.Errorf("打开数据库 %s：%w", dbPath, err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	// VACUUM INTO 的 filename 参数是表达式，可以安全使用占位符。
	if _, err := db.Exec("VACUUM INTO ?", destPath); err != nil {
		return fmt.Errorf("创建数据库快照 %s：%w", dbPath, err)
	}
	return nil
}

// countSlips 统计快照内的粘贴单总数。
func countSlips(dbPath string) (int, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return 0, fmt.Errorf("打开快照 %s：%w", dbPath, err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM slips").Scan(&n); err != nil {
		return 0, fmt.Errorf("统计快照单据数：%w", err)
	}
	return n, nil
}

// WriteBackupFile 把备份写入 destPath（必须不存在）。
func WriteBackupFile(opts BackupOptions, destPath string) error {
	b, err := PrepareBackup(opts)
	if err != nil {
		return err
	}
	defer b.Close()
	out, err := os.OpenFile(destPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("创建备份文件 %s：%w", destPath, err)
	}
	writeErr := b.WriteZip(out)
	closeErr := out.Close()
	if writeErr != nil {
		os.Remove(destPath)
		return writeErr
	}
	if closeErr != nil {
		os.Remove(destPath)
		return fmt.Errorf("关闭备份文件 %s：%w", destPath, closeErr)
	}
	return nil
}

// nextBackupPath 生成不冲突的导入前备份路径（按秒时间戳，冲突时加序号）。
func nextBackupPath(backupDir string, now time.Time) string {
	base := "pre-import-" + now.UTC().Format("20060102-150405")
	for i := 0; ; i++ {
		name := base + ".zip"
		if i > 0 {
			name = fmt.Sprintf("%s-%d.zip", base, i)
		}
		path := filepath.Join(backupDir, name)
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return path
		}
	}
}

// PruneAutoBackups 只保留最近 keep 个导入前自动备份，按修改时间清理更旧的。
func PruneAutoBackups(dataDir string, keep int) error {
	type autoBackup struct {
		name    string
		modTime time.Time
	}
	entries, err := os.ReadDir(BackupDir(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("读取备份目录失败：%w", err)
	}
	files := make([]autoBackup, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !isAutoBackupName(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		files = append(files, autoBackup{name: entry.Name(), modTime: info.ModTime()})
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].modTime.Equal(files[j].modTime) {
			return files[i].name < files[j].name
		}
		return files[i].modTime.Before(files[j].modTime)
	})
	if len(files) <= keep {
		return nil
	}
	var errs []error
	for _, item := range files[:len(files)-keep] {
		if err := os.Remove(filepath.Join(BackupDir(dataDir), item.name)); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
