package datafs

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/slip"
	"github.com/LuSrackhall/zhan_tie_dan/internal/store"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// openTestStore 打开 dir 下的数据库并登记清理。
func openTestStore(t *testing.T, dir string) *store.Store {
	t.Helper()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("store.Open(%s): %v", dir, err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// addTestSlip 写入一张合法粘贴单。
func addTestSlip(t *testing.T, st *store.Store, summary string) {
	t.Helper()
	amount := int64(123456)
	attachments := 1
	_, err := st.CreateSlip(context.Background(), slip.Draft{
		TemplateID:  template.SimpleA4HW,
		Summary:     summary,
		Handler:     "张三",
		Source:      slip.SourceDesktop,
		AmountCents: &amount,
		Attachments: &attachments,
		Extra:       map[string]string{template.FieldWitness: "李四"},
	})
	if err != nil {
		t.Fatalf("CreateSlip(%s): %v", summary, err)
	}
}

// writeTestConfig 在数据目录写一份合法 config.json。
func writeTestConfig(t *testing.T, dir, templateID string) {
	t.Helper()
	data := fmt.Sprintf(`{"http":{"port":6680},"print":{"template":%q,"color":"#3F7F6E"}}`, templateID)
	if err := os.WriteFile(filepath.Join(dir, config.FileName), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

type zipEntry struct {
	name string
	data []byte
}

// writeTestZip 生成指定条目的 zip。
func writeTestZip(t *testing.T, path string, entries []zipEntry) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, entry := range entries {
		w, err := zw.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// testDBBytes 契约一个包含一张粘贴单的数据库文件字节（已关库）。
func testDBBytes(t *testing.T, summary string) []byte {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	addTestSlip(t, st, summary)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, store.DBFileName))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// manifestBytes 生成合法 manifest.json。
func manifestBytes(t *testing.T, format string, schemaVersion int) []byte {
	t.Helper()
	data, err := json.Marshal(Manifest{
		Format:           format,
		AppSchemaVersion: schemaVersion,
		ExportedAt:       time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC),
		SlipCount:        1,
		Template:         template.SimpleA4HW,
	})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSnapshotConsistent(t *testing.T) {
	dataDir := t.TempDir()
	st := openTestStore(t, dataDir)
	addTestSlip(t, st, "快照一致性检查")

	dest := filepath.Join(t.TempDir(), "snapshot.db")
	if err := Snapshot(filepath.Join(dataDir, store.DBFileName), dest); err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	snap, err := store.OpenFile(dest)
	if err != nil {
		t.Fatalf("打开快照: %v", err)
	}
	defer snap.Close()
	list, err := snap.ListSlips(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Summary != "快照一致性检查" {
		t.Fatalf("快照数据不一致：%+v", list)
	}
}

func TestPrepareBackupZipStructure(t *testing.T) {
	dataDir := t.TempDir()
	st := openTestStore(t, dataDir)
	addTestSlip(t, st, "备份结构检查")
	writeTestConfig(t, dataDir, template.StandardA4RB)

	b, err := PrepareBackup(BackupOptions{DataDir: dataDir, Template: template.StandardA4RB, Now: time.Date(2026, 12, 8, 10, 30, 0, 0, time.UTC)})
	if err != nil {
		t.Fatalf("PrepareBackup: %v", err)
	}
	defer b.Close()
	var buf bytes.Buffer
	if err := b.WriteZip(&buf); err != nil {
		t.Fatalf("WriteZip: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	names := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		names[f.Name] = data
	}
	for _, want := range []string{ManifestFileName, store.DBFileName, config.FileName} {
		if _, ok := names[want]; !ok {
			t.Fatalf("备份缺少条目 %s（实际 %v）", want, mapKeys(names))
		}
	}
	var manifest Manifest
	if err := json.Unmarshal(names[ManifestFileName], &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Format != BackupFormat || manifest.AppSchemaVersion != store.SchemaVersion() ||
		manifest.SlipCount != 1 || manifest.Template != template.StandardA4RB {
		t.Fatalf("manifest = %+v", manifest)
	}
	if !manifest.ExportedAt.Equal(time.Date(2026, 12, 8, 10, 30, 0, 0, time.UTC)) {
		t.Fatalf("exported_at = %v", manifest.ExportedAt)
	}

	dbCopy := filepath.Join(t.TempDir(), "from-backup.db")
	if err := os.WriteFile(dbCopy, names[store.DBFileName], 0o600); err != nil {
		t.Fatal(err)
	}
	restored, err := store.OpenFile(dbCopy)
	if err != nil {
		t.Fatalf("打开备份内数据库: %v", err)
	}
	defer restored.Close()
	list, err := restored.ListSlips(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Summary != "备份结构检查" {
		t.Fatalf("备份内数据不一致：%+v", list)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
}

func mapKeys(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestStageImportValidation(t *testing.T) {
	validDB := testDBBytes(t, "导入校验数据单")
	tooNewDB := testDBBytes(t, "新版本数据单")
	tooNewPath := filepath.Join(t.TempDir(), "too-new.db")
	if err := os.WriteFile(tooNewPath, tooNewDB, 0o600); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", tooNewPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(fmt.Sprintf("PRAGMA user_version = %d", store.SchemaVersion()+1)); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	tooNewDB, err = os.ReadFile(tooNewPath)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		entries []zipEntry
		wantErr error
	}{
		{
			name:    "missing manifest",
			entries: []zipEntry{{name: store.DBFileName, data: validDB}},
			wantErr: ErrInvalidBackup,
		},
		{
			name:    "missing db",
			entries: []zipEntry{{name: ManifestFileName, data: manifestBytes(t, BackupFormat, store.SchemaVersion())}},
			wantErr: ErrInvalidBackup,
		},
		{
			name: "path traversal entry",
			entries: []zipEntry{
				{name: "../evil", data: []byte("x")},
				{name: ManifestFileName, data: manifestBytes(t, BackupFormat, store.SchemaVersion())},
				{name: store.DBFileName, data: validDB},
			},
			wantErr: ErrInvalidBackup,
		},
		{
			name: "bad format",
			entries: []zipEntry{
				{name: ManifestFileName, data: manifestBytes(t, "other-format", store.SchemaVersion())},
				{name: store.DBFileName, data: validDB},
			},
			wantErr: ErrInvalidBackup,
		},
		{
			name: "manifest too new",
			entries: []zipEntry{
				{name: ManifestFileName, data: manifestBytes(t, BackupFormat, store.SchemaVersion()+1)},
				{name: store.DBFileName, data: validDB},
			},
			wantErr: ErrBackupTooNew,
		},
		{
			name: "db corrupt",
			entries: []zipEntry{
				{name: ManifestFileName, data: manifestBytes(t, BackupFormat, store.SchemaVersion())},
				{name: store.DBFileName, data: []byte("not a sqlite database")},
			},
			wantErr: ErrInvalidBackup,
		},
		{
			name: "db too new",
			entries: []zipEntry{
				{name: ManifestFileName, data: manifestBytes(t, BackupFormat, store.SchemaVersion())},
				{name: store.DBFileName, data: tooNewDB},
			},
			wantErr: ErrBackupTooNew,
		},
		{
			name: "config invalid",
			entries: []zipEntry{
				{name: ManifestFileName, data: manifestBytes(t, BackupFormat, store.SchemaVersion())},
				{name: store.DBFileName, data: validDB},
				{name: config.FileName, data: []byte(`{"print":{"template":"no-such-template"}}`)},
			},
			wantErr: ErrInvalidBackup,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dataDir := t.TempDir()
			zipPath := filepath.Join(t.TempDir(), "backup.zip")
			writeTestZip(t, zipPath, tt.entries)
			err := StageImport(dataDir, zipPath)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("StageImport err = %v, want %v", err, tt.wantErr)
			}
			if PendingImport(dataDir) {
				t.Fatal("校验失败时不应留下导入暂存")
			}
		})
	}
}

func TestStageImportSuccessAndPending(t *testing.T) {
	src := t.TempDir()
	st := openTestStore(t, src)
	addTestSlip(t, st, "待导入数据单")
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	writeTestConfig(t, src, template.SimpleA4HW)
	zipPath := filepath.Join(t.TempDir(), "backup.zip")
	if err := WriteBackupFile(BackupOptions{DataDir: src, Now: time.Now()}, zipPath); err != nil {
		t.Fatal(err)
	}

	dataDir := t.TempDir()
	if err := StageImport(dataDir, zipPath); err != nil {
		t.Fatalf("StageImport: %v", err)
	}
	if !PendingImport(dataDir) {
		t.Fatal("PendingImport = false, want true")
	}
	for _, name := range []string{ManifestFileName, store.DBFileName, config.FileName} {
		if _, err := os.Stat(filepath.Join(dataDir, StagingDirName, name)); err != nil {
			t.Fatalf("暂存缺少 %s：%v", name, err)
		}
	}
	if err := StageImport(dataDir, zipPath); !errors.Is(err, ErrImportStaged) {
		t.Fatalf("二次 StageImport err = %v, want ErrImportStaged", err)
	}
}

func TestApplyPendingImportReplacesAndBacksUp(t *testing.T) {
	// 当前数据：旧单。
	dataDir := t.TempDir()
	oldStore := openTestStore(t, dataDir)
	addTestSlip(t, oldStore, "旧数据粘贴单")
	if err := oldStore.Close(); err != nil {
		t.Fatal(err)
	}
	writeTestConfig(t, dataDir, template.SimpleA4HW)

	// 待导入数据：新单。
	src := t.TempDir()
	newStore := openTestStore(t, src)
	addTestSlip(t, newStore, "新数据粘贴单")
	if err := newStore.Close(); err != nil {
		t.Fatal(err)
	}
	writeTestConfig(t, src, template.StandardA4RB)
	zipPath := filepath.Join(t.TempDir(), "new.zip")
	if err := WriteBackupFile(BackupOptions{DataDir: src, Template: template.StandardA4RB, Now: time.Now()}, zipPath); err != nil {
		t.Fatal(err)
	}
	if err := StageImport(dataDir, zipPath); err != nil {
		t.Fatalf("StageImport: %v", err)
	}

	applied, err := ApplyPendingImport(dataDir, time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ApplyPendingImport: %v", err)
	}
	if !applied {
		t.Fatal("applied = false")
	}
	if PendingImport(dataDir) {
		t.Fatal("暂存目录应已删除")
	}

	reopened, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("打开替换后的库: %v", err)
	}
	list, err := reopened.ListSlips(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Summary != "新数据粘贴单" {
		t.Fatalf("替换后数据 = %+v", list)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(BackupDir(dataDir))
	if err != nil {
		t.Fatal(err)
	}
	var backupNames []string
	for _, entry := range entries {
		if isAutoBackupName(entry.Name()) {
			backupNames = append(backupNames, entry.Name())
		}
	}
	if len(backupNames) != 1 {
		t.Fatalf("自动备份数量 = %d（%v），want 1", len(backupNames), backupNames)
	}

	// 备份 zip 内应是替换前的旧单。
	zr, err := zip.OpenReader(filepath.Join(BackupDir(dataDir), backupNames[0]))
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var dbData []byte
	for _, f := range zr.File {
		if f.Name != store.DBFileName {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		dbData, err = io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	if dbData == nil {
		t.Fatal("备份缺少数据库")
	}
	backupDB := filepath.Join(t.TempDir(), "old.db")
	if err := os.WriteFile(backupDB, dbData, 0o600); err != nil {
		t.Fatal(err)
	}
	oldCopy, err := store.OpenFile(backupDB)
	if err != nil {
		t.Fatal(err)
	}
	defer oldCopy.Close()
	oldList, err := oldCopy.ListSlips(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(oldList) != 1 || oldList[0].Summary != "旧数据粘贴单" {
		t.Fatalf("导入前备份数据 = %+v", oldList)
	}
}

func TestApplyPendingImportRollsBackOnFailure(t *testing.T) {
	dataDir := t.TempDir()
	oldStore := openTestStore(t, dataDir)
	addTestSlip(t, oldStore, "回滚旧数据单")
	if err := oldStore.Close(); err != nil {
		t.Fatal(err)
	}
	writeTestConfig(t, dataDir, template.SimpleA4HW)

	src := t.TempDir()
	newStore := openTestStore(t, src)
	addTestSlip(t, newStore, "回滚新数据单")
	if err := newStore.Close(); err != nil {
		t.Fatal(err)
	}
	writeTestConfig(t, src, template.SimpleA4HW)
	zipPath := filepath.Join(t.TempDir(), "new.zip")
	if err := WriteBackupFile(BackupOptions{DataDir: src, Now: time.Now()}, zipPath); err != nil {
		t.Fatal(err)
	}
	if err := StageImport(dataDir, zipPath); err != nil {
		t.Fatal(err)
	}

	origRename := renameFile
	renameFile = func(oldPath, newPath string) error {
		if strings.HasSuffix(oldPath, filepath.Join(StagingDirName, config.FileName)) {
			return errors.New("injected rename failure")
		}
		return origRename(oldPath, newPath)
	}
	t.Cleanup(func() { renameFile = origRename })

	if _, err := ApplyPendingImport(dataDir, time.Now()); err == nil {
		t.Fatal("ApplyPendingImport should fail")
	}
	if !PendingImport(dataDir) {
		t.Fatal("失败回滚后应保留导入暂存")
	}
	reopened, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("回滚后打开原库: %v", err)
	}
	list, err := reopened.ListSlips(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Summary != "回滚旧数据单" {
		t.Fatalf("回滚后数据 = %+v", list)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPruneAutoBackupsKeepsNewestFive(t *testing.T) {
	dataDir := t.TempDir()
	backupDir := BackupDir(dataDir)
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 7; i++ {
		name := fmt.Sprintf("pre-import-2026120%d-000000.zip", i+1)
		path := filepath.Join(backupDir, name)
		if err := os.WriteFile(path, []byte("zip"), 0o600); err != nil {
			t.Fatal(err)
		}
		mod := base.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(backupDir, "unrelated.zip"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := PruneAutoBackups(dataDir, 5); err != nil {
		t.Fatalf("PruneAutoBackups: %v", err)
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatal(err)
	}
	var autos int
	for _, entry := range entries {
		if isAutoBackupName(entry.Name()) {
			autos++
		}
	}
	if autos != 5 {
		t.Fatalf("自动备份数量 = %d, want 5", autos)
	}
	if _, err := os.Stat(filepath.Join(backupDir, "pre-import-20261201-000000.zip")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("最旧的两个自动备份应被清理")
	}
	if _, err := os.Stat(filepath.Join(backupDir, "unrelated.zip")); err != nil {
		t.Fatal("无关文件不应被清理")
	}
}

func TestValidateChangeDir(t *testing.T) {
	// 空路径。
	if _, err := ValidateChangeDir("  "); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("空路径 err = %v", err)
	}
	// 普通文件不是目录。
	filePath := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(filePath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateChangeDir(filePath); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("文件路径 err = %v", err)
	}
	// 不存在的目录允许（新建）。
	if _, err := ValidateChangeDir(filepath.Join(t.TempDir(), "new", "data")); err != nil {
		t.Fatalf("新目录 err = %v", err)
	}
	// 已有同版本数据库允许。
	existing := t.TempDir()
	st := openTestStore(t, existing)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := ValidateChangeDir(existing)
	if err != nil {
		t.Fatalf("接管已有库 err = %v", err)
	}
	if got != existing {
		t.Fatalf("规范化路径 = %q, want %q", got, existing)
	}
	// 版本过高拒绝。
	tooNew := t.TempDir()
	st2 := openTestStore(t, tooNew)
	if err := st2.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(tooNew, store.DBFileName))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", store.SchemaVersion()+1)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := ValidateChangeDir(tooNew); !errors.Is(err, ErrDatabaseTooNew) {
		t.Fatalf("过高版本 err = %v", err)
	}
}

func TestValidateChangeDirRejectsReadOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 下不使用 chmod 模拟只读目录")
	}
	if os.Geteuid() == 0 {
		t.Skip("root 可写任意目录")
	}
	dir := t.TempDir()
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	// 已存在的只读目录。
	if _, err := ValidateChangeDir(dir); !errors.Is(err, ErrNotWritable) {
		t.Fatalf("只读目录 err = %v, want ErrNotWritable", err)
	}
	// 不存在的新目录：最近已存在父目录只读。
	if _, err := ValidateChangeDir(filepath.Join(dir, "new-data")); !errors.Is(err, ErrNotWritable) {
		t.Fatalf("只读父目录 err = %v, want ErrNotWritable", err)
	}
}

func TestValidateChangeDirRejectsInvalidConfig(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, config.FileName),
		[]byte(`{"print":{"template":"no-such-template"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateChangeDir(dir); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("非法配置 err = %v, want ErrInvalidConfig", err)
	}
	// 合法配置继续通过。
	valid := t.TempDir()
	writeTestConfig(t, valid, config.TemplateSimpleHW)
	if _, err := ValidateChangeDir(valid); err != nil {
		t.Fatalf("合法配置 err = %v", err)
	}
}

func TestValidateChangeDirRejectsCorruptDatabase(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, store.DBFileName),
		[]byte("this is not a sqlite database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateChangeDir(dir); !errors.Is(err, ErrInvalidDatabase) {
		t.Fatalf("损坏数据库 err = %v, want ErrInvalidDatabase", err)
	}
}

// TestStageImportAcceptsOldVersion 验证旧 schema 版本的备份可以导入
// （升级在下次打开数据库时由迁移链完成）。
func TestStageImportAcceptsOldVersion(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA user_version = 1"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	oldDB, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(t.TempDir(), "old.zip")
	writeTestZip(t, zipPath, []zipEntry{
		{name: ManifestFileName, data: manifestBytes(t, BackupFormat, 1)},
		{name: store.DBFileName, data: oldDB},
	})
	dataDir := t.TempDir()
	if err := StageImport(dataDir, zipPath); err != nil {
		t.Fatalf("旧版本备份应可导入：%v", err)
	}
	if !PendingImport(dataDir) {
		t.Fatal("旧版本备份导入后应有暂存")
	}
}
