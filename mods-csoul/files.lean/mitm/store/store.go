// Package store 提供 MITM 中心（Repeater 重放 + 标签页 + 抓包历史）的持久化层。
//
// 与 A 现有 traffic 子系统一致，采用 sidecar SQLite（元数据索引）+ 内容寻址
// blob 文件树（body/raw 大包）的方案，而非 PostgreSQL——抓包/重放数据是高频
// 写入、大 body、需游标分页的类型，PG 并不合适（见 traffic/traffic.go 同款理由）。
//
// 设计要点（对齐 B 的 store 层，docs/SPEC-API.md）：
//   - 元数据与 body 分离：大包写文件，DB 只存 sha256；
//   - 时间统一 Unix 毫秒，索引即排序；
//   - 写入通过 writeMu 串行化，避免 SQLITE_BUSY；
//   - schema 内联、幂等（CREATE IF NOT EXISTS），随进程启动执行。
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// schema 在每次 Open 时执行；全部语句幂等。
const schema = `
CREATE TABLE IF NOT EXISTS flows (
    id            TEXT PRIMARY KEY,
    seq           INTEGER,
    source        TEXT NOT NULL DEFAULT 'replay',
    ts            INTEGER NOT NULL,
    duration_ms   INTEGER,
    method        TEXT NOT NULL,
    scheme        TEXT NOT NULL DEFAULT 'http',
    host          TEXT NOT NULL,
    port          INTEGER NOT NULL DEFAULT 80,
    path          TEXT NOT NULL DEFAULT '',
    query         TEXT NOT NULL DEFAULT '',
    http_version  TEXT NOT NULL DEFAULT '',
    req_headers   TEXT NOT NULL DEFAULT '[]',
    req_body_sha  TEXT,
    req_size      INTEGER NOT NULL DEFAULT 0,
    req_raw_sha   TEXT,
    status        INTEGER,
    resp_headers  TEXT NOT NULL DEFAULT '[]',
    resp_body_sha TEXT,
    resp_size     INTEGER NOT NULL DEFAULT 0,
    resp_raw_sha  TEXT,
    tls           TEXT,
    timings       TEXT,
    error         TEXT,
    tags          TEXT NOT NULL DEFAULT '[]',
    note          TEXT NOT NULL DEFAULT '',
    created_at    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_flows_ts ON flows(ts DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_flows_host ON flows(host);
CREATE INDEX IF NOT EXISTS idx_flows_method ON flows(method);
CREATE INDEX IF NOT EXISTS idx_flows_source ON flows(source);

-- counters：全局单调计数器（当前只用于 flows.seq，Burp 式包编号）。
CREATE TABLE IF NOT EXISTS counters (
    name TEXT PRIMARY KEY,
    val  INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS tabs (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    raw_request TEXT NOT NULL DEFAULT '',
    script_id   TEXT,
    highlights  TEXT,
    sort_order  INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_tabs_order ON tabs(sort_order, created_at);

CREATE TABLE IF NOT EXISTS blobs (    sha256     TEXT PRIMARY KEY,
    size       INTEGER NOT NULL,
    refcount   INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL
);
`

// Store 是 MITM 中心进程内唯一的持久化入口。
type Store struct {
	db    *sql.DB
	blobs *blobStore

	wmu sync.Mutex // 串行化写入，避免 SQLITE_BUSY
	now func() time.Time
}

// Open 打开（必要时创建）数据目录下的 sidecar SQLite 并应用 schema。
func Open(ctx context.Context, dir string) (*Store, error) {
	indexDir := filepath.Join(dir, "_index")
	blobDir := filepath.Join(dir, "_blobs")
	for _, d := range []string{dir, indexDir, blobDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, fmt.Errorf("mitm store: 创建数据目录失败: %w", err)
		}
	}

	index := filepath.Join(indexDir, "index.sqlite")
	dsn := index
	if !containsQuery(index) {
		dsn = "file:" + index + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("mitm store: 打开数据库失败: %w", err)
	}
	// sidecar SQLite 单实例低并发足够；保留小连接池避免写竞争。
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)

	s := &Store{
		db:    db,
		blobs: &blobStore{root: blobDir},
		now:   time.Now,
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("mitm store: 连接数据库失败: %w", err)
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("mitm store: 应用 schema 失败: %w", err)
	}
	if err := migrateFlowSeq(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("mitm store: 迁移 flow 编号失败: %w", err)
	}
	return s, nil
}

