package pdfgen

// 版式几何，单位一律为毫米（mm），坐标系原点在纸张左下角、y 轴向上。
// 所有数字都来自版式蓝本 template.html 的 CSS 规则；CSS 像素按 1px = 25.4/96 mm 换算。

const (
	// PageW、PageH 是 A4 横版纸张尺寸。
	PageW = 297.0
	PageH = 210.0

	// 页边距：CSS .paper { padding: 9mm 12mm 11mm }（上 右 下 左）。
	MarginTop    = 9.0
	MarginRight  = 12.0
	MarginBottom = 11.0
	MarginLeft   = 12.0

	HeaderH = 17.0 // .header { height: 17mm }
	SideW   = 33.0 // .form { grid-template-columns: 1fr 33mm }
	BottomH = 24.0 // .form { grid-template-rows: 1fr 24mm }

	// 线宽：外框与主要分隔 1.3px ≈ 0.35mm（实现方案定稿），细分隔 1px ≈ 0.26mm。
	StrokeHeavy = 0.35
	StrokeLight = 0.26
)

// Rect 是左下角为 (X, Y) 的矩形，单位 mm。
type Rect struct {
	X, Y, W, H float64
}

// Top 返回矩形上边线的 y 坐标。
func (r Rect) Top() float64 { return r.Y + r.H }

// Right 返回矩形右边线的 x 坐标。
func (r Rect) Right() float64 { return r.X + r.W }

// CenterX 返回矩形水平中心。
func (r Rect) CenterX() float64 { return r.X + r.W/2 }

// CenterY 返回矩形垂直中心。
func (r Rect) CenterY() float64 { return r.Y + r.H/2 }

// 右侧竖栏各格的下标（自上而下）。
const (
	SideFeeName  = iota // 费用名称（印摘要）
	SideAmount          // 金额
	SideTotal           // 合计
	SideApproval        // 领导审批
	SideAttach          // 附单据
	sideCount
)

// 底部横栏各格的下标（自左而右）。
const (
	BottomUpper   = iota // 合计人民币（大写）
	BottomLeader         // 负责人
	BottomReview         // 复核
	BottomAudit          // 审核
	BottomHandler        // 报销人（印经办人）
	bottomCount
)

// Layout 是一次渲染用到的全部版式几何。
type Layout struct {
	Page        Rect
	Header      Rect
	Form        Rect
	PasteArea   Rect
	SideCells   [sideCount]Rect
	BottomCells [bottomCount]Rect
}

// DefaultLayout 按蓝本 CSS 推导出整页几何。
func DefaultLayout() Layout {
	contentW := PageW - MarginLeft - MarginRight
	contentH := PageH - MarginTop - MarginBottom

	formTop := PageH - MarginTop - HeaderH
	formH := contentH - HeaderH
	form := Rect{X: MarginLeft, Y: formTop - formH, W: contentW, H: formH}

	mainW := contentW - SideW
	pasteH := formH - BottomH
	paste := Rect{X: MarginLeft, Y: form.Y + BottomH, W: mainW, H: pasteH}

	// .side-strip { grid-template-rows: 1.7fr .8fr .7fr 1.3fr .9fr }
	sideFractions := [sideCount]float64{1.7, 0.8, 0.7, 1.3, 0.9}
	var side [sideCount]Rect
	y := paste.Top()
	for i, f := range sideFractions {
		h := pasteH * f / 5.4
		side[i] = Rect{X: paste.Right(), Y: y - h, W: SideW, H: h}
		y -= h
	}

	// .bottom-band { grid-template-columns: 1fr 27mm 25mm 25mm 30mm }
	bottomWidths := [bottomCount]float64{contentW - 27 - 25 - 25 - 30, 27, 25, 25, 30}
	var bottom [bottomCount]Rect
	x := MarginLeft
	for i, w := range bottomWidths {
		bottom[i] = Rect{X: x, Y: form.Y, W: w, H: BottomH}
		x += w
	}

	return Layout{
		Page:        Rect{X: 0, Y: 0, W: PageW, H: PageH},
		Header:      Rect{X: MarginLeft, Y: form.Top(), W: contentW, H: HeaderH},
		Form:        form,
		PasteArea:   paste,
		SideCells:   side,
		BottomCells: bottom,
	}
}
