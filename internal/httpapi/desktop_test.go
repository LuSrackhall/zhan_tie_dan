package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
)

// fakeDesktop 是 DesktopActions 的测试替身，记录收到的 PDF 与文件名。
type fakeDesktop struct {
	printPath string
	printErr  error
	printed   []byte
	printName string

	savePath  string
	saveSaved bool
	saveErr   error
	savedData []byte
	saveName  string

	backupSaved bool
	backupErr   error
	backupData  []byte
	backupName  string

	pickDirPath  string
	pickDirOK    bool
	pickDirErr   error
	pickDirTitle string

	pickImportPath string
	pickImportOK   bool
	pickImportErr  error

	canSave bool
}

func (f *fakeDesktop) PrintPDF(filename string, data []byte) (string, error) {
	f.printName, f.printed = filename, data
	return f.printPath, f.printErr
}

func (f *fakeDesktop) SavePDF(filename string, data []byte) (string, bool, error) {
	f.saveName, f.savedData = filename, data
	return f.savePath, f.saveSaved, f.saveErr
}

func (f *fakeDesktop) SaveBackup(filename string, data []byte) (bool, error) {
	f.backupName, f.backupData = filename, data
	return f.backupSaved, f.backupErr
}

func (f *fakeDesktop) PickDirectory(title string) (string, bool, error) {
	f.pickDirTitle = title
	return f.pickDirPath, f.pickDirOK, f.pickDirErr
}

func (f *fakeDesktop) PickImportFile() (string, bool, error) {
	return f.pickImportPath, f.pickImportOK, f.pickImportErr
}

func (f *fakeDesktop) CanSave() bool { return f.canSave }

