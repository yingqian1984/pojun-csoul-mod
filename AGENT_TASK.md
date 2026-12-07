# 任务书：把「赤血龙骧」二开层应用到最新版 Pojun

> 交给 AI 执行。请先完整读完再动手，不要跳过第 2 步的 dry-run。

## 0. 你拿到的是什么

```
mods-csoul/                 二开层本体（补丁 + 新增文件 + 脚本）
├── apply.sh                重放脚本（--profile lean|full）
├── verify.sh               残留冲突 / go build / tsc
├── MODS.md                 22 个锚点「改了什么、为什么、冲突风险」
├── anchors.lean/           16 个文件级补丁（默认档）
├── anchors.full/           22 个补丁（含 Token 预算、漏洞合并）
├── files.lean/             29 个新增文件
├── files.full/             32 个
└── files.*.txt             拷贝清单
reference/
├── base-commit.txt         二开基线（v0.4.70 / 187b353）
└── modified-full-files/    22 个被改文件的「改后完整内容」，解冲突时对照用
```

上游仓库：`https://github.com/chu0119/Pojun`

## 1. 先判断用哪档

| 目标上游版本 | 用哪档 | 原因 |
|---|---|---|
| **≥ v0.4.101**（绝大多数情况） | `lean` | 上游已有任务级预算网关（Token/USD/分钟）与 `root_cause_key` 自动归并，本层的预算/合并实现属于重复造轮子，已剔除 |
| < v0.4.101 | `full` | 那时候上游没有预算与自动归并 |

不确定就先用 `lean`。**不要**把两档混着贴。

## 2. 准备目标仓库

```bash
git clone https://github.com/chu0119/Pojun.git /tmp/pojun-new
cd /tmp/pojun-new
git tag --sort=-creatordate | head -5     # 确认要贴的版本
git checkout <目标 tag>
```

要求：Go 1.22+（上游自带 go.mod 版本要求），Node 20+，能联网拉依赖。

## 3. 先空跑

```bash
/path/to/mods-csoul/apply.sh /tmp/pojun-new --profile lean --dry-run
```

输出两种：`ok`（能自动贴）、`CONFLICT`（要人工）。**先看清楚哪几个冲突，再真贴。**

## 4. 真贴

```bash
/path/to/mods-csoul/apply.sh /tmp/pojun-new --profile lean
```

结果可能是 `ok` / `part`（部分应用，留 `.rej`）/ `FAIL`（整体贴不上）。
退出码 1 表示有需人工项，脚本会列出补丁名。

## 5. 处理冲突（重点）

冲突文件里会有 `<<<<<<< / ======= / >>>>>>>` 标记，或同目录 `.rej`。
参考 `MODS.md` 对应条目，**不要在旧结构上硬贴**，按下面的方式重挂：

### 5.1 `web/src/app/(main)/_components/sidebar/app-sidebar.tsx`

上游现在写的是：

```tsx
import logo from "@/assets/logo.png";
...
<img src={logo.src} alt="" aria-hidden width={40} height={40} className="shrink-0" />
```

**推荐做法：不要改这段代码。** 直接把 `mods-csoul/files.lean/web/public/logo.jpg` 复制成
`web/src/assets/logo.jpg`，把 import 改成 `@/assets/logo.jpg` 即可（或转码成 png 覆盖原文件）。

### 5.2 `agent/tools.go`（上游重写了工具注册）

本层的意图是：**只读图工具的 15 秒结果缓存，写操作立刻失效**。参考实现（来自本层）：

```go
// ToolSet 增加字段
readCacheMu sync.Mutex
readCache   map[string]readCacheEntry

// 只读工具包一层
func (t *ToolSet) readExpTool(name, desc string, schema map[string]any, run func(context.Context, json.RawMessage) (actool.Result, error)) actool.CoreTool {
	return readTool(name, desc, schema, t.cachedRead(name, t.needExploration(name, run)))
}

// 写工具执行后清缓存
func (t *ToolSet) writeExpTool(...) actool.CoreTool {
	inner := t.needExploration(name, run)
	return writeTool(name, desc, schema, func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
		res, err := inner(ctx, in)
		t.clearReadCache()
		return res, err
	})
}
```

