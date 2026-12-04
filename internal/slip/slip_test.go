package slip

import (
	"errors"
	"testing"
	"time"
)

func TestDraftNormalizeAndValidate(t *testing.T) {
	amount := int64(123456)
	slipDate := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	d := Draft{Summary: "  购买打印纸  ", Handler: " 张三 ", Source: " Desktop ", AmountCents: &amount, SlipDate: &slipDate}
	n := d.Normalize()
	if n.Summary != "购买打印纸" || n.Handler != "张三" || n.Source != SourceDesktop {
		t.Fatalf("Normalize() = %+v，期望修剪空白且来源转小写", n)
	}
	if n.AmountCents != d.AmountCents || n.SlipDate != d.SlipDate {
		t.Fatalf("Normalize() 丢失金额/日期：%+v", n)
	}
	if err := n.Validate(); err != nil {
		t.Fatalf("Validate() = %v，期望通过", err)
	}
}

func TestDraftValidateRejects(t *testing.T) {
	neg := int64(-1)
	tooMuch := AmountMaxCents + 1
	tooEarly := time.Date(1899, 12, 31, 0, 0, 0, 0, time.UTC)
	tooLate := time.Date(2101, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		d    Draft
		want error
	}{
		{"空摘要", Draft{Summary: "  ", Handler: "张三", Source: SourceDesktop}, ErrSummaryRequired},
		{"空经办人", Draft{Summary: "办公用品", Handler: "\t\n", Source: SourceDesktop}, ErrHandlerRequired},
		{"未知来源", Draft{Summary: "办公用品", Handler: "张三", Source: "web"}, ErrInvalidSource},
		{"空来源", Draft{Summary: "办公用品", Handler: "张三"}, ErrInvalidSource},
		{"负数金额", Draft{Summary: "办公用品", Handler: "张三", Source: SourceDesktop, AmountCents: &neg}, ErrInvalidAmount},
		{"超额金额", Draft{Summary: "办公用品", Handler: "张三", Source: SourceDesktop, AmountCents: &tooMuch}, ErrInvalidAmount},
		{"过早日期", Draft{Summary: "办公用品", Handler: "张三", Source: SourceDesktop, SlipDate: &tooEarly}, ErrInvalidDate},
		{"过晚日期", Draft{Summary: "办公用品", Handler: "张三", Source: SourceDesktop, SlipDate: &tooLate}, ErrInvalidDate},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.d.Normalize().Validate(); !errors.Is(err, tc.want) {
				t.Fatalf("Validate() = %v，期望 errors.Is %v", err, tc.want)
			}
		})
	}
}

func TestVoidStateMachine(t *testing.T) {
	created := time.Date(2026, 12, 4, 10, 0, 0, 0, time.Local)
	s := Slip{ID: "PS-20261204-0001", Status: StatusActive, CreatedAt: created, UpdatedAt: created}

	voidAt := created.Add(time.Hour)
	if err := s.Void(voidAt); err != nil {
		t.Fatalf("Void(active) = %v，期望成功", err)
	}
	if s.Status != StatusVoided {
		t.Fatalf("状态 = %q，期望 %q", s.Status, StatusVoided)
	}
	if s.VoidedAt == nil || !s.VoidedAt.Equal(voidAt) {
		t.Fatalf("VoidedAt = %v，期望 %v", s.VoidedAt, voidAt)
	}
	if !s.UpdatedAt.Equal(voidAt) {
		t.Fatalf("UpdatedAt = %v，期望 %v", s.UpdatedAt, voidAt)
	}

	if err := s.Void(voidAt.Add(time.Hour)); !errors.Is(err, ErrNotActive) {
		t.Fatalf("重复 Void = %v，期望 errors.Is ErrNotActive", err)
	}
	if s.Status != StatusVoided {
		t.Fatalf("重复 Void 后状态 = %q，应保持 %q", s.Status, StatusVoided)
	}
}

func TestStatusValid(t *testing.T) {
	for _, st := range []Status{StatusActive, StatusVoided} {
		if !st.Valid() {
			t.Fatalf("%q.Valid() = false，期望 true", st)
		}
	}
	for _, st := range []Status{"", "deleted", "ACTIVE"} {
		if st.Valid() {
			t.Fatalf("%q.Valid() = true，期望 false", st)
		}
	}
}

func TestFormatID(t *testing.T) {
	day := time.Date(2026, 12, 4, 23, 59, 59, 0, time.Local)
	if got, want := FormatID(day, 7), "PS-20261204-0007"; got != want {
		t.Fatalf("FormatID() = %q，期望 %q", got, want)
	}
	if !ValidID("PS-20261204-0042") {
		t.Fatal("ValidID(合法 ID) = false，期望 true")
	}
	for _, id := range []string{"", "PS-20261204-42", "PS-20261204-042", "ps-20261204-0042", "PS-2026-0042", "PS-20261204-0042x"} {
		if ValidID(id) {
			t.Fatalf("ValidID(%q) = true，期望 false", id)
		}
	}
}

// TestFormatIDSequenceBoundary 覆盖当日序号超过 9999 的边界：FormatID 的
// %04d 会产出 5 位序号，ValidID 必须继续接受（此前正则固定 \d{4}，这类
// ID 会被判非法，导致记录无法再通过 API 访问）。
func TestFormatIDSequenceBoundary(t *testing.T) {
	day := time.Date(2026, 12, 4, 10, 0, 0, 0, time.Local)
	for _, tc := range []struct {
		seq  int
		want string
	}{
		{9999, "PS-20261204-9999"},
		{10000, "PS-20261204-10000"},
	} {
		id := FormatID(day, tc.seq)
		if id != tc.want {
			t.Fatalf("FormatID(seq=%d) = %q，期望 %q", tc.seq, id, tc.want)
		}
		if !ValidID(id) {
			t.Fatalf("ValidID(%q) = false，期望 true", id)
		}
	}
}
