package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/slip"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// newTestStore 在 t.TempDir 上打开临时库，测试结束自动关闭。
func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := OpenFile(filepath.Join(t.TempDir(), DBFileName))
	if err != nil {
		t.Fatalf("OpenFile: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return s
}

// setClock 固定 store 的时钟，返回*后续*拨动时钟的函数。
func setClock(s *Store, ts time.Time) func(time.Time) {
	s.now = func() time.Time { return ts }
	return func(next time.Time) { s.now = func() time.Time { return next } }
}

var testClock = time.Date(2026, 12, 4, 10, 30, 0, 0, time.FixedZone("CST", 8*3600))

// mustDraft 返回一张各字段都合法的草稿（simple-a4-hw 模板，摘要至少 6 个
// 有效字符），测试只改关心的字段。
func mustDraft(t *testing.T, summary string) slip.Draft {
	t.Helper()
	amount := int64(123456)
	attachments := 2
	return slip.Draft{
		TemplateID:  template.SimpleA4HW,
		Summary:     summary,
		Handler:     "张三",
		Source:      slip.SourceDesktop,
		AmountCents: &amount,
		Attachments: &attachments,
		Extra:       map[string]string{template.FieldWitness: "李四"},
	}
}

func TestCreateAndGetSlipRoundTrip(t *testing.T) {
	s := newTestStore(t)
	setClock(s, testClock)
	ctx := context.Background()

	amount := int64(123456)
	attachments := 3
	sl, err := s.CreateSlip(ctx, slip.Draft{
		TemplateID:  template.SimpleA4HW,
		Summary:     "  购买打印纸一批  ",
		Handler:     " 李四 ",
		Source:      "Desktop",
		AmountCents: &amount,
		Attachments: &attachments,
		Extra:       map[string]string{template.FieldWitness: " 王五 "},
	})
	if err != nil {
		t.Fatalf("CreateSlip: %v", err)
	}
	if sl.ID != "PS-20261204-0001" {
		t.Fatalf("ID = %q，期望 PS-20261204-0001", sl.ID)
	}
	if !slip.ValidID(sl.ID) {
		t.Fatalf("ID = %q 不符合 PS-YYYYMMDD-NNNN", sl.ID)
	}
	if sl.Summary != "购买打印纸一批" || sl.Handler != "李四" {
		t.Fatalf("Summary/Handler 未修剪空白：%q/%q", sl.Summary, sl.Handler)
	}
	if sl.TemplateID != template.SimpleA4HW || sl.Attachments == nil || *sl.Attachments != attachments {
		t.Fatalf("模板/附件数未落库：%+v", sl)
	}
	if sl.Extra[template.FieldWitness] != "王五" {
		t.Fatalf("专有字段未修剪或未落库：%v", sl.Extra)
	}
	if sl.Source != slip.SourceDesktop || sl.Status != slip.StatusActive {
		t.Fatalf("Source/Status = %q/%q，期望 desktop/active", sl.Source, sl.Status)
	}
	if !sl.CreatedAt.Equal(testClock) || !sl.UpdatedAt.Equal(testClock) {
		t.Fatalf("CreatedAt/UpdatedAt = %v/%v，期望 %v", sl.CreatedAt, sl.UpdatedAt, testClock)
	}
	if sl.VoidedAt != nil {
		t.Fatalf("VoidedAt = %v，期望 nil", sl.VoidedAt)
	}

	got, err := s.GetSlip(ctx, sl.ID)
	if err != nil {
		t.Fatalf("GetSlip: %v", err)
	}
	if got.ID != sl.ID || got.Summary != sl.Summary || got.Handler != sl.Handler ||
		got.Source != sl.Source || got.Status != sl.Status ||
		got.TemplateID != sl.TemplateID || !reflect.DeepEqual(got.Extra, sl.Extra) ||
		got.Attachments == nil || *got.Attachments != *sl.Attachments {
		t.Fatalf("GetSlip 往返不一致：%+v vs %+v", got, sl)
	}
	if !got.CreatedAt.Equal(testClock) || got.VoidedAt != nil {
		t.Fatalf("GetSlip 时间字段失衡：CreatedAt=%v VoidedAt=%v", got.CreatedAt, got.VoidedAt)
	}

	second, err := s.CreateSlip(ctx, mustDraft(t, "报销快递费一单"))
	if err != nil {
		t.Fatalf("CreateSlip 第二张: %v", err)
	}
	if second.ID != "PS-20261204-0002" {
		t.Fatalf("第二张 ID = %q，期望 PS-20261204-0002", second.ID)
	}
}

func TestCreateSlipValidation(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	cases := []struct {
		name string
		d    slip.Draft
		want error
	}{
		{"空摘要", mutate(mustDraft(t, "购买办公用品"), func(d *slip.Draft) { d.Summary = "" }), slip.ErrSummaryRequired},
		{"空经办人", mutate(mustDraft(t, "购买办公用品"), func(d *slip.Draft) { d.Handler = "" }), slip.ErrHandlerRequired},
		{"未知来源", mutate(mustDraft(t, "购买办公用品"), func(d *slip.Draft) { d.Source = "web" }), slip.ErrInvalidSource},
		{"未知模板", mutate(mustDraft(t, "购买办公用品"), func(d *slip.Draft) { d.TemplateID = "green-a4" }), slip.ErrInvalidTemplate},
		{"摘要过短", mutate(mustDraft(t, "购买办公用品"), func(d *slip.Draft) { d.Summary = "买纸" }), slip.ErrSummaryTooShort},
		{"缺金额", mutate(mustDraft(t, "购买办公用品"), func(d *slip.Draft) { d.AmountCents = nil }), slip.ErrInvalidAmount},
		{"缺附件数", mutate(mustDraft(t, "购买办公用品"), func(d *slip.Draft) { d.Attachments = nil }), slip.ErrAttachmentsRequired},
		{"缺证明人", mutate(mustDraft(t, "购买办公用品"), func(d *slip.Draft) { d.Extra = nil }), slip.ErrFieldRequired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := s.CreateSlip(ctx, tc.d); err == nil || !errorIs(err, tc.want) {
				t.Fatalf("CreateSlip = %v，期望 errors.Is %v", err, tc.want)
			}
		})
	}

	all, err := s.ListSlips(ctx, "")
	if err != nil {
		t.Fatalf("ListSlips: %v", err)
	}
	if len(all) != 0 {
		t.Fatalf("校验失败不应落库，实际 %d 张", len(all))
	}
}

