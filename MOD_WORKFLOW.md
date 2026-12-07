# MOD_WORKFLOW — 继续二开的操作规程（给 AI / 给自己）

> 本仓库是**补丁层**，不是完整工程。任何「继续开发」都必须遵守下面的回写规则，
> 否则下一次重放会让你的改动凭空消失。

## 一、四条铁律

1. **优先新建文件**，别改上游文件。
   新建文件进 `files.<档>/`，上游永远不会有同名路径，重放零冲突。
2. **改了上游文件，必须回写补丁**。
   跑 `sync-layer.sh`，它会重新生成 `anchors.<档>/` 和 `reference/`。
3. **每次改动都要在 `MODS.md` 补一行**：改了什么、为什么、冲突风险。
4. **lean 与 full 要同步**。lean 是默认发布档；如果改动属于 lean 范围，必须同时存在于
   `files.full/` / `anchors.full/`，否则 full 档会退回旧行为。

## 二、三种任务

### A. 只是把二开贴到新版本上游

```bash
git clone https://github.com/chu0119/Pojun.git /tmp/pojun
cd /tmp/pojun && git checkout <tag>
/path/to/pojun-csoul-mod/mods-csoul/apply.sh . --profile lean --dry-run
/path/to/pojun-csoul-mod/mods-csoul/apply.sh . --profile lean
/path/to/pojun-csoul-mod/mods-csoul/verify.sh .
```

冲突解法见 `AGENT_TASK.md` 第 5 节。

### B. 新增一个二开功能

1. 在**已贴好二开层**的仓库里开发（`apply.sh` 之后再改）。
2. 先判断落在哪一类：

   | 情况 | 做法 |
   |---|---|
   | 全新页面 / 新包 / 新后端文件 | 直接新建文件（推荐） |
   | 必须挂到上游文件的钩子 | 只加最小锚点（一行路由、一行初始化、一次函数调用） |
   | 需要改上游逻辑本身 | 尽量收成一个函数，别散落多处 |

3. 编译 + 自测通过后，**回写**：

   ```bash
   /path/to/pojun-csoul-mod/sync-layer.sh --out /path/to/pojun-csoul-mod --profile lean
   # 如果该功能也属于 full 档（一般都属于），再在 full 树上跑一次：
   /path/to/pojun-csoul-mod/sync-layer.sh --out /path/to/pojun-csoul-mod --profile full --base v0.4.70
   ```

   > full 档需要在「上游 + full 层」的树上跑，否则会少掉预算/合并相关内容。
   > 若本次改动与预算/合并无关，只需把新文件复制进 `files.full/`、把补丁复制进
   > `anchors.full/`，不必重跑整棵树。

4. 更新 `MODS.md`，然后提交：

   ```bash
   git -C /path/to/pojun-csoul-mod add -A
   git -C /path/to/pojun-csoul-mod commit -m "feat: <功能>（lean+full 已同步）"
   git -C /path/to/pojun-csoul-mod push
   ```

### C. 上游发版后，确认层还能不能用

```bash
git clone https://github.com/chu0119/Pojun.git /tmp/up && cd /tmp/up
git checkout <最新 tag>
/path/to/pojun-csoul-mod/mods-csoul/apply.sh . --profile lean --dry-run
```

关注两个数字：`ok` 数与 `CONFLICT` 数。健康区间：**ok ≥ 13 / 冲突 ≤ 4**（18 个补丁时）。
冲突数突然上涨 = 上游又重构了你依赖的文件，先按 `MODS.md` 修挂法，再升级。

> 仓库里配了 `.github/workflows/layer-check.yml`，每次 push 会自动拉上游最新 tag
> 跑 dry-run，结果写在 Actions 的 Job Summary 里。层腐化会第一时间暴露。

## 三、常见坑

| 坑 | 说明 |
|---|---|
| 换行符 | Windows 上 `core.autocrlf` 会把补丁变噪音。`sync-layer.sh` 已过滤「纯换行」改动，但仍建议 `.gitattributes` 统一 LF |
| 忘了回写就提交 | 改了代码但没跑 `sync-layer.sh` → 层里没有，下次重放丢失。提交前 `git status` 看 `anchors.*` 有没有更新 |
| lean/full 不同步 | 只更新 lean，full 档就会退回旧逻辑。改动完成后确认两边都在 |
| 提交 `dist/*.zip` | 那是分发快照，每次大的改动后重新打包并替换，别只改代码不换包 |
| 上游源码进仓库 | 不要把 `chu0119/Pojun` clone 进本仓库并提交，AGPL 与体积都会出问题 |
| 直接改 `reference/` | 它由 `sync-layer.sh` 生成，手改会在下次同步被覆盖 |

## 四、提交规范

```
feat: <新增功能>（lean+full 已同步）
fix: <修复>
sync: <某版本上游，冲突数 N>
chore: 重新打包 dist
```

## 五、安全边界

- 本项目仅供**授权测试**使用；不得加入任何绕过授权、隐藏痕迹、破坏性能力。
- 新增功能若扩大了平台能力边界（例如更激进的扫描、自动利用），必须在 `MODS.md`
  写明用途与限制，并在 README 的免责声明范围内使用。
