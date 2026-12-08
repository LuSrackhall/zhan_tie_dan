package pdfgen

import "github.com/tdewolff/canvas"

// 墨色常量：全项目唯一来源。预印内容（框线、标题、栏名、单位字、签字线、
// 占位提示、英文副标签）用 InkPreprinted，动态录入内容（日期数字、摘要、
// 金额小写、大写、姓名、附件数）用 InkTyped。两个模板共用这一套颜色。
var (
	// InkPreprinted 是预印绿：取自用户表单照片实测 #4E8D7D，为保证白纸上
	// 的打印对比度取略深一档。
	InkPreprinted = canvas.Hex("#3F7F6E")
	// InkTyped 是动态内容墨色：纯黑。
	InkTyped = canvas.Hex("#000000")
)
