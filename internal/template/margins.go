package template

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// 纸张尺寸（mm）：A4 横版。边距与版心几何统一以毫米计。
const (
	PageWidthMM  = 297.0
	PageHeightMM = 210.0
)

// 版式名：按模板 ID 前缀归类。
const (
	LayoutSimple   = "simple"
	LayoutStandard = "standard"
)

// Margins 是一个模板的四边边距（mm）：表格外框（版心）距纸张四边的距离。
// 表格宽度 = PageWidthMM − Left − Right；表格高度 = PageHeightMM − Top − Bottom。
type Margins struct {
	Left   float64 `json:"left"`
	Right  float64 `json:"right"`
	Top    float64 `json:"top"`
	Bottom float64 `json:"bottom"`
}

// IsZero 报告四边是否全为 0。零值表示「用该模板的默认边距」——
// 合法边距的 Top ≥ 22、Bottom ≥ 12，不会与用户设置冲突。
func (m Margins) IsZero() bool {
	return m.Left == 0 && m.Right == 0 && m.Top == 0 && m.Bottom == 0
}

// LayoutOf 按模板 ID 前缀判断版式：standard-a4-* 为标准版，其余为简明版。
func LayoutOf(templateID string) string {
	if strings.HasPrefix(templateID, "standard-a4-") {
		return LayoutStandard
	}
	return LayoutSimple
}

// DefaultMargins 返回某模板的默认边距，等于 v0.7.12 的现状几何：
// 简明 {12,12,30,26}（210 − (26 + 154) = 30、formY = 26、marginX = 12）；
// 标准 {12,12,36,26}（210 − (26 + 148) = 36）。未注册模板返回零值。
func DefaultMargins(templateID string) Margins {
	if !Valid(templateID) {
		return Margins{}
	}
	switch LayoutOf(templateID) {
	case LayoutStandard:
		return Margins{Left: 12, Right: 12, Top: 36, Bottom: 26}
	default:
		return Margins{Left: 12, Right: 12, Top: 30, Bottom: 26}
	}
}

// MarginLimits 是某版式允许的边距范围与版心最小尺寸（mm）。
type MarginLimits struct {
	Min, Max                    Margins
	MinFormWidth, MinFormHeight float64
}

// LimitsFor 返回某模板所属版式的边距范围与版心最小尺寸。每边范围之外
// 还要求 PageWidthMM − Left − Right ≥ MinFormWidth（简明 left+right ≤ 97、
// 标准 left+right ≤ 77）与 PageHeightMM − Top − Bottom ≥ MinFormHeight
// （两者 top+bottom ≤ 150）。
func LimitsFor(templateID string) MarginLimits {
	if LayoutOf(templateID) == LayoutStandard {
		return MarginLimits{
			Min:           Margins{Left: 0, Right: 0, Top: 30, Bottom: 12},
			Max:           Margins{Left: 50, Right: 50, Top: 120, Bottom: 120},
			MinFormWidth:  220,
			MinFormHeight: 60,
		}
	}
	// 下限理由：top 下限保证 20pt 标题不越出纸顶；bottom 下限保证签字基线
	// （form.Y − 9）与文字降部不离纸；表格宽下限保证简明粘贴区提示文字/
	// 大写底栏与标准 11 单位格「数字+单位」对（≈9.5mm）放得下；表格高下限
	// 保证简明竖栏 50mm 行高与标准 36mm 底行之外仍留粘贴区。
	return MarginLimits{
		Min:           Margins{Left: 0, Right: 0, Top: 22, Bottom: 12},
		Max:           Margins{Left: 60, Right: 60, Top: 120, Bottom: 120},
		MinFormWidth:  200,
		MinFormHeight: 60,
	}
}

// ErrInvalidMargins 表示边距不合法（非有限数、越界或版心过小）。
var ErrInvalidMargins = errors.New("边距不合法")

// ErrInvalidTemplate 表示模板 ID 未注册。
var ErrInvalidTemplate = errors.New("未知的模板")

// ValidateMargins 校验某模板的边距：逐边有限且在 [Min, Max]、版心宽/高
// 不低于下限。按 left→right→top→bottom→宽→高的固定顺序报第一个错，
// 错误信息为中文并带具体数字与限值。
func ValidateMargins(templateID string, m Margins) error {
	if !Valid(templateID) {
		return fmt.Errorf("%w：%q", ErrInvalidTemplate, templateID)
	}
	lim := LimitsFor(templateID)
	check := func(name string, value, min, max float64) error {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return fmt.Errorf("%w：%s不是有限数", ErrInvalidMargins, name)
		}
		if value < min {
			return fmt.Errorf("%w：%s %gmm 小于下限 %gmm", ErrInvalidMargins, name, value, min)
		}
		if value > max {
			return fmt.Errorf("%w：%s %gmm 大于上限 %gmm", ErrInvalidMargins, name, value, max)
		}
		return nil
	}
	if err := check("左边距", m.Left, lim.Min.Left, lim.Max.Left); err != nil {
		return err
	}
	if err := check("右边距", m.Right, lim.Min.Right, lim.Max.Right); err != nil {
		return err
	}
	if err := check("上边距", m.Top, lim.Min.Top, lim.Max.Top); err != nil {
		return err
	}
	if err := check("下边距", m.Bottom, lim.Min.Bottom, lim.Max.Bottom); err != nil {
		return err
	}
	if maxSum := PageWidthMM - lim.MinFormWidth; m.Left+m.Right > maxSum {
		return fmt.Errorf("%w：左边距 %gmm + 右边距 %gmm 超过上限 %gmm（表格宽至少 %gmm）",
			ErrInvalidMargins, m.Left, m.Right, maxSum, lim.MinFormWidth)
	}
	if maxSum := PageHeightMM - lim.MinFormHeight; m.Top+m.Bottom > maxSum {
		return fmt.Errorf("%w：上边距 %gmm + 下边距 %gmm 超过上限 %gmm（表格高至少 %gmm）",
			ErrInvalidMargins, m.Top, m.Bottom, maxSum, lim.MinFormHeight)
	}
	return nil
}

// SameFieldSet 报告两个模板是否都已注册且字段 key 集合（非顺序）完全相同。
func SameFieldSet(aID, bID string) bool {
	a, aOK := Get(aID)
	b, bOK := Get(bID)
	if !aOK || !bOK || len(a.Fields) != len(b.Fields) {
		return false
	}
	keys := make(map[string]struct{}, len(a.Fields))
	for _, f := range a.Fields {
		keys[f.Key] = struct{}{}
	}
	for _, f := range b.Fields {
		if _, ok := keys[f.Key]; !ok {
			return false
		}
	}
	return true
}

// Switchable 按注册顺序返回与 id 字段 key 集合相同、且不是自身的模板副本；
// id 未注册时返回 nil。8 个内置模板应得 4 对（简明 ↔ 标准）。
func Switchable(id string) []Template {
	if !Valid(id) {
		return nil
	}
	var out []Template
	for _, t := range registry {
		if t.ID == id {
			continue
		}
		if SameFieldSet(id, t.ID) {
			out = append(out, clone(t))
		}
	}
	return out
}
