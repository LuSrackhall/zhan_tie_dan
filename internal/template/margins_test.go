package template

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func TestSameFieldSet(t *testing.T) {
	pairs := [][2]string{
		{SimpleA4HW, StandardA4HW},
		{SimpleA4RB, StandardA4RB},
		{SimpleA4HWPayee, StandardA4HWPayee},
		{SimpleA4RBPayee, StandardA4RBPayee},
	}
	for _, p := range pairs {
		if !SameFieldSet(p[0], p[1]) || !SameFieldSet(p[1], p[0]) {
			t.Errorf("SameFieldSet(%s, %s) = false，期望 true", p[0], p[1])
		}
	}

	// witness / payee 差异都使字段集合不同。
	differing := [][2]string{
		{SimpleA4HW, SimpleA4RB},
		{SimpleA4HW, SimpleA4HWPayee},
		{SimpleA4RB, SimpleA4RBPayee},
		{StandardA4HW, StandardA4RB},
		{SimpleA4HW, StandardA4RBPayee},
	}
	for _, p := range differing {
		if SameFieldSet(p[0], p[1]) || SameFieldSet(p[1], p[0]) {
			t.Errorf("SameFieldSet(%s, %s) = true，期望 false", p[0], p[1])
		}
	}
	if SameFieldSet(SimpleA4HW, "no-such-template") || SameFieldSet("no-such-template", SimpleA4HW) {
		t.Error("未注册模板的 SameFieldSet 应为 false")
	}
}

func TestSwitchable(t *testing.T) {
	want := map[string]string{
		SimpleA4HW:        StandardA4HW,
		StandardA4HW:      SimpleA4HW,
		SimpleA4RB:        StandardA4RB,
		StandardA4RB:      SimpleA4RB,
		SimpleA4HWPayee:   StandardA4HWPayee,
		StandardA4HWPayee: SimpleA4HWPayee,
		SimpleA4RBPayee:   StandardA4RBPayee,
		StandardA4RBPayee: SimpleA4RBPayee,
	}
	for _, tmpl := range All() {
		list := Switchable(tmpl.ID)
		wantPartner, ok := want[tmpl.ID]
		if !ok {
			t.Fatalf("测试表缺少模板 %s", tmpl.ID)
		}
		if len(list) != 1 {
			t.Fatalf("Switchable(%s) = %+v，期望恰好 1 个搭档", tmpl.ID, list)
		}
		if list[0].ID != wantPartner {
			t.Errorf("Switchable(%s) = %s，期望 %s", tmpl.ID, list[0].ID, wantPartner)
		}
		if list[0].ID == tmpl.ID {
			t.Errorf("Switchable(%s) 不应包含自身", tmpl.ID)
		}
	}
	if got := Switchable("no-such-template"); got != nil {
		t.Errorf("Switchable(未注册) = %+v，期望 nil", got)
	}
}

func TestDefaultMargins(t *testing.T) {
	simple := Margins{Left: 12, Right: 12, Top: 30, Bottom: 26}
	standard := Margins{Left: 12, Right: 12, Top: 36, Bottom: 26}
	for _, id := range []string{SimpleA4HW, SimpleA4RB, SimpleA4HWPayee, SimpleA4RBPayee} {
		if got := DefaultMargins(id); got != simple {
			t.Errorf("DefaultMargins(%s) = %+v，期望 %+v", id, got, simple)
		}
	}
	for _, id := range []string{StandardA4HW, StandardA4RB, StandardA4HWPayee, StandardA4RBPayee} {
		if got := DefaultMargins(id); got != standard {
			t.Errorf("DefaultMargins(%s) = %+v，期望 %+v", id, got, standard)
		}
	}
	if got := DefaultMargins("no-such-template"); !got.IsZero() {
		t.Errorf("DefaultMargins(未注册) = %+v，期望零值", got)
	}
	if !(Margins{}).IsZero() {
		t.Error("零值 Margins 的 IsZero 应为 true")
	}
	if (Margins{Left: 1}).IsZero() {
		t.Error("非零 Margins 的 IsZero 应为 false")
	}
}

func TestLayoutOf(t *testing.T) {
	if got := LayoutOf(StandardA4HW); got != LayoutStandard {
		t.Errorf("LayoutOf(standard) = %q", got)
	}
	if got := LayoutOf(SimpleA4HW); got != LayoutSimple {
		t.Errorf("LayoutOf(simple) = %q", got)
	}
}

