#!/usr/bin/env bash
# 二开层应用后的校验：后端编译 + 前端类型检查（能跑多久算多久）
# 用法: ./verify.sh <目标仓库目录>
set -uo pipefail
TARGET="${1:-.}"

echo "== 1/3 残留冲突检查 =="
left=$(cd "$TARGET" && find . -name '*.rej' -o -name '*.orig' | head -20)
if [ -n "$left" ]; then
  echo "  ✗ 还有未处理的补丁残留："
  echo "$left" | sed 's/^/    /'
  echo "  先解掉这些再往下走。"
  exit 1
fi
conflicts=$(cd "$TARGET" && grep -rln '^<<<<<<< ' --include='*.go' --include='*.ts' --include='*.tsx' --include='*.sql' . 2>/dev/null | head -20)
if [ -n "$conflicts" ]; then
  echo "  ✗ 源码里还有冲突标记："
  echo "$conflicts" | sed 's/^/    /'
  exit 1
fi
echo "  ✓ 无残留"

echo
echo "== 2/3 后端编译 =="
if (cd "$TARGET" && go build ./... 2>&1 | tail -20); then
  echo "  ✓ go build 通过"
else
  echo "  ✗ go build 失败（看上面报错）"
  exit 1
fi

echo
echo "== 3/3 前端类型检查 =="
if [ -d "$TARGET/web/node_modules" ]; then
  if (cd "$TARGET/web" && npx tsc --noEmit 2>&1 | tail -20); then
    echo "  ✓ tsc 通过"
  else
    echo "  ✗ tsc 失败"
    exit 1
  fi
else
  echo "  - 跳过（web/node_modules 不存在，先 cd web && npm ci）"
fi

echo
echo "✅ 校验通过。下一步构建："
echo "   cd \"$TARGET/web\" && npm run build:static && cd .. && \\"
echo "   rm -rf server/webui/dist && mkdir -p server/webui/dist && cp -r web/out/. server/webui/dist/ && \\"
echo "   CGO_ENABLED=0 go build -tags embedui -o dist/pojun ./cmd/pojun"