**在上游新结构里的正确挂法**：不要逐个包 20 个调用点。上游 `readTool` / `writeTool`
（`agent/tools.go` 里，约 480-520 行）签名没变，直接在**这两个函数内部**包一层缓存/失效，
就可以删掉原来的逐个包装，冲突面从 5 处降到 1 处。

### 5.3 `server/manager.go`（上游 Manager 大幅扩容）

本层要加的东西只有 4 处：

```go
import mitmcenter "github.com/chu0119/pojun/mitm"

// 结构体字段
mitm *mitmcenter.Center

// 初始化（位置：其它子系统初始化旁边）
if mc, err := mitmcenter.Open(context.Background(), filepath.Join(dir, "mitm")); err != nil {
	log.Printf("[mitm] disabled: %v", err)
} else {
	m.mitm = mc
}

// 访问器
func (m *Manager) Mitm() *mitmcenter.Center { return m.mitm }

// 关闭（现有 Close/Shutdown 里）
if m.mitm != nil { m.mitm.Close() }
```

上游若把初始化拆成 `initXxx()` 之类，就照样加一个 `initMitm()`，保持**单点调用**。

### 5.4 `agent/planner.go`（上游改成 RuntimeSystem 组装）

本层原本在 `plannerSystem()` 里字符串拼接 `planningCostPlannerGuidance`。上游现在走
`RuntimeSystem(...)` + `PlannerTailOptions(workDir)`，没有拼接点了。

**正确做法**：把这段纪律文本放进**模板数据**
（`plannerDefaultTmpl` 或 `PlannerTailOptions` 组装处），不要在 Go 代码里拼字符串。
文本内容见 `reference/modified-full-files/agent/planner.go` 里的 `planningCostPlannerGuidance` 常量。

## 6. 校验

```bash
/path/to/mods-csoul/verify.sh /tmp/pojun-new
```

它会检查：`.rej/.orig` 残留 → 源码里的 `<<<<<<<` → `go build ./...` → `npx tsc --noEmit`。

然后构建前端与内嵌二进制（注意上游 AGENTS.md 的坑：**不要在 Windows cmd 下跑
`npm run build:static`**，环境变量语法会挂）：

```bash
cd /tmp/pojun-new/web
npm ci
NEXT_EXPORT=1 npx next build      # 产物在 web/out
cd ..
rm -rf server/webui/dist && mkdir -p server/webui/dist
cp -r web/out/. server/webui/dist/
CGO_ENABLED=0 go build -tags embedui -ldflags '-s -w' -o dist/pojun ./cmd/pojun
```

## 7. 冒烟测试（必须全过）

1. 启动容器/进程，`GET /api/health` 返回 200 且含 `ok`
2. 登录页能开，侧边栏有「MITM 中心」和「重放」
3. 「发现」表格第一列是**漏洞 ID**
4. MITM 中心能启动代理；`curl -x http://127.0.0.1:8888 http://example.com/` 能抓到记录
5. `GET /api/mitm/ca.crt` 返回 200
6. 任务详情页有「攻击链」标签（紫色）
7. 覆盖图能切换「点状/图标」、能搜索

## 8. 约束（违反就算失败）

- **不要**把本层删掉的 Token 预算 / 漏洞合并再加回来（上游已有）。
- **不要**修改上游数据库迁移顺序；本层只追加 `task_role_profiles` 相关表，schema 是幂等的。
- **不要**引入新的 npm / Go 依赖（本层只用到标准库与上游已有依赖）。
- 不要动 `data/`、`dist/`、`.env` 等运行时文件。
- 冲突解决以「上游结构为准，功能为准入」为原则；看不懂就去 `MODS.md` 查该改动的目的。
- 如果你改动了任何上游文件，请同步更新 `anchors.lean/` 与 `anchors.full/` 里对应的补丁，
  并在 `MODS.md` 补一行说明。

## 9. 交付

完成后请给出：

1. 目标版本 tag 与自测结果（每条冒烟测试的通过情况）
2. `git diff --stat`（相对上游 tag）
3. 如果有冲突处理偏离了本任务书，写明原因
4. 构建产物路径（`dist/pojun`）与前端产物（`web/out`）
