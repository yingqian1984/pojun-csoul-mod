package server

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/chu0119/pojun/db"
)

const (
	maxTaskNameRunes           = 200
	maxTaskMetadataRequestSize = 16 << 10
)

// updateTaskMetadata changes list-only task metadata. It intentionally does not
// touch lifecycle state, scheduling, or the task's immutable description/goal.
func (s *Server) updateTaskMetadata(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	if _, ok := s.m.Task(taskID); !ok {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxTaskMetadataRequestSize)
	var request struct {
		Name   *string `json:"name"`
		Pinned *bool   `json:"pinned"`
		// TokenBudgetM 任务 Token 预算（M=100 万 Token）；0=不限。改预算不触发生命
		// 周期变化：预算耗尽的任务要先把预算调大、再 resume 才能继续跑。
		TokenBudgetM *int `json:"token_budget_m"`
	}
	if err := decode(r, &request); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeErr(w, http.StatusRequestEntityTooLarge, "请求正文过大")
		} else {
			writeErr(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	if request.Name == nil && request.Pinned == nil && request.TokenBudgetM == nil {
		writeErr(w, http.StatusBadRequest, "至少需要提供 name、pinned 或 token_budget_m")
		return
	}
	if request.TokenBudgetM != nil &&
		(*request.TokenBudgetM < 0 || *request.TokenBudgetM > db.MaxTokenBudgetM) {
		writeErr(w, http.StatusBadRequest,
			fmt.Sprintf("Token 预算必须在 0–%d 之间（0=不限）", db.MaxTokenBudgetM))
		return
	}
	if request.Name != nil {
		name := strings.TrimSpace(*request.Name)
		if name == "" {
			writeErr(w, http.StatusBadRequest, "任务名称不能为空")
			return
		}
		if utf8.RuneCountInString(name) > maxTaskNameRunes {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("任务名称最多 %d 个字符", maxTaskNameRunes))
			return
		}
		request.Name = &name
	}
	// 预算单独写：它不属于 UpdateTaskMetadata 的 name/pin 元数据路径，直接落到
	// tasks.token_budget_m，避免把 UI 的「改名/置顶」语义和预算混在一个 patch 里。
	if request.TokenBudgetM != nil {
		id, perr := strconv.ParseInt(taskID, 10, 64)
		if perr != nil {
			writeErr(w, http.StatusBadRequest, "task id 无效")
			return
		}
		if err := s.m.PG().SetTokenBudget(id, *request.TokenBudgetM); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	task, err := s.m.UpdateTaskMetadata(taskID, db.TaskPatch{Name: request.Name, Pinned: request.Pinned})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if task == nil {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	if request.TokenBudgetM != nil {
		task.TokenBudgetM = *request.TokenBudgetM
	}
	writeJSON(w, http.StatusOK, taskDTO(task, s.resolvedTaskStatus(task)))
}
