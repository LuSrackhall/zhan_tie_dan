package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/slip"
)

// slipColumns 是读取 slip 的固定列序，与 scanSlip 对应。
const slipColumns = `id, summary, handler, source, status, created_at, updated_at, voided_at`

// CreateSlip 校验草稿、在同一事务内分配当日序号 ID 并落库。
// 校验失败返回 slip 包的哨兵错误，不触碰数据库。
func (s *Store) CreateSlip(ctx context.Context, d slip.Draft) (slip.Slip, error) {
	d = d.Normalize()
	if err := d.Validate(); err != nil {
		return slip.Slip{}, err
	}

	now := s.now()
	day := now.Format("20060102")

	tx, err := s.db.BeginTx(ctx, nil) // _txlock=immediate：事务开始即持写锁
	if err != nil {
		return slip.Slip{}, fmt.Errorf("开启事务：%w", err)
	}
	defer tx.Rollback()

	var seq int64
	if err := tx.QueryRowContext(ctx,
		`INSERT INTO slip_sequences(day, seq) VALUES(?, 1)
		 ON CONFLICT(day) DO UPDATE SET seq = seq + 1
		 RETURNING seq`, day).Scan(&seq); err != nil {
		return slip.Slip{}, fmt.Errorf("分配当日序号：%w", err)
	}

	sl := slip.Slip{
		ID:        slip.FormatID(now, int(seq)),
		Summary:   d.Summary,
		Handler:   d.Handler,
		Source:    d.Source,
		Status:    slip.StatusActive,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO slips(`+slipColumns+`) VALUES(?, ?, ?, ?, ?, ?, ?, NULL)`,
		sl.ID, sl.Summary, sl.Handler, string(sl.Source), string(sl.Status),
		toMillis(sl.CreatedAt), toMillis(sl.UpdatedAt)); err != nil {
		return slip.Slip{}, fmt.Errorf("写入粘贴单：%w", err)
	}
	if err := tx.Commit(); err != nil {
		return slip.Slip{}, fmt.Errorf("提交事务：%w", err)
	}
	return sl, nil
}

// GetSlip 按 ID 读取一张粘贴单；不存在时返回 ErrNotFound。
func (s *Store) GetSlip(ctx context.Context, id string) (slip.Slip, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+slipColumns+` FROM slips WHERE id = ?`, id)
	sl, err := scanSlip(row, id)
	if err != nil {
		return slip.Slip{}, err
	}
	return sl, nil
}

// ListSlips 列出粘贴单，按创建时间新到旧；status 为空表示全部，
// 否则只返回该状态（active|voided）。
func (s *Store) ListSlips(ctx context.Context, status slip.Status) ([]slip.Slip, error) {
	query := `SELECT ` + slipColumns + ` FROM slips`
	var args []any
	if status != "" {
		if !status.Valid() {
			return nil, fmt.Errorf("%w：%q", slip.ErrInvalidStatus, status)
		}
		query += ` WHERE status = ?`
		args = append(args, string(status))
	}
	query += ` ORDER BY created_at DESC, id DESC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("查询粘贴单列表：%w", err)
	}
	defer rows.Close()

	var out []slip.Slip
	for rows.Next() {
		sl, err := scanSlip(rows, "")
		if err != nil {
			return nil, err
		}
		out = append(out, sl)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历粘贴单列表：%w", err)
	}
	return out, nil
}

// VoidSlip 把有效粘贴单置为已作废。不存在返回 ErrNotFound，
// 已作废再作废返回 slip.ErrNotActive。
func (s *Store) VoidSlip(ctx context.Context, id string) (slip.Slip, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return slip.Slip{}, fmt.Errorf("开启事务：%w", err)
	}
	defer tx.Rollback()

	row := tx.QueryRowContext(ctx, `SELECT `+slipColumns+` FROM slips WHERE id = ?`, id)
	sl, err := scanSlip(row, id)
	if err != nil {
		return slip.Slip{}, err
	}
	if err := sl.Void(s.now()); err != nil {
		return slip.Slip{}, err
	}

	res, err := tx.ExecContext(ctx,
		`UPDATE slips SET status = ?, updated_at = ?, voided_at = ? WHERE id = ?`,
		string(sl.Status), toMillis(sl.UpdatedAt), toMillis(*sl.VoidedAt), sl.ID)
	if err != nil {
		return slip.Slip{}, fmt.Errorf("作废粘贴单：%w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return slip.Slip{}, fmt.Errorf("作废粘贴单：%w", err)
	} else if n != 1 {
		return slip.Slip{}, fmt.Errorf("作废粘贴单：预期更新 1 行，实际 %d 行（%s）", n, sl.ID)
	}
	if err := tx.Commit(); err != nil {
		return slip.Slip{}, fmt.Errorf("提交事务：%w", err)
	}
	return sl, nil
}

// rowScanner 抽象 *sql.Row 与 *sql.Rows 的共同 Scan。
type rowScanner interface {
	Scan(dest ...any) error
}

// scanSlip 把一行记录读成 slip.Slip；id 仅用于 NotFound 报错信息。
func scanSlip(row rowScanner, id string) (slip.Slip, error) {
	var (
		sl             slip.Slip
		source, status string
		createdMs      int64
		updatedMs      int64
		voidedMs       sql.NullInt64
	)
	if err := row.Scan(&sl.ID, &sl.Summary, &sl.Handler, &source, &status,
		&createdMs, &updatedMs, &voidedMs); err != nil {
		if errors.Is(err, sql.ErrNoRows) && id != "" {
			return slip.Slip{}, fmt.Errorf("%w：%s", ErrNotFound, id)
		}
		return slip.Slip{}, fmt.Errorf("读取粘贴单：%w", err)
	}
	sl.Source = slip.Source(source)
	sl.Status = slip.Status(status)
	sl.CreatedAt = fromMillis(createdMs)
	sl.UpdatedAt = fromMillis(updatedMs)
	if voidedMs.Valid {
		voidedAt := fromMillis(voidedMs.Int64)
		sl.VoidedAt = &voidedAt
	}
	return sl, nil
}

// toMillis/fromMillis 以 Unix 毫秒（UTC）作为数据库时间表示，
// 排序语义正确且往返无时区歧义。
func toMillis(t time.Time) int64 { return t.UnixMilli() }

func fromMillis(ms int64) time.Time { return time.UnixMilli(ms).UTC() }
