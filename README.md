# pojun-csoul-mod — 「赤血龙骧」二开层

把「赤血龙骧」（Pojun 的二开版本）相对上游的功能改动，做成**可重放的补丁层**：上游发新版时，一条命令把二开功能贴回去。

- **基线**：`chu0119/Pojun` @ `v0.4.70`（commit `187b353`）
- **上游**：https://github.com/chu0119/Pojun
- **本仓库内容**：补丁 + 新增文件 + 应用/校验脚本 + 参照文件，**不包含上游源码**

## 包含哪些二开

| 功能 | 位置 | 上游是否已有 |
|---|---|---|
| MITM 中心（抓包 / 重放 / CA / 证据） | `mods-csoul/files.lean/mitm/` + `server/mitm.go` | 无 |
| MITM 包编号（Burp 式持久 `seq`） | 同上（`mitm/store/`） | 无 |
| 按角色选模型（任务级） | `server/task_role_models.go`、`db/task_role_profiles.go` | 无 |
| 只读图工具 15s 缓存 | `agent/tools.go` 补丁 | 无 |
| 规划成本纪律提示词 | `agent/planner.go` 补丁 | 无 |
| 攻击链 tab / 覆盖图点状+搜索 | `web/.../attack-chain-tab.tsx`、`coverage-graph-tab` 补丁 | 无 |
| 「发现」列表漏洞 ID 列 | `findings-table.tsx` 补丁 | 无 |
| 品牌（赤血龙骧 / logo / 标题） | `app-config.ts`、`layout.tsx`、`assets` | 无 |
| 政府站点放行（去掉内置 `.gov`/`.gov.cn` 拦截） | `db/db.go` 补丁 | 无 |
| Token 预算 / 漏洞合并 | `anchors.full`（**默认不启用**） | v0.4.101+ 已有 |

## 用法

```bash
git clone https://github.com/chu0119/Pojun.git /tmp/pojun
cd /tmp/pojun && git checkout <目标 tag>

/path/to/mods-csoul/apply.sh /tmp/pojun --profile lean --dry-run
/path/to/mods-csoul/apply.sh /tmp/pojun --profile lean
/path/to/mods-csoul/verify.sh /tmp/pojun
```

- `--profile lean`（默认）：只保留上游没有的功能
- `--profile full`：额外包含 Token 预算与漏洞合并（仅适用于 v0.4.101 之前的上游）

交给其他 AI 执行时，见 `AGENT_TASK.md` 与 `PROMPT.txt`。
**要继续在这个基础上开发新功能**，见 `MOD_WORKFLOW.md`（含回写规则与 `sync-layer.sh` 用法）。

## 目录

```
mods-csoul/        补丁层（anchors.* / files.* / apply.sh / verify.sh / MODS.md）
reference/         被改文件的「改后完整内容」+ 基线 commit，解冲突时对照
sync-layer.sh      改完代码后回写补丁层（避免下次重放丢改动）
MOD_WORKFLOW.md    继续二开的操作规程（铁律 / 流程 / 常见坑）
AGENT_TASK.md      给执行方 AI 的任务书（应用 + 冲突解法 + 冒烟）
PROMPT.txt         随包发送的提示词
.github/workflows/layer-check.yml   每次 push 自动拉上游最新 tag 跑 dry-run
```

## 许可与来源

- 本项目是 **Pojun**（https://github.com/chu0119/Pojun）的修改版本（二开补丁），
  依 **AGPL-3.0** 分发，许可证全文见 [`LICENSE`](LICENSE)，修改说明见 [`NOTICE.md`](NOTICE.md)。
- 补丁中引用的上游代码版权归原作者 chu0119 所有。
- 完整对应源码 = 上述上游仓库 + 本仓库的补丁与新增文件（按 `AGENT_TASK.md` 应用）。

## 免责声明

仅供**已获授权**的安全测试使用（自有资产，或已取得书面授权的目标）。
禁止用于未授权目标或任何破坏性用途，使用者自行承担合规责任。
