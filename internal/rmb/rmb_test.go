package rmb

import (
	"math/rand"
	"strings"
	"testing"
)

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
		{10001 * 100, "壹万零壹元整"},                    // 跨组一个零
		{11000 * 100, "壹万壹仟元整"},                    // 组内无零
		{100010000 * 100, "壹亿零壹万元整"},               // 中间整组为零
		{100000001 * 100, "壹亿零壹元整"},                // 高组与最低组之间整组为零
		{210 * 100, "贰佰壹拾元整"},                      // 组内末尾零不读
		{20000000 * 100, "贰仟万元整"},                  // 最高组自身小于 1000 起读
		{10_0000_0000*100 + 1, "壹拾亿元零壹分"},          // 已超出校验上限（原上限附近：10 亿元 + 1 分）
		{99_999_999_999, "玖亿玖仟玖佰玖拾玖万玖仟玖佰玖拾玖元玖角玖分"}, // 校验上限本身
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
		// 校验上限（slip.AmountMaxCents = 99,999,999,999 分）：整数部分恰好 9 位，
		// 11 格全部有字、无空串。rmb 不依赖 slip 包，故在此写死同一个数值。
		{"上限整元", 99_999_999_900, [11]string{"玖", "玖", "玖", "玖", "玖", "玖", "玖", "玖", "玖", "", ""}},
		{"上限", 99_999_999_999, [11]string{"玖", "玖", "玖", "玖", "玖", "玖", "玖", "玖", "玖", "玖", "玖"}},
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

// TestCellsAtAmountMax 钉死「校验上限内 11 格完整呈现大写」这一约束：
// 1601 版格位最高只到亿位，金额上限（slip.AmountMaxCents = 99,999,999,999 分，
// 整数部分最多 9 位）之内的任何金额，格位都不丢任何一位有效数字；上限本身
// 更是 11 格全部有字、无空串。rmb 不依赖 slip，故在此写死同一个上限值。
func TestCellsAtAmountMax(t *testing.T) {
	const amountMaxCents int64 = 99_999_999_999

	// 上限本身：整数 9 位 + 角 + 分，11 格全部有字、无空串。
	full := Cells(amountMaxCents)
	for i, c := range full {
		if c == "" {
			t.Fatalf("Cells(%d) = %#v，格位 %d（%s）不应为空", amountMaxCents, full, i, CellUnits[i])
		}
	}
	if full != [11]string{"玖", "玖", "玖", "玖", "玖", "玖", "玖", "玖", "玖", "玖", "玖"} {
		t.Fatalf("Cells(%d) = %#v，期望 11 格全为「玖」", amountMaxCents, full)
	}

	// 逐格连读后只保留非零数字：必须与 Upper 的非零数字逐字一致。
	// 「零」的落格位置不参与比较：Cells 把合并后的「零」写在紧邻下一个有效
	// 数字左侧的格位，跨组时与 Upper 的读法位置不同（如 330,904,101.36 元）。
	keepDigits := strings.NewReplacer(
		"零", "", "拾", "", "佰", "", "仟", "", "万", "", "亿", "", "元", "", "角", "", "分", "", "整", "",
	)
	join := func(cells [11]string) string {
		var b strings.Builder
		for _, c := range cells {
			b.WriteString(c)
		}
		return b.String()
	}
	check := func(cents int64) {
		t.Helper()
		want := keepDigits.Replace(Upper(cents))
		if got := keepDigits.Replace(join(Cells(cents))); got != want {
			t.Fatalf("Cells(%d) 逐格连读的有效数字 = %q，期望与 Upper 一致 %q", cents, got, want)
		}
	}

	// 每个十进制位上的边界：10^k 及其上下相邻、每位为 9 的最大值。
	for p := int64(1); p <= 10_000_000_000; p *= 10 {
		for _, cents := range []int64{0, p - 1, p, p + 1, p*9 - 1, p * 9, p*9 + 1} {
			if cents >= 0 && cents <= amountMaxCents {
				check(cents)
			}
		}
	}
	check(amountMaxCents - 1)
	check(amountMaxCents)

	// 固定种子的确定性抽样，覆盖 0..上限 内的普通金额。
	rng := rand.New(rand.NewSource(20261207))
	for i := 0; i < 50_000; i++ {
		check(rng.Int63n(amountMaxCents + 1))
	}

	// 对照：恰好 10 亿元已超出校验上限，整数部分 10 位，唯一的有效数字在
	// 「十亿」位——没有对应格位，于是 11 格全空（这正是上限降到 9.99 亿的
	// 原因）。此行为作为已知限制保留：不 panic，小写合计金额仍完整。
	if over := Cells(100_000_000_000); over != [11]string{} {
		t.Fatalf("Cells(100000000000) = %#v，期望 11 格全空（已知限制，超出上限）", over)
	}
}
