// Package slip 定义粘贴单模型与校验：模板绑定、公共字段与模板专有字段的
// 必填规则、来源枚举，以及 active→voided 状态机。持久化在 internal/store。
package slip

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// Source 标识粘贴单的录入来源。
type Source string

// 支持的录入来源。
const (
	SourceDesktop Source = "desktop"
	SourceMobile  Source = "mobile"
)

// Status 是粘贴单状态；状态机只允许 active→voided。
type Status string

// 全部合法状态。
const (
	StatusActive Status = "active"
	StatusVoided Status = "voided"
)

// 校验与状态机错误。调用方用 errors.Is 判别。
var (
	ErrSummaryRequired = errors.New("摘要不能为空")
	ErrSummaryTooShort = errors.New("摘要太短")
	ErrSummaryTooLong  = errors.New("摘要太长")
	ErrHandlerRequired = errors.New("经办人不能为空")
	ErrInvalidSource   = errors.New("来源必须是 desktop 或 mobile")
	ErrInvalidStatus   = errors.New("未知的粘贴单状态")
	ErrNotActive       = errors.New("只有有效状态的粘贴单才能作废")
	ErrInvalidAmount   = errors.New("金额不合法")
	ErrInvalidDate     = errors.New("日期不合法")
	ErrInvalidTemplate = errors.New("未知的模板")
	// ErrAttachmentsRequired 表示附件数未填；超出范围归入 ErrInvalidAttachments。
	ErrAttachmentsRequired = errors.New("附件数不能为空")
	ErrInvalidAttachments  = errors.New("附件数不合法")
	// ErrFieldRequired 表示模板专有字段缺失；错误信息携带字段 key 与标签。
	ErrFieldRequired = errors.New("必填项未填")
	// ErrFieldTooLong 表示经办人或模板专有字段超出长度上限。
	ErrFieldTooLong = errors.New("字段内容过长")
	// ErrIncompatibleTemplate 表示目标模板的字段 key 集合与当前模板不同，不能切换。
	ErrIncompatibleTemplate = errors.New("目标模板与当前模板的字段不一致，不能切换")
	// ErrSwitchNotActive 表示只有有效状态的粘贴单才能切换模板。
	ErrSwitchNotActive = errors.New("只有有效状态的粘贴单才能切换模板")
)

const (
	// AmountMaxCents 是金额上限：999,999,999.99 元，即 99,999,999,999 分。
	// 取这个值而不是整 10 亿元，是因为整数部分最多 9 位，标准版的 11 个大写
	// 格位最高到「亿」位，恰好能完整呈现大写；≥ 10 亿元时整数部分
	// 达 10 位，超出亿位的高位会被丢弃、整个整数部分都不印。
	AmountMaxCents int64 = 99_999_999_999
	// SummaryMinRunes 是摘要的有效字符数下限：去除所有空白（含全角空格
	// U+3000）后至少这么多字符，摘要才算把一件事说清楚。
	SummaryMinRunes = 6
	// SummaryMaxRunes 是摘要的字符数上限：按码点计、空白也算字（首尾空白已由
	// Normalize 去除）。与下限不同口径——下限问「说没说清楚」，上限问「纸面
	// 装不装得下」，排版占位的是字符本身。给纸面容量留余量；仍超出格位的
	// 部分在 PDF 里截断为省略号。
	SummaryMaxRunes = 120
	// AttachmentsMax 是附件数上限。
	AttachmentsMax = 9999
	// NameMaxRunes 是姓名类字段的长度上限：经办人与模板专有字段值（证明人等
	// 姓名）共用这一个值——纸面上两者都是姓名栏，容量相同。按码点计、空白
	// 也算字（首尾空白已由 Normalize 去除）。两端表单不自带常量，由
	// GET /api/settings/template 与 GET /api/template/current 下发。
	NameMaxRunes = 20
)

