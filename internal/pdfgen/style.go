package pdfgen

// Style 是粘贴单的打印样式（持久化在 config.json 的 print.style 字段）。
type Style string

const (
	// StyleGreenA4 是现行绿印 A4 横版样式（默认，版式蓝本 template.html）。
	StyleGreenA4 Style = "green-a4"
	// StyleClassicA4 是白底黑框 A4 横版「原始凭证粘贴单」样式
	//（参照「A4 原始单据粘贴单横版 1601」表单照片实现）。
	StyleClassicA4 Style = "classic-a4"
)

// ValidStyle 报告 style 是否为已知打印样式。
func ValidStyle(style Style) bool {
	return style == StyleGreenA4 || style == StyleClassicA4
}
