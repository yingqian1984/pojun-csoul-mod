#!/usr/bin/env bash
# 赤血龙骧二开层 — 把你的二开功能重放到任意上游版本
#
# 用法: ./apply.sh <目标仓库> [--profile lean|full] [--dry-run] [--force]
#
#   lean（默认）只保留「上游没有的」：MITM 中心 / 按角色选模型 / 只读缓存 /
#                规划成本纪律 / 攻击链 / 覆盖图增强 / 漏洞ID列 / 品牌
#                —— 不含 Token 预算、漏洞合并后端（上游 v0.4.101+ 已自带）
#   full        全量重放（含预算与合并），适用于 v0.4.101 之前的上游
#
# 原理：files.<档>/ 直接拷新增文件；anchors.<档>/ 按文件三路合并。
# 退出码：0 全部干净；1 有锚点需人工；2 用法/环境错误
set -uo pipefail

MOD_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TARGET=""; PROFILE="lean"; DRY=0; FORCE=0

while [ $# -gt 0 ]; do
  case "$1" in
    --profile) PROFILE="${2:-}"; shift 2 ;;
    --dry-run) DRY=1; shift ;;
    --force)   FORCE=1; shift ;;
    -h|--help) sed -n '2,14p' "$0"; exit 0 ;;
    *) TARGET="$1"; shift ;;
  esac
done

[ -n "$TARGET" ] || { echo "用法: $0 <目标仓库> [--profile lean|full] [--dry-run] [--force]" >&2; exit 2; }
[ -d "$TARGET/.git" ] || { echo "错误: $TARGET 不是 git 仓库根目录" >&2; exit 2; }
[ -d "$MOD_DIR/anchors.$PROFILE" ] || { echo "错误: 未知档位 $PROFILE" >&2; exit 2; }
TARGET="$(cd "$TARGET" && pwd)"

echo "=============================================="
echo " 二开层 : csoul"
echo " 目标   : $TARGET"
echo " 版本   : $(git -C "$TARGET" describe --tags --always 2>/dev/null || echo '?')"
echo " 档位   : $PROFILE"
echo " 模式   : $([ $DRY = 1 ] && echo '仅检查' || echo '写入')$([ $FORCE = 1 ] && echo ' + 覆盖')"
echo "=============================================="

# ---------- 1) 新增文件 ----------
echo
echo "[1/3] 拷贝新增文件"
copied=0; skipped=0
while IFS= read -r rel; do
  [ -n "$rel" ] || continue
  src="$MOD_DIR/files.$PROFILE/$rel"; dst="$TARGET/$rel"
  if [ -e "$dst" ]; then
    if [ $FORCE = 1 ]; then [ $DRY = 0 ] && rm -rf "$dst"
    else echo "  ! 已存在，跳过: $rel"; skipped=$((skipped+1)); continue; fi
  fi
  if [ $DRY = 0 ]; then mkdir -p "$(dirname "$dst")"; cp -R "$src" "$dst"; fi
  copied=$((copied+1))
done < "$MOD_DIR/files.$PROFILE.txt"
echo "  新增 $copied 个，跳过 $skipped 个"

# ---------- 2) 锚点 ----------
echo
echo "[2/3] 应用锚点补丁"
ok=0; part=0; fail=0; bad=()
for p in "$MOD_DIR"/anchors.$PROFILE/*.patch; do
  [ -f "$p" ] || continue
  name="$(basename "$p" .patch)"

  if [ $DRY = 1 ]; then
    tmpidx="$(mktemp)"; cp "$TARGET/.git/index" "$tmpidx"
    if GIT_INDEX_FILE="$tmpidx" git -C "$TARGET" apply --cached -3 --whitespace=nowarn "$p" >/dev/null 2>&1 \
       && ! GIT_INDEX_FILE="$tmpidx" git -C "$TARGET" ls-files -u | grep -q .; then
      ok=$((ok+1)); echo "  ok    $name"
    else
      echo "  CONFLICT $name"; bad+=("$name"); part=$((part+1))
    fi
    rm -f "$tmpidx"; continue
  fi

  if git -C "$TARGET" apply -3 --whitespace=nowarn "$p" >/dev/null 2>&1; then
    ok=$((ok+1)); echo "  ok    $name"
  elif git -C "$TARGET" apply --reject --whitespace=nowarn "$p" >/dev/null 2>&1; then
    echo "  part  $name"; bad+=("$name"); part=$((part+1))
  else
    echo "  FAIL  $name"; bad+=("$name"); fail=$((fail+1))
  fi
done

# ---------- 3) 汇总 ----------
echo
echo "[3/3] 汇总"
echo "  ok=$ok  需人工=$((part+fail))  (part=$part fail=$fail)"
if [ $((part+fail)) -gt 0 ]; then
  echo
  echo "  需人工的补丁："
  for r in "${bad[@]}"; do
    echo "    - ${r//__//}   ← 补丁: anchors.$PROFILE/$r.patch"
  done
  echo
  echo "  看目标文件里的 <<<<<<< 或同目录 .rej；对照 MODS.md 的「为什么改」。"
  exit 1
fi
echo "  ✅ 应用完成。下一步： $MOD_DIR/verify.sh \"$TARGET\""
exit 0
