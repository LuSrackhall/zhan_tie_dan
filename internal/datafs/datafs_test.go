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
	"github.com/LuSrackhall/zhan_tie_dan/internal/version"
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
	originalVersion := version.Version
	version.Version = "v0.7.1-test"
	t.Cleanup(func() { version.Version = originalVersion })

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
	if manifest.AppVersion != "v0.7.1-test" {
		t.Fatalf("manifest.app_version = %q, want v0.7.1-test", manifest.AppVersion)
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

// TestStageImportAcceptsLegacyV0712MDNSConfig 锁定向后兼容：v0.7.12 导出的
// 备份包（config.json 含 http.mdns: true）在 v0.7.14 移除 mDNS 后仍可导入。
func TestStageImportAcceptsLegacyV0712MDNSConfig(t *testing.T) {
	dataDir := t.TempDir()
	zipPath := filepath.Join(t.TempDir(), "legacy-mdns-backup.zip")
	writeTestZip(t, zipPath, []zipEntry{
		{name: ManifestFileName, data: manifestBytes(t, BackupFormat, store.SchemaVersion())},
		{name: store.DBFileName, data: testDBBytes(t, "v0.7.12 旧配置备份数据单")},
		{name: config.FileName, data: []byte(`{
  "//": "http.port：本机 HTTP 服务端口（桌面界面、API 与手机入口共用），修改后重启应用生效；http.mdns：是否用 mDNS 主机名（zhan-tie-dan.local）生成手机入口地址，默认 false，每个工作目录独立；print.template：当前模板；print.color：预印墨色（#RRGGBB，默认 #3F7F6E）。",
  "http": {"port": 6680, "mdns": true},
  "print": {"template": "simple-a4-hw", "color": "#3F7F6E"}
}`)},
	})
	if err := StageImport(dataDir, zipPath); err != nil {
		t.Fatalf("含 http.mdns:true 的 v0.7.12 备份应可导入：%v", err)
	}
	if !PendingImport(dataDir) {
		t.Fatal("PendingImport = false, want true")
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

// TestApplyPendingImportPreservesCurrentConfigWhenBackupLacksConfig 验证 F-3：
// 备份包不含 config.json 时，导入不得移动或删除当前设置。
func TestApplyPendingImportPreservesCurrentConfigWhenBackupLacksConfig(t *testing.T) {
	dataDir := t.TempDir()
	oldStore := openTestStore(t, dataDir)
	addTestSlip(t, oldStore, "保留设置旧单")
	if err := oldStore.Close(); err != nil {
		t.Fatal(err)
	}
	configBefore := []byte(`{"http":{"port":6680},"print":{"template":"standard-a4-rb","color":"#112233","labels":{"standard-a4-rb":{"summary":"自定义摘要"}}}}`)
	if err := os.WriteFile(filepath.Join(dataDir, config.FileName), configBefore, 0o600); err != nil {
		t.Fatal(err)
	}

	newDB := testDBBytes(t, "无配置导入新单")
	zipPath := filepath.Join(t.TempDir(), "no-config.zip")
	writeTestZip(t, zipPath, []zipEntry{
		{name: ManifestFileName, data: manifestBytes(t, BackupFormat, store.SchemaVersion())},
		{name: store.DBFileName, data: newDB},
	})
	if err := StageImport(dataDir, zipPath); err != nil {
		t.Fatalf("StageImport: %v", err)
	}
	applied, err := ApplyPendingImport(dataDir, time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ApplyPendingImport: %v", err)
	}
	if !applied {
		t.Fatal("applied = false")
	}
	configAfter, err := os.ReadFile(filepath.Join(dataDir, config.FileName))
	if err != nil {
		t.Fatalf("读取导入后 config.json：%v", err)
	}
	if !bytes.Equal(configAfter, configBefore) {
		t.Fatalf("无 config 备份导入后当前设置被改动：\nbefore=%s\nafter=%s", configBefore, configAfter)
	}
	reopened, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("打开替换后的库: %v", err)
	}
	defer reopened.Close()
	list, err := reopened.ListSlips(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Summary != "无配置导入新单" {
		t.Fatalf("替换后数据 = %+v", list)
	}
}

// TestApplyPendingImportCleansResidueWhenStagingLacksDB 验证 F-4：
// 数据文件已替换但清理未完成（崩溃/删除失败）时，下次启动按完成残留清理，
// 不因缺少暂存数据库而启动失败。
func TestApplyPendingImportCleansResidueWhenStagingLacksDB(t *testing.T) {
	for _, tt := range []struct {
		name        string
		writeMarker bool
	}{
		{name: "完成标记存在", writeMarker: true},
		{name: "数据目录已有可用数据库", writeMarker: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dataDir := t.TempDir()
			st := openTestStore(t, dataDir)
			addTestSlip(t, st, "残留清理数据单")
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}
			staging := filepath.Join(dataDir, StagingDirName)
			if err := os.MkdirAll(staging, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(staging, ManifestFileName), manifestBytes(t, BackupFormat, store.SchemaVersion()), 0o600); err != nil {
				t.Fatal(err)
			}
			if tt.writeMarker {
				if err := os.WriteFile(filepath.Join(staging, StagingCompleteMarker), []byte("complete\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			applied, err := ApplyPendingImport(dataDir, time.Now())
			if err != nil {
				t.Fatalf("ApplyPendingImport: %v", err)
			}
			if applied {
				t.Fatal("applied = true, want false（残留不应重复应用）")
			}
			if _, err := os.Stat(staging); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("暂存残留应被清理，stat err = %v", err)
			}
		})
	}
}

// TestApplyPendingImportManifestDeleteFailureRetriesNextStart 验证 F-4：
// 删除 manifest 失败时 os.RemoveAll 降级为 warning，本次导入仍成功；
// 下次启动按完成残留重试清理。
func TestApplyPendingImportManifestDeleteFailureRetriesNextStart(t *testing.T) {
	dataDir := t.TempDir()
	oldStore := openTestStore(t, dataDir)
	addTestSlip(t, oldStore, "清理失败旧单")
	if err := oldStore.Close(); err != nil {
		t.Fatal(err)
	}
	writeTestConfig(t, dataDir, template.SimpleA4HW)

	src := t.TempDir()
	newStore := openTestStore(t, src)
	addTestSlip(t, newStore, "清理失败新单")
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

	staging := filepath.Join(dataDir, StagingDirName)
	origRemoveAll := removeAll
	removeAll = func(path string) error {
		if path == staging {
			// 模拟完成标记已删除、manifest 删除失败：仅剩 manifest 残留。
			_ = os.Remove(filepath.Join(staging, StagingCompleteMarker))
			return errors.New("injected remove failure")
		}
		return origRemoveAll(path)
	}
	t.Cleanup(func() { removeAll = origRemoveAll })

	applied, err := ApplyPendingImport(dataDir, time.Now())
	if err != nil {
		t.Fatalf("清理失败不应让导入失败：%v", err)
	}
	if !applied {
		t.Fatal("applied = false")
	}
	if _, err := os.Stat(filepath.Join(staging, ManifestFileName)); err != nil {
		t.Fatalf("清理失败后应保留 manifest 残留供下次清理：%v", err)
	}

	removeAll = origRemoveAll
	applied, err = ApplyPendingImport(dataDir, time.Now())
	if err != nil {
		t.Fatalf("下次启动清理: %v", err)
	}
	if applied {
		t.Fatal("第二次启动不应重复应用导入")
	}
	if _, err := os.Stat(staging); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("暂存残留应被清理，stat err = %v", err)
	}
	reopened, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("打开替换后的库: %v", err)
	}
	defer reopened.Close()
	list, err := reopened.ListSlips(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Summary != "清理失败新单" {
		t.Fatalf("替换后数据 = %+v", list)
	}
}

// TestPrepareBackupIncludesFonts 验证 O-2：导出备份包含 fonts/ 与 manifest.font_count。
func TestPrepareBackupIncludesFonts(t *testing.T) {
	dataDir := t.TempDir()
	st := openTestStore(t, dataDir)
	addTestSlip(t, st, "字体备份数据单")
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	writeTestConfig(t, dataDir, template.SimpleA4HW)
	if err := os.MkdirAll(filepath.Join(dataDir, FontsDirName, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, FontsDirName, "custom.ttf"), []byte("font-one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, FontsDirName, "sub", "extra.otf"), []byte("font-two"), 0o600); err != nil {
		t.Fatal(err)
	}

	b, err := PrepareBackup(BackupOptions{DataDir: dataDir, Now: time.Now()})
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
		t.Fatal(err)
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
	if got := names[FontsDirName+"/custom.ttf"]; string(got) != "font-one" {
		t.Fatalf("备份缺少字体 custom.ttf：%q", got)
	}
	if got := names[FontsDirName+"/sub/extra.otf"]; string(got) != "font-two" {
		t.Fatalf("备份缺少字体 sub/extra.otf：%q", got)
	}
	var manifest Manifest
	if err := json.Unmarshal(names[ManifestFileName], &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.FontCount != 2 {
		t.Fatalf("manifest.font_count = %d, want 2", manifest.FontCount)
	}
}

// TestApplyPendingImportRestoresFonts 验证 O-2：导入把备份内 fonts/ 合并到
// 当前字体目录并覆盖同名文件，未涉及的现有字体保留。
func TestApplyPendingImportRestoresFonts(t *testing.T) {
	src := t.TempDir()
	newStore := openTestStore(t, src)
	addTestSlip(t, newStore, "字体导入新单")
	if err := newStore.Close(); err != nil {
		t.Fatal(err)
	}
	writeTestConfig(t, src, template.SimpleA4HW)
	if err := os.MkdirAll(filepath.Join(src, FontsDirName, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, FontsDirName, "custom.ttf"), []byte("new-font"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, FontsDirName, "sub", "new.otf"), []byte("new-sub-font"), 0o600); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(t.TempDir(), "fonts.zip")
	if err := WriteBackupFile(BackupOptions{DataDir: src, Now: time.Now()}, zipPath); err != nil {
		t.Fatal(err)
	}

	dataDir := t.TempDir()
	oldStore := openTestStore(t, dataDir)
	addTestSlip(t, oldStore, "字体导入旧单")
	if err := oldStore.Close(); err != nil {
		t.Fatal(err)
	}
	writeTestConfig(t, dataDir, template.SimpleA4HW)
	if err := os.MkdirAll(filepath.Join(dataDir, FontsDirName), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, FontsDirName, "custom.ttf"), []byte("old-font"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, FontsDirName, "existing.ttf"), []byte("keep-font"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := StageImport(dataDir, zipPath); err != nil {
		t.Fatalf("StageImport: %v", err)
	}
	if _, err := ApplyPendingImport(dataDir, time.Now()); err != nil {
		t.Fatalf("ApplyPendingImport: %v", err)
	}

	assertFileContent := func(rel, want string) {
		t.Helper()
		got, err := os.ReadFile(filepath.Join(dataDir, FontsDirName, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("读取字体 %s：%v", rel, err)
		}
		if string(got) != want {
			t.Fatalf("字体 %s = %q, want %q", rel, got, want)
		}
	}
	assertFileContent("custom.ttf", "new-font")
	assertFileContent("existing.ttf", "keep-font")
	assertFileContent("sub/new.otf", "new-sub-font")
	reopened, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("打开替换后的库: %v", err)
	}
	defer reopened.Close()
	list, err := reopened.ListSlips(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Summary != "字体导入新单" {
		t.Fatalf("替换后数据 = %+v", list)
	}
}

// TestStageImportRejectsUnsafeFontEntries 验证 fonts/ 条目同样受路径与重复校验。
func TestStageImportRejectsUnsafeFontEntries(t *testing.T) {
	validDB := testDBBytes(t, "字体条目校验单")
	tests := []struct {
		name    string
		entries []zipEntry
	}{
		{
			name: "font path traversal",
			entries: []zipEntry{
				{name: ManifestFileName, data: manifestBytes(t, BackupFormat, store.SchemaVersion())},
				{name: store.DBFileName, data: validDB},
				{name: "fonts/../evil.ttf", data: []byte("x")},
			},
		},
		{
			name: "font duplicate after cleaning",
			entries: []zipEntry{
				{name: ManifestFileName, data: manifestBytes(t, BackupFormat, store.SchemaVersion())},
				{name: store.DBFileName, data: validDB},
				{name: "fonts/a.ttf", data: []byte("x")},
				{name: "fonts//a.ttf", data: []byte("y")},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dataDir := t.TempDir()
			zipPath := filepath.Join(t.TempDir(), "backup.zip")
			writeTestZip(t, zipPath, tt.entries)
			if err := StageImport(dataDir, zipPath); !errors.Is(err, ErrInvalidBackup) {
				t.Fatalf("StageImport err = %v, want ErrInvalidBackup", err)
			}
		})
	}
}
