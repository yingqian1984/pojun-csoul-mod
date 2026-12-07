package server

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/chu0119/pojun/db"
)

// roleForAgentKey 把 agent key 映射到「按角色选模型」的角色名。
// 未知 agent（自定义 agent / auto / pentest）返回空串 = 不参与角色覆盖，
// 继续走原来的解析链（agent 绑定 → 任务链 → 全局）。
func roleForAgentKey(agentKey string) string {
	if db.ValidTaskRole(agentKey) {
		return agentKey
	}
	return ""
}

// taskRoleProfile 解析任务级角色覆盖；0 = 未配置或该 agent 不参与角色覆盖。
// 读失败一律按「未配置」处理：模型解析不能因为一次 DB 抖动就把任务卡死。
func (s *Server) taskRoleProfile(taskID string, agentKey string) int64 {
	role := roleForAgentKey(agentKey)
	if role == "" {
		return 0
	}
	num, err := strconv.ParseInt(taskID, 10, 64)
	if err != nil || num <= 0 {
		return 0
	}
	pid, err := s.m.pg.TaskRoleProfile(num, role)
	if err != nil {
		return 0
	}
	return pid
}

// taskRoleProfiles 是 GET/PUT /api/tasks/{id}/role-models 的处理器：
// 读时返回该任务已配置的角色映射 + 可选 profile 列表由前端自己取；
// 写时接受 {"roles":{"planner":3,"worker":0}}，0/null 表示清除。
func (s *Server) taskRoleProfilesHandler(w http.ResponseWriter, r *http.Request) {
	t, ok := s.m.Task(r.PathValue("id"))
	if !ok {
		writeErr(w, 404, "task not found")
		return
	}
	taskID, _ := strconv.ParseInt(t.ID, 10, 64)

	switch r.Method {
	case http.MethodGet:
		roles, err := s.m.pg.TaskRoleProfiles(taskID)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"roles": roles, "available": db.TaskRoleNames})
		return
	}

	var body struct {
		Roles map[string]int64 `json:"roles"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, "bad json: "+err.Error())
		return
	}
	for role, pid := range body.Roles {
		if !db.ValidTaskRole(role) {
			writeErr(w, 400, "未知角色: "+role)
			return
		}
		if pid > 0 {
			if _, ok := s.loadProfileConfig(pid); !ok {
				writeErr(w, 400, "LLM 配置 #"+strconv.FormatInt(pid, 10)+" 不存在或未设置 API Key")
				return
			}
		}
	}
	for role, pid := range body.Roles {
		if err := s.m.pg.SetTaskRoleProfile(taskID, role, pid); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	roles, err := s.m.pg.TaskRoleProfiles(taskID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "roles": roles})
}
