// MITM 中心（Repeater）HTTP 层：把 B 平台的「存储 + 查询 + 证据 + CA」移植到 A。
//
// 路由前缀 /api/mitm/*，走 A 的 JWT 鉴权（requireAuth）。数据存 sidecar SQLite
// （mitm/store），重放引擎用 mitm/httpreplay（字节级保真，直连目标，不经过 A 的
// 记录代理）。不搬 B 的 proxy 引擎、脚本化、截图证据（见交接文档第 5/7 节）。
package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	mitmcenter "github.com/chu0119/pojun/mitm"
	"github.com/chu0119/pojun/mitm/evidence"
	"github.com/chu0119/pojun/mitm/httpreplay"
	"github.com/chu0119/pojun/mitm/importer"
	"github.com/chu0119/pojun/mitm/store"
)

// mitmClient 是字节级重放引擎（无状态）。
var mitmClient = &httpreplay.Client{}

// mitmCenter 返回 MITM 中心（未初始化时为 nil）。
func (s *Server) mitmCenter() *mitmcenter.Center { return s.m.Mitm() }

// registerMitmRoutes 在 /api/mitm/* 下注册 Repeater 相关路由。由 Handler() 调用。
func (s *Server) registerMitmRoutes(mux *http.ServeMux) {
	// flows（抓包/重放历史）
	mux.HandleFunc("GET /api/mitm/flows", s.handleMitmListFlows)
	mux.HandleFunc("DELETE /api/mitm/flows", s.handleMitmClearFlows)
	mux.HandleFunc("GET /api/mitm/flows/{id}", s.handleMitmGetFlow)
	mux.HandleFunc("DELETE /api/mitm/flows/{id}", s.handleMitmDeleteFlow)
	mux.HandleFunc("GET /api/mitm/flows/{id}/raw", s.handleMitmFlowRaw)

	// replay / import
	mux.HandleFunc("POST /api/mitm/replay", s.handleMitmReplay)
	mux.HandleFunc("POST /api/mitm/import", s.handleMitmImport)

	// tabs（Repeater 标签页）
	mux.HandleFunc("GET /api/mitm/tabs", s.handleMitmListTabs)
	mux.HandleFunc("POST /api/mitm/tabs", s.handleMitmCreateTab)
	mux.HandleFunc("GET /api/mitm/tabs/{id}", s.handleMitmGetTab)
	mux.HandleFunc("PATCH /api/mitm/tabs/{id}", s.handleMitmPatchTab)
	mux.HandleFunc("DELETE /api/mitm/tabs/{id}", s.handleMitmDeleteTab)
	mux.HandleFunc("PUT /api/mitm/tabs/{id}/highlights", s.handleMitmPutTabHighlights)

	// evidence（时间取证）
	mux.HandleFunc("GET /api/mitm/evidence", s.handleMitmEvidence)
	mux.HandleFunc("GET /api/mitm/evidence/sources", s.handleMitmEvidenceSources)
	mux.HandleFunc("GET /api/mitm/evidence/snapshot/{id}", s.handleMitmEvidenceSnapshot)

	// 抓包代理控制（监听端口、MITM 解密、抓包落 flows）
	mux.HandleFunc("GET /api/mitm/proxy", s.handleMitmProxyStatus)
	mux.HandleFunc("POST /api/mitm/proxy/start", s.handleMitmProxyStart)
	mux.HandleFunc("POST /api/mitm/proxy/stop", s.handleMitmProxyStop)
	mux.HandleFunc("POST /api/mitm/proxy/insecure", s.handleMitmProxyInsecure)
	mux.HandleFunc("POST /api/mitm/proxy/bypass", s.handleMitmProxyBypass)
	mux.HandleFunc("POST /api/mitm/proxy/capture-policy", s.handleMitmProxyCapturePolicy)

	// CA 下载（MITM 中心自己的 CA）
	mux.HandleFunc("GET /api/mitm/ca.pem", s.handleMitmCAPEM)
	mux.HandleFunc("GET /api/mitm/ca.crt", s.handleMitmCACRT)
}

func (s *Server) mitmOrErr(w http.ResponseWriter) *store.Store {
	c := s.mitmCenter()
	if c == nil {
		writeErr(w, http.StatusServiceUnavailable, "MITM 中心未初始化")
		return nil
	}
	return c.Store
}

// ---------------------------------------------------------------- flows

type mitmFlowListResponse struct {
	Items      []*store.Flow `json:"items"`
	NextCursor string        `json:"nextCursor,omitempty"`
	Total      int64         `json:"total"`
	HasMore    bool          `json:"hasMore"`
}

