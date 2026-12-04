// Package slip 定义粘贴单模型与校验：摘要/经办人必填、来源枚举、
// 以及 active→voided 状态机。持久化在 internal/store。
package slip

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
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
	ErrHandlerRequired = errors.New("经办人不能为空")
	ErrInvalidSource   = errors.New("来源必须是 desktop 或 mobile")
	ErrInvalidStatus   = errors.New("未知的粘贴单状态")
	ErrNotActive       = errors.New("只有有效状态的粘贴单才能作废")
	ErrInvalidAmount   = errors.New("金额不合法")
	ErrInvalidDate     = errors.New("日期不合法")
)

// AmountMaxCents 是金额上限：10 亿元，即 10^11 分。
const AmountMaxCents int64 = 100_000_000_000

// Slip 是一张已持久化的粘贴单。VoidedAt 仅在作废后非空。
// AmountCents 为 nil 表示未填金额（旧数据或旧客户端建的单一律如此）；
// SlipDate 为 nil 表示未填日期，存储格式为 YYYY-MM-DD，读出时为零时 UTC。
type Slip struct {
	ID          string
	Summary     string
	Handler     string
	Source      Source
	Status      Status
	CreatedAt   time.Time
	UpdatedAt   time.Time
	VoidedAt    *time.Time
	AmountCents *int64
	SlipDate    *time.Time
}

// Draft 是新建粘贴单的输入；ID 与时间戳由 store 分配。
// AmountCents 为 nil 允许建单（兼容旧客户端）；SlipDate 为 nil 时
// store 缺省取服务器当天。
type Draft struct {
	Summary     string
	Handler     string
	Source      Source
	AmountCents *int64
	SlipDate    *time.Time
}

// Normalize 去除必填文本的首尾空白，并把来源规范为小写。
func (d Draft) Normalize() Draft {
	return Draft{
		Summary:     strings.TrimSpace(d.Summary),
		Handler:     strings.TrimSpace(d.Handler),
		Source:      Source(strings.ToLower(strings.TrimSpace(string(d.Source)))),
		AmountCents: d.AmountCents,
		SlipDate:    d.SlipDate,
	}
}

// Validate 校验必填项、来源取值与金额/日期范围。先用 Normalize 处理输入。
// 金额与日期都可省略（nil）：金额留空兼容旧客户端，日期由 store 补当天。
func (d Draft) Validate() error {
	if d.Summary == "" {
		return ErrSummaryRequired
	}
	if d.Handler == "" {
		return ErrHandlerRequired
	}
	if d.AmountCents != nil && (*d.AmountCents < 0 || *d.AmountCents > AmountMaxCents) {
		return fmt.Errorf("%w：%d 分（允许 0–%d 分）", ErrInvalidAmount, *d.AmountCents, AmountMaxCents)
	}
	if d.SlipDate != nil {
		if y := d.SlipDate.Year(); y < 1900 || y > 2100 {
			return fmt.Errorf("%w：年份 %d 超出 1900–2100", ErrInvalidDate, y)
		}
	}
	switch d.Source {
	case SourceDesktop, SourceMobile:
		return nil
	default:
		return fmt.Errorf("%w：%q", ErrInvalidSource, d.Source)
	}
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
