package rmb

import "testing"

// TestUpperVectors 钉死任务书给出的测试向量（银行惯例）。
// 前端 frontend/src/money.ts 的大写实现共用同一清单，改动本表需同步。
func TestUpperVectors(t *testing.T) {
	cases := []struct {
		name  string
		cents int64
		want  string
	}{
		{"零", 0, "零元整"},
		{"五分", 5, "零元零伍分"},
		{"五角", 50, "零元伍角"},
		{"壹元零伍分", 105, "壹元零伍分"},
		{"壹拾元壹角", 1010, "壹拾元壹角"},
		{"壹仟零壹元整", 100100, "壹仟零壹元整"},
		{"壹仟零壹拾元零壹分", 101001, "壹仟零壹拾元零壹分"},
		{"壹亿元整", 10_000_000_000, "壹亿元整"},
		{"壹亿贰仟叁佰肆拾伍万陆仟柒佰捌拾玖元壹角贰分", 12_345_678_912, "壹亿贰仟叁佰肆拾伍万陆仟柒佰捌拾玖元壹角贰分"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Upper(tc.cents); got != tc.want {
				t.Fatalf("Upper(%d) = %q，期望 %q", tc.cents, got, tc.want)
			}
		})
	}
}

// TestUpperNoPanicAtBounds 覆盖大额边界：它们超出 API 校验上限，
// Upper 允许作为纯函数被调用，但绝不能 panic。
func TestUpperNoPanicAtBounds(t *testing.T) {
	// 10^12 - 1 分 = 玖拾玖亿玖仟玖佰玖拾玖万玖仟玖佰玖拾玖元玖角玖分
	if got, want := Upper(999_999_999_999), "玖拾玖亿玖仟玖佰玖拾玖万玖仟玖佰玖拾玖元玖角玖分"; got != want {
		t.Fatalf("Upper(999999999999) = %q，期望 %q", got, want)
	}
	// int64 上限附近也不 panic（结果超出常规范式，仅要求不崩溃）。
	_ = Upper(1<<63 - 1)
}

// TestUpperNonPositive 负数不是合法金额，按 0 处理。
func TestUpperNonPositive(t *testing.T) {
	for _, cents := range []int64{0, -1, -123456} {
		if got := Upper(cents); got != "零元整" {
			t.Fatalf("Upper(%d) = %q，期望 零元整", cents, got)
		}
	}
}

// TestUpperIntegerZeros 覆盖跨组/组内的连续零合并。
func TestUpperIntegerZeros(t *testing.T) {
	cases := []struct {
		cents int64
		want  string
	}{
		{10001 * 100, "壹万零壹元整"},           // 跨组一个零
		{11000 * 100, "壹万壹仟元整"},           // 组内无零
		{100010000 * 100, "壹亿零壹万元整"},      // 中间整组为零
		{100000001 * 100, "壹亿零壹元整"},       // 高组与最低组之间整组为零
		{210 * 100, "贰佰壹拾元整"},             // 组内末尾零不读
		{20000000 * 100, "贰仟万元整"},         // 最高组自身小于 1000 起读
		{10_0000_0000*100 + 1, "壹拾亿元零壹分"}, // 校验上限附近：10 亿元 + 1 分
	}
	for _, tc := range cases {
		if got := Upper(tc.cents); got != tc.want {
			t.Fatalf("Upper(%d) = %q，期望 %q", tc.cents, got, tc.want)
		}
	}
}

// TestCells 钉死「按单位分格」的 11 格输出（白底黑框样式逐格打印用）。
// 格位下标与 CellUnits 对齐：0=亿 1=仟 2=佰 3=拾 4=万 5=仟 6=佰 7=拾 8=元 9=角 10=分。
func TestCells(t *testing.T) {
	cases := []struct {
		name  string
		cents int64
		want  [11]string
	}{
		{"零在元格", 0, [11]string{"", "", "", "", "", "", "", "", "零", "", ""}},
		{"壹元零伍分", 105, [11]string{"", "", "", "", "", "", "", "", "壹", "零", "伍"}},
		{"零元伍角", 50, [11]string{"", "", "", "", "", "", "", "", "零", "伍", ""}},
		{"零元零伍分", 5, [11]string{"", "", "", "", "", "", "", "", "零", "零", "伍"}},
		{"壹拾元壹角", 1010, [11]string{"", "", "", "", "", "", "", "壹", "", "壹", ""}},
		{"壹仟零壹元整", 100100, [11]string{"", "", "", "", "", "壹", "", "零", "壹", "", ""}},
		{"壹仟零壹拾元零壹分", 101001, [11]string{"", "", "", "", "", "壹", "零", "壹", "", "零", "壹"}},
		{"壹亿元整", 10_000_000_000, [11]string{"壹", "", "", "", "", "", "", "", "", "", ""}},
		{"壹仟贰佰叁拾肆元伍角陆分", 123456, [11]string{"", "", "", "", "", "壹", "贰", "叁", "肆", "伍", "陆"}},
		{"壹亿贰仟叁佰肆拾伍万陆仟柒佰捌拾玖元壹角贰分", 12_345_678_912, [11]string{"壹", "贰", "叁", "肆", "伍", "陆", "柒", "捌", "玖", "壹", "贰"}},
		{"壹拾万元整舍弃末尾零", 10_000_000, [11]string{"", "", "", "壹", "", "", "", "", "", "", ""}},
		{"壹万零壹元整", 10001 * 100, [11]string{"", "", "", "", "壹", "", "", "零", "壹", "", ""}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Cells(tc.cents); got != tc.want {
				t.Fatalf("Cells(%d) = %#v，期望 %#v", tc.cents, got, tc.want)
			}
		})
	}
}

// TestCellsNonPositive 负数不是合法金额，按 0 处理（与 Upper 一致）。
func TestCellsNonPositive(t *testing.T) {
	for _, cents := range []int64{0, -1, -123456} {
		if got := Cells(cents); got[8] != "零" {
			t.Fatalf("Cells(%d) = %#v，元格期望「零」", cents, got)
		}
	}
}

// TestCellsNoPanicAtBounds 任意 int64 输入都不得 panic；超出亿位的部分
// 允许在格位中缺失（小写合计仍完整）。
func TestCellsNoPanicAtBounds(t *testing.T) {
	for _, cents := range []int64{1, 999_999_999_999, 1e11 - 1, 1e11, 1 << 62, 1<<63 - 1} {
		_ = Cells(cents)
	}
}