func (s *Server) handleMitmListFlows(w http.ResponseWriter, r *http.Request) {
	st := s.mitmOrErr(w)
	if st == nil {
		return
	}
	q := r.URL.Query()
	f := store.Filter{
		Host:   q.Get("host"),
		Method: q.Get("method"),
		Source: q.Get("source"),
		Search: q.Get("q"),
		Cursor: q.Get("cursor"),
		Limit:  atoiDefault(q.Get("limit"), 50),
	}
	if v := q.Get("status"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			f.Status = &n
		}
	}
	if v := q.Get("from"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			f.From = n
		}
	}
	if v := q.Get("to"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			f.To = n
		}
	}

	items, next, err := st.ListFlows(r.Context(), f)
	if err != nil {
		writeInternalError(w, "mitm list flows", err)
		return
	}
	if items == nil {
		items = []*store.Flow{}
	}
	total, err := st.CountFlows(r.Context(), f)
	if err != nil {
		total = 0
	}
	writeJSON(w, http.StatusOK, mitmFlowListResponse{Items: items, NextCursor: next, Total: total, HasMore: next != ""})
}

func (s *Server) handleMitmGetFlow(w http.ResponseWriter, r *http.Request) {
	st := s.mitmOrErr(w)
	if st == nil {
		return
	}
	withBodies := r.URL.Query().Get("body") == "1"
	f, err := st.GetFlow(r.Context(), r.PathValue("id"), withBodies)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "flow 不存在")
		return
	}
	if err != nil {
		writeInternalError(w, "mitm get flow", err)
		return
	}
	resp := struct {
		*store.Flow
		Bodies *mitmFlowBodies `json:"bodies,omitempty"`
	}{Flow: f}
	if withBodies {
		resp.Bodies = newMitmFlowBodies(f)
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleMitmClearFlows 清空全部抓包/重放记录（需 confirm）。
func (s *Server) handleMitmClearFlows(w http.ResponseWriter, r *http.Request) {
	st := s.mitmOrErr(w)
	if st == nil {
		return
	}
	var in struct {
		Confirm bool `json:"confirm"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	if !in.Confirm {
		writeErr(w, http.StatusBadRequest, "清空全部数据需 {\"confirm\": true}")
		return
	}
	n, err := st.ClearFlows(r.Context())
	if err != nil {
		writeInternalError(w, "mitm clear flows", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": n})
}

func (s *Server) handleMitmDeleteFlow(w http.ResponseWriter, r *http.Request) {
	st := s.mitmOrErr(w)
	if st == nil {
		return
	}
	err := st.DeleteFlow(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "flow 不存在")
		return
	}
	if err != nil {
		writeInternalError(w, "mitm delete flow", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMitmFlowRaw(w http.ResponseWriter, r *http.Request) {
	st := s.mitmOrErr(w)
	if st == nil {
		return
	}
	f, err := st.GetFlow(r.Context(), r.PathValue("id"), true)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "flow 不存在")
		return
	}
	if err != nil {
		writeInternalError(w, "mitm flow raw", err)
		return
	}
	side := r.URL.Query().Get("side")
	var data []byte
	name := "request"
	switch side {
	case "req":
		data = f.ReqRaw
	case "resp", "":
		data = f.RespRaw
		name = "response"
	default:
		writeErr(w, http.StatusBadRequest, "side 只能是 req 或 resp")
		return
	}
	ct := "text/plain; charset=utf-8"
	if !utf8.Valid(data) {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Disposition", `attachment; filename="`+f.ID+`-`+name+`.http"`)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// mitmFlowBodies 把原始字节转成前端可直接显示的形式：合法 UTF-8 给文本，否则 base64。
type mitmFlowBodies struct {
	ReqRaw      string `json:"reqRaw,omitempty"`
	RespRaw     string `json:"respRaw,omitempty"`
	ReqBody     string `json:"reqBody,omitempty"`
	RespBody    string `json:"respBody,omitempty"`
	ReqRawB64   string `json:"reqRawBase64,omitempty"`
	RespRawB64  string `json:"respRawBase64,omitempty"`
	ReqBodyB64  string `json:"reqBodyBase64,omitempty"`
	RespBodyB64 string `json:"respBodyBase64,omitempty"`
}

func newMitmFlowBodies(f *store.Flow) *mitmFlowBodies {
	b := &mitmFlowBodies{}
	b.ReqRaw, b.ReqRawB64 = viewText(f.ReqRaw)
	b.RespRaw, b.RespRawB64 = viewText(f.RespRaw)
	b.ReqBody, b.ReqBodyB64 = viewText(f.ReqBody)
	b.RespBody, b.RespBodyB64 = viewText(f.RespBody)
	return b
}

func viewText(data []byte) (text, b64 string) {
	if len(data) == 0 {
		return "", ""
	}
	if utf8.Valid(data) {
		return string(data), ""
	}
	return "", base64.StdEncoding.EncodeToString(data)
}

// ---------------------------------------------------------------- replay

type mitmReplayTarget struct {
	Scheme string `json:"scheme"`
	Host   string `json:"host"`
	Port   int    `json:"port"`
}

type mitmReplayRequest struct {
	Raw           string           `json:"raw"`
	Target        mitmReplayTarget `json:"target"`
	InsecureTLS   bool             `json:"insecureTLS"`
	SNI           string           `json:"sni"`
	UpstreamProxy string           `json:"upstreamProxy"`
	Save          *bool            `json:"save"`
}

type mitmReplayResponse struct {
	FlowID     string                 `json:"flowId,omitempty"`
	Proto      string                 `json:"proto,omitempty"`
	Status     int                    `json:"status,omitempty"`
	Reason     string                 `json:"reason,omitempty"`
	Headers    []httpreplay.Header    `json:"headers,omitempty"`
	BodyText   string                 `json:"bodyText,omitempty"`
	BodyBase64 string                 `json:"bodyBase64,omitempty"`
	Truncated  bool                   `json:"truncated"`
	Timings    httpreplay.Timings     `json:"timings"`
	Error      *httpreplay.Error      `json:"error,omitempty"`
	Warnings   []httpreplay.Warning   `json:"warnings,omitempty"`
	DurationMS int64                  `json:"durationMs"`
}

func (s *Server) handleMitmReplay(w http.ResponseWriter, r *http.Request) {
	st := s.mitmOrErr(w)
	if st == nil {
		return
	}
	var in mitmReplayRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不合法: "+err.Error())
		return
	}
	if strings.TrimSpace(in.Raw) == "" {
		writeErr(w, http.StatusBadRequest, "raw 不能为空")
		return
	}

	opts := httpreplay.Options{InsecureTLS: in.InsecureTLS, SNI: in.SNI, UpstreamProxy: in.UpstreamProxy}
	if in.Target.Host != "" {
		t := targetFromMitm(&in.Target)
		opts.FallbackURL = t.Scheme + "://" + net.JoinHostPort(t.Host, strconv.Itoa(t.Port))
	}

	res := mitmClient.Send(r.Context(), []byte(in.Raw), opts)
	out := mitmReplayResponse{
		Timings:    res.Timings,
		Error:      res.Err,
		DurationMS: res.Timings.TotalMS,
	}
	if res.Response != nil {
		out.Proto = res.Response.Proto
		out.Status = res.Response.Status
		out.Reason = res.Response.Reason
		out.Headers = res.Response.Headers
		out.Truncated = res.Response.Truncated
		out.Warnings = res.Response.Warnings
		out.BodyText, out.BodyBase64 = viewText(res.Response.Body)
	}
	if res.Request != nil {
		out.Warnings = append(out.Warnings, res.Request.Warnings...)
	}

	// 落库：只要请求已发出就记录
	save := in.Save == nil || *in.Save
	if save && res.Request != nil && res.Request.URL.Host != "" {
		flow := flowFromResult(&res)
		if err := st.InsertFlow(r.Context(), flow); err == nil {
			out.FlowID = flow.ID
		} else {
			log.Printf("[mitm] replay 落库失败: %v", err)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func targetFromMitm(t *mitmReplayTarget) httpreplay.Target {
	if t == nil || t.Host == "" {
		return httpreplay.Target{}
	}
	scheme := t.Scheme
	if scheme == "" {
		scheme = "http"
	}
	host, port := t.Host, t.Port
	if h, p, err := net.SplitHostPort(host); err == nil {
		host = h
		if n, perr := strconv.Atoi(p); perr == nil {
			port = n
		}
	}
	if port == 0 {
		if scheme == "https" {
			port = 443
		} else {
			port = 80
		}
	}
	return httpreplay.Target{Scheme: scheme, Host: host, Port: port}
}

// flowFromResult 把重放引擎结果转换为可入库的 flow。
func flowFromResult(res *httpreplay.Result) *store.Flow {
	req := res.Request
	f := &store.Flow{
		Source:      "replay",
		Method:      req.Method,
		Scheme:      req.URL.Scheme,
		Host:        req.URL.Host,
		Port:        req.URL.Port,
		Path:        req.URL.Path,
		HTTPVersion: req.Proto,
		ReqHeaders:  convHeaders(req.Headers),
		ReqRaw:      req.Raw,
		ReqBody:     req.Body,
	}
	if i := indexQuery(req.URL.Path); i >= 0 {
		f.Path, f.Query = req.URL.Path[:i], req.URL.Path[i+1:]
	}
	if res.Response != nil {
		status := res.Response.Status
		f.Status = &status
		f.RespHeaders = convHeaders(res.Response.Headers)
		f.RespRaw = res.Response.Raw
		f.RespBody = res.Response.Body
		f.RespSize = int64(len(res.Response.Raw))
	}
	if res.Err != nil {
		b, _ := json.Marshal(res.Err)
		f.Error = b
	}
	tj, _ := json.Marshal(res.Timings)
	f.Timings = tj
	d := res.Timings.TotalMS
	f.DurationMS = &d
	return f
}

func convHeaders(hs []httpreplay.Header) []store.Header {
	if hs == nil {
		return nil
	}
	out := make([]store.Header, len(hs))
	for i, h := range hs {
		out[i] = store.Header{N: h.Name, V: h.Value}
	}
	return out
}

func indexQuery(p string) int {
	for i := 0; i < len(p); i++ {
		if p[i] == '?' {
			return i
		}
	}
	return -1
}

// ---------------------------------------------------------------- import

type mitmImportRequest struct {
	Format     string `json:"format"` // curl | har
	Content    string `json:"content"`
	CreateTabs *bool  `json:"createTabs"`
}

type mitmImportResponse struct {
	Tabs     []*store.Tab `json:"tabs"`
	Requests []struct {
		Raw    string `json:"raw"`
		Method string `json:"method"`
		URL    string `json:"url"`
	} `json:"requests"`
	Warnings []string `json:"warnings,omitempty"`
}

func (s *Server) handleMitmImport(w http.ResponseWriter, r *http.Request) {
	st := s.mitmOrErr(w)
	if st == nil {
		return
	}
	var in mitmImportRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不合法: "+err.Error())
		return
	}
	if in.Content == "" {
		writeErr(w, http.StatusBadRequest, "content 不能为空")
		return
	}
	var (
		res *importer.Result
		err error
	)
	switch in.Format {
	case "curl":
		res, err = importer.FromCurl(in.Content)
	case "har":
		res, err = importer.FromHAR([]byte(in.Content), 50)
	default:
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("未知格式 %q（支持 curl | har）", in.Format))
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	out := mitmImportResponse{Warnings: res.Warnings}
	for _, req := range res.Requests {
		out.Requests = append(out.Requests, struct {
			Raw    string `json:"raw"`
			Method string `json:"method"`
			URL    string `json:"url"`
		}{Raw: req.Raw, Method: req.Method, URL: req.URL})
	}

	if in.CreateTabs == nil || *in.CreateTabs {
		for i, req := range res.Requests {
			name := req.Method + " " + shortLabel(req.URL)
			if len(res.Requests) > 1 {
				name = fmt.Sprintf("%s #%d", name, i+1)
			}
			tab := &store.Tab{Name: name, RawRequest: req.Raw}
			if err := st.InsertTab(r.Context(), tab); err == nil {
				out.Tabs = append(out.Tabs, tab)
			}
		}
	}
	if out.Tabs == nil {
		out.Tabs = []*store.Tab{}
	}
	writeJSON(w, http.StatusOK, out)
}

func shortLabel(rawURL string) string {
	for _, prefix := range []string{"https://", "http://"} {
		if len(rawURL) > len(prefix) && rawURL[:len(prefix)] == prefix {
			rawURL = rawURL[len(prefix):]
			break
		}
	}
	if len(rawURL) > 60 {
		rawURL = rawURL[:60] + "…"
	}
	return rawURL
}

// ---------------------------------------------------------------- tabs

func (s *Server) handleMitmListTabs(w http.ResponseWriter, r *http.Request) {
	st := s.mitmOrErr(w)
	if st == nil {
		return
	}
	tabs, err := st.ListTabs(r.Context())
	if err != nil {
		writeInternalError(w, "mitm list tabs", err)
		return
	}
	if tabs == nil {
		tabs = []*store.Tab{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": tabs})
}

func (s *Server) handleMitmCreateTab(w http.ResponseWriter, r *http.Request) {
	st := s.mitmOrErr(w)
	if st == nil {
		return
	}
	var in struct {
		Name       string `json:"name"`
		RawRequest string `json:"rawRequest"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "请求体不合法")
		return
	}
	tab := &store.Tab{Name: in.Name, RawRequest: in.RawRequest}
	if err := st.InsertTab(r.Context(), tab); err != nil {
		writeInternalError(w, "mitm create tab", err)
		return
	}
	writeJSON(w, http.StatusCreated, tab)
}

