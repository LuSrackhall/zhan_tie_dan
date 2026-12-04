package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/slip"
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

func mustDraft(t *testing.T, summary string) slip.Draft {
	t.Helper()
	return slip.Draft{Summary: summary, Handler: "张三", Source: slip.SourceDesktop}
}

func TestCreateAndGetSlipRoundTrip(t *testing.T) {
	s := newTestStore(t)
	setClock(s, testClock)
	ctx := context.Background()

	sl, err := s.CreateSlip(ctx, slip.Draft{Summary: "  购买打印纸  ", Handler: " 李四 ", Source: "Desktop"})
	if err != nil {
		t.Fatalf("CreateSlip: %v", err)
	}
	if sl.ID != "PS-20261204-0001" {
		t.Fatalf("ID = %q，期望 PS-20261204-0001", sl.ID)
	}
	if !slip.ValidID(sl.ID) {
		t.Fatalf("ID = %q 不符合 PS-YYYYMMDD-NNNN", sl.ID)
	}
	if sl.Summary != "购买打印纸" || sl.Handler != "李四" {
		t.Fatalf("Summary/Handler 未修剪空白：%q/%q", sl.Summary, sl.Handler)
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
		got.Source != sl.Source || got.Status != sl.Status {
		t.Fatalf("GetSlip 往返不一致：%+v vs %+v", got, sl)
	}
	if !got.CreatedAt.Equal(testClock) || got.VoidedAt != nil {
		t.Fatalf("GetSlip 时间字段失衡：CreatedAt=%v VoidedAt=%v", got.CreatedAt, got.VoidedAt)
	}

	second, err := s.CreateSlip(ctx, mustDraft(t, "报销快递费"))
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
		{"空摘要", slip.Draft{Handler: "张三", Source: slip.SourceDesktop}, slip.ErrSummaryRequired},
		{"空经办人", slip.Draft{Summary: "办公用品", Source: slip.SourceDesktop}, slip.ErrHandlerRequired},
		{"未知来源", slip.Draft{Summary: "办公用品", Handler: "张三", Source: "web"}, slip.ErrInvalidSource},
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
	for i, summary := range []string{"第一张", "第二张", "第三张"} {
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

	sl, err := s.CreateSlip(ctx, mustDraft(t, "差旅报销"))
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

	first, err := s.CreateSlip(ctx, mustDraft(t, "今天第一张"))
	if err != nil {
		t.Fatalf("CreateSlip: %v", err)
	}
	nextDay := testClock.Add(24 * time.Hour)
	advance(nextDay)
	otherDay, err := s.CreateSlip(ctx, mustDraft(t, "明天第一张"))
	if err != nil {
		t.Fatalf("CreateSlip(次日): %v", err)
	}
	advance(testClock)
	backToToday, err := s.CreateSlip(ctx, mustDraft(t, "今天第二张"))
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
		drafts[i] = slip.Draft{Summary: "并发-" + string(rune('A'+i%26)), Handler: "张三", Source: slip.SourceDesktop}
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

// errorIs 是 errors.Is 的薄封装，保持测试可读。
func errorIs(err, target error) bool {
	return errors.Is(err, target)
}
