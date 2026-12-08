// Package store 负责 SQLite 持久化（modernc.org/sqlite，无 CGO）：
// 数据目录与库文件管理、迁移、以及 slip 的增查列与作废。
//
// 并发约定：进程内通过单连接串行化（database/sql 连接池上限 1），
// 跨进程写冲突由 busy_timeout(5000) 与 BEGIN IMMEDIATE（_txlock=immediate）
// 兜底，因此 ID 分配等“读-改-写”在同一事务内是安全的。
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// DBFileName 是数据目录下的数据库文件名。
const DBFileName = "zhan-tie-dan.db"

// ErrNotFound 表示指定 ID 的粘贴单不存在。
var ErrNotFound = errors.New("粘贴单不存在")

// Store 封装 SQLite 连接；零值不可用，请用 Open 或 OpenFile。
type Store struct {
	db *sql.DB
	// now 是时钟，测试可替换以获得确定性时间。
	now func() time.Time
}

// Open 打开数据目录下的数据库（目录与库文件不存在时创建）并完成迁移。
// dataDir 由 config 决定：Windows %LOCALAPPDATA%\ZhanTieDan，dev 模式 ./data。
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建数据目录 %s：%w", dataDir, err)
	}
	return OpenFile(filepath.Join(dataDir, DBFileName))
}

// OpenFile 打开指定路径的数据库文件并完成迁移。测试用临时库走这里。
func OpenFile(dbPath string) (*Store, error) {
	db, err := sql.Open("sqlite", sqliteDSN(dbPath))
	if err != nil {
		return nil, fmt.Errorf("打开数据库 %s：%w", dbPath, err)
	}
	// 单机桌面应用：一条连接足够，天然串行化本进程的读写。
	db.SetMaxOpenConns(1)

	s := &Store{db: db, now: time.Now}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, fmt.Errorf("迁移数据库 %s：%w", dbPath, err)
	}
	return s, nil
}

// Close 关闭底层数据库连接。
func (s *Store) Close() error {
	return s.db.Close()
}

// sqliteDSN 组装 modernc.org/sqlite 的连接串：WAL、NORMAL 同步、
// 写锁等待 5s，事务一律 BEGIN IMMEDIATE。
func sqliteDSN(dbPath string) string {
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Set("_txlock", "immediate")
	return dbPath + "?" + q.Encode()
}

// migrations 按版本顺序保存迁移；每项是一组单语句 SQL。
// 已应用数量记录在 PRAGMA user_version，只增不改——历史条目只能追加，
// 不能修改，否则旧库不会重放变更。
var migrations = [][]string{
	{
		`CREATE TABLE IF NOT EXISTS slips (
			id         TEXT PRIMARY KEY,
			summary    TEXT NOT NULL,
			handler    TEXT NOT NULL,
			source     TEXT NOT NULL CHECK (source IN ('desktop', 'mobile')),
			status     TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'voided')),
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			voided_at  INTEGER
		)`,
		`CREATE INDEX IF NOT EXISTS idx_slips_created_at ON slips(created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_slips_status ON slips(status)`,
		`CREATE TABLE IF NOT EXISTS slip_sequences (
			day TEXT PRIMARY KEY,
			seq INTEGER NOT NULL
		)`,
	},
	{
		// v2：金额与日期为可选字段；旧行升级后保持 NULL（未填）。
		`ALTER TABLE slips ADD COLUMN amount_cents INTEGER`,
		`ALTER TABLE slips ADD COLUMN slip_date TEXT`,
	},
	{
		// v3：模板绑定。旧行全部归到 photo-a4（对应原默认绿印样式），
		// 附件数未填（NULL），专有字段为空（{}）。旧行不满足新校验规则
		// （如摘要不足 6 字）也原样保留——新规则只在建单时校验。
		`ALTER TABLE slips ADD COLUMN template_id TEXT NOT NULL DEFAULT 'photo-a4'`,
		`ALTER TABLE slips ADD COLUMN attachments INTEGER`,
		`ALTER TABLE slips ADD COLUMN extra TEXT NOT NULL DEFAULT '{}'`,
		`CREATE INDEX IF NOT EXISTS idx_slips_template_id ON slips(template_id)`,
	},
	{
		// v4：模板 ID 改名。旧模板按签名人语义重映射：照片版（经办人+证明人）
		// → simple-a4-hw，1601 版（报销人）→ standard-a4-rb。只改数据，
		// 不改 v3 的列定义与默认值。
		`UPDATE slips SET template_id = 'simple-a4-hw' WHERE template_id = 'photo-a4'`,
		`UPDATE slips SET template_id = 'standard-a4-rb' WHERE template_id = 'scan1601-a4'`,
	},
}

// SchemaVersion 返回本程序支持的最新数据库 schema 版本（迁移总数）。
func SchemaVersion() int {
	return len(migrations)
}

// migrate 应用尚未执行的迁移；重复打开同一库不会重复建表。
func (s *Store) migrate(ctx context.Context) error {
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("读取 schema 版本：%w", err)
	}
	if version > len(migrations) {
		return fmt.Errorf("数据库 schema 版本 %d 高于本程序支持的 %d，请升级应用", version, len(migrations))
	}
	for v := version; v < len(migrations); v++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("迁移 v%d 开启事务：%w", v+1, err)
		}
		for _, stmt := range migrations[v] {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				tx.Rollback()
				return fmt.Errorf("迁移 v%d：%w", v+1, err)
			}
		}
		// PRAGMA 不支持参数占位，版本号来自常量数组长度，无注入面。
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", v+1)); err != nil {
			tx.Rollback()
			return fmt.Errorf("迁移 v%d 记录版本：%w", v+1, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("迁移 v%d 提交：%w", v+1, err)
		}
	}
	return nil
}