func (s *Server) handleMitmGetTab(w http.ResponseWriter, r *http.Request) {
	st := s.mitmOrErr(w)
	if st == nil {
		return
	}
	tab, err := st.GetTab(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "标签页不存在")
		return
	}
	if err != nil {
		writeInternalError(w, "mitm get tab", err)
		return
	}
	writeJSON(w, http.StatusOK, tab)
}

func (s *Server) handleMitmPatchTab(w http.ResponseWriter, r *http.Request) {
	st := s.mitmOrErr(w)
	if st == nil {
		return
	}
	var in struct {
		Name       *string `json:"name"`
		RawRequest *string `json:"rawRequest"`
		ScriptID   *string `json:"scriptId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不合法")
		return
	}
	tab, err := st.UpdateTab(r.Context(), r.PathValue("id"), store.TabPatch{
		Name:       in.Name,
		RawRequest: in.RawRequest,
		ScriptID:   in.ScriptID,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "标签页不存在")
		return
	}
	if err != nil {
		writeInternalError(w, "mitm update tab", err)
		return
	}
	writeJSON(w, http.StatusOK, tab)
}

func (s *Server) handleMitmDeleteTab(w http.ResponseWriter, r *http.Request) {
	st := s.mitmOrErr(w)
	if st == nil {
		return
	}
	err := st.DeleteTab(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "标签页不存在")
		return
	}
	if err != nil {
		writeInternalError(w, "mitm delete tab", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- highlights

var mitmHighlightColors = map[string]bool{"yellow": true, "green": true, "red": true, "blue": true}

const (
	mitmMaxHighlights      = 300
	mitmMaxHighlightJSON   = 64 << 10
	mitmMaxHighlightOffset = 8 << 20
)

type mitmHighlightItem struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Color string `json:"color"`
}

type mitmHighlightsPayload struct {
	Request  []mitmHighlightItem            `json:"request,omitempty"`
	Response map[string][]mitmHighlightItem `json:"response,omitempty"`
}

func (s *Server) handleMitmPutTabHighlights(w http.ResponseWriter, r *http.Request) {
	st := s.mitmOrErr(w)
	if st == nil {
		return
	}
	tabID := r.PathValue("id")
	body, err := io.ReadAll(io.LimitReader(r.Body, mitmMaxHighlightJSON+1))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "读取请求体失败")
		return
	}
	if len(body) > mitmMaxHighlightJSON {
		writeErr(w, http.StatusBadRequest, "高亮数据过大（上限 64KB）")
		return
	}
	payload := mitmHighlightsPayload{}
	trimmed := strings.TrimSpace(string(body))
	if trimmed != "" && trimmed != "{}" && trimmed != "null" {
		dec := json.NewDecoder(strings.NewReader(trimmed))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&payload); err != nil {
			writeErr(w, http.StatusBadRequest, "高亮数据不合法: "+err.Error())
			return
		}
	}
	if err := normalizeMitmHighlights(&payload); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	stored := ""
	if len(payload.Request) > 0 || len(payload.Response) > 0 {
		if enc, err := json.Marshal(payload); err == nil {
			stored = string(enc)
		}
	}
	tab, err := st.UpdateTabHighlights(r.Context(), tabID, stored)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "标签页不存在")
		return
	}
	if err != nil {
		writeInternalError(w, "mitm save highlights", err)
		return
	}
	writeJSON(w, http.StatusOK, tab)
}

func normalizeMitmHighlights(p *mitmHighlightsPayload) error {
	p.Request = normalizeHighlightItems(p.Request)
	cleaned := make(map[string][]mitmHighlightItem, len(p.Response))
	for view, items := range p.Response {
		view = strings.TrimSpace(view)
		if view == "" || len(view) > 16 {
			return fmt.Errorf("response 的视图名不合法: %s", view)
		}
		if n := normalizeHighlightItems(items); len(n) > 0 {
			cleaned[view] = n
		}
	}
	p.Response = cleaned
	if len(p.Request)+countHighlightItems(p.Response) > mitmMaxHighlights {
		return fmt.Errorf("高亮数量超过上限（300 条）")
	}
	return nil
}

func normalizeHighlightItems(items []mitmHighlightItem) []mitmHighlightItem {
	out := make([]mitmHighlightItem, 0, len(items))
	for _, item := range items {
		if item.Start < 0 || item.End <= item.Start || item.End > mitmMaxHighlightOffset {
			continue
		}
		if !mitmHighlightColors[item.Color] {
			continue
		}
		out = append(out, item)
	}
	return out
}

func countHighlightItems(m map[string][]mitmHighlightItem) int {
	total := 0
	for _, items := range m {
		total += len(items)
	}
	return total
}

// ---------------------------------------------------------------- evidence

type mitmEvidenceSource struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	URL   string `json:"url"`
	Note  string `json:"note,omitempty"`
}

func mitmEvidenceSources() []mitmEvidenceSource {
	return []mitmEvidenceSource{
		{Key: "beijing-time", Label: "beijing-time.org（北京时间）", URL: "https://www.beijing-time.org/", Note: "允许内嵌"},
		{Key: "bjtime", Label: "bjtime.cn（北京时间）", URL: "https://bjtime.cn/", Note: "允许内嵌"},
		{Key: "timeis", Label: "time.is/Beijing", URL: "https://time.is/Beijing", Note: "拒绝内嵌 → 服务端快照"},
		{Key: "ntsc", Label: "国家授时中心 ntsc.ac.cn", URL: "https://www.ntsc.ac.cn/", Note: "拒绝内嵌 → 服务端快照"},
		{Key: "timeapi", Label: "timeapi.io（Asia/Shanghai JSON）", URL: "https://timeapi.io/api/Time/current/zone?timeZone=Asia/Shanghai", Note: "JSON 文本"},
	}
}

type mitmEvidenceResponse struct {
	Mode        string               `json:"mode"`
	URL         string               `json:"url"`
	Reason      string               `json:"reason,omitempty"`
	Status      int                  `json:"status,omitempty"`
	ContentType string               `json:"contentType,omitempty"`
	FetchedAt   string               `json:"fetchedAt"`
	LocalTime   string               `json:"localTime"`
	LocalZone   string               `json:"localZone"`
	FlowID      string               `json:"flowId,omitempty"`
	SnapshotID  string               `json:"snapshotId,omitempty"`
	SnapshotURL string               `json:"snapshotUrl,omitempty"`
	Timings     httpreplay.Timings   `json:"timings"`
	Error       *httpreplay.Error    `json:"error,omitempty"`
}

func (s *Server) handleMitmEvidenceSources(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"items": mitmEvidenceSources()})
}

func (s *Server) handleMitmEvidence(w http.ResponseWriter, r *http.Request) {
	st := s.mitmOrErr(w)
	if st == nil {
		return
	}
	q := r.URL.Query()
	rawURL := strings.TrimSpace(q.Get("url"))
	if rawURL == "" {
		writeErr(w, http.StatusBadRequest, "缺少 url 参数")
		return
	}
	if !strings.Contains(rawURL, "://") {
		rawURL = "https://" + rawURL
	}
	target, err := evidenceTarget(rawURL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	mode := strings.ToLower(strings.TrimSpace(q.Get("mode")))
	if mode == "" {
		mode = "auto"
	}
	allowScripts := q.Get("allowScripts") == "1" || strings.EqualFold(q.Get("allowScripts"), "true")
	insecure := q.Get("insecure") == "1" || strings.EqualFold(q.Get("insecure"), "true")
	record := q.Get("record") != "0"

	now := time.Now()
	out := mitmEvidenceResponse{
		URL:       rawURL,
		FetchedAt: now.Format(time.RFC3339),
		LocalTime: now.Format("2006-01-02 15:04:05"),
		LocalZone: now.Format("MST"),
	}

	// 简单拼接请求行（目标站点取证只需 GET 根路径）
	raw := "GET / HTTP/1.1\r\nHost: " + target.Host + "\r\n" +
		"User-Agent: Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/124.0 Safari/537.36\r\n" +
		"Accept: text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8\r\n" +
		"Connection: close\r\n\r\n"

	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()

	res := mitmClient.Send(ctx, []byte(raw), httpreplay.Options{
		FallbackURL: target.Scheme + "://" + net.JoinHostPort(target.Host, strconv.Itoa(target.Port)),
		InsecureTLS: insecure,
	})
	out.Timings = res.Timings

	if res.Err != nil || res.Response == nil {
		out.Mode = "error"
		out.Error = res.Err
		if res.Err == nil {
			out.Error = &httpreplay.Error{Code: "protocol", Message: "目标未返回可解析的响应"}
		}
		if record {
			out.FlowID = s.recordMitmEvidenceFlow(r.Context(), st, rawURL, "error", &res)
		}
		writeJSON(w, http.StatusOK, out)
		return
	}

	resp := res.Response
	frameable, reason := evidence.Frameable(toHTTPHeader(resp.Headers))
	out.Reason = reason
	out.Status = resp.Status

	useDirect := mode == "direct" || (mode != "snapshot" && frameable)
	if useDirect {
		out.Mode = "direct"
	} else {
		out.Mode = "snapshot"
		contentType := ""
		if v, ok := httpreplay.HeaderIn(resp.Headers, "Content-Type"); ok {
			contentType = v
		}
		body := resp.Body
		if strings.Contains(strings.ToLower(contentType), "html") {
			if rewritten, rerr := evidence.Rewrite(body, evidenceBaseURL(rawURL), allowScripts); rerr == nil {
				body = rewritten
			}
		}
		snap := &evidence.Snapshot{
			SourceURL:   rawURL,
			ContentType: contentType,
			Body:        body,
			Status:      out.Status,
			FetchedAt:   now,
			Truncated:   resp.Truncated,
		}
		id := s.mitmCenter().Evidence.Put(snap)
		out.SnapshotID = id
		out.SnapshotURL = "/api/mitm/evidence/snapshot/" + id
		out.ContentType = contentType
	}

	if record {
		out.FlowID = s.recordMitmEvidenceFlow(r.Context(), st, rawURL, out.Mode, &res)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleMitmEvidenceSnapshot(w http.ResponseWriter, r *http.Request) {
	c := s.mitmCenter()
	if c == nil {
		writeErr(w, http.StatusServiceUnavailable, "MITM 中心未初始化")
		return
	}
	snap, ok := c.Evidence.Get(r.PathValue("id"))
	if !ok {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><body style="font-family:system-ui;background:#0b0f14;color:#94a3b8;padding:24px"><p>快照已过期或不存在，请在取证面板点「刷新」重新抓取。</p></body></html>`))
		return
	}
	ct := snap.ContentType
	if ct == "" {
		ct = "text/html; charset=utf-8"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(snap.Body)
}