// Slip 是一张已持久化的粘贴单。VoidedAt 仅在作废后非空。
// TemplateID 在建单时绑定；有效单可在字段 key 集合完全相同的模板间切换
// （只改版式，字段值原样保留），已作废单不可改。Attachments 为 nil 表示未填
// （旧数据）；Extra 是模板专有字段值（旧数据为空 map）。
// AmountCents 与 SlipDate 为 nil 表示未填（旧数据），日期存储格式为
// YYYY-MM-DD，读出时为零时 UTC。
type Slip struct {
	ID          string
	TemplateID  string
	Summary     string
	Handler     string
	Source      Source
	Status      Status
	CreatedAt   time.Time
	UpdatedAt   time.Time
	VoidedAt    *time.Time
	AmountCents *int64
	SlipDate    *time.Time
	Attachments *int
	Extra       map[string]string
}

// Draft 是新建粘贴单的输入；ID 与时间戳由 store 分配。
// TemplateID 必须是已注册模板；SlipDate 为 nil 时 store 缺省取服务器当天。
// Extra 只保留 TemplateID 声明的专有字段（Normalize 时丢弃其余 key 与公共
// 字段的 key——公共字段走顶层列，不经 extra 存储）。
type Draft struct {
	TemplateID  string
	Summary     string
	Handler     string
	Source      Source
	AmountCents *int64
	SlipDate    *time.Time
	Attachments *int
	Extra       map[string]string
}

// Normalize 去除必填文本的首尾空白，并把来源规范为小写；
// 同时按草稿绑定的模板丢弃 extra 里该模板未声明的 key 与公共字段的 key。
func (d Draft) Normalize() Draft {
	out := d
	out.TemplateID = strings.TrimSpace(d.TemplateID)
	out.Summary = strings.TrimSpace(d.Summary)
	out.Handler = strings.TrimSpace(d.Handler)
	out.Source = Source(strings.ToLower(strings.TrimSpace(string(d.Source))))
	out.Extra = normalizeExtra(d.Extra, out.TemplateID)
	return out
}

