package server

import (
	"errors"
	"fmt"
	"log"
	"strconv"

	"github.com/chu0119/pojun/db"
)

// errBudgetExhausted 是预算耗尽时的 Pause cause：让「用户手动暂停」和「预算
// 自动停」在日志、意图收尾和前端提示里可以区分开。
var errBudgetExhausted = errors.New("任务 Token 预算耗尽")

// tokenBudgetLimit 返回任务预算上限（单位 Token）。0 = 不限。
// 预算以 M（百万 Token）存储，换算在这里做，避免调用方各自乘错量级。
func tokenBudgetLimit(t *Task) int64 {
	if t == nil || t.TokenBudgetM <= 0 {
		return 0
	}
	return int64(t.TokenBudgetM) * 1_000_000
}

// enforceTokenBudget 在轮次边界检查任务是否已烧穿预算；超限则把任务转入
// budget_exhausted 并停止推进，返回 true。
//
// 为什么只在轮次边界检查而不是每次 LLM 调用都查库：用量账本（llm_usage）
// 是按调用累加的，逐调用查库会让 planner/worker 每跑一个工具都多一次聚合
// 查询；轮次边界已经足够及时，代价是最后一个在途 turn 可能略超预算（更新
// 公告里也提示了留 5–10% 余量）。
func (e *Engine) enforceTokenBudget(t *Task) bool {
	limit := tokenBudgetLimit(t)
	if limit == 0 {
		return false
	}
	pg := e.m.PG()
	if pg == nil {
		return false
	}
	used, err := pg.TokenBudgetTotal(t.ID)
	if err != nil {
		// 读不到账本时**不**停止任务：宁可多烧一点 Token，也不因为一次查询
		// 失败把正在推进的任务误杀。
		log.Printf("[budget] task %s 读取 Token 用量失败: %v", t.ID, err)
		return false
	}
	if used < limit {
		return false
	}
	e.markBudgetExhausted(t, used, limit)
	return true
}

// markBudgetExhausted 把任务落到 budget_exhausted 并暂停引擎。幂等：重复调用
// 只是再写一次同样的状态，不会产生额外的副作用。
func (e *Engine) markBudgetExhausted(t *Task, used, limit int64) {
	if t == nil {
		return
	}
	if id, err := strconv.ParseInt(t.ID, 10, 64); err == nil {
		if err := e.m.PG().SetStatus(id, "budget_exhausted"); err != nil {
			log.Printf("[budget] task %s 写入「预算耗尽」状态失败: %v", t.ID, err)
		}
	}
	t.updateLifecycle(func(state *taskLifecycleState) { state.Status = "budget_exhausted" })
	e.emitActivity(t, db.Activity{
		Worker: "planner",
		Kind:   "budget",
		Summary: fmt.Sprintf("Token 预算耗尽：已用 %.2fM / 上限 %dM（%s），任务已停止；"+
			"调大预算后可重新启动继续", float64(used)/1e6, t.TokenBudgetM,
			humanTokens(used)),
	})
	log.Printf("[budget] task %s 预算耗尽 used=%d limit=%d，停止推进", t.ID, used, limit)
	e.Pause(t.ID, errBudgetExhausted)
}

// humanTokens 把 Token 数渲染成便于阅读的 K/M 形式，只用于活动摘要。
func humanTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	default:
		return fmt.Sprintf("%d", n)
	}
}