func (s *Server) recordMitmEvidenceFlow(ctx context.Context, st *store.Store, sourceURL, mode string, res *httpreplay.Result) string {
	if res.Request == nil || res.Request.URL.Host == "" {
		return ""
	}
	flow := flowFromResult(res)
	flow.Note = "evidence: " + sourceURL + " · " + mode
	if err := st.InsertFlow(ctx, flow); err != nil {
		log.Printf("[mitm] evidence 落库失败: %v", err)
		return ""
	}
	return flow.ID
}

func toHTTPHeader(headers []httpreplay.Header) http.Header {
	h := http.Header{}
	for _, item := range headers {
		h.Add(item.Name, item.Value)
	}
	return h
}

func evidenceTarget(rawURL string) (httpreplay.Target, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return httpreplay.Target{}, fmt.Errorf("url 不合法: %s", rawURL)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return httpreplay.Target{}, fmt.Errorf("只支持 http/https")
	}
	port := 0
	if p := u.Port(); p != "" {
		port, _ = strconv.Atoi(p)
	}
	if port == 0 {
		if scheme == "https" {
			port = 443
		} else {
			port = 80
		}
	}
	return httpreplay.Target{Scheme: scheme, Host: u.Hostname(), Port: port}, nil
}

func evidenceBaseURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	u.RawQuery = ""
	u.Fragment = ""
	if !strings.HasSuffix(u.Path, "/") {
		if i := strings.LastIndex(u.Path, "/"); i >= 0 {
			u.Path = u.Path[:i+1]
		} else {
			u.Path = "/"
		}
	}
	return u.String()
}

