# 赤血龙骧 · 二开层（mods-csoul）

把二开功能做成**可重放的层**，贴到上游任意版本。上游更新后不用手工解一整天冲突，一条命令跑完，贴不上的地方明确报出来。

## 两档

| 档 | 内容 | 补丁 | 新增文件 |
|---|---|---|---|
| **lean**（默认） | 只留上游没有的 | 18 | 29 |
| **full** | lean + Token 预算 + 漏洞合并后端（**仅适用于 v0.4.101 之前**的上游） | 24 | 32 |

砍掉预算与合并的理由：上游 v0.4.101 已有任务级预算网关（Token/USD/分钟 + 80% 预警），且 `root_cause_key` 已能自动归并同根因漏洞。

## 用法

```bash
git clone https://github.com/chu0119/Pojun.git /tmp/new
cd /tmp/new && git checkout v0.4.123

/path/mods-csoul/apply.sh /tmp/new --profile lean --dry-run   # 先空跑
/path/mods-csoul/apply.sh /tmp/new --profile lean             # 真贴
/path/mods-csoul/verify.sh /tmp/new                           # 残留 + 编译 + tsc
```

`--dry-run` 用临时索引试贴，不写工作区；`--force` 允许覆盖同名文件。

## 实测（靶子 v0.4.123）

| 档 | 结果 |
|---|---|
| lean | **14/18 自动**，4 个需人工 |
| full | **20/24 自动**，4 个需人工 |

两个档位需人工的都是这 4 个文件，原因见 `MODS.md`：

- `server/manager.go`（上游 +502 行，MITM 初始化要重新找位置）
- `agent/tools.go`（上游重写工具注册，只读缓存要重挂）
- `agent/planner.go`（上游改成 `RuntimeSystem` 组装，提示词没有拼接点了）
- `app-sidebar.tsx`（logo 改成 `import "@/assets/logo.png"`，一行）

## 上游怎么拉（本机 GitHub 不通时）

```bash
# 虚拟机（能直连）
git init -q /tmp/up && cd /tmp/up
git remote add origin https://github.com/chu0119/Pojun.git
git fetch --tags --force origin && git bundle create /tmp/up.bundle --all

# 本机
git fetch /tmp/up.bundle "refs/tags/*:refs/tags/*"
```

## 维护规则

1. 能新建文件就别改上游文件（新文件永不冲突）；
2. 必须改的，改完重新生成该文件的补丁：
   ```bash
   git diff HEAD -- <file> > anchors.lean/<path-with-__>.patch
   ```
   同时同步到 `anchors.full/`；
3. 在 `MODS.md` 补一行「改了什么 / 为什么」。

## 目录

```
mods-csoul/
├── apply.sh       重放（lean/full）
├── verify.sh      残留冲突 + go build + tsc
├── MODS.md        每个改动为什么存在
├── anchors.lean/  16 个补丁（文件级）
├── anchors.full/  22 个补丁
├── files.lean/    29 个新增文件
├── files.full/    32 个新增文件
└── files.*.txt    拷贝清单
```

