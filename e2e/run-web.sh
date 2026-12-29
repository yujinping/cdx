#!/usr/bin/env bash
# e2e/run-web.sh — 准备临时 git 工作区与 CODEX_HOME，再通过 e2e/harness.sh 拉起
# 真实 cdx 守护进程（配假 codex），跑 Playwright Web E2E 基线。
#
# 用法: bash e2e/run-web.sh [额外的 playwright 参数，如 --grep CHAT-01]
# 环境变量:
#   CDX_E2E_BIN  复用已构建的 cdx 可执行文件（透传给 harness.sh）
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

FIXTURE_ROOT=$(mktemp -d "${TMPDIR:-/tmp}/cdx-e2e-fixture.XXXXXX")
WORKDIR="$FIXTURE_ROOT/workspace"
CODEX_HOME_TMP="$FIXTURE_ROOT/codex-home"

cleanup() {
  rm -r "$FIXTURE_ROOT" 2>/dev/null || true
}
trap cleanup EXIT INT TERM

mkdir -p "$WORKDIR/src" "$WORKDIR/docs" "$CODEX_HOME_TMP"

# --- 临时 git 工作区：覆盖文件树、预览、.gitignore 过滤、变更分组与分支切换 ---
cat > "$WORKDIR/.gitignore" <<'GITIGNORE'
ignored.log
GITIGNORE

cat > "$WORKDIR/README.md" <<'MD'
# E2E 样例工作区

这是文件预览用的 **Markdown**。

- 列表项一
- 列表项二
MD

cat > "$WORKDIR/src/app.js" <<'JS'
export function hello(name) {
  return `hello ${name}`;
}
JS

cat > "$WORKDIR/both.txt" <<'TXT'
# both.txt 基线
first line
TXT

git -C "$WORKDIR" init -q -b main
git -C "$WORKDIR" config user.email "e2e@example.com"
git -C "$WORKDIR" config user.name "CDX E2E"
git -C "$WORKDIR" add .gitignore README.md src/app.js both.txt
git -C "$WORKDIR" commit -q -m "chore: e2e fixture base"
git -C "$WORKDIR" branch feature

# 「更改」组：src/app.js 工作区修改
cat > "$WORKDIR/src/app.js" <<'JS'
export function hello(name) {
  return `hello ${name}!`;
}
JS

# 「已暂存的更改」组：docs/staged.md 新文件已暂存
cat > "$WORKDIR/docs/staged.md" <<'MD'
# 已暂存文档

staged 内容
MD
git -C "$WORKDIR" add docs/staged.md

# both.txt 同时有暂存与工作区改动，用于 diff 里的「工作区 / 已暂存」版本切换
cat > "$WORKDIR/both.txt" <<'TXT'
# both.txt 基线
first line
staged 改动
TXT
git -C "$WORKDIR" add both.txt
cat > "$WORKDIR/both.txt" <<'TXT'
# both.txt 基线
first line
staged 改动
worktree 改动
TXT

# 「未跟踪」组
cat > "$WORKDIR/untracked.txt" <<'TXT'
尚未跟踪的新文件
TXT

# 被 .gitignore 忽略的文件（默认应从文件树隐藏）
cat > "$WORKDIR/ignored.log" <<'LOG'
ignored content
LOG

export CDX_E2E_WORKDIR="$WORKDIR"
export CODEX_HOME="$CODEX_HOME_TMP"
export FAKE_ROLLOUT=1
# 假 codex 的场景默认值；每个用例会通过 $CDX_STATE_DIR/fake-scenario 动态覆盖。
export FAKE_SCENARIO=default
export FAKE_DELAY=0.2

# --- 浏览器回退：本机缺少当前 Playwright 版本的 chromium revision 时，优先用系统 Chrome ---
# 可用 CDX_E2E_CHANNEL=chrome 或 CDX_E2E_CHROMIUM=/path/to/chrome 显式覆盖。
if [ -z "${CDX_E2E_CHANNEL:-}" ] && [ -z "${CDX_E2E_CHROMIUM:-}" ]; then
  PW_REV=$(node -p "try{require('./node_modules/playwright-core/browsers.json').browsers.find(b=>b.name==='chromium').revision}catch(e){''}" 2>/dev/null || true)
  if [ -n "$PW_REV" ]; then
    PW_CACHE=""
    for cache in "${PLAYWRIGHT_BROWSERS_PATH:-}" "$HOME/Library/Caches/ms-playwright" "$HOME/.cache/ms-playwright"; do
      [ -n "$cache" ] || continue
      if [ -d "$cache/chromium-$PW_REV" ] || [ -d "$cache/chromium_headless_shell-$PW_REV" ]; then
        PW_CACHE="$cache"
        break
      fi
    done
    if [ -z "$PW_CACHE" ]; then
      if [ -x "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" ]; then
        export CDX_E2E_CHANNEL=chrome
      else
        echo "run-web: 未找到 Playwright chromium $PW_REV，请先执行 npx playwright install chromium（或设置 CDX_E2E_CHANNEL=chrome）" >&2
      fi
    fi
  fi
fi

if [ "$#" -gt 0 ]; then
  ./e2e/harness.sh npm run e2e:web -- "$@"
else
  ./e2e/harness.sh npm run e2e:web
fi