// ---------------------------------------------------------------- CA 下载

// ---------------------------------------------------------------- 抓包代理控制

// mitmProxyAddr 是代理的固定监听地址（容器内）。宿主侧需在 compose 里映射到
// 同一个容器端口才能从外部配置代理指向它。
const mitmProxyAddr = ":8888"

// mitmProxyStatusBody 组装代理完整状态（运行态 + 请求级设置），供所有代理接口返回。
func (s *Server) mitmProxyStatusBody(c *mitmcenter.Center) map[string]any {
	st := c.Proxy.Status()
	return map[string]any{
		"running":       st.Running,
		"listen":        st.Listen,
		"caReady":       st.CAReady,
		"captured":      st.Captured,
		"insecure":      c.Proxy.InsecureUpstream(),
		"bypass":        c.Proxy.BypassList(),
		"skipStatic":    c.Proxy.SkipStatic(),
		"defaultListen": mitmProxyAddr,
	}
}

func (s *Server) handleMitmProxyStatus(w http.ResponseWriter, r *http.Request) {
	c := s.mitmCenter()
	if c == nil {
		writeErr(w, http.StatusServiceUnavailable, "MITM 中心未初始化")
		return
	}
	writeJSON(w, http.StatusOK, s.mitmProxyStatusBody(c))
}