// normalizeExtra 修剪专有字段值的首尾空白并复制一份，调用方后续修改原 map
// 不会影响已规范化的草稿；空值条目直接丢弃。模板未声明的 key 与公共字段
// （Core）的 key 一并丢弃：公共字段各有自己的顶层列（摘要、经办人、金额、
// 日期、附件数），不经 extra 存储——把它们留在 extra 里既让同一份数据有两个
// 来源、绕过顶层的长度校验，也让单据响应随请求体膨胀。客户端可能按旧模板
// 提交（桌面切了模板而手机页没刷新），把别的模板的专有字段写进本单既污染
// 数据，也不会印在纸上。模板未知时（非法 template_id，交由 Validate 报错）
// 原样保留，不做猜测。读路径不经过这里，库里已有的未知 key 仍原样读出。
func normalizeExtra(extra map[string]string, templateID string) map[string]string {
	if len(extra) == 0 {
		return nil
	}
	tmpl, known := template.Get(templateID)
	out := make(map[string]string, len(extra))
	for k, v := range extra {
		if known {
			if f, ok := template.Field(tmpl, k); !ok || f.Core {
				continue
			}
		}
		if v = strings.TrimSpace(v); v != "" {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Validate 校验模板、必填项、来源取值与金额/日期/附件数范围。先用 Normalize
// 处理输入（Normalize 已按模板丢弃未声明的专有字段 key 与公共字段 key）。
// 校验规则来自模板定义：公共字段对所有模板一致，模板专有字段按模板的
// Required 判定。只在建单时调用——旧数据不满足新规则时原样保留。
func (d Draft) Validate() error {
	tmpl, ok := template.Get(d.TemplateID)
	if !ok {
		return fmt.Errorf("%w：%q", ErrInvalidTemplate, d.TemplateID)
	}

	if d.Summary == "" {
		return ErrSummaryRequired
	}
	if n := EffectiveRunes(d.Summary); n < SummaryMinRunes {
		return fmt.Errorf("%w：摘要去掉空白后只有 %d 个字，至少要 %d 个字", ErrSummaryTooShort, n, SummaryMinRunes)
	}
	if n := utf8.RuneCountInString(d.Summary); n > SummaryMaxRunes {
		return fmt.Errorf("%w：摘要最多 %d 个字，当前 %d 个字", ErrSummaryTooLong, SummaryMaxRunes, n)
	}
	if d.Handler == "" {
		return ErrHandlerRequired
	}
	if n := utf8.RuneCountInString(d.Handler); n > NameMaxRunes {
		return fmt.Errorf("%w：经办人最多 %d 个字，当前 %d 个字", ErrFieldTooLong, NameMaxRunes, n)
	}
	if d.AmountCents == nil {
		return fmt.Errorf("%w：金额不能为空", ErrInvalidAmount)
	}
	if *d.AmountCents <= 0 || *d.AmountCents > AmountMaxCents {
		return fmt.Errorf("%w：%d 分（允许 1–%d 分）", ErrInvalidAmount, *d.AmountCents, AmountMaxCents)
	}
	if d.SlipDate != nil {
		if y := d.SlipDate.Year(); y < 1900 || y > 2100 {
			return fmt.Errorf("%w：年份 %d 超出 1900–2100", ErrInvalidDate, y)
		}
	}
	if d.Attachments == nil {
		return ErrAttachmentsRequired
	}
	if *d.Attachments < 0 || *d.Attachments > AttachmentsMax {
		return fmt.Errorf("%w：%d（允许 0–%d）", ErrInvalidAttachments, *d.Attachments, AttachmentsMax)
	}

	for _, f := range tmpl.Fields {
		if f.Core {
			continue
		}
		value := d.Extra[f.Key]
		if value == "" {
			if f.Required {
				return fmt.Errorf("%w：%s（%s）", ErrFieldRequired, f.Key, f.Label)
			}
			continue
		}
		if n := utf8.RuneCountInString(value); n > NameMaxRunes {
			return fmt.Errorf("%w：%s（%s）有 %d 个字，最多 %d 个", ErrFieldTooLong, f.Key, f.Label, n, NameMaxRunes)
		}
	}

	switch d.Source {
	case SourceDesktop, SourceMobile:
		return nil
	default:
		return fmt.Errorf("%w：%q", ErrInvalidSource, d.Source)
	}
}

// EffectiveRunes 返回 s 去掉所有空白字符（含全角空格 U+3000 与换行）后的
// 字符数。摘要的有效字数按此计算，前端计数与服务端校验共用同一口径。
func EffectiveRunes(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		n++
	}
	return n
}

// Valid 报告状态是否为已知取值。
func (s Status) Valid() bool {
	return s == StatusActive || s == StatusVoided
}

// Void 把粘贴单置为已作废。状态机仅允许 active→voided，
// 重复作废返回 ErrNotActive。
func (s *Slip) Void(at time.Time) error {
	if s.Status != StatusActive {
		return fmt.Errorf("%w（当前状态 %q）", ErrNotActive, s.Status)
	}
	voidedAt := at
	s.Status = StatusVoided
	s.VoidedAt = &voidedAt
	s.UpdatedAt = at
	return nil
}

// idPattern 匹配 PS-YYYYMMDD-NNNN 形式的粘贴单 ID。序号至少 4 位；
// 当日超过 9999 张后 FormatID 的 %04d 会产出更宽的序号，仍视为合法。
var idPattern = regexp.MustCompile(`^PS-\d{8}-\d{4,}$`)

// ValidID 报告 id 是否符合 PS-YYYYMMDD-NNNN 格式。
func ValidID(id string) bool {
	return idPattern.MatchString(id)
}

// FormatID 按 PS-YYYYMMDD-NNNN 组装粘贴单 ID；日期取 day 的本地日期，
// seq 为当日序号（自 1 起）。
func FormatID(day time.Time, seq int) string {
	return fmt.Sprintf("PS-%s-%04d", day.Format("20060102"), seq)
}
