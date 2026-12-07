package server

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
)

// findingMergeCandidates 返回可并入的目标漏洞候选（同任务、未删、非自身）。
// 前端「合并到其他发现」用它填下拉选项；同根因自动聚合走 report_finding 的
// root_cause_key，不依赖这个接口。
func (s *Server) findingMergeCandidates(w http.ResponseWriter, r *http.Request) {
	id := int64(atoiDefault(r.PathValue("id"), 0))
	if id <= 0 {
		writeErr(w, 400, "bad finding id")
		return
	}
	if _, err := s.m.pg.GetFinding(id); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	cands, err := s.m.pg.FindingMergeCandidates(r.Context(), id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	out := make([]map[string]any, 0, len(cands))
	for _, c := range cands {
		out = append(out, map[string]any{
			"id":         i64s(c.ID),
			"name":       c.Name,
			"vulnclass":  c.VulnClass,
			"severity":   c.Severity,
			"status":     c.Status,
			"summary":    c.Summary,
			"created_at": rfc3339(c.CreatedAt),
		})
	}
	writeJSON(w, 200, map[string]any{"candidates": out})
}

// mergeFinding 把 {id} 这条发现并入 target_id，原记录保留用于审计（列表/统计/
// 报告默认只显示主发现）。这是「同根因聚合」的手工补口：自动聚合靠
// root_cause_key，历史数据或人工判断的重复项用这里合并。
func (s *Server) mergeFinding(w http.ResponseWriter, r *http.Request) {
	id := int64(atoiDefault(r.PathValue("id"), 0))
	if id <= 0 {
		writeErr(w, 400, "bad finding id")
		return
	}
	var body struct {
		TargetID int64  `json:"target_id"`
		Reason   string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, "bad json: "+err.Error())
		return
	}
	if body.TargetID <= 0 {
		writeErr(w, 400, "target_id 必须为目标发现 id")
		return
	}
	if body.TargetID == id {
		writeErr(w, 400, "不能并入自己")
		return
	}
	f, err := s.m.pg.GetFinding(id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if f == nil {
		writeErr(w, 404, "finding not found")
		return
	}
	var taskID int64
	if f.TaskID != nil {
		taskID = *f.TaskID
	}
	reason := strings.TrimSpace(body.Reason)
	if reason == "" {
		reason = "人工合并（同根因）"
	}
	merged, err := s.m.pg.MergeFindings(r.Context(), taskID, body.TargetID, []int64{id}, reason)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	log.Printf("[finding] 合并 #%d → #%d（任务 %d）：%s", id, body.TargetID, taskID, reason)
	writeJSON(w, 200, map[string]any{
		"ok":            true,
		"target_id":     i64s(merged.ID),
		"source_id":     i64s(id),
		"target_status": merged.Status,
	})
}
