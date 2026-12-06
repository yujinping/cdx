#!/usr/bin/env bash
# cdx.sh — 启动/停止/重启 Codex Web（本地网页 GUI）。
#
#   ./cdx.sh start     后台启动，并在浏览器里打开
#   ./cdx.sh stop      停止
#   ./cdx.sh restart   重启（令牌与会话 Cookie 保持不变）
#   ./cdx.sh status    查看运行状态
#
# 环境变量：PORT（默认 5299）、CDX_NO_OPEN=1（不自动开浏览器）、CODEX_WEB_TOKEN（指定令牌）。
set -uo pipefail
# 注意：macOS 自带 bash 3.2 在 UTF-8 locale 下会把紧跟变量的中文全角标点
# （如 “$pid）”）并进变量名，触发 set -u 的 unbound variable；变量后接非 ASCII 时
# 必须写成 ${pid}。下面所有 “${pid}）” 都是为此保留的，不要改回 $pid。
cd "$(dirname "$0")"
APP_DIR="$PWD"

STATE_DIR="${CODEX_WEB_STATE_DIR:-$HOME/.codex-web}"
PID_FILE="$STATE_DIR/cdx.pid"
LOG_FILE="$STATE_DIR/cdx.log"
TOKEN_FILE="$STATE_DIR/token"
PORT="${PORT:-5299}"

mkdir -p "$STATE_DIR" 2>/dev/null || true
chmod 700 "$STATE_DIR" 2>/dev/null || true

say() { printf '%s\n' "$*"; }
die() { printf '%s\n' "$*" >&2; exit 1; }

find_node() {
  command -v node >/dev/null 2>&1 && return 0
  for p in /usr/local/bin/node /opt/homebrew/bin/node "$HOME/.local/bin/node"; do
    [ -x "$p" ] && PATH="$(dirname "$p"):$PATH" && export PATH && return 0
  done
  return 1
}

ensure_deps() {
  find_node || die "找不到 node（需要 Node.js 18+）。"
  node -e 'process.exit(Number(process.versions.node.split(".")[0]) >= 18 ? 0 : 1)' \
    || die "Node.js 版本过低（当前 $(node --version)），需要 18+。"
  if ! command -v codex >/dev/null 2>&1; then
    for p in /usr/local/bin/codex /opt/homebrew/bin/codex "$HOME/.local/bin/codex"; do
      [ -x "$p" ] && PATH="$(dirname "$p"):$PATH" && export PATH && break
    done
  fi
  command -v codex >/dev/null 2>&1 \
    || die "找不到 codex 命令。先安装：brew install --cask codex（或按官方文档安装 CLI）"
}

get_token() {
  if [ -n "${CODEX_WEB_TOKEN:-}" ]; then
    printf '%s\n' "$CODEX_WEB_TOKEN"
    return 0
  fi
  if [ -s "$TOKEN_FILE" ]; then
    cat "$TOKEN_FILE"
    return 0
  fi
  local t
  t="$(node -e 'console.log(require("crypto").randomBytes(18).toString("hex"))')"
  ( umask 077; printf '%s\n' "$t" > "$TOKEN_FILE" )
  printf '%s\n' "$t"
}

# pid 文件里的进程还活着，且确实是本目录的 server.mjs
pid_is_ours() {
  local pid="$1"
  kill -0 "$pid" 2>/dev/null || return 1
  ps -o command= -p "$pid" 2>/dev/null | grep -q "server\.mjs" || return 1
  local cwd
  cwd="$(lsof -a -p "$pid" -d cwd -Fn 2>/dev/null | sed -n 's/^n//p' | head -1)"
  [ "$cwd" = "$APP_DIR" ]
}

current_pid() {
  local pid
  pid="$(cat "$PID_FILE" 2>/dev/null || true)"
  if [ -n "$pid" ] && pid_is_ours "$pid"; then
    printf '%s\n' "$pid"
    return 0
  fi
  # pid 文件丢了，但端口上可能有本项目的实例
  local p
  p="$(lsof -nP -tiTCP:"$PORT" -sTCP:LISTEN 2>/dev/null | head -1 || true)"
  if [ -n "$p" ] && pid_is_ours "$p"; then
    printf '%s\n' "$p"
    return 0
  fi
  return 1
}