// migrateFlowSeq 给老库补 seq 列并按插入顺序回填（Burp 式包编号）。
//
// 老版本只有 ULID 主键、列表用 ts 排序，前端拿行号当编号，导致「最新一条永远
// 是 #1」。这里加持久序号：一次性回填 rowid（= 插入顺序），再把计数器对齐到
// 当前最大值；新库由 schema 直接建列，无需回填。
func migrateFlowSeq(ctx context.Context, db *sql.DB) error {
	var n int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pragma_table_info('flows') WHERE name='seq'`).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		if _, err := db.ExecContext(ctx, `ALTER TABLE flows ADD COLUMN seq INTEGER`); err != nil {
			return err
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE flows SET seq = rowid WHERE seq IS NULL`); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_flows_seq ON flows(seq DESC)`); err != nil {
		return err
	}
	// 计数器必须 >= 已有最大编号，否则新插入会撞号。
	// 注意：不能用 `SELECT MAX(seq) FROM flows WHERE NOT EXISTS(...)`——聚合查询在
	// WHERE 过滤成 0 行时仍会返回一行 NULL，导致每次启动都重复插入、撞 counters 主键。
	if _, err := db.ExecContext(ctx, `
INSERT INTO counters(name, val)
SELECT 'flow', COALESCE((SELECT MAX(seq) FROM flows), 0)
WHERE NOT EXISTS (SELECT 1 FROM counters WHERE name = 'flow')
ON CONFLICT(name) DO NOTHING`); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `
UPDATE counters SET val = (SELECT COALESCE(MAX(seq), 0) FROM flows)
 WHERE name = 'flow' AND val < (SELECT COALESCE(MAX(seq), 0) FROM flows)`)
	return err
}

func containsQuery(path string) bool {
	for i := 0; i < len(path); i++ {
		if path[i] == '?' {
			return true
		}
	}
	return false
}

// Close 关闭数据库连接。
func (s *Store) Close() error { return s.db.Close() }

// Ping 用于健康检查。
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// ---------------------------------------------------------------- blob store

// blobStore 用内容寻址文件树存储大包；sha256 即路径。
type blobStore struct{ root string }

func (b *blobStore) path(sha string) string {
	return filepath.Join(b.root, sha[0:2], sha[2:4], sha)
}

// put 写入内容寻址文件；已存在则直接复用。
func (b *blobStore) put(data []byte) (string, int64, error) {
	sha := sha256Hex(data)
	p := b.path(sha)
	if _, err := os.Stat(p); err == nil {
		return sha, int64(len(data)), nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", 0, fmt.Errorf("mitm store: 创建 blob 目录失败: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return "", 0, fmt.Errorf("mitm store: 创建临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return "", 0, fmt.Errorf("mitm store: 写入 blob 失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return "", 0, fmt.Errorf("mitm store: 关闭临时文件失败: %w", err)
	}
	if err := os.Rename(tmpName, p); err != nil {
		_ = os.Remove(tmpName)
		return "", 0, fmt.Errorf("mitm store: 落盘 blob 失败: %w", err)
	}
	return sha, int64(len(data)), nil
}

func (b *blobStore) get(sha string) ([]byte, error) {
	data, err := os.ReadFile(b.path(sha))
	if err != nil {
		return nil, fmt.Errorf("mitm store: 读取 blob %s 失败: %w", sha, err)
	}
	return data, nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ---------------------------------------------------------------- helpers

func marshalJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(b)
}

func nullIfEmpty(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func rawOrNil(v string) []byte {
	if v == "" {
		return nil
	}
	return []byte(v)
}
