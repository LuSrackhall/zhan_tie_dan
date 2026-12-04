// Package rmb 把以分为单位的金额转成人民币中文大写（银行惯例）。
// 本包是金额大写的服务端唯一事实来源：PDF 与 API 的 amount_upper 都经由
// Upper 派生，前端 TS 实现仅用于输入时的实时预览，结果以服务端为准。
//
// 规则（写进注释并用测试钉死）：
//   - 数字用零壹贰叁肆伍陆柒捌玖，单位用分角元拾佰仟万拾佰仟亿拾佰仟；
//   - 整元且无角分时末尾加「整」；有角无分时角后不加整；有分时末尾不加整；
//   - 连续零合并为一个「零」；元位为零且角/分非零时写「零元…」；
//   - 0 写作「零元整」。
//
// 负数不是合法金额（调用方校验保证非负），Upper 把任何 ≤0 的输入按 0 处理，
// 返回「零元整」。任意 int64 输入都不会 panic。
package rmb

import "strings"

// digitList 是大写数字，下标即数值。
var digitList = [10]string{"零", "壹", "贰", "叁", "肆", "伍", "陆", "柒", "捌", "玖"}

// groupUnits 按 4 位一组的组单位（自低组起）：个、万、亿、万亿、亿亿。
// 校验允许的金额上限（10 亿元）远小于「万亿」，更宽的组仅为覆盖任意
// int64 输入时不 panic。
var groupUnits = []string{"", "万", "亿", "万亿", "亿亿"}

// digitUnits 是组内单位（自低位起）：个、拾、佰、仟。
var digitUnits = [4]string{"", "拾", "佰", "仟"}

// Upper 返回 cents 分的中文大写金额，如 123456 → 壹仟贰佰叁拾肆元伍角陆分。
func Upper(cents int64) string {
	if cents <= 0 {
		return "零元整"
	}
	yuan := cents / 100
	jiao := cents / 10 % 10
	fen := cents % 10

	var b strings.Builder
	b.WriteString(upperInteger(yuan))
	b.WriteString("元")
	switch {
	case jiao == 0 && fen == 0:
		b.WriteString("整")
	case fen == 0:
		b.WriteString(digitList[jiao])
		b.WriteString("角")
	case jiao == 0:
		// 元位之后缺角：以「零」占位再读分，如 1.05 → 壹元零伍分。
		b.WriteString("零")
		b.WriteString(digitList[fen])
		b.WriteString("分")
	default:
		b.WriteString(digitList[jiao])
		b.WriteString("角")
		b.WriteString(digitList[fen])
		b.WriteString("分")
	}
	return b.String()
}

// upperInteger 把非负整数元转成大写（不含「元」），0 返回「零」。
// 按 4 位分组自高组向低组输出；组内与组间连续零合并为单个「零」。
func upperInteger(n int64) string {
	if n == 0 {
		return "零"
	}
	var groups []int
	for n > 0 {
		groups = append(groups, int(n%10000))
		n /= 10000
	}

	var b strings.Builder
	zeroPending := false // 高低组之间是否欠一个「零」
	for i := len(groups) - 1; i >= 0; i-- {
		g := groups[i]
		if g == 0 {
			if b.Len() > 0 {
				zeroPending = true
			}
			continue
		}
		// 组间整组为零（zeroPending）或本组高位为零（g < 1000）时补「零」。
		if b.Len() > 0 && (zeroPending || g < 1000) {
			b.WriteString("零")
		}
		b.WriteString(upperGroup(g))
		b.WriteString(groupUnits[i])
		zeroPending = false
	}
	return b.String()
}

// upperGroup 把 1..9999 的组值转成大写（不含组单位）。
// 组内连续零合并为一个「零」，末尾零不读。
func upperGroup(g int) string {
	var b strings.Builder
	zeroPending := false
	for pos := 3; pos >= 0; pos-- {
		d := g / pow10(pos) % 10
		if d == 0 {
			if b.Len() > 0 {
				zeroPending = true
			}
			continue
		}
		if zeroPending {
			b.WriteString("零")
			zeroPending = false
		}
		b.WriteString(digitList[d])
		b.WriteString(digitUnits[pos])
	}
	return b.String()
}

// pow10 返回 10 的 pos 次方（pos ≤ 3）。
func pow10(pos int) int {
	p := 1
	for i := 0; i < pos; i++ {
		p *= 10
	}
	return p
}