func TestPrintSlip(t *testing.T) {
	fake := &fakeDesktop{printPath: "/tmp/print/PS-20261204-0001.pdf"}
	env := newTestEnv(t, func(o *Options) { o.Desktop = fake })
	sl := env.createSlip("购买办公用品", "张三", "desktop", loopbackAddr)

	rec := env.do(newAdminPost("/api/slips/"+sl.ID+"/print", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Opened bool   `json:"opened"`
		Path   string `json:"path"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Opened || body.Path != fake.printPath {
		t.Fatalf("body = %+v", body)
	}
	if fake.printName != sl.ID+".pdf" {
		t.Fatalf("filename = %q, want %q", fake.printName, sl.ID+".pdf")
	}
	if string(fake.printed) != "%PDF-1.7 stub" {
		t.Fatalf("pdf bytes = %q", fake.printed)
	}
	// 打印渲染的是与预览接口相同的库内数据。
	if env.pdf.last.Summary != "购买办公用品" || env.pdf.last.Handler != "张三" {
		t.Fatalf("render input = %+v", env.pdf.last)
	}
}

func TestPrintSlipLoopbackOnly(t *testing.T) {
	fake := &fakeDesktop{printPath: "/tmp/x.pdf"}
	env := newTestEnv(t, func(o *Options) { o.Desktop = fake })
	sl := env.createSlip("购买办公用品", "甲", "desktop", loopbackAddr)

	wantError(t, env.do(newRequest(http.MethodPost, "/api/slips/"+sl.ID+"/print", "", lanAddr)),
		http.StatusForbidden, "loopback_required")
	if fake.printed != nil {
		t.Fatal("desktop actions must not be invoked for LAN requests")
	}
}

func TestPrintSlipWithoutDesktop(t *testing.T) {
	env := newTestEnv(t)
	sl := env.createSlip("购买办公用品", "甲", "desktop", loopbackAddr)

	wantError(t, env.do(newAdminPost("/api/slips/"+sl.ID+"/print", loopbackAddr)),
		http.StatusServiceUnavailable, "desktop_unavailable")
}

func TestPrintSlipRenderFailure(t *testing.T) {
	env := newTestEnv(t, func(o *Options) { o.Desktop = &fakeDesktop{} })
	env.pdf.err = errors.New("canvas boom")
	sl := env.createSlip("购买办公用品", "甲", "desktop", loopbackAddr)

	wantError(t, env.do(newAdminPost("/api/slips/"+sl.ID+"/print", loopbackAddr)),
		http.StatusInternalServerError, "pdf_render_failed")
}

func TestPrintSlipOpenFailure(t *testing.T) {
	env := newTestEnv(t, func(o *Options) {
		o.Desktop = &fakeDesktop{printErr: errors.New("no viewer")}
	})
	sl := env.createSlip("购买办公用品", "甲", "desktop", loopbackAddr)

	wantError(t, env.do(newAdminPost("/api/slips/"+sl.ID+"/print", loopbackAddr)),
		http.StatusInternalServerError, "print_failed")
}

func TestPrintSlipRejectsFormContentType(t *testing.T) {
	env := newTestEnv(t, func(o *Options) { o.Desktop = &fakeDesktop{} })
	sl := env.createSlip("购买办公用品", "甲", "desktop", loopbackAddr)

	req := newRequest(http.MethodPost, "/api/slips/"+sl.ID+"/print", "summary=x", loopbackAddr)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	wantError(t, env.do(req), http.StatusUnsupportedMediaType, "json_required")
}

func TestPrintSlipNotFound(t *testing.T) {
	env := newTestEnv(t, func(o *Options) { o.Desktop = &fakeDesktop{} })

	wantError(t, env.do(newAdminPost("/api/slips/PS-20260101-9999/print", loopbackAddr)),
		http.StatusNotFound, "not_found")
}

func TestSaveSlip(t *testing.T) {
	fake := &fakeDesktop{savePath: "/Users/me/Desktop/PS-20261204-0001.pdf", saveSaved: true, canSave: true}
	env := newTestEnv(t, func(o *Options) { o.Desktop = fake })
	sl := env.createSlip("购买办公用品", "甲", "desktop", loopbackAddr)

	rec := env.do(newAdminPost("/api/slips/"+sl.ID+"/save", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Saved bool   `json:"saved"`
		Path  string `json:"path"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Saved || body.Path != fake.savePath {
		t.Fatalf("body = %+v", body)
	}
	if fake.saveName != sl.ID+".pdf" || string(fake.savedData) != "%PDF-1.7 stub" {
		t.Fatalf("save call = %q, %q", fake.saveName, fake.savedData)
	}
}

func TestSaveSlipCanceled(t *testing.T) {
	env := newTestEnv(t, func(o *Options) { o.Desktop = &fakeDesktop{canSave: true} })
	sl := env.createSlip("购买办公用品", "甲", "desktop", loopbackAddr)

	rec := env.do(newAdminPost("/api/slips/"+sl.ID+"/save", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Saved bool   `json:"saved"`
		Path  string `json:"path"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Saved || body.Path != "" {
		t.Fatalf("body = %+v, want saved=false", body)
	}
}

func TestSaveSlipUnavailable(t *testing.T) {
	env := newTestEnv(t, func(o *Options) { o.Desktop = &fakeDesktop{canSave: false} })
	sl := env.createSlip("购买办公用品", "甲", "desktop", loopbackAddr)

	wantError(t, env.do(newAdminPost("/api/slips/"+sl.ID+"/save", loopbackAddr)),
		http.StatusServiceUnavailable, "desktop_unavailable")
}

func TestSaveSlipLoopbackOnly(t *testing.T) {
	fake := &fakeDesktop{canSave: true, saveSaved: true}
	env := newTestEnv(t, func(o *Options) { o.Desktop = fake })
	sl := env.createSlip("购买办公用品", "甲", "desktop", loopbackAddr)

	wantError(t, env.do(newRequest(http.MethodPost, "/api/slips/"+sl.ID+"/save", "", lanAddr)),
		http.StatusForbidden, "loopback_required")
	if fake.savedData != nil {
		t.Fatal("desktop actions must not be invoked for LAN requests")
	}
}

func TestSaveSlipFailure(t *testing.T) {
	env := newTestEnv(t, func(o *Options) {
		o.Desktop = &fakeDesktop{canSave: true, saveErr: errors.New("disk full")}
	})
	sl := env.createSlip("购买办公用品", "甲", "desktop", loopbackAddr)

	wantError(t, env.do(newAdminPost("/api/slips/"+sl.ID+"/save", loopbackAddr)),
		http.StatusInternalServerError, "save_failed")
}