// TestCreateSlipWithAmountAndDate 覆盖金额与日期的落库/回读：
// 金额以分存储，日期只保留年月日（输入里的时分秒被截断）。
func TestCreateSlipWithAmountAndDate(t *testing.T) {
	s := newTestStore(t)
	setClock(s, testClock)
	ctx := context.Background()

	amount := int64(123456) // 1234.56 元
	attachments := 4
	slipDate := time.Date(2026, 12, 3, 15, 4, 5, 0, time.Local)
	sl, err := s.CreateSlip(ctx, slip.Draft{
		TemplateID:  template.SimpleA4HW,
		Summary:     "购买办公用品",
		Handler:     "张三",
		Source:      slip.SourceDesktop,
		AmountCents: &amount,
		SlipDate:    &slipDate,
		Attachments: &attachments,
		Extra:       map[string]string{template.FieldWitness: "李四"},
	})
	if err != nil {
		t.Fatalf("CreateSlip: %v", err)
	}
	if sl.AmountCents == nil || *sl.AmountCents != amount {
		t.Fatalf("AmountCents = %v，期望 %d", sl.AmountCents, amount)
	}
	if sl.SlipDate == nil || sl.SlipDate.Format("2006-01-02") != "2026-12-03" {
		t.Fatalf("SlipDate = %v，期望 2026-12-03（仅日期）", sl.SlipDate)
	}

	got, err := s.GetSlip(ctx, sl.ID)
	if err != nil {
		t.Fatalf("GetSlip: %v", err)
	}
	if got.AmountCents == nil || *got.AmountCents != amount {
		t.Fatalf("回读 AmountCents = %v，期望 %d", got.AmountCents, amount)
	}
	if got.SlipDate == nil || got.SlipDate.Format("2006-01-02") != "2026-12-03" {
		t.Fatalf("回读 SlipDate = %v，期望 2026-12-03", got.SlipDate)
	}
	if got.SlipDate.Location() != time.UTC || got.SlipDate.Hour() != 0 {
		t.Fatalf("回读 SlipDate 应为 UTC 零时，实际 %v", got.SlipDate)
	}

	listed, err := s.ListSlips(ctx, "")
	if err != nil || len(listed) != 1 {
		t.Fatalf("ListSlips = %v, %v", listed, err)
	}
	if listed[0].AmountCents == nil || *listed[0].AmountCents != amount {
		t.Fatalf("列表 AmountCents = %v，期望 %d", listed[0].AmountCents, amount)
	}
}

