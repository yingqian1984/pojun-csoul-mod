package db

import (
	"database/sql"
	"fmt"
)

// TaskRoleProfiles 是任务级「按角色选模型」的落点：一个任务可以为每个 agent 角色
// 单独指定 LLM 配置（渠道+模型），未指定的角色沿用任务模型链/全局配置。
//
// role 取值与 agent key 对齐（goals=目标拆解、planner=规划、worker=执行、
// mainagent=主 Agent、reporter=报告撰写、retest=复测）。用 agent key 而不是另造
// 一套枚举，是为了让解析处只做一次字符串比对，不用维护映射表。
var TaskRoleNames = []string{"goals", "planner", "worker", "mainagent", "reporter", "retest"}

// ValidTaskRole 判断角色名是否合法。
func ValidTaskRole(role string) bool {
	for _, r := range TaskRoleNames {
		if r == role {
			return true
		}
	}
	return false
}

// TaskRoleProfiles 返回该任务已配置的角色→profile 映射（未配置的角色不在 map 里）。
func (d *DB) TaskRoleProfiles(taskID int64) (map[string]int64, error) {
	out := map[string]int64{}
	if taskID <= 0 {
		return out, nil
	}
	rows, err := d.Query(`SELECT role, profile_id FROM task_role_profiles WHERE task_id=$1`, taskID)
	if err != nil {
		return nil, fmt.Errorf("task role profiles: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var role string
		var pid int64
		if err := rows.Scan(&role, &pid); err != nil {
			return nil, err
		}
		out[role] = pid
	}
	return out, rows.Err()
}

// TaskRoleProfile 返回某任务某角色钉住的 profile id；0 = 未配置（调用方回落任务链）。
// 单行主键查询，供每次 LLM 调用前的解析路径使用。
func (d *DB) TaskRoleProfile(taskID int64, role string) (int64, error) {
	if taskID <= 0 || role == "" {
		return 0, nil
	}
	var pid int64
	err := d.QueryRow(`SELECT profile_id FROM task_role_profiles WHERE task_id=$1 AND role=$2`, taskID, role).Scan(&pid)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return pid, nil
}

// SetTaskRoleProfile 写入/清除一个角色的模型绑定（profileID<=0 表示清除）。
func (d *DB) SetTaskRoleProfile(taskID int64, role string, profileID int64) error {
	if taskID <= 0 {
		return fmt.Errorf("task id 无效")
	}
	if !ValidTaskRole(role) {
		return fmt.Errorf("未知角色 %q", role)
	}
	if profileID <= 0 {
		_, err := d.Exec(`DELETE FROM task_role_profiles WHERE task_id=$1 AND role=$2`, taskID, role)
		return err
	}
	_, err := d.Exec(`INSERT INTO task_role_profiles(task_id, role, profile_id) VALUES($1,$2,$3)
ON CONFLICT (task_id, role) DO UPDATE SET profile_id=EXCLUDED.profile_id`, taskID, role, profileID)
	return err
}
