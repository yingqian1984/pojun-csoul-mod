package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/chu0119/pojun/mitm/id"
)

const flowColumns = `id, COALESCE(seq,0), source, ts, duration_ms, method, scheme, host, port,
	path, COALESCE(query,''), COALESCE(http_version,''), status, req_headers, req_size,
	resp_headers, resp_size, COALESCE(tls,''), COALESCE(timings,''), COALESCE(error,''),
	COALESCE(tags,'[]'), COALESCE(note,''), created_at`

// Filter 是 flow 列表的查询条件；零值表示不过滤。
type Filter struct {
	Host   string
	Method string
	Source string
	Search string
	Status *int
	From   int64
	To     int64
	Limit  int
	Cursor string
}

type scanner interface{ Scan(dest ...any) error }

func scanFlow(sc scanner) (*Flow, error) {
	var (
		f           Flow
		duration    sql.NullInt64
		status      sql.NullInt64
		reqHeaders  string
		respHeaders string
		tls         string
		timings     string
		errJSON     string
		tags        string
	)
	err := sc.Scan(
		&f.ID, &f.Seq, &f.Source, &f.TS, &duration, &f.Method, &f.Scheme,
		&f.Host, &f.Port, &f.Path, &f.Query, &f.HTTPVersion, &status,
		&reqHeaders, &f.ReqSize, &respHeaders, &f.RespSize,
		&tls, &timings, &errJSON, &tags, &f.Note, &f.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	if duration.Valid {
		v := duration.Int64
		f.DurationMS = &v
	}
	if status.Valid {
		v := int(status.Int64)
		f.Status = &v
	}
	f.ReqHeaders = decodeHeaders(reqHeaders)
	f.RespHeaders = decodeHeaders(respHeaders)
	f.Tags = decodeTags(tags)
	if tls != "" {
		f.TLS = []byte(tls)
	}
	if timings != "" {
		f.Timings = []byte(timings)
	}
	if errJSON != "" {
		f.Error = []byte(errJSON)
	}
	return &f, nil
}

// InsertFlow 写入一条 flow：先落 blob，再写元数据；同一事务内维护引用计数。
func (s *Store) InsertFlow(ctx context.Context, f *Flow) error {
	if f.Source == "" {
		f.Source = "replay"
	}
	if f.ID == "" {
		f.ID = id.New("flw")
	}
	now := s.now().UnixMilli()
	if f.TS == 0 {
		f.TS = now
	}
	if f.CreatedAt == 0 {
		f.CreatedAt = now
	}

	s.wmu.Lock()
	defer s.wmu.Unlock()

	type blobMeta struct {
		sha  string
		size int64
	}
	metas := make([]blobMeta, 0, 4)
	save := func(data []byte, dst *string) error {
		if len(data) == 0 {
			return nil
		}
		sha, size, err := s.blobs.put(data)
		if err != nil {
			return err
		}
		*dst = sha
		metas = append(metas, blobMeta{sha: sha, size: size})
		return nil
	}
	if err := save(f.ReqBody, &f.reqBodySHA); err != nil {
		return err
	}
	if err := save(f.ReqRaw, &f.reqRawSHA); err != nil {
		return err
	}
	if err := save(f.RespBody, &f.respBodySHA); err != nil {
		return err
	}
	if err := save(f.RespRaw, &f.respRawSHA); err != nil {
		return err
	}
	if f.ReqSize == 0 && len(f.ReqRaw) > 0 {
		f.ReqSize = int64(len(f.ReqRaw))
	}
	if f.RespSize == 0 && len(f.RespRaw) > 0 {
		f.RespSize = int64(len(f.RespRaw))
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("mitm store: 开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, m := range metas {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO blobs(sha256, size, refcount, created_at) VALUES(?, ?, 0, ?)
			 ON CONFLICT(sha256) DO NOTHING`, m.sha, m.size, now); err != nil {
			return fmt.Errorf("mitm store: 写入 blob 元数据失败: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE blobs SET refcount = refcount + 1 WHERE sha256 = ?`, m.sha); err != nil {
			return fmt.Errorf("mitm store: 更新 blob 引用失败: %w", err)
		}
	}

	// Burp 式包编号：在事务内取号，保证并发写入不重号；删除不回收。
	var seq int64
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO counters(name, val) VALUES ('flow', 1)
		ON CONFLICT(name) DO UPDATE SET val = val + 1
		RETURNING val`).Scan(&seq); err != nil {
		return fmt.Errorf("mitm store: 分配 flow 编号失败: %w", err)
	}
	f.Seq = seq

	_, err = tx.ExecContext(ctx, `INSERT INTO flows (
			id, seq, source, ts, duration_ms, method, scheme, host, port, path, query,
			http_version, req_headers, req_body_sha, req_size, req_raw_sha, status, resp_headers,
			resp_body_sha, resp_size, resp_raw_sha, tls, timings, error, tags, note, created_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		f.ID, f.Seq, f.Source, f.TS, f.DurationMS, f.Method, f.Scheme, f.Host, f.Port,
		f.Path, f.Query, f.HTTPVersion, marshalHeaders(f.ReqHeaders), nullIfEmpty(f.reqBodySHA),
		f.ReqSize, nullIfEmpty(f.reqRawSHA), f.Status, marshalHeaders(f.RespHeaders),
		nullIfEmpty(f.respBodySHA), f.RespSize, nullIfEmpty(f.respRawSHA),
		nullIfEmpty(string(f.TLS)), nullIfEmpty(string(f.Timings)), nullIfEmpty(string(f.Error)),
		marshalJSON(f.Tags), f.Note, f.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("mitm store: 写入 flow 失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("mitm store: 提交 flow 失败: %w", err)
	}
	return nil
}

// GetFlow 读取单条 flow；withBodies 为 true 时一并加载请求/响应体与原文。
func (s *Store) GetFlow(ctx context.Context, flowID string, withBodies bool) (*Flow, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+flowColumns+`,
		COALESCE(req_body_sha,''), COALESCE(req_raw_sha,''),
		COALESCE(resp_body_sha,''), COALESCE(resp_raw_sha,'')
		FROM flows WHERE id = ?`, flowID)

	var (
		f                                              Flow
		duration                                       sql.NullInt64
		status                                         sql.NullInt64
		reqHeaders                                     string
		respHeaders                                    string
		tls, timings, errJSON, tags                    string
		reqBodySHA, reqRawSHA, respBodySHA, respRawSHA string
	)
	err := row.Scan(
		&f.ID, &f.Seq, &f.Source, &f.TS, &duration, &f.Method, &f.Scheme,
		&f.Host, &f.Port, &f.Path, &f.Query, &f.HTTPVersion, &status,
		&reqHeaders, &f.ReqSize, &respHeaders, &f.RespSize,
		&tls, &timings, &errJSON, &tags, &f.Note, &f.CreatedAt,
		&reqBodySHA, &reqRawSHA, &respBodySHA, &respRawSHA,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("mitm store: 读取 flow 失败: %w", err)
	}
	if duration.Valid {
		v := duration.Int64
		f.DurationMS = &v
	}
	if status.Valid {
		v := int(status.Int64)
		f.Status = &v
	}
	f.ReqHeaders = decodeHeaders(reqHeaders)
	f.RespHeaders = decodeHeaders(respHeaders)
	f.Tags = decodeTags(tags)
	f.TLS = rawOrNil(tls)
	f.Timings = rawOrNil(timings)
	f.Error = rawOrNil(errJSON)
	f.reqBodySHA, f.reqRawSHA = reqBodySHA, reqRawSHA
	f.respBodySHA, f.respRawSHA = respBodySHA, respRawSHA

	if withBodies {
		if f.ReqBody, err = s.loadBlob(f.reqBodySHA); err != nil {
			return nil, err
		}
		if f.ReqRaw, err = s.loadBlob(f.reqRawSHA); err != nil {
			return nil, err
		}
		if f.RespBody, err = s.loadBlob(f.respBodySHA); err != nil {
			return nil, err
		}
		if f.RespRaw, err = s.loadBlob(f.respRawSHA); err != nil {
			return nil, err
		}
	}
	return &f, nil
}

// CountFlows 统计符合筛选条件的记录总数（忽略游标）。
func (s *Store) CountFlows(ctx context.Context, filter Filter) (int64, error) {
	where, args := flowWhere(filter, false)
	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM flows WHERE `+where, args...).Scan(&total); err != nil {
		return 0, fmt.Errorf("mitm store: 统计 flow 总数失败: %w", err)
	}
	return total, nil
}

func flowWhere(filter Filter, withCursor bool) (string, []any) {
	var (
		where []string
		args  []any
	)
	if filter.Host != "" {
		where = append(where, "host = ?")
		args = append(args, filter.Host)
	}
	if filter.Method != "" {
		where = append(where, "method = ?")
		args = append(args, strings.ToUpper(filter.Method))
	}
	if filter.Source != "" {
		where = append(where, "source = ?")
		args = append(args, filter.Source)
	}
	if filter.Status != nil {
		where = append(where, "status = ?")
		args = append(args, *filter.Status)
	}
	if filter.Search != "" {
		where = append(where, "(host LIKE ? OR path LIKE ?)")
		like := "%" + filter.Search + "%"
		args = append(args, like, like)
	}
	if filter.From > 0 {
		where = append(where, "ts >= ?")
		args = append(args, filter.From)
	}
	if filter.To > 0 {
		where = append(where, "ts <= ?")
		args = append(args, filter.To)
	}
	if withCursor && filter.Cursor != "" {
		if seq, err := decodeCursor(filter.Cursor); err == nil {
			where = append(where, "seq < ?")
			args = append(args, seq)
		}
	}
	if len(where) == 0 {
		return "1=1", args
	}
	return strings.Join(where, " AND "), args
}

// ListFlows 按 seq 倒序返回一页结果与下一页游标（Burp 式：最新编号在最前）。
func (s *Store) ListFlows(ctx context.Context, filter Filter) ([]*Flow, string, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}

	where, args := flowWhere(filter, true)

	q := `SELECT ` + flowColumns + ` FROM flows WHERE ` + where +
		` ORDER BY seq DESC LIMIT ?`
	args = append(args, limit+1)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, "", fmt.Errorf("mitm store: 查询 flow 列表失败: %w", err)
	}
	defer rows.Close()

	out := make([]*Flow, 0, limit)
	for rows.Next() {
		f, err := scanFlow(rows)
		if err != nil {
			return nil, "", fmt.Errorf("mitm store: 解析 flow 行失败: %w", err)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("mitm store: 遍历 flow 失败: %w", err)
	}

	var next string
	if len(out) > limit {
		out = out[:limit]
		next = encodeCursor(out[len(out)-1].Seq)
	}
	return out, next, nil
}

// DeleteFlow 删除一条 flow 并递减其 blob 引用计数。
func (s *Store) DeleteFlow(ctx context.Context, flowID string) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("mitm store: 开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var shas []string
	rows, err := tx.QueryContext(ctx, `SELECT COALESCE(req_body_sha,''), COALESCE(req_raw_sha,''),
		COALESCE(resp_body_sha,''), COALESCE(resp_raw_sha,'') FROM flows WHERE id = ?`, flowID)
	if err != nil {
		return fmt.Errorf("mitm store: 查询 flow blob 失败: %w", err)
	}
	for rows.Next() {
		var a, b, c, d string
		if err := rows.Scan(&a, &b, &c, &d); err != nil {
			_ = rows.Close()
			return fmt.Errorf("mitm store: 解析 flow blob 失败: %w", err)
		}
		for _, sha := range []string{a, b, c, d} {
			if sha != "" {
				shas = append(shas, sha)
			}
		}
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("mitm store: 遍历 flow blob 失败: %w", err)
	}

	res, err := tx.ExecContext(ctx, `DELETE FROM flows WHERE id = ?`, flowID)
	if err != nil {
		return fmt.Errorf("mitm store: 删除 flow 失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	for _, sha := range shas {
		if _, err := tx.ExecContext(ctx,
			`UPDATE blobs SET refcount = MAX(refcount - 1, 0) WHERE sha256 = ?`, sha); err != nil {
			return fmt.Errorf("mitm store: 更新 blob 引用失败: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("mitm store: 提交删除失败: %w", err)
	}
	return nil
}

func (s *Store) loadBlob(sha string) ([]byte, error) {
	if sha == "" {
		return nil, nil
	}
	return s.blobs.get(sha)
}

// ClearFlows 清空全部抓包/重放记录，并回收所有 blob 文件。返回删除条数。
func (s *Store) ClearFlows(ctx context.Context) (int64, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()

	res, err := s.db.ExecContext(ctx, `DELETE FROM flows`)
	if err != nil {
		return 0, fmt.Errorf("mitm store: 清空 flows 失败: %w", err)
	}
	n, _ := res.RowsAffected()
	// 清空后编号重新从 1 开始（Burp 的「清空会话」语义）。
	if _, err := s.db.ExecContext(ctx, `DELETE FROM counters WHERE name = 'flow'`); err != nil {
		return n, fmt.Errorf("mitm store: 重置 flow 编号失败: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM blobs`); err != nil {
		return n, fmt.Errorf("mitm store: 清空 blob 元数据失败: %w", err)
	}
	// 回收内容寻址文件树（重建空目录）。
	if err := os.RemoveAll(s.blobs.root); err != nil {
		return n, fmt.Errorf("mitm store: 删除 blob 目录失败: %w", err)
	}
	if err := os.MkdirAll(s.blobs.root, 0o755); err != nil {
		return n, fmt.Errorf("mitm store: 重建 blob 目录失败: %w", err)
	}
	return n, nil
}

// ---------------------------------------------------------------- cursors

func encodeCursor(seq int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(seq, 10)))
}

func decodeCursor(v string) (int64, error) {
	raw, err := base64.RawURLEncoding.DecodeString(v)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(string(raw), 10, 64)
}
