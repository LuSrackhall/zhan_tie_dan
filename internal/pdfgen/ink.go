package pdfgen

import (
	"fmt"
	"image/color"
	"regexp"

	"github.com/tdewolff/canvas"
)

// 墨色常量：全项目唯一来源。预印内容（框线、标题、栏名、单位字、签字线、
// 占位提示、英文副标签）用 InkPreprinted（可被配置覆盖），动态录入内容
// （日期数字、摘要、金额小写、大写、附件数）用 InkTyped，签名姓名用固定的
// InkSignatureName。所有模板共用这一套颜色。
var (
	// InkPreprinted 是预印绿的默认值：取自用户表单照片实测 #4E8D7D，为保证
	// 白纸上的打印对比度取略深一档。实际渲染色由 Options.Ink 覆盖。
	InkPreprinted = canvas.Hex("#3F7F6E")
	// InkTyped 是动态内容墨色：纯黑。
	InkTyped = canvas.Hex("#000000")
	// InkSignatureName 是签名姓名的固定浅灰：白纸上可读、手写覆盖自然，
	// 不随预印色配置变化。
	InkSignatureName = canvas.Hex("#A6A6A6")
)

var inkHexPattern = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// parseInk 校验并解析 #RRGGBB 形式的预印墨色。
func parseInk(s string) (color.RGBA, error) {
	if !inkHexPattern.MatchString(s) {
		return color.RGBA{}, fmt.Errorf("pdfgen: 无效的墨色 %q（应为 #RRGGBB）", s)
	}
	return canvas.Hex(s), nil
}