// TestCreateSlipDefaults 覆盖缺省行为：日期取服务器当天；模板、附件数与
// 专有字段按草稿原样落库并能回读。
func TestCreateSlipDefaults(t *testing.T) {
	s := newTestStore(t)
	setClock(s, testClock)
	ctx := context.Background()

	sl, err := s.CreateSlip(ctx, mustDraft(t, "缺省字段检查"))
	if err != nil {
		t.Fatalf("CreateSlip: %v", err)
	}
	if sl.SlipDate == nil || sl.SlipDate.Format("2006-01-02") != testClock.Format("2006-01-02") {
		t.Fatalf("缺省 SlipDate = %v，期望服务器当天 %s", sl.SlipDate, testClock.Format("2006-01-02"))
	}
	if sl.AmountCents == nil || *sl.AmountCents != 123456 {
		t.Fatalf("AmountCents = %v，期望 123456", sl.AmountCents)
	}
	if sl.Attachments == nil || *sl.Attachments != 2 {
		t.Fatalf("Attachments = %v，期望 2", sl.Attachments)
	}
	if sl.TemplateID != template.SimpleA4HW {
		t.Fatalf("TemplateID = %q，期望 %q", sl.TemplateID, template.SimpleA4HW)
	}
	if got := sl.Extra[template.FieldWitness]; got != "李四" {
		t.Fatalf("Extra = %v，期望 witness=李四", sl.Extra)
	}

	got, err := s.GetSlip(ctx, sl.ID)
	if err != nil {
		t.Fatalf("GetSlip: %v", err)
	}
	if got.SlipDate == nil || got.SlipDate.Format("2006-01-02") != testClock.Format("2006-01-02") {
		t.Fatalf("回读缺省 SlipDate = %v", got.SlipDate)
	}
	if got.AmountCents == nil || *got.AmountCents != 123456 {
		t.Fatalf("回读 AmountCents = %v，期望 123456", got.AmountCents)
	}
	if got.Attachments == nil || *got.Attachments != 2 {
		t.Fatalf("回读 Attachments = %v，期望 2", got.Attachments)
	}
	if got.TemplateID != template.SimpleA4HW {
		t.Fatalf("回读 TemplateID = %q，期望 %q", got.TemplateID, template.SimpleA4HW)
	}
	if got.Extra[template.FieldWitness] != "李四" || len(got.Extra) != 1 {
		t.Fatalf("回读 Extra = %v，期望仅 witness=李四", got.Extra)
	}
}

// TestExtraJSONRoundTrip 覆盖 extra 列的 JSON 往返：建单路径丢弃模板未声明的
// key（不落库），读路径原样保留库里已有的未知 key（向前兼容），空 map 存为
// "{}" 并读回空 map（永不为 nil），专有字段值保持原样不做修剪以外的加工。
func TestExtraJSONRoundTrip(t *testing.T) {
	s := newTestStore(t)
	setClock(s, testClock)
	ctx := context.Background()

	// 建单路径：模板未声明的 key 被丢弃，库里只剩 witness。
	withUnknown := mustDraft(t, "往返测试第一张")
	withUnknown.Extra = map[string]string{
		template.FieldWitness: "李四",
		"future_field":        "未来字段的值",
		"nested":              `{"a":[1,2]}`,
	}
	created, err := s.CreateSlip(ctx, withUnknown)
	if err != nil {
		t.Fatalf("CreateSlip(未知 key): %v", err)
	}
	wantCreated := map[string]string{template.FieldWitness: "李四"}
	if !reflect.DeepEqual(created.Extra, wantCreated) {
		t.Fatalf("CreateSlip 返回的 Extra = %v，期望只保留已声明的 %v", created.Extra, wantCreated)
	}
	got, err := s.GetSlip(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetSlip(未知 key): %v", err)
	}
	if !reflect.DeepEqual(got.Extra, wantCreated) {
		t.Fatalf("extra 往返不一致：%v vs %v", got.Extra, wantCreated)
	}

	// 原始列文本确实是 JSON 对象，且不含未声明的 key。
	var raw string
	if err := s.db.QueryRow(`SELECT extra FROM slips WHERE id = ?`, created.ID).Scan(&raw); err != nil {
		t.Fatalf("读取 extra 列: %v", err)
	}
	if strings.Contains(raw, `"future_field"`) || strings.Contains(raw, `"nested"`) {
		t.Fatalf("extra 列不应含未声明的 key：%s", raw)
	}

	// 读路径：库里已有的未知 key（如旧版本写入）原样读出，不被过滤。
	stored := `{"witness":"李四","future_field":"未来字段的值","nested":"{\"a\":[1,2]}"}`
	if _, err := s.db.Exec(`UPDATE slips SET extra = ? WHERE id = ?`, stored, created.ID); err != nil {
		t.Fatalf("写入含未知 key 的 extra: %v", err)
	}
	wantStored := map[string]string{
		template.FieldWitness: "李四",
		"future_field":        "未来字段的值",
		"nested":              `{"a":[1,2]}`,
	}
	got, err = s.GetSlip(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetSlip(库内未知 key): %v", err)
	}
	if !reflect.DeepEqual(got.Extra, wantStored) {
		t.Fatalf("读路径应保留库内未知 key：%v vs %v", got.Extra, wantStored)
	}

	// 空 extra（standard-a4-rb 没有专有字段）：列文本 "{}"，读回非 nil 空 map。
	empty := mustDraft(t, "往返测试第二张")
	empty.TemplateID = template.StandardA4RB
	empty.Extra = nil
	createdEmpty, err := s.CreateSlip(ctx, empty)
	if err != nil {
		t.Fatalf("CreateSlip(空 extra): %v", err)
	}
	if err := s.db.QueryRow(`SELECT extra FROM slips WHERE id = ?`, createdEmpty.ID).Scan(&raw); err != nil {
		t.Fatalf("读取空 extra 列: %v", err)
	}
	if raw != "{}" {
		t.Fatalf("空 extra 列 = %q，期望 {}", raw)
	}
	gotEmpty, err := s.GetSlip(ctx, createdEmpty.ID)
	if err != nil {
		t.Fatalf("GetSlip(空 extra): %v", err)
	}
	if gotEmpty.Extra == nil || len(gotEmpty.Extra) != 0 {
		t.Fatalf("空 extra 回读 = %v，期望非 nil 空 map", gotEmpty.Extra)
	}

	// 列表接口同样带回模板与专有字段（含读路径保留的未知 key）。
	listed, err := s.ListSlips(ctx, "")
	if err != nil || len(listed) != 2 {
		t.Fatalf("ListSlips = %v, %v", listed, err)
	}
	byID := map[string]slip.Slip{listed[0].ID: listed[0], listed[1].ID: listed[1]}
	if !reflect.DeepEqual(byID[created.ID].Extra, wantStored) {
		t.Fatalf("列表 extra 不一致：%v", byID[created.ID].Extra)
	}
	if byID[createdEmpty.ID].TemplateID != template.StandardA4RB {
		t.Fatalf("列表 TemplateID = %q，期望 %q", byID[createdEmpty.ID].TemplateID, template.StandardA4RB)
	}
}