func (s *Server) handleMitmProxyStart(w http.ResponseWriter, r *http.Request) {
	c := s.mitmCenter()
	if c == nil {
		writeErr(w, http.StatusServiceUnavailable, "MITM 中心未初始化")
		return
	}
	var in struct {
		Listen string `json:"listen"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	listen := strings.TrimSpace(in.Listen)
	if listen == "" {
		listen = mitmProxyAddr
	}
	if err := c.Proxy.Start(listen); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.mitmProxyStatusBody(c))
}

func (s *Server) handleMitmProxyStop(w http.ResponseWriter, r *http.Request) {
	c := s.mitmCenter()
	if c == nil {
		writeErr(w, http.StatusServiceUnavailable, "MITM 中心未初始化")
		return
	}
	if err := c.Proxy.Stop(); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.mitmProxyStatusBody(c))
}

func (s *Server) handleMitmProxyInsecure(w http.ResponseWriter, r *http.Request) {
	c := s.mitmCenter()
	if c == nil {
		writeErr(w, http.StatusServiceUnavailable, "MITM 中心未初始化")
		return
	}
	var in struct {
		On bool `json:"on"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不合法")
		return
	}
	c.Proxy.SetInsecureUpstream(in.On)
	writeJSON(w, http.StatusOK, s.mitmProxyStatusBody(c))
}

