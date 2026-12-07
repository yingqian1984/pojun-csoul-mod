# 二开改动清单（锚点 / Anchor）

> **两档说明**
> - `lean`（默认，18 补丁）：只保留上游没有的功能。
> - `full`（24 补丁）：lean + Token 预算 + 漏洞合并后端，仅用于 v0.4.101 之前的上游。
>
> lean 砍掉的内容：`server/budget.go`、`db/task_budget.go`、`server/findings_merge.go`，
> 以及 `schema.sql`(status 枚举) / `tasks.go` / `dto.go` / `engine.go` / `task_metadata.go` /
> `status.ts` / `types.ts` / `tasks*页` 中的预算与合并相关 hunk。
> 理由：上游 v0.4.101 已有任务级预算网关（Token/USD/分钟 + 80% 预警），`root_cause_key` 已自动归并同根因。

> base = `v0.4.70`。本文件回答一个问题：**每个改动为什么存在**。
> 上游升级后补丁贴不上时，看这里判断「这个改动上游是不是已经有了 / 该换个地方挂」。

## 一、新增文件（13 组，永不冲突）

| 路径 | 内容 | 依赖的锚点 |
|---|---|---|
| `mitm/` (20 文件) | MITM 中心后端：store(SQLite+blob) / httpproxy / httpreplay / cert / eventbus / evidence / importer | `server/manager.go` `server/server.go` |
| `server/mitm.go` (33 KB) | `/api/mitm/*` 全部 handler | `server/server.go` |
| `server/budget.go` | Token 预算闸门（限制/标记耗尽/humanTokens） | `server/engine.go` `db/tasks.go` |
| `server/findings_merge.go` | 同根因漏洞人工合并 | `server/server.go` `web/.../findings/detail` |
| `server/task_role_models.go` | 任务内「按角色选模型」 | `server/task_llm.go` `server/server.go` |
| `db/task_budget.go` | 预算读写（TokenBudgetTotal/SetTokenBudget） | `db/schema.sql` `db/tasks.go` |
| `db/task_role_profiles.go` | 角色→模型配置表读写 | `db/schema.sql` |
| `web/src/app/(main)/function/mitm/` | MITM 中心页面 | `sidebar-items` `api.ts` |
| `web/src/app/(main)/function/repeater/` | 重放页 | `sidebar-items` |
| `.../tasks/detail/_tabs/attack-chain-tab.tsx` | 攻击链视图 | `tasks/detail/page.tsx` |
| `web/src/lib/mitm.ts` | MITM API 封装 | — |
| `web/src/lib/mod-mark.ts` | 二开功能的视觉标记（紫色徽标） | 多处 UI |
| `web/public/logo.jpg` | 侧边栏 logo | `app-sidebar.tsx` |

## 二、锚点补丁（22 个）

### 后端

| 文件 | 规模 | 改了什么 | 上游冲突风险 |
|---|---|---|---|
| `agent/planner.go` | +15/-1 | 加 `planningCostPlannerGuidance` 提示词：禁止 planner 自己 curl 抓页面、态势块优先、别重复读图 | 中（提示词段落位置） |
| `agent/tools.go` | +76/-5 | 只读图工具 15s 结果缓存 `readCache`；写操作 `clearReadCache()` 失效 | **高**（上游重写了工具注册） |
| `db/schema.sql` | +28/-1 | ① `tasks.status` 枚举加 `budget_exhausted` ② 新表 `task_role_profiles` ③ `tasks.token_budget_m` 列 | **高**（上游 schema +366 行） |
| `db/tasks.go` | +18/-6 | `Task.TokenBudgetM` 字段、创建任务落库、0=不限的边界处理 | 中 |
| `server/dto.go` | +5 | 列表/详情返回 `token_budget_m` / `token_budget_used` | 低 |
| `server/engine.go` | +8 | planner 轮次、worker 每意图结束 两处调用 `enforceTokenBudget()` | 中 |
| `server/manager.go` | +16/-1 | 引入 `mitmcenter`、字段 `mitm`、`Open()` 初始化、`Mitm()` 访问器、`Close()` | **高**（上游 +502 行） |
| `server/server.go` | +47 | 注册 `role-models`、`findings/{id}/merge*`、`/api/mitm/*`；列表页预算批量聚合 | **高**（上游 +554 行） |
| `server/task_llm.go` | +15 | 选模型时「任务角色配置」优先于全局绑定，profile 失效则回落 | 中 |
| `server/task_metadata.go` | +28 | PATCH 任务支持改 `token_budget_m`（独立写入，不混 name/pinned） | 低（上游没动） |