// TestCreateSlipDropsExtraNotDeclaredByTemplate 建单只落库该模板声明的专有
// 字段：手机页按旧模板提交（桌面已切到 standard-a4-rb）时，多余的 witness
// 不写入 extra；simple-a4-hw 下的未知 key 同样被丢弃。
func TestCreateSlipDropsExtraNotDeclaredByTemplate(t *testing.T) {
	s := newTestStore(t)
	setClock(s, testClock)
	ctx := context.Background()

	scan := mustDraft(t, "切模板后提交的第一张")
	scan.TemplateID = template.StandardA4RB
	scan.Extra = map[string]string{template.FieldWitness: "李四", "future_field": "x"}
	createdScan, err := s.CreateSlip(ctx, scan)
	if err != nil {
		t.Fatalf("CreateSlip(standard-a4-rb): %v", err)
	}
	if len(createdScan.Extra) != 0 {
		t.Fatalf("standard-a4-rb 的 Extra = %v，期望空", createdScan.Extra)
	}
	gotScan, err := s.GetSlip(ctx, createdScan.ID)
	if err != nil {
		t.Fatalf("GetSlip(standard-a4-rb): %v", err)
	}
	if gotScan.Extra == nil || len(gotScan.Extra) != 0 {
		t.Fatalf("standard-a4-rb 回读 Extra = %v，期望非 nil 空 map", gotScan.Extra)
	}
	var raw string
	if err := s.db.QueryRow(`SELECT extra FROM slips WHERE id = ?`, createdScan.ID).Scan(&raw); err != nil {
		t.Fatalf("读取 extra 列: %v", err)
	}
	if raw != "{}" {
		t.Fatalf("standard-a4-rb 的 extra 列 = %q，期望 {}", raw)
	}

	photo := mustDraft(t, "带未知 key 的第二张")
	photo.Extra = map[string]string{template.FieldWitness: "李四", "future_field": "x"}
	createdPhoto, err := s.CreateSlip(ctx, photo)
	if err != nil {
		t.Fatalf("CreateSlip(simple-a4-hw): %v", err)
	}
	gotPhoto, err := s.GetSlip(ctx, createdPhoto.ID)
	if err != nil {
		t.Fatalf("GetSlip(simple-a4-hw): %v", err)
	}
	if !reflect.DeepEqual(gotPhoto.Extra, map[string]string{template.FieldWitness: "李四"}) {
		t.Fatalf("simple-a4-hw 回读 Extra = %v，期望仅 witness=李四", gotPhoto.Extra)
	}
}

