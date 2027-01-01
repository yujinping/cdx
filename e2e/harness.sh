#!/usr/bin/env bash
# e2e/harness.sh — 为 E2E 拉起一次性 cdx 守护进程（真实 cdx 可执行文件 + 假 codex），
# 执行给定命令，命令结束后收掉进程与临时状态目录。
#
# 用法: ./e2e/harness.sh <cmd...>
# 导出（仅对 <cmd> 生效）:
#   CDX_BASE       http://127.0.0.1:<实际端口>
#   CDX_URL        $CDX_BASE/?token=<token>（浏览器首访用，会种 session cookie）
#   CDX_STATE_DIR  本次运行的临时状态目录（token / session-id / cdx.port / cdx.log）
# 可选环境变量:
#   CDX_TEST_PORT  起始端口（默认由系统挑一个空闲端口，便于并行跑多个 harness）
#   CDX_E2E_BIN    复用已构建的 cdx 可执行文件（默认在临时目录里 go build 一份）
#   FAKE_SCENARIO  default|slow|error|command，透传给 fake_codex.py
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)

# 隔离宿主环境：不继承用户自己的 CDX 状态目录 / 令牌 / 端口 / 浏览器开关。
unset CDX_DAEMON CDX_NO_OPEN CDX_BIND CDX_REQUIRE_AUTH CDX_STATE_DIR CDX_PORT PORT \
      CODEX_BIN CODEX_WEB_TOKEN CODEX_WEB_SESSION CODEX_WEB_STATE_DIR CODEX_WEB_HOST 2>/dev/null || true

STATE=$(mktemp -d "${TMPDIR:-/tmp}/cdx-e2e.XXXXXX")
PID=""

cleanup() {
  if [ -n "$PID" ] && kill -0 "$PID" 2>/dev/null; then
    kill "$PID" 2>/dev/null || true
    for _ in $(seq 1 50); do
      kill -0 "$PID" 2>/dev/null || break
      sleep 0.1
    done
    kill -9 "$PID" 2>/dev/null || true
    wait "$PID" 2>/dev/null || true
  fi
  # 兜底：若 cdx 记录了 pid 文件但没被收掉，按 pid 再杀一次。
  if [ -s "$STATE/cdx.pid" ]; then
    p=$(tr -d '[:space:]' < "$STATE/cdx.pid" 2>/dev/null || true)
    if [ -n "${p:-}" ]; then kill -9 "$p" 2>/dev/null || true; fi
  fi
  rm -r "$STATE" 2>/dev/null || true
}
trap cleanup EXIT INT TERM

# 1) 准备 cdx 可执行文件。直接跑编译产物而不是 `go run`，信号能直达守护进程，
#    不会留孤儿进程。
BIN=${CDX_E2E_BIN:-}
if [ -z "$BIN" ]; then
  BIN="$STATE/cdx"
  if ! (cd "$ROOT" && go build -o "$BIN" ./cmd/cdx) >"$STATE/build.log" 2>&1; then
    echo "harness: 构建 cdx 失败：" >&2
    cat "$STATE/build.log" >&2
    exit 1
  fi
fi

pick_port() {
  python3 - <<'PY'
import socket
s = socket.socket()
s.bind(("127.0.0.1", 0))
print(s.getsockname()[1])
s.close()
PY
}
PORT=${CDX_TEST_PORT:-$(pick_port)}

export CDX_STATE_DIR="$STATE"
export CDX_CONFIG_DIR="$STATE"
export CDX_NO_OPEN=1
export CDX_BIND=127.0.0.1
export CDX_PORT="$PORT"
export CODEX_BIN="$ROOT/e2e/fake-codex/fake_codex.py"

# 2) 拉起守护进程（前台 run 模式）。
"$BIN" run >"$STATE/cdx.log" 2>&1 &
PID=$!

# 3) 等就绪：端口以状态目录里的 cdx.port 为准（CDX_PORT 被占用时守护进程会自动换端口）。
ACTUAL_PORT=""
TOKEN=""
for _ in $(seq 1 120); do
  if ! kill -0 "$PID" 2>/dev/null; then
    echo "harness: cdx 守护进程提前退出：" >&2
    cat "$STATE/cdx.log" >&2
    exit 1
  fi
  if [ -s "$STATE/cdx.port" ] && [ -s "$STATE/token" ]; then
    ACTUAL_PORT=$(tr -d '[:space:]' < "$STATE/cdx.port")
    TOKEN=$(tr -d '[:space:]' < "$STATE/token")
    if curl -fsS --max-time 2 -H "X-Auth-Token: $TOKEN" \
      "http://127.0.0.1:$ACTUAL_PORT/api/health" >/dev/null 2>&1; then
      break
    fi
  fi
  sleep 0.25
done
if [ -z "$ACTUAL_PORT" ] || ! curl -fsS --max-time 2 -H "X-Auth-Token: $TOKEN" \
  "http://127.0.0.1:$ACTUAL_PORT/api/health" >/dev/null 2>&1; then
  echo "harness: cdx 未在 30s 内就绪，日志：" >&2
  cat "$STATE/cdx.log" >&2
  exit 1
fi

export CDX_BASE="http://127.0.0.1:$ACTUAL_PORT"
export CDX_URL="$CDX_BASE/?token=$TOKEN"

# 4) 执行调用方命令，透传退出码。
rc=0
"$@" || rc=$?
exit "$rc"
