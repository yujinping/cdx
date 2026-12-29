#!/usr/bin/env bash
# e2e/harness_test.sh — 验证 harness.sh 能拉起真实 cdx 守护进程（配假 codex），
# 导出的 CDX_BASE / CDX_URL 可用，认证与 SSE 正常，退出后不残留进程。
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

fail() { echo "FAIL: $*" >&2; exit 1; }

OUT=$(mktemp "${TMPDIR:-/tmp}/cdx-harness-test.XXXXXX")
MARKER=$(mktemp "${TMPDIR:-/tmp}/cdx-fake-marker.XXXXXX")
trap 'rm -f "$OUT" "$MARKER"' EXIT

# --- 1. 守护进程 + 认证 + SSE + 假 codex 审批闭环 ---
./e2e/harness.sh bash -c '
  set -euo pipefail
  echo "BASE=$CDX_BASE" >> "$1"
  echo "URL=$CDX_URL" >> "$1"
  TOKEN=$(cat "$CDX_STATE_DIR/token")

  # /api/* 一律要求认证：无 token 必须 401
  code=$(curl -s -o /dev/null -w "%{http_code}" "$CDX_BASE/api/health")
  [ "$code" = "401" ] || { echo "无 token 访 /api/health 应 401，实际 $code" >&2; exit 1; }

  # 带令牌可访问 health / bootstrap / threads（threads 走假 codex 的 thread/list）
  body=$(curl -fsS -H "X-Auth-Token: $TOKEN" "$CDX_BASE/api/health")
  grep -q "\"ok\":true" <<<"$body"
  curl -fsS -H "X-Auth-Token: $TOKEN" "$CDX_BASE/api/bootstrap" >/dev/null
  body=$(curl -fsS -H "X-Auth-Token: $TOKEN" "$CDX_BASE/api/threads")
  grep -q "测试会话" <<<"$body"

  # SSE hello（连接保持打开，--max-time 到点退出属正常）
  body=$(curl -s --max-time 2 -H "X-Auth-Token: $TOKEN" "$CDX_BASE/api/events" || true)
  grep -q "\"type\":\"hello\"" <<<"$body"

  # CDX_URL 带 ?token=，访问后 302 并种 codex_web_session cookie
  case "$CDX_URL" in
    "$CDX_BASE/?token="?*) ;;
    *) echo "CDX_URL 形状不对: $CDX_URL" >&2; exit 1;;
  esac
  hdrs=$(curl -s -o /dev/null -D - "$CDX_URL")
  grep -qi "^HTTP/1.1 302" <<<"$hdrs"
  grep -qi "^set-cookie: codex_web_session=" <<<"$hdrs"

  # 假 codex 闭环：turn/start → 审批请求出现在 /api/pending → /api/respond 应答
  body=$(curl -fsS -X POST -H "X-Auth-Token: $TOKEN" -H "X-Codex-Web: 1" \
    -H "Content-Type: application/json" \
    -d "{\"method\":\"turn/start\",\"params\":{\"threadId\":\"t1\",\"input\":[{\"type\":\"text\",\"text\":\"hi\"}]}}" \
    "$CDX_BASE/api/rpc")
  grep -q "\"ok\":true" <<<"$body"
  pending=""
  for _ in $(seq 1 50); do
    pending=$(curl -fsS -H "X-Auth-Token: $TOKEN" "$CDX_BASE/api/pending")
    if grep -q "item/commandExecution/requestApproval" <<<"$pending"; then break; fi
    sleep 0.1
  done
  grep -q "item/commandExecution/requestApproval" <<<"$pending"
  grep -q "\"id\":900" <<<"$pending"
  body=$(curl -fsS -X POST -H "X-Auth-Token: $TOKEN" -H "X-Codex-Web: 1" \
    -H "Content-Type: application/json" \
    -d "{\"id\":900,\"result\":{\"decision\":\"accept\"}}" "$CDX_BASE/api/respond")
  grep -q "\"ok\":true" <<<"$body"
' _ "$OUT"

BASE=$(sed -n 's/^BASE=//p' "$OUT")
[ -n "$BASE" ] || fail "harness 未导出 CDX_BASE"
grep -q '^URL=.*/?token=.' "$OUT" || fail "harness 未导出带 token 的 CDX_URL"

# --- 2. 退出码透传 ---
if ./e2e/harness.sh bash -c 'exit 7'; then
  fail "harness 未透传非零退出码"
fi

# --- 3. 退出后守护进程已停止（端口不再监听） ---
for _ in $(seq 1 20); do
  curl -s -o /dev/null --max-time 1 "$BASE/api/health" || break
  sleep 0.2
done
if curl -s -o /dev/null --max-time 1 "$BASE/api/health"; then
  fail "harness 退出后守护进程仍在监听 $BASE"
fi

# --- 4. 假 codex 场景开关 ---
out=$(printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}' \
  | FAKE_SCENARIO=default ./e2e/fake-codex/fake_codex.py)
grep -q '"userAgent": "fake-codex/1"' <<<"$out" || fail "initialize 应答不对: $out"

# default：流式回答 + 审批请求（server request id 900）
out=$(printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}' \
  '{"jsonrpc":"2.0","id":2,"method":"turn/start","params":{"threadId":"t1","input":[]}}' \
  | FAKE_SCENARIO=default ./e2e/fake-codex/fake_codex.py)
grep -q '"item/agentMessage/delta"' <<<"$out" || fail "default 场景应流式回答"
grep -q '"item/commandExecution/requestApproval"' <<<"$out" || fail "default 场景应发审批请求"

# default：收到审批应答后补发 turn/completed
out=$(printf '%s\n' \
  '{"jsonrpc":"2.0","id":2,"method":"turn/start","params":{"threadId":"t1","input":[]}}' \
  '{"id":900,"result":{"decision":"accept"}}' \
  | FAKE_SCENARIO=default FAKE_MARKER="$MARKER" ./e2e/fake-codex/fake_codex.py)
grep -q '"turn/completed"' <<<"$out" || fail "default 场景应答审批后应 turn/completed"

# error：turn/start 返回 JSON-RPC error
out=$(printf '%s\n' '{"jsonrpc":"2.0","id":2,"method":"turn/start","params":{"threadId":"t1","input":[]}}' \
  | FAKE_SCENARIO=error ./e2e/fake-codex/fake_codex.py)
grep -q '"error"' <<<"$out" || fail "error 场景应返回 JSON-RPC error: $out"

# command：产出 commandExecution 项与 turn/completed
out=$(printf '%s\n' '{"jsonrpc":"2.0","id":2,"method":"turn/start","params":{"threadId":"t1","input":[]}}' \
  | FAKE_SCENARIO=command ./e2e/fake-codex/fake_codex.py)
grep -q '"commandExecution"' <<<"$out" || fail "command 场景应带命令执行项"
grep -q '"turn/completed"' <<<"$out" || fail "command 场景应以 turn/completed 收尾"

# slow：多块流式
out=$(printf '%s\n' '{"jsonrpc":"2.0","id":2,"method":"turn/start","params":{"threadId":"t1","input":[]}}' \
  | FAKE_SCENARIO=slow FAKE_DELAY=0.01 ./e2e/fake-codex/fake_codex.py)
n=$(grep -c 'item/agentMessage/delta' <<<"$out" || true)
[ "$n" -ge 4 ] || fail "slow 场景应至少 4 块 delta，实际 $n"

echo "harness_test: PASS"