// TestCreateSlipRejectsUnknownExtraShape 确认 extra 列只接受字符串字典：
// 库里出现非法 JSON 时读取报错而不是静默丢弃数据。
func TestCreateSlipRejectsUnknownExtraShape(t *testing.T) {
	s := newTestStore(t)
	setClock(s, testClock)
	ctx := context.Background()

	created, err := s.CreateSlip(ctx, mustDraft(t, "非法 JSON 测试"))
	if err != nil {
		t.Fatalf("CreateSlip: %v", err)
	}
	if _, err := s.db.Exec(`UPDATE slips SET extra = ? WHERE id = ?`, `{"witness":1}`, created.ID); err != nil {
		t.Fatalf("写入非法 extra: %v", err)
	}
	if _, err := s.GetSlip(ctx, created.ID); err == nil || !strings.Contains(err.Error(), "专有字段") {
		t.Fatalf("GetSlip(非法 extra) = %v，期望报错并说明专有字段", err)
	}
}

// TestCreateSlipAmountDateValidation 覆盖金额范围与日期年份范围的校验，
// 校验失败的草稿不得落库。
func TestCreateSlipAmountDateValidation(t *testing.T) {
	s := newTestStore(t)
	setClock(s, testClock)
	ctx := context.Background()

	neg := int64(-1)
	zero := int64(0)
	tooMuch := slip.AmountMaxCents + 1
	tooEarly := time.Date(1899, 12, 31, 0, 0, 0, 0, time.UTC)
	tooLate := time.Date(2101, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		d    slip.Draft
		want error
	}{
		{"负数金额", mutate(mustDraft(t, "购买办公用品"), func(d *slip.Draft) { d.AmountCents = &neg }), slip.ErrInvalidAmount},
		{"零金额", mutate(mustDraft(t, "购买办公用品"), func(d *slip.Draft) { d.AmountCents = &zero }), slip.ErrInvalidAmount},
		{"超额金额", mutate(mustDraft(t, "购买办公用品"), func(d *slip.Draft) { d.AmountCents = &tooMuch }), slip.ErrInvalidAmount},
		{"过早日期", mutate(mustDraft(t, "购买办公用品"), func(d *slip.Draft) { d.SlipDate = &tooEarly }), slip.ErrInvalidDate},
		{"过晚日期", mutate(mustDraft(t, "购买办公用品"), func(d *slip.Draft) { d.SlipDate = &tooLate }), slip.ErrInvalidDate},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := s.CreateSlip(ctx, tc.d); !errorIs(err, tc.want) {
				t.Fatalf("CreateSlip = %v，期望 errors.Is %v", err, tc.want)
			}
		})
	}

	all, err := s.ListSlips(ctx, "")
	if err != nil {
		t.Fatalf("ListSlips: %v", err)
	}
	if len(all) != 0 {
		t.Fatalf("校验失败不应落库，实际 %d 张", len(all))
	}
}

func TestGetSlipNotFound(t *testing.T) {
	s := newTestStore(t)
	_, err := s.GetSlip(context.Background(), "PS-19990101-0001")
	if !errorIs(err, ErrNotFound) {
		t.Fatalf("GetSlip(不存在) = %v，期望 errors.Is ErrNotFound", err)
	}
}

