# NOTICE — 修改说明（AGPL-3.0 §5）

本仓库是对下列作品的**修改版本（补丁形式）**：

- 名称：Pojun（破军）
- 作者/来源：https://github.com/chu0119/Pojun
- 本仓库基线：`v0.4.70`（commit `187b353`）
- 许可证：GNU Affero General Public License v3.0（见 `LICENSE`）

## 修改内容

本仓库**不包含**上游完整源码，只包含：

1. `mods-csoul/anchors.lean/`、`mods-csoul/anchors.full/`：对上游文件的修改补丁（unified diff）
2. `mods-csoul/files.lean/`、`mods-csoul/files.full/`：新增文件的完整内容
3. `mods-csoul/apply.sh`、`mods-csoul/verify.sh`：应用与校验脚本
4. `reference/`：被修改文件在基线版本上的「改后完整内容」，供冲突对照

具体改动清单与每项改动的目的见 `mods-csoul/MODS.md`。

## 如何获得完整对应源码

按 AGPL-3.0 的要求，完整对应源码可由以下步骤获得：

```bash
git clone https://github.com/chu0119/Pojun.git
cd Pojun && git checkout v0.4.70
/path/to/mods-csoul/apply.sh . --profile lean
```

得到的代码树即为本二开版本的完整源码。上游本身公开可获取，因此该组合满足
「提供对应源码」的要求。

## 分发要求

若你分发本补丁层或应用后的二进制，须同时：

- 保留本 `NOTICE.md` 与 `LICENSE`（AGPL-3.0 全文）
- 以 AGPL-3.0 许可分发修改后的完整源码（或提供获取方式）
- 保留上游作者的版权声明
