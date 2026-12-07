package store

import "encoding/json"

// ErrNotFound 表示资源不存在。
var ErrNotFound = errNotFound{}

type errNotFound struct{}

func (errNotFound) Error() string { return "store: 资源不存在" }

// Header 保留原始名称大小写与顺序；不要用 map 替代。
type Header struct {
	N string `json:"n"`
	V string `json:"v"`
}

// Flow 是一条重放记录（Repeater 的发送结果）。
//
// ReqBody/RespBody/ReqRaw/RespRaw 只在 GetFlow(withBodies=true) 时填充，
// 其余场景为 nil（列表页不需要把大包搬进内存）。
type Flow struct {
	ID          string          `json:"id"`
	Seq         int64           `json:"seq"`    // Burp 式自增编号：插入时分配，删除不回收，清空后重新从 1 开始
	Source      string          `json:"source"` // replay | import | evidence
	TS          int64           `json:"ts"`     // Unix 毫秒
	DurationMS  *int64          `json:"durationMs,omitempty"`
	Method      string          `json:"method"`
	Scheme      string          `json:"scheme"`
	Host        string          `json:"host"`
	Port        int             `json:"port"`
	Path        string          `json:"path"`
	Query       string          `json:"query,omitempty"`
	HTTPVersion string          `json:"httpVersion"`
	ReqHeaders  []Header        `json:"reqHeaders,omitempty"`
	ReqSize     int64           `json:"reqSize"`
	Status      *int            `json:"status,omitempty"`
	RespHeaders []Header        `json:"respHeaders,omitempty"`
	RespSize    int64           `json:"respSize"`
	TLS         json.RawMessage `json:"tls,omitempty"`
	Timings     json.RawMessage `json:"timings,omitempty"`
	Error       json.RawMessage `json:"error,omitempty"`
	Tags        []string        `json:"tags,omitempty"`
	Note        string          `json:"note,omitempty"`
	CreatedAt   int64           `json:"createdAt"`

	ReqBody  []byte `json:"-"`
	RespBody []byte `json:"-"`
	ReqRaw   []byte `json:"-"`
	RespRaw  []byte `json:"-"`

	// 内部引用，不参与序列化。
	reqBodySHA  string
	reqRawSHA   string
	respBodySHA string
	respRawSHA  string
}

// Tab 是 Repeater 的持久化标签页。
type Tab struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	RawRequest string `json:"rawRequest"`
	ScriptID   string `json:"scriptId,omitempty"`
	// Highlights 是高亮标记的 JSON（请求 + 各视图的响应），由前端生成、服务端原样保存。
	Highlights json.RawMessage `json:"highlights,omitempty"`
	SortOrder  int             `json:"sortOrder"`
	CreatedAt  int64           `json:"createdAt"`
	UpdatedAt  int64           `json:"updatedAt"`
}

func marshalHeaders(h []Header) string {
	if len(h) == 0 {
		return "[]"
	}
	return marshalJSON(h)
}

func decodeHeaders(raw string) []Header {
	if raw == "" || raw == "null" {
		return nil
	}
	var h []Header
	if err := json.Unmarshal([]byte(raw), &h); err != nil {
		return nil
	}
	return h
}

func decodeTags(raw string) []string {
	if raw == "" || raw == "null" {
		return nil
	}
	var t []string
	if err := json.Unmarshal([]byte(raw), &t); err != nil {
		return nil
	}
	return t
}
