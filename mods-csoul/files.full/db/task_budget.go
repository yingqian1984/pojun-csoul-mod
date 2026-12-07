package db

import "fmt"

// MaxTokenBudgetM 是任务 Token 预算的上限（单位 M = 100 万 Token）。
// 1e6 M = 1 万亿 Token，远超任何真实任务的用量，只是拦住误输入（比如把
// 「50」写成了「5000000」）把数据库塞进一个不合理的大数。
const MaxTokenBudgetM = 1000000

// TokenBudgetTotal 返回该任务累计消耗的 Token 总量（输入 + 输出 + 缓存读 +
// 缓存写），与任务列表页 Tokens 的四段口径一致。
//
// 为什么用 llm_usage 而不是 llm_records：前者是常开的轻量账本，每次补全调用
// 都写一行（成功/失败都写），后者是 gated 的调试功能（存全量请求响应体，默认
// 关闭）。预算必须在默认配置下也算得出来，所以只能读 llm_usage。
func (d *DB) TokenBudgetTotal(taskID string) (int64, error) {
	var total int64
	err := d.QueryRow(`
SELECT COALESCE(SUM(COALESCE(input_tokens,0) + COALESCE(output_tokens,0)
                  + COALESCE(cache_read,0) + COALESCE(cache_write,0)), 0)
  FROM llm_usage
 WHERE task_id = $1`, taskID).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("task token total: %w", err)
	}
	return total, nil
}

// TokenBudgetTotals 批量返回一组任务的累计 Token 用量（输入+输出+缓存），
// 口径与 TokenBudgetTotal / 预算闸门完全一致（都按 llm_usage.task_id 聚合）。
//
// 为什么列表不用 TaskListMetricsAll：那个聚合按 exploration_id 关联，和预算
// 判定（task_id）不是一个键；两边口径不一致会让「列表显示 80%、实际还在跑」
// 这种鬼故事出现。列表页一次批量查询即可，代价可控。
func (d *DB) TokenBudgetTotals(taskIDs []string) (map[string]int64, error) {
	out := make(map[string]int64, len(taskIDs))
	if len(taskIDs) == 0 {
		return out, nil
	}
	rows, err := d.Query(`
SELECT task_id,
       COALESCE(SUM(COALESCE(input_tokens,0) + COALESCE(output_tokens,0)
                  + COALESCE(cache_read,0) + COALESCE(cache_write,0)), 0)
  FROM llm_usage
 WHERE task_id = ANY($1::text[])
 GROUP BY task_id`, taskIDs)
	if err != nil {
		return nil, fmt.Errorf("task token totals: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var total int64
		if err := rows.Scan(&id, &total); err != nil {
			return nil, err
		}
		out[id] = total
	}
	return out, rows.Err()
}

// SetTokenBudget 更新任务的 Token 预算（单位 M；0=不限）。调大预算后任务可以
// 从 budget_exhausted 重新启动继续跑，因此这里只改预算，不动生命周期状态。
func (d *DB) SetTokenBudget(id int64, budgetM int) error {
	if budgetM < 0 {
		budgetM = 0
	}
	if budgetM > MaxTokenBudgetM {
		budgetM = MaxTokenBudgetM
	}
	_, err := d.Exec(`UPDATE tasks SET token_budget_m=$1 WHERE id=$2 AND deleted_at IS NULL`, budgetM, id)
	return err
}