### 前端

| 文件 | 规模 | 改了什么 | 上游冲突风险 |
|---|---|---|---|
| `web/src/app/(auth)/layout.tsx` | +3/-2 | 登录页 title → 赤血龙骧 | 无（上游没动） |
| `web/src/config/app-config.ts` | +3/-3 | 产品名/版权 → 赤血龙骧 | 无（上游没动） |
| `web/src/app/(main)/_components/sidebar/app-sidebar.tsx` | +1/-2 | 侧边栏标题 + logo 指向 `logo.jpg` | 低 |
| `web/src/navigation/sidebar/sidebar-items.ts` | +5/-1 | 「MITM 中心」「重放」两个入口 | 低 |
| `web/src/lib/types.ts` | +11 | `budget_exhausted` 状态、`token_budget_*` 字段 | **高**（上游 +996 行） |
| `web/src/lib/status.ts` | +2 | `budget_exhausted` → 「预算耗尽 / violet」 | 无（上游没动） |
| `web/src/lib/api.ts` | +32 | 预算字段、`findingMergeCandidates`/合并、MITM API | **高**（上游 +385 行） |
| `.../findings/_components/findings-table.tsx` | +6/-2 | **「漏洞 ID」列**（表头 + 单元格 + COLUMN_COUNT 9→10） | 低（上游只动 1 行） |
| `.../findings/detail/page.tsx` | +79 | 漏洞「合并到其他发现」弹窗与候选列表 | 中（上游 +81） |
| `.../tasks/page.tsx` | +113/-4 | 列表：预算进度、创建时设预算、按角色选模型的 UI | 中（上游 +127） |
| `.../tasks/detail/page.tsx` | +65/-7 | 「攻击链」tab、预算条 + 编辑预算、预算耗尽的恢复逻辑 | 无（上游没动） |
| `.../tasks/detail/_tabs/coverage-graph-tab.tsx` | +103/-6 | 覆盖图：点状/图标切换、未测/已测过滤、搜索（保留祖先不断树） | 无（上游没动） |

## 三、上游已有、别重复造的功能

| 你的二开 | 上游 v0.4.12x 对应物 | 说明 |
|---|---|---|
| `server/budget.go` + `db/task_budget.go`（Token 预算） | `server/task_budget.go` + `db/task_pause_budget_test.go`（任务预算/暂停） | **概念重叠**：上游是「预算暂停」，你的是「Token 用量闸门」。升级时二选一，别两套并行 |
| `mitm/`（抓包） | `mihomo/` + `server/proxy_pool*.go`（代理池） | **不重叠**：上游是扫描出口代理，没有抓包/重放 |
| MITM 自签 CA | `tlsmgr/`（内置 HTTPS + 证书管理） | **部分重叠**：都管证书，但用途不同（站点证书 vs 抓包 CA） |
| `findings_merge.go` | 上游 `findings` 相关 12 个文件 | 需逐条比对，上游可能已有去重逻辑 |
| `mod-mark.ts` 紫色标记 | 无 | 纯二开视觉，无冲突 |

## 四、已知的「换行符噪音」

`build.sh` `dev.sh` `install.sh` `reset-password.sh` `start.sh` 这 5 个文件在工作区里显示为已修改，**实际只是 LF→CRLF**，内容零改动。二开层已自动排除，不生成补丁。


---

## 五、政府站点放行（2026-12-01）

| 文件 | 规模 | 改了什么 | 说明 |
|---|---|---|---|
| `db/db.go` | +31/-5 | ① 内置种子去掉 `.gov` / `.gov.cn` 两条模糊拦截 ② 新增 `migrateRemoveGovAssetRules`，老库启动时删除 `builtin=true` 的这两条 | 只删内置行；用户自建的政府规则（`builtin=false`）不动。闸门 setting：`asset_intercept_gov_rules_removed_v1` |
| `web/src/app/(main)/system/intercept/assets/page.tsx` | +2/-2 | 页面说明从「默认拦截政府与教育」改成「默认只拦教育，政府已放行」 | 文案同步，避免误解 |

> 为什么两条都要删：`fuzzy_domain` 用的是 `strings.Contains` 匹配，`.gov` 会把 `www.xxx.gov.cn` 以及任何含 `.gov` 的域名都拦住，只删 `.gov.cn` 无效。
