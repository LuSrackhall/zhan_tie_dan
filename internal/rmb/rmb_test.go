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