func (s *Server) handleMitmProxyBypass(w http.ResponseWriter, r *http.Request) {
	c := s.mitmCenter()
	if c == nil {
		writeErr(w, http.StatusServiceUnavailable, "MITM 中心未初始化")
		return
	}
	var in struct {
		Host string `json:"host"`
		On   bool   `json:"on"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || strings.TrimSpace(in.Host) == "" {
		writeErr(w, http.StatusBadRequest, "需要 host 字段")
		return
	}
	c.Proxy.SetBypass(strings.TrimSpace(in.Host), in.On)
	if err := c.SaveBypass(); err != nil {
		log.Printf("[mitm] 持久化 bypass 失败: %v", err)
	}
	writeJSON(w, http.StatusOK, s.mitmProxyStatusBody(c))
}

// handleMitmProxyCapturePolicy 设置「过滤常见静态资源」开关（图片/音视频/字体/CSS 不入库，
// 保留 JS、SVG、接口、提交请求与错误响应），并持久化。
func (s *Server) handleMitmProxyCapturePolicy(w http.ResponseWriter, r *http.Request) {
	c := s.mitmCenter()
	if c == nil {
		writeErr(w, http.StatusServiceUnavailable, "MITM 中心未初始化")
		return
	}
	var in struct {
		SkipStatic bool `json:"skipStatic"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不合法")
		return
	}
	c.Proxy.SetCapturePolicy(in.SkipStatic, 0)
	if err := c.SaveCapturePolicy(in.SkipStatic, 0); err != nil {
		log.Printf("[mitm] 持久化抓包策略失败: %v", err)
	}
	writeJSON(w, http.StatusOK, s.mitmProxyStatusBody(c))
}

func (s *Server) handleMitmCAPEM(w http.ResponseWriter, r *http.Request) {
	c := s.mitmCenter()
	if c == nil {
		writeErr(w, http.StatusServiceUnavailable, "MITM 中心未初始化")
		return
	}
	s.serveMitmCA(w, "pojun-mitm-ca.pem", "application/x-pem-file", c.Cert.CAPEM())
}

func (s *Server) handleMitmCACRT(w http.ResponseWriter, r *http.Request) {
	c := s.mitmCenter()
	if c == nil {
		writeErr(w, http.StatusServiceUnavailable, "MITM 中心未初始化")
		return
	}
	s.serveMitmCA(w, "pojun-mitm-ca.crt", "application/x-x509-ca-cert", c.Cert.CADER())
}

func (s *Server) serveMitmCA(w http.ResponseWriter, filename, contentType string, data []byte) {
	if len(data) == 0 {
		writeErr(w, http.StatusServiceUnavailable, "MITM CA 未就绪")
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
