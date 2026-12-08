package pdfgen

// 锁住 third_party/textprocessing-standin 的行为与本项目的使用前提。
//
// 替身用 golang.org/x/text/unicode/bidi 从零实现，替换上游 LGPL-2.1 的 fribidi
// （见 plans/template-refactor-v1/fx5-lgpl-verification.md）。本项目只排中文与
// 拉丁字符，因此替身给出的嵌入层级对这里用到的全部字符串都必须是全 0，且与
// x/text 直接算出的方向一致。
//
// 「与上游 fribidi 的对照」不在这里做：上游模块只进隔离副本，不进仓库的测试
// 依赖（对照结果记录在 plans/template-refactor-v1/fx5-lgpl-regression.md）。

import (
	"testing"

	"github.com/benoitkugler/textprocessing/fribidi"
	"github.com/tdewolff/canvas/text"
	"golang.org/x/text/unicode/bidi"
)

// lgplStandinSamples 是应用实际会打印的字符串类别：中文、拉丁、数字、金额大写、
// 全角标点与空串。
var lgplStandinSamples = []struct {
	name string
	text string
}{
	{"中文摘要", "购买财务室办公用品一批（打印纸、文件夹）"},
	{"中文姓名", "欧阳娜娜娜娜娜娜娜娜娜娜娜娜娜娜"},
	{"中文日期", "2026年12月08日"},
	{"金额大写", "壹仟贰佰叁拾肆元伍角陆分"},
	{"固定标签", "原始凭证粘贴单"},
	{"拉丁与符号", "USB3.0 x86_64 100% No.001 ¥1,234.56"},
	{"拉丁姓名", "Alex Chen"},
	{"纯数字", "99999999999"},
	{"全角标点", "（）：、。￥"},
	{"半角空格", " "},
	{"空串", ""},
}

// standinLevels 按 canvas/text/fribidi.go 的调用方式取嵌入层级。
func standinLevels(str []rune) []int {
	pbase := fribidi.CharType(fribidi.ON)
	vis, _ := fribidi.LogicalToVisual(fribidi.DefaultFlags, str, &pbase)
	levels := make([]int, len(str))
	for i, level := range vis.EmbeddingLevels {
		levels[i] = int(level)
	}
	return levels
}

// xtextLevels 用 x/text 直接算逐码点方向：层级取自 Order() 的各个 run，
// run 的 Direction() 只区分左到右与右到左，与替身的口径一致。
func xtextLevels(str []rune) []int {
	levels := make([]int, len(str))
	if len(str) == 0 {
		return levels
	}
	var p bidi.Paragraph
	if _, err := p.SetString(string(str), bidi.DefaultDirection(bidi.Neutral)); err != nil {
		return levels
	}
	order, err := p.Order()
	if err != nil {
		return levels
	}
	for i := 0; i < order.NumRuns(); i++ {
		run := order.Run(i)
		start, end := run.Pos()
		if run.Direction() == bidi.RightToLeft {
			for j := start; j <= end && j < len(levels); j++ {
				levels[j] = 1
			}
		}
	}
	return levels
}

// TestStandinLevelsAreZeroForProjectText 替身对本项目会打印的全部字符串给出
// 全 0 层级，且与 x/text 直接算出的方向一致。
func TestStandinLevelsAreZeroForProjectText(t *testing.T) {
	for _, s := range lgplStandinSamples {
		t.Run(s.name, func(t *testing.T) {
			runes := []rune(s.text)
			got := standinLevels(runes)
			if len(got) != len(runes) {
				t.Fatalf("层级数 %d，期望 %d（与码点数一致）", len(got), len(runes))
			}
			for i, level := range got {
				if level != 0 {
					t.Errorf("第 %d 个码点 %q 的层级为 %d，期望 0（本项目只排中文与拉丁字符）", i, runes[i], level)
				}
			}
			want := xtextLevels(runes)
			for i := range want {
				if got[i] != want[i] {
					t.Errorf("第 %d 个码点 %q：替身层级 %d，x/text 方向 %d", i, runes[i], got[i], want[i])
				}
			}
		})
	}
}

// TestStandinKeepsLeftToRightOrder 纯左到右文本的视觉顺序必须与逻辑顺序相同：
// canvas 依赖这一点把中文与拉丁字符按原顺序排版。
func TestStandinKeepsLeftToRightOrder(t *testing.T) {
	for _, s := range lgplStandinSamples {
		t.Run(s.name, func(t *testing.T) {
			runes := []rune(s.text)
			pbase := fribidi.CharType(fribidi.ON)
			vis, maxLevel := fribidi.LogicalToVisual(fribidi.DefaultFlags, runes, &pbase)
			if maxLevel != 0 {
				t.Errorf("最高层级 %d，期望 0", maxLevel)
			}
			if len(vis.Str) != len(runes) {
				t.Fatalf("视觉串长度 %d，期望 %d", len(vis.Str), len(runes))
			}
			for i := range runes {
				if vis.Str[i] != runes[i] {
					t.Errorf("位置 %d：视觉 %q，逻辑 %q", i, vis.Str[i], runes[i])
				}
				if vis.VisualToLogical[i] != i {
					t.Errorf("位置 %d：VisualToLogical %d，期望 %d", i, vis.VisualToLogical[i], i)
				}
			}
		})
	}
}

// TestStandinEmptyString 锁定空串的行为：canvas 会把空串交给 EmbeddingLevels，
// 替身不能 panic，且返回空层级。
func TestStandinEmptyString(t *testing.T) {
	pbase := fribidi.CharType(fribidi.ON)
	vis, maxLevel := fribidi.LogicalToVisual(fribidi.DefaultFlags, nil, &pbase)
	if maxLevel != 0 {
		t.Errorf("最高层级 %d，期望 0", maxLevel)
	}
	if len(vis.EmbeddingLevels) != 0 || len(vis.Str) != 0 || len(vis.VisualToLogical) != 0 {
		t.Errorf("空串应返回空的层级、视觉串与映射，实际 %d/%d/%d", len(vis.EmbeddingLevels), len(vis.Str), len(vis.VisualToLogical))
	}
	if levels := text.EmbeddingLevels(nil); len(levels) != 0 {
		t.Errorf("canvas EmbeddingLevels(nil) = %v，期望空", levels)
	}
}

// TestStandinItemizerSegmentsProjectText canvas 的 ScriptItemizer 在替身给出的
// 层级上分段：段数与每段的 Level 由此锁定。与上游 fribidi 的逐段对照只在隔离
// 副本里做（见 fx5-lgpl-regression.md）。
func TestStandinItemizerSegmentsProjectText(t *testing.T) {
	for _, s := range lgplStandinSamples {
		t.Run(s.name, func(t *testing.T) {
			runes := []rune(s.text)
			items := text.ScriptItemizer(runes, text.EmbeddingLevels(runes))
			if len(runes) == 0 {
				if len(items) != 0 {
					t.Fatalf("空串应得到 0 段，实际 %d 段", len(items))
				}
				return
			}
			if len(items) == 0 {
				t.Fatal("非空串应至少得到 1 段")
			}
			var joined string
			for i, item := range items {
				if item.Level != 0 {
					t.Errorf("第 %d 段 %q 的 Level 为 %d，期望 0", i, item.Text, item.Level)
				}
				joined += item.Text
			}
			if joined != s.text {
				t.Errorf("各段拼接为 %q，期望 %q（分段不得丢字或改字）", joined, s.text)
			}
		})
	}
}