func TestListSlipsFilterAndOrder(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	advance := setClock(s, testClock)

	var ids [3]string
	for i, summary := range []string{"第一张粘贴单", "第二张粘贴单", "第三张粘贴单"} {
		sl, err := s.CreateSlip(ctx, mustDraft(t, summary))
		if err != nil {
			t.Fatalf("CreateSlip(%s): %v", summary, err)
		}
		ids[i] = sl.ID
	}

	// 把中间一张作废；作废时间晚于创建时间。
	advance(testClock.Add(time.Hour))
	if _, err := s.VoidSlip(ctx, ids[1]); err != nil {
		t.Fatalf("VoidSlip: %v", err)
	}

	all, err := s.ListSlips(ctx, "")
	if err != nil {
		t.Fatalf("ListSlips(全部): %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("ListSlips(全部) 数量 = %d，期望 3", len(all))
	}
	// 创建时间相同，按 ID 倒序：第三张、第二张、第一张。
	if all[0].ID != ids[2] || all[1].ID != ids[1] || all[2].ID != ids[0] {
		t.Fatalf("ListSlips 顺序 = %s,%s,%s，期望 %s,%s,%s",
			all[0].ID, all[1].ID, all[2].ID, ids[2], ids[1], ids[0])
	}

	active, err := s.ListSlips(ctx, slip.StatusActive)
	if err != nil {
		t.Fatalf("ListSlips(active): %v", err)
	}
	if len(active) != 2 || active[0].ID != ids[2] || active[1].ID != ids[0] {
		t.Fatalf("ListSlips(active) = %+v，期望两张有效单", active)
	}

	voided, err := s.ListSlips(ctx, slip.StatusVoided)
	if err != nil {
		t.Fatalf("ListSlips(voided): %v", err)
	}
	if len(voided) != 1 || voided[0].ID != ids[1] || voided[0].VoidedAt == nil {
		t.Fatalf("ListSlips(voided) = %+v，期望仅第二张且带作废时间", voided)
	}

	if _, err := s.ListSlips(ctx, "bogus"); !errorIs(err, slip.ErrInvalidStatus) {
		t.Fatalf("ListSlips(bogus) = %v，期望 errors.Is ErrInvalidStatus", err)
	}
}

func TestVoidSlipTransitions(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	advance := setClock(s, testClock)

	sl, err := s.CreateSlip(ctx, mustDraft(t, "差旅报销费用"))
	if err != nil {
		t.Fatalf("CreateSlip: %v", err)
	}

	voidAt := testClock.Add(2 * time.Hour)
	advance(voidAt)
	voided, err := s.VoidSlip(ctx, sl.ID)
	if err != nil {
		t.Fatalf("VoidSlip: %v", err)
	}
	if voided.Status != slip.StatusVoided {
		t.Fatalf("作废后状态 = %q，期望 voided", voided.Status)
	}
	if voided.VoidedAt == nil || !voided.VoidedAt.Equal(voidAt) {
		t.Fatalf("VoidedAt = %v，期望 %v", voided.VoidedAt, voidAt)
	}
	if !voided.UpdatedAt.Equal(voidAt) {
		t.Fatalf("UpdatedAt = %v，期望 %v", voided.UpdatedAt, voidAt)
	}

	// 持久化确认。
	reloaded, err := s.GetSlip(ctx, sl.ID)
	if err != nil {
		t.Fatalf("GetSlip: %v", err)
	}
	if reloaded.Status != slip.StatusVoided || reloaded.VoidedAt == nil ||
		!reloaded.VoidedAt.Equal(voidAt) {
		t.Fatalf("重读作废状态不一致：%+v", reloaded)
	}

	// 状态机：active→voided 之后不能再作废。
	if _, err := s.VoidSlip(ctx, sl.ID); !errorIs(err, slip.ErrNotActive) {
		t.Fatalf("重复作废 = %v，期望 errors.Is ErrNotActive", err)
	}
	// 不存在的单。
	if _, err := s.VoidSlip(ctx, "PS-19990101-0001"); !errorIs(err, ErrNotFound) {
		t.Fatalf("作废不存在单 = %v，期望 errors.Is ErrNotFound", err)
	}
}

func TestCreateSlipPerDaySequence(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	advance := setClock(s, testClock)

	first, err := s.CreateSlip(ctx, mustDraft(t, "今天第一张单"))
	if err != nil {
		t.Fatalf("CreateSlip: %v", err)
	}
	nextDay := testClock.Add(24 * time.Hour)
	advance(nextDay)
	otherDay, err := s.CreateSlip(ctx, mustDraft(t, "明天第一张单"))
	if err != nil {
		t.Fatalf("CreateSlip(次日): %v", err)
	}
	advance(testClock)
	backToToday, err := s.CreateSlip(ctx, mustDraft(t, "今天第二张单"))
	if err != nil {
		t.Fatalf("CreateSlip(回到今天): %v", err)
	}

	if first.ID != "PS-20261204-0001" || otherDay.ID != "PS-20261205-0001" || backToToday.ID != "PS-20261204-0002" {
		t.Fatalf("按日序号不符合预期：%s / %s / %s", first.ID, otherDay.ID, backToToday.ID)
	}
}

func TestCreateSlipConcurrentIDs(t *testing.T) {
	s := newTestStore(t)
	setClock(s, testClock)
	ctx := context.Background()

	const n = 64
	var (
		wg      = make(chan struct{})
		results = make([]slip.Slip, n)
		errs    = make([]error, n)
	)
	drafts := make([]slip.Draft, n)
	for i := range drafts {
		drafts[i] = mustDraft(t, "并发建单-"+string(rune('A'+i%26)))
	}
	for i := 0; i < n; i++ {
		go func(i int) {
			defer func() { wg <- struct{}{} }()
			results[i], errs[i] = s.CreateSlip(ctx, drafts[i])
		}(i)
	}
	for i := 0; i < n; i++ {
		<-wg
	}

	seen := make(map[string]bool, n)
	seqs := make(map[int]bool, n)
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("goroutine %d CreateSlip: %v", i, errs[i])
		}
		id := results[i].ID
		if !slip.ValidID(id) {
			t.Fatalf("并发 ID %q 格式非法", id)
		}
		if seen[id] {
			t.Fatalf("并发 ID 重复：%q", id)
		}
		seen[id] = true

		var seq int
		for _, c := range id[len(id)-4:] {
			seq = seq*10 + int(c-'0')
		}
		if seqs[seq] {
			t.Fatalf("当日序号重复：%d", seq)
		}
		seqs[seq] = true
	}
	for seq := 1; seq <= n; seq++ {
		if !seqs[seq] {
			t.Fatalf("当日序号缺口：缺少 %04d", seq)
		}
	}
}