func TestLimitsFor(t *testing.T) {
	simple := LimitsFor(SimpleA4HW)
	wantSimple := MarginLimits{
		Min:           Margins{Left: 0, Right: 0, Top: 22, Bottom: 12},
		Max:           Margins{Left: 60, Right: 60, Top: 120, Bottom: 120},
		MinFormWidth:  200,
		MinFormHeight: 60,
	}
	if simple != wantSimple {
		t.Errorf("LimitsFor(simple) = %+v，期望 %+v", simple, wantSimple)
	}
	standard := LimitsFor(StandardA4HW)
	wantStandard := MarginLimits{
		Min:           Margins{Left: 0, Right: 0, Top: 30, Bottom: 12},
		Max:           Margins{Left: 50, Right: 50, Top: 120, Bottom: 120},
		MinFormWidth:  220,
		MinFormHeight: 60,
	}
	if standard != wantStandard {
		t.Errorf("LimitsFor(standard) = %+v，期望 %+v", standard, wantStandard)
	}
}

func TestValidateMarginsDefaultsAndBoundaries(t *testing.T) {
	for _, tmpl := range All() {
		if err := ValidateMargins(tmpl.ID, DefaultMargins(tmpl.ID)); err != nil {
			t.Errorf("默认边距应合法（%s）：%v", tmpl.ID, err)
		}
	}

	cases := []struct {
		name     string
		id       string
		m        Margins
		wantPass bool
		wantSub  string
	}{
		{"simple 边界合法", SimpleA4HW, Margins{Left: 60, Right: 37, Top: 120, Bottom: 30}, true, ""},
		{"standard 边界合法", StandardA4HW, Margins{Left: 50, Right: 27, Top: 120, Bottom: 30}, true, ""},
		{"simple 左边距过小", SimpleA4HW, Margins{Left: -0.1, Right: 12, Top: 30, Bottom: 26}, false, "左边距"},
		{"simple 左边距过大", SimpleA4HW, Margins{Left: 60.1, Right: 12, Top: 30, Bottom: 26}, false, "左边距"},
		{"simple 右边距过大", SimpleA4HW, Margins{Left: 12, Right: 60.1, Top: 30, Bottom: 26}, false, "右边距"},
		{"simple 上边距过小", SimpleA4HW, Margins{Left: 12, Right: 12, Top: 21.9, Bottom: 26}, false, "上边距"},
		{"simple 上边距过大", SimpleA4HW, Margins{Left: 12, Right: 12, Top: 120.1, Bottom: 26}, false, "上边距"},
		{"simple 下边距过小", SimpleA4HW, Margins{Left: 12, Right: 12, Top: 30, Bottom: 11.9}, false, "下边距"},
		{"simple 下边距过大", SimpleA4HW, Margins{Left: 12, Right: 12, Top: 30, Bottom: 120.1}, false, "下边距"},
		{"simple 左右组合超限", SimpleA4HW, Margins{Left: 60, Right: 60, Top: 30, Bottom: 26}, false, "左边距 60mm + 右边距 60mm 超过上限 97mm"},
		{"simple 上下组合超限", SimpleA4HW, Margins{Left: 12, Right: 12, Top: 80, Bottom: 80}, false, "上边距 80mm + 下边距 80mm 超过上限 150mm"},
		{"standard 左边距过大", StandardA4HW, Margins{Left: 50.1, Right: 12, Top: 36, Bottom: 26}, false, "左边距"},
		{"standard 上边距过小", StandardA4HW, Margins{Left: 12, Right: 12, Top: 29.9, Bottom: 26}, false, "上边距"},
		{"standard 左右组合超限", StandardA4HW, Margins{Left: 40, Right: 40, Top: 36, Bottom: 26}, false, "超过上限 77mm"},
		{"standard 上下组合超限", StandardA4HW, Margins{Left: 12, Right: 12, Top: 75, Bottom: 80}, false, "超过上限 150mm"},
		{"NaN 左边距", SimpleA4HW, Margins{Left: math.NaN(), Right: 12, Top: 30, Bottom: 26}, false, "不是有限数"},
		{"Inf 上边距", SimpleA4HW, Margins{Left: 12, Right: 12, Top: math.Inf(1), Bottom: 26}, false, "不是有限数"},
		{"负 Inf 下边距", StandardA4HW, Margins{Left: 12, Right: 12, Top: 36, Bottom: math.Inf(-1)}, false, "不是有限数"},
	}
	for _, c := range cases {
		err := ValidateMargins(c.id, c.m)
		if c.wantPass {
			if err != nil {
				t.Errorf("%s：期望通过，得到 %v", c.name, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s：期望报错，却通过了", c.name)
			continue
		}
		if !errors.Is(err, ErrInvalidMargins) {
			t.Errorf("%s：错误未包装 ErrInvalidMargins：%v", c.name, err)
		}
		if !strings.Contains(err.Error(), c.wantSub) {
			t.Errorf("%s：错误信息 %q 应包含 %q", c.name, err.Error(), c.wantSub)
		}
	}

	if err := ValidateMargins("no-such-template", DefaultMargins(SimpleA4HW)); !errors.Is(err, ErrInvalidTemplate) {
		t.Errorf("未注册模板应返回 ErrInvalidTemplate，得到 %v", err)
	}
}
