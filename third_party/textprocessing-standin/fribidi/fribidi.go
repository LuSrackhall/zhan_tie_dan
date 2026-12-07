// Package fribidi 是 github.com/benoitkugler/textprocessing/fribidi 的最小替身，
// 只为 tdewolff/canvas/text 提供它实际调用的那几个符号。
//
// 为什么存在：上游 fribidi 以 LGPL-2.1 许可发布，会被静态链接进本项目的
// 单文件二进制并随发布物分发。本替身不含上游的任何代码，只用
// golang.org/x/text/unicode/bidi（BSD-3-Clause）实现 Unicode 双向算法
// （UAX #9）中本项目用得到的部分，使发布物里不再有 LGPL 组件。
//
// 能力边界（与上游的差异）：
//   - 嵌入层级只区分左到右（0）与右到左（1），不还原显式嵌入的嵌套层级
//     （2、3…）。canvas 只用层级的奇偶性与边界，这个精度足够。
//   - 不做阿拉伯文连写与字形镜像；不做括号配对之外的其他整形。
//   - 只处理单行段落，与上游的 LogicalToVisual 一致。
//
// 前提：本项目只排中文与拉丁字符。这些字符的嵌入层级全为 0，替身与上游
// fribidi 的输出一致；超出这个前提的文本（双向文本、阿拉伯文）不在本项目的
// 使用范围内，替身也不保证与上游一致。
package fribidi

import "golang.org/x/text/unicode/bidi"

// CharType 是码点的双向类别。本包只用到「中性」这一个取值。
type CharType uint32

// ParType 是段落基准方向，canvas 以 *CharType 的形式传入。
type ParType = CharType

// Level 是码点的嵌入层级。
type Level int8

// Options 是算法开关。替身不区分开关，取值仅为兼容调用点。
type Options int

const (
	// ON 表示「其他中性」类别，也是 canvas 请求的段落基准方向：
	// 由首个强方向字符决定（UAX #9 规则 P2/P3）。
	ON CharType = 0x0038

	// DefaultFlags 是 canvas 传入的默认开关。替身忽略其内容。
	DefaultFlags Options = 0
)

// Visual 是逻辑顺序到视觉顺序的映射结果。
type Visual struct {
	// Str 是视觉顺序的字符串。
	Str []rune
	// VisualToLogical[i] 是视觉位置 i 上的码点在逻辑顺序里的下标。
	VisualToLogical []int
	// EmbeddingLevels 是按逻辑顺序排列的嵌入层级。
	EmbeddingLevels []Level
}

// LogicalToVisual 按 UAX #9 把逻辑顺序的 str 转成视觉顺序，并给出逐码点的
// 嵌入层级。paragraphBaseDir 是请求的段落基准方向：ON 时按首个强方向字符
// 决定，其余取值按「中性」处理。返回的第二个值是最高层级。
func LogicalToVisual(flags Options, str []rune, paragraphBaseDir *ParType) (Visual, Level) {
	n := len(str)
	vis := Visual{
		Str:             append([]rune{}, str...),
		VisualToLogical: make([]int, n),
		EmbeddingLevels: make([]Level, n),
	}
	for i := range vis.VisualToLogical {
		vis.VisualToLogical[i] = i
	}
	if n == 0 {
		return vis, 0
	}

	var p bidi.Paragraph
	if _, err := p.SetString(string(str), bidi.DefaultDirection(bidi.Neutral)); err != nil {
		return vis, 0
	}
	order, err := p.Order()
	if err != nil {
		return vis, 0
	}

	var maxLevel Level
	for i := 0; i < order.NumRuns(); i++ {
		run := order.Run(i)
		start, end := run.Pos()
		level := Level(0)
		if run.Direction() == bidi.RightToLeft {
			level = 1
		}
		for j := start; j <= end && j < n; j++ {
			vis.EmbeddingLevels[j] = level
		}
		if maxLevel < level {
			maxLevel = level
		}
	}

	// UAX #9 规则 L2：从最高层级逐级降到最低的奇数层级，把每一段
	// 「层级不小于当前层级」的连续码点整体反转。
	for level := maxLevel; 1 <= level; level-- {
		for i := 0; i < n; i++ {
			if vis.EmbeddingLevels[i] < level {
				continue
			}
			j := i + 1
			for j < n && vis.EmbeddingLevels[j] >= level {
				j++
			}
			reverseRunes(vis.Str[i:j])
			reverseInts(vis.VisualToLogical[i:j])
			i = j
		}
	}
	return vis, maxLevel
}

func reverseRunes(s []rune) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}

func reverseInts(s []int) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}