// mutate 复制草稿并应用改动，供校验用例「在合法草稿上只改一个字段」。
func mutate(d slip.Draft, fn func(*slip.Draft)) slip.Draft {
	fn(&d)
	return d
}

// errorIs 是 errors.Is 的薄封装，保持测试可读。
func errorIs(err, target error) bool {
	return errors.Is(err, target)
}

// mustDraftFor 返回一张指定模板的合法草稿（字段按模板声明补齐）。
func mustDraftFor(t *testing.T, templateID string, extra map[string]string) slip.Draft {
	t.Helper()
	d := mustDraft(t, "购买办公用品")
	d.TemplateID = templateID
	d.Extra = extra
	return d
}

// TestSwitchSlipTemplateSuccess 覆盖同字段集合的模板切换：只改 template_id，
// updated_at 前进，其余字段值与 extra 全等；简明↔标准三组搭档都成功。
func TestSwitchSlipTemplateSuccess(t *testing.T) {
	ctx := context.Background()
	hwExtra := map[string]string{template.FieldWitness: "李四"}
	payeeExtra := map[string]string{template.FieldWitness: "李四", template.FieldPayee: "王五"}

	cases := []struct {
		name     string
		from, to string
		extra    map[string]string
	}{
		{"hw 简明→标准", template.SimpleA4HW, template.StandardA4HW, hwExtra},
		{"hw 标准→简明", template.StandardA4HW, template.SimpleA4HW, hwExtra},
		{"rb 简明→标准", template.SimpleA4RB, template.StandardA4RB, nil},
		{"payee 简明→标准", template.SimpleA4HWPayee, template.StandardA4HWPayee, payeeExtra},
		{"payee 标准→简明", template.StandardA4RBPayee, template.SimpleA4RBPayee, map[string]string{template.FieldPayee: "王五"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newTestStore(t)
			later := testClock.Add(90 * time.Second)
			setClock(s, testClock)
			created, err := s.CreateSlip(ctx, mustDraftFor(t, c.from, c.extra))
			if err != nil {
				t.Fatalf("CreateSlip: %v", err)
			}

			setClock(s, later)
			got, err := s.SwitchSlipTemplate(ctx, created.ID, c.to)
			if err != nil {
				t.Fatalf("SwitchSlipTemplate: %v", err)
			}
			if got.ID != created.ID || got.TemplateID != c.to {
				t.Fatalf("切换结果 = %+v，期望 template_id=%s", got, c.to)
			}
			if want := later.UTC().Truncate(time.Millisecond); !got.UpdatedAt.Equal(want) {
				t.Errorf("updated_at = %v，期望 %v", got.UpdatedAt, want)
			}
			if !got.UpdatedAt.After(created.UpdatedAt) {
				t.Errorf("updated_at 应前进：before=%v after=%v", created.UpdatedAt, got.UpdatedAt)
			}
			if got.Summary != created.Summary || got.Handler != created.Handler || got.Source != created.Source ||
				got.Status != slip.StatusActive || got.VoidedAt != nil {
				t.Errorf("切换不应改动其它标量字段：created=%+v got=%+v", created, got)
			}
			if got.AmountCents == nil || created.AmountCents == nil || *got.AmountCents != *created.AmountCents {
				t.Errorf("amount_cents 变了：%v → %v", created.AmountCents, got.AmountCents)
			}
			if got.SlipDate == nil || created.SlipDate == nil || !got.SlipDate.Equal(*created.SlipDate) {
				t.Errorf("slip_date 变了：%v → %v", created.SlipDate, got.SlipDate)
			}
			if got.Attachments == nil || created.Attachments == nil || *got.Attachments != *created.Attachments {
				t.Errorf("attachments 变了：%v → %v", created.Attachments, got.Attachments)
			}
			if !sameExtra(got.Extra, created.Extra) {
				t.Errorf("extra 变了：%v → %v", created.Extra, got.Extra)
			}

			// 再读库，确认落库的是切换后的值。
			stored, err := s.GetSlip(ctx, created.ID)
			if err != nil {
				t.Fatalf("GetSlip: %v", err)
			}
			if stored.TemplateID != c.to {
				t.Errorf("落库 template_id = %s，期望 %s", stored.TemplateID, c.to)
			}
			if !sameExtra(stored.Extra, created.Extra) {
				t.Errorf("落库 extra 变了：%v", stored.Extra)
			}
		})
	}
}

