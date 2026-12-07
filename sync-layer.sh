#!/usr/bin/env bash
# sync-layer.sh — 把「当前工作树」的改动回写成二开层（anchors / files / reference）
#
# 典型用法（在贴好二开层、又继续改了代码的仓库里执行）：
#   /path/to/pojun-csoul-mod/sync-layer.sh --out /path/to/pojun-csoul-mod --profile lean
#
# 前提：当前仓库的 HEAD 仍是基线（默认 v0.4.70），改动都在工作区/未跟踪文件里。
# 如果你的 HEAD 不是基线，用 --base 指定基线 ref。
#
# 选项：
#   --profile lean|full   写哪一档（默认 lean）
#   --base <ref>          基线 ref（默认 v0.4.70，找不到则用 HEAD）
#   --out <dir>           二开层仓库根目录（默认：本脚本所在目录）
#   --dry-run             只打印将要写入的内容，不落盘
#   --force               允许覆盖已有补丁（默认也覆盖，此参数为兼容保留）
set -uo pipefail

PROFILE=lean
BASE=""
OUT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DRY=0

while [ $# -gt 0 ]; do
  case "$1" in
    --profile) PROFILE="${2:-}"; shift 2 ;;
    --base)    BASE="${2:-}"; shift 2 ;;
    --out)     OUT="${2:-}"; shift 2 ;;
    --dry-run) DRY=1; shift ;;
    --force)   shift ;;
    -h|--help) sed -n '2,20p' "$0"; exit 0 ;;
    *) echo "未知参数: $1" >&2; exit 2 ;;
  esac
done

[ "$PROFILE" = "lean" ] || [ "$PROFILE" = "full" ] || { echo "--profile 只能是 lean 或 full" >&2; exit 2; }
git rev-parse --git-dir >/dev/null 2>&1 || { echo "当前目录不是 git 仓库" >&2; exit 2; }

if [ -z "$BASE" ]; then
  if git rev-parse -q --verify "refs/tags/v0.4.70" >/dev/null; then BASE="v0.4.70"; else BASE="HEAD"; fi
fi
git rev-parse -q --verify "$BASE^{commit}" >/dev/null || { echo "基线 $BASE 不存在" >&2; exit 2; }

WORK="$(git rev-parse --show-toplevel)"
echo "=============================================="
echo " 工作树 : $WORK"
echo " 基线   : $BASE ($(git rev-parse --short "$BASE"))"
echo " 档位   : $PROFILE"
echo " 输出   : $OUT"
echo " 模式   : $([ $DRY = 1 ] && echo 仅预览 || echo 写入)"
echo "=============================================="

# 忽略清单：文档、脚本、截图、compose 覆盖等不参与重放的东西
IGNORE_RE='(^|/)(\.git/|node_modules/|dist/|data/|二开截图/|00-先读我|README-二开|二开说明|部署说明|二开改动\.patch|docker-compose\.(local|mitm)\.yml|up\.sh|down\.sh|build-mod\.sh)'

mapfile -t MODIFIED < <(git diff --name-only --diff-filter=M "$BASE" -- | grep -Ev "$IGNORE_RE" || true)
mapfile -t ADDED    < <(git diff --name-only --diff-filter=A "$BASE" -- | grep -Ev "$IGNORE_RE" || true)
mapfile -t UNTRACKED < <(git ls-files --others --exclude-standard | grep -Ev "$IGNORE_RE" || true)

# 合并新增来源并去重
declare -A NEW_SEEN=()
NEW_FILES=()
for f in "${ADDED[@]}" "${UNTRACKED[@]}"; do
  [ -n "$f" ] || continue
  [ -z "${NEW_SEEN[$f]:-}" ] || continue
  NEW_SEEN[$f]=1
  [ -f "$f" ] && NEW_FILES+=("$f")
done

echo
echo "改动文件 ${#MODIFIED[@]} 个，新增文件 ${#NEW_FILES[@]} 个"

slug() { printf '%s' "$1" | sed 's|/|__|g'; }

ANCHOR_DIR="$OUT/anchors.$PROFILE"
FILES_DIR="$OUT/files.$PROFILE"
REF_DIR="$OUT/reference/modified-full-files"
LIST="$OUT/files.$PROFILE.txt"

if [ $DRY = 0 ]; then
  mkdir -p "$ANCHOR_DIR" "$FILES_DIR" "$REF_DIR"
  # 清掉旧补丁，避免已不再改动的文件残留
  find "$ANCHOR_DIR" -maxdepth 1 -name '*.patch' -delete 2>/dev/null || true
  rm -rf "$FILES_DIR"; mkdir -p "$FILES_DIR"
fi

ANCHOR_COUNT=0
SKIPPED=0
: > /tmp/.layer_newlist.$$
for f in "${MODIFIED[@]}"; do
  [ -n "$f" ] || continue
  diff="$(git diff --no-color --no-ext-diff "$BASE" -- "$f")"
  [ -n "$diff" ] || continue
  add=$(printf '%s\n' "$diff" | grep -c '^+[^+]' || true)
  del=$(printf '%s\n' "$diff" | grep -c '^-[^-]' || true)
  if [ "${add:-0}" -eq 0 ] && [ "${del:-0}" -eq 0 ]; then
    echo "  skip(仅换行) $f"; SKIPPED=$((SKIPPED+1)); continue
  fi
  ANCHOR_COUNT=$((ANCHOR_COUNT+1))
  if [ $DRY = 1 ]; then
    echo "  anchor $f  +$add/-$del"
  else
    printf '%s' "$diff" > "$ANCHOR_DIR/$(slug "$f").patch"
    mkdir -p "$REF_DIR/$(dirname "$f")"
    cp "$f" "$REF_DIR/$f"
    echo "  anchor $f  +$add/-$del"
  fi
done

for f in "${NEW_FILES[@]}"; do
  if [ $DRY = 1 ]; then
    echo "  file   $f"
  else
    mkdir -p "$FILES_DIR/$(dirname "$f")"
    cp "$f" "$FILES_DIR/$f"
    echo "  file   $f"
  fi
  printf '%s\n' "$f" >> /tmp/.layer_newlist.$$
done

if [ $DRY = 0 ]; then
  sort -o "$LIST" /tmp/.layer_newlist.$$
else
  echo "  （预览模式不更新 $LIST）"
fi
rm -f /tmp/.layer_newlist.$$

echo
echo "完成：$ANCHOR_COUNT 个补丁，${#NEW_FILES[@]} 个新增文件，跳过 ${SKIPPED} 个纯换行改动"
[ $DRY = 0 ] && echo "下一步："
[ $DRY = 0 ] && echo "  1) 检查 git -C \"$OUT\" status"
[ $DRY = 0 ] && echo "  2) 在 MODS.md 补一行「改了什么/为什么」"
[ $DRY = 0 ] && echo "  3) git -C \"$OUT\" add -A && git -C \"$OUT\" commit -m 'sync: ...'"