url_from_log() {
  grep -o 'http://[^ ]*token=[0-9a-f]*' "$LOG_FILE" 2>/dev/null | tail -1
}

open_url() {
  local url="$1"
  [ -n "${CDX_NO_OPEN:-}" ] && return 0
  if command -v open >/dev/null 2>&1; then
    open "$url" >/dev/null 2>&1 || true
  elif command -v xdg-open >/dev/null 2>&1; then
    xdg-open "$url" >/dev/null 2>&1 || true
  fi
}

start_cmd() {
  local pid
  if pid="$(current_pid)"; then
    say "Codex Web 已在运行（pid ${pid}）。"
    local url; url="$(url_from_log)"
    [ -n "$url" ] && { say "  → $url"; open_url "$url"; }
    return 0
  fi
  rm -f "$PID_FILE"
  ensure_deps

  local token; token="$(get_token)"
  # 日志超过 5MB 时轮转一次，避免无限增长
  if [ -f "$LOG_FILE" ] && [ "$(wc -c < "$LOG_FILE" | tr -d ' ')" -gt 5242880 ]; then
    mv -f "$LOG_FILE" "$LOG_FILE.1"
  fi
  local before=0
  [ -f "$LOG_FILE" ] && before="$(wc -l < "$LOG_FILE" | tr -d ' ')"

  CODEX_WEB_TOKEN="$token" PORT="$PORT" CODEX_WEB_NO_OPEN=1 \
    nohup node server.mjs >>"$LOG_FILE" 2>&1 &
  pid=$!
  printf '%s\n' "$pid" > "$PID_FILE"

  local url="" i
  for i in $(seq 1 120); do
    url="$(tail -n "+$((before + 1))" "$LOG_FILE" 2>/dev/null | grep -o 'http://[^ ]*token=[0-9a-f]*' | tail -1 || true)"
    [ -n "$url" ] && break
    if ! pid_is_ours "$pid"; then
      say "启动失败，最近日志："
      tail -n 15 "$LOG_FILE" >&2
      rm -f "$PID_FILE"
      exit 1
    fi
    sleep 0.15
  done

  if [ -z "$url" ]; then
    say "服务已启动（pid ${pid}），但没等到地址；最近日志："
    tail -n 15 "$LOG_FILE" >&2
    exit 1
  fi

  say "Codex Web 已启动（pid ${pid}）"
  say "  → $url"
  say "  日志：$LOG_FILE"
  open_url "$url"
}

stop_cmd() {
  local pid
  if ! pid="$(current_pid)"; then
    say "Codex Web 未在运行。"
    rm -f "$PID_FILE"
    return 0
  fi
  kill -TERM "$pid" 2>/dev/null || true
  local i
  for i in $(seq 1 100); do
    kill -0 "$pid" 2>/dev/null || break
    sleep 0.1
  done
  if kill -0 "$pid" 2>/dev/null; then
    kill -KILL "$pid" 2>/dev/null || true
    sleep 0.3
  fi
  rm -f "$PID_FILE"
  say "Codex Web 已停止（pid ${pid}）。"
}

status_cmd() {
  local pid
  if pid="$(current_pid)"; then
    say "运行中（pid ${pid}）"
    local url; url="$(url_from_log)"
    [ -n "$url" ] && say "  → $url"
  else
    say "未运行"
    return 1
  fi
}

usage() {
  cat <<'USAGE'
用法：./cdx.sh <命令>

  start     后台启动 Codex Web，并在浏览器中打开
  stop      停止
  restart   重启（令牌与会话 Cookie 保持不变）
  status    查看运行状态

环境变量：PORT=5299  CDX_NO_OPEN=1（不自动开浏览器）  CODEX_WEB_TOKEN=...
USAGE
}

case "${1:-}" in
  start)   start_cmd ;;
  stop)    stop_cmd ;;
  restart) stop_cmd; start_cmd ;;
  status)  status_cmd ;;
  ""|-h|--help|help) usage ;;
  *) usage; die "未知命令：$1" ;;
esac