// TestSwitchSlipTemplateRejections 覆盖拒绝路径：字段集合不同、已作废、
// 未注册模板、不存在；失败后库内行保持不变。
func TestSwitchSlipTemplateRejections(t *testing.T) {
	ctx := context.Background()
	hwExtra := map[string]string{template.FieldWitness: "李四"}

	t.Run("字段集合不同", func(t *testing.T) {
		s := newTestStore(t)
		setClock(s, testClock)
		created, err := s.CreateSlip(ctx, mustDraftFor(t, template.SimpleA4HW, hwExtra))
		if err != nil {
			t.Fatalf("CreateSlip: %v", err)
		}
		for _, target := range []string{template.StandardA4RB, template.SimpleA4HWPayee, template.SimpleA4RBPayee, template.StandardA4HWPayee} {
			_, err := s.SwitchSlipTemplate(ctx, created.ID, target)
			if !errors.Is(err, slip.ErrIncompatibleTemplate) {
				t.Errorf("切换到 %s 错误 = %v，期望 ErrIncompatibleTemplate", target, err)
			}
		}
		// 简明 hw 不能∑到标准 rb（同为 hw 之外的字段差异）。
		if _, err := s.SwitchSlipTemplate(ctx, created.ID, template.StandardA4RB); !errors.Is(err, slip.ErrIncompatibleTemplate) {
			t.Errorf("simple-a4-hw→standard-a4-rb 错误 = %v", err)
		}
		stored, err := s.GetSlip(ctx, created.ID)
		if err != nil {
			t.Fatalf("GetSlip: %v", err)
		}
		if stored.TemplateID != template.SimpleA4HW {
			t.Errorf("失败后 template_id 被改动：%s", stored.TemplateID)
		}
	})

	t.Run("已作废单", func(t *testing.T) {
		s := newTestStore(t)
		setClock(s, testClock)
		created, err := s.CreateSlip(ctx, mustDraftFor(t, template.SimpleA4HW, hwExtra))
		if err != nil {
			t.Fatalf("CreateSlip: %v", err)
		}
		if _, err := s.VoidSlip(ctx, created.ID); err != nil {
			t.Fatalf("VoidSlip: %v", err)
		}
		if _, err := s.SwitchSlipTemplate(ctx, created.ID, template.StandardA4HW); !errors.Is(err, slip.ErrSwitchNotActive) {
			t.Errorf("作废单切换错误 = %v，期望 ErrSwitchNotActive", err)
		}
		stored, _ := s.GetSlip(ctx, created.ID)
		if stored.TemplateID != template.SimpleA4HW || stored.Status != slip.StatusVoided {
			t.Errorf("作废单被改动：%+v", stored)
		}
	})

	t.Run("未注册模板", func(t *testing.T) {
		s := newTestStore(t)
		setClock(s, testClock)
		created, err := s.CreateSlip(ctx, mustDraftFor(t, template.SimpleA4HW, hwExtra))
		if err != nil {
			t.Fatalf("CreateSlip: %v", err)
		}
		if _, err := s.SwitchSlipTemplate(ctx, created.ID, "no-such-template"); !errors.Is(err, slip.ErrInvalidTemplate) {
			t.Errorf("未知模板错误 = %v，期望 ErrInvalidTemplate", err)
		}
	})

	t.Run("单据不存在", func(t *testing.T) {
		s := newTestStore(t)
		setClock(s, testClock)
		if _, err := s.SwitchSlipTemplate(ctx, "PS-20261204-9999", template.StandardA4HW); !errors.Is(err, ErrNotFound) {
			t.Errorf("不存在单据错误 = %v，期望 ErrNotFound", err)
		}
	})
}

// TestSwitchSlipTemplateIdempotent 同模板切换是幂等空操作：返回原单、
// 不改 updated_at、不写库。
func TestSwitchSlipTemplateIdempotent(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	setClock(s, testClock)
	created, err := s.CreateSlip(ctx, mustDraftFor(t, template.SimpleA4HW, map[string]string{template.FieldWitness: "李四"}))
	if err != nil {
		t.Fatalf("CreateSlip: %v", err)
	}
	setClock(s, testClock.Add(time.Hour))
	got, err := s.SwitchSlipTemplate(ctx, created.ID, template.SimpleA4HW)
	if err != nil {
		t.Fatalf("SwitchSlipTemplate: %v", err)
	}
	if !got.UpdatedAt.Equal(created.UpdatedAt) {
		t.Errorf("同模板切换改动了 updated_at：%v → %v", created.UpdatedAt, got.UpdatedAt)
	}
	stored, err := s.GetSlip(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetSlip: %v", err)
	}
	if !stored.UpdatedAt.Equal(created.UpdatedAt) {
		t.Errorf("库内 updated_at 被改动：%v → %v", created.UpdatedAt, stored.UpdatedAt)
	}
}

// sameExtra 比较两份专有字段：nil 与空 map 等价。
func sameExtra(a, b map[string]string) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}
