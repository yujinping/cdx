#!/usr/bin/env python3
"""e2e/fake-codex/fake_codex.py — 独立假 codex app-server（E2E 用）。

从 internal/web/server_test.go 的 fakeCodex 抽出并扩展：stdin 每行读一个
JSON-RPC 消息，stdout 每行写一个 JSON-RPC 消息。把 CODEX_BIN 指向本文件，
真实 cdx 守护进程就能在没有真 codex 的情况下跑完整 UI 流程。

环境变量：
  FAKE_SCENARIO   default | slow | error | command ，控制 turn/start 行为（默认 default）
  FAKE_DELAY      slow 场景每块 delta 之间的间隔秒数（默认 0.2）
  FAKE_MARKER     收到对 server request 的应答时，把应答 JSON 写到该文件
  FAKE_CONFIG_FILE / FAKE_BATCH  config/read、config/batchWrite 的落盘路径

turn/start 场景：
  default  流式回答「收到」，随后向客户端发审批请求（server request id=900，
           命令 curl http://example.com）；收到 /api/respond 的应答后补发
           item/completed 与 turn/completed（accept* → completed，其它 → declined）。
  slow     把回答拆成 8 块流式输出（每块间隔 FAKE_DELAY 秒），不请求审批，
           最后 item/completed + turn/completed。
  error    turn/start 直接返回 JSON-RPC error（code -32000），不产生任何事件。
  command  先输出一个 commandExecution 项（item/started + outputDelta +
           item/completed，命令 echo hi，输出 "hi\\n"），再输出回答文本，最后
           turn/completed。
"""
import json
import os
import sys
import time

SCENARIO = os.environ.get("FAKE_SCENARIO", "default") or "default"
try:
    DELAY = float(os.environ.get("FAKE_DELAY", "0.2") or "0.2")
except ValueError:
    DELAY = 0.2
MARKER = os.environ.get("FAKE_MARKER", "/tmp/fake-marker")
CONFIG_FILE = os.environ.get("FAKE_CONFIG_FILE", "/tmp/fake-config.toml")
BATCH_FILE = os.environ.get("FAKE_BATCH", "/tmp/fake-batch.json")

# 进程内状态：单次 cdx 会话内持续有效，app-server 重启后重置。
threads = {
    "t1": {
        "id": "t1",
        "name": "测试会话",
        "preview": "hi",
        "cwd": "/tmp",
        "updatedAt": 1,
        "createdAt": 1,
        "status": {"type": "idle"},
    }
}
turns = {}          # threadId -> [turn, ...]（按完成先后）
next_turn = [1]
pending = {}        # server request id -> 上下文（default 场景的审批）


def send(obj):
    sys.stdout.write(json.dumps(obj, ensure_ascii=False) + "\n")
    sys.stdout.flush()


def notify(method, params):
    send({"method": method, "params": params})


def item_completed(thread_id, turn_id, item):
    notify("item/completed", {"threadId": thread_id, "turnId": turn_id, "item": item})


def finish_turn(thread_id, turn_id, items, status="completed", error=None):
    turn = {"id": turn_id, "status": status, "items": items}
    if error is not None:
        turn["error"] = error
    turns.setdefault(thread_id, []).append(turn)
    notify("turn/completed", {"threadId": thread_id, "turn": turn})


def start_turn(msg):
    rid = msg.get("id")
    params = msg.get("params") or {}
    thread_id = params.get("threadId") or "t1"
    turn_id = "turn%d" % next_turn[0]
    next_turn[0] += 1

    if SCENARIO == "error":
        send({"id": rid, "error": {"code": -32000, "message": "fake codex 出错（FAKE_SCENARIO=error）"}})
        return

    send({"id": rid, "result": {"turn": {"id": turn_id, "status": "inProgress", "items": []}}})
    notify("turn/started", {"threadId": thread_id, "turn": {"id": turn_id, "status": "inProgress"}})

    if SCENARIO == "slow":
        chunks = ["收到", "，", "这", "是", "慢", "速", "流", "式回答"]
        for chunk in chunks:
            notify("item/agentMessage/delta", {
                "threadId": thread_id, "turnId": turn_id, "itemId": "a1", "delta": chunk,
            })
            time.sleep(DELAY)
        item = {"type": "agentMessage", "id": "a1", "text": "".join(chunks)}
        item_completed(thread_id, turn_id, item)
        finish_turn(thread_id, turn_id, [item])
        return

    if SCENARIO == "command":
        cmd = {"type": "commandExecution", "id": "c2", "command": "echo hi",
               "status": "inProgress", "aggregatedOutput": ""}
        notify("item/started", {"threadId": thread_id, "turnId": turn_id, "item": cmd})
        notify("item/commandExecution/outputDelta", {
            "threadId": thread_id, "turnId": turn_id, "itemId": "c2", "delta": "hi\n",
        })
        cmd_done = dict(cmd, status="completed", aggregatedOutput="hi\n", exitCode=0, durationMs=12)
        item_completed(thread_id, turn_id, cmd_done)
        answer = {"type": "agentMessage", "id": "a1", "text": "命令已执行"}
        notify("item/agentMessage/delta", {
            "threadId": thread_id, "turnId": turn_id, "itemId": "a1", "delta": "命令已执行",
        })
        item_completed(thread_id, turn_id, answer)
        finish_turn(thread_id, turn_id, [cmd_done, answer])
        return

    # default：流式回答「收到」，随后发审批请求等客户端回应。
    notify("item/agentMessage/delta", {
        "threadId": thread_id, "turnId": turn_id, "itemId": "a1", "delta": "收到",
    })
    answer = {"type": "agentMessage", "id": "a1", "text": "收到"}
    item_completed(thread_id, turn_id, answer)
    pending[900] = {"threadId": thread_id, "turnId": turn_id, "answer": answer}
    send({"id": 900, "method": "item/commandExecution/requestApproval",
          "params": {"threadId": thread_id, "turnId": turn_id, "itemId": "c1",
                     "command": "curl http://example.com", "cwd": "/tmp", "reason": "network"}})


def handle_response(msg):
    """处理客户端对我们（假 codex）发出的 server request 的应答。"""
    rid = msg.get("id")
    if rid == 900:
        try:
            with open(MARKER, "w") as f:
                f.write(json.dumps(msg, ensure_ascii=False))
        except OSError:
            pass
        ctx = pending.pop(900, None)
        if not ctx:
            return
        result = msg.get("result") or {}
        decision = result.get("decision") if isinstance(result, dict) else None
        accepted = isinstance(decision, str) and decision.startswith("accept")
        cmd = {"type": "commandExecution", "id": "c1", "command": "curl http://example.com",
               "status": "completed" if accepted else "declined",
               "aggregatedOutput": "example.com\n" if accepted else "",
               "exitCode": 0 if accepted else None}
        item_completed(ctx["threadId"], ctx["turnId"], cmd)
        finish_turn(ctx["threadId"], ctx["turnId"], [ctx["answer"], cmd])


def handle(msg):
    if "method" not in msg:
        handle_response(msg)
        return
    rid = msg.get("id")
    method = msg["method"]
    params = msg.get("params") or {}

    if method == "initialize":
        send({"id": rid, "result": {"userAgent": "fake-codex/1", "codexHome": "/tmp/fake-home",
                                    "platformFamily": "unix", "platformOs": "macos"}})
    elif method == "model/list":
        send({"id": rid, "result": {"data": [
            {"id": "m1", "model": "m1", "displayName": "Fake One", "description": "d", "hidden": False,
             "isDefault": True, "defaultReasoningEffort": "high",
             "supportedReasoningEfforts": [{"reasoningEffort": "high"}]},
            {"id": "m2", "model": "m2", "displayName": "Hidden", "hidden": True},
        ]}})
    elif method == "config/read":
        send({"id": rid, "result": {
            "config": {"model": "m1", "model_provider": "fake-provider",
                       "model_providers": {"fake-provider": {"env_key": "FAKE_PROVIDER_KEY"}}},
            "layers": [{"name": {"type": "user", "file": CONFIG_FILE}, "version": "cfg-v1"}],
            "origins": {}}})
    elif method == "config/batchWrite":
        try:
            with open(BATCH_FILE, "w") as f:
                f.write(json.dumps(params))
        except OSError:
            pass
        send({"id": rid, "result": {"filePath": CONFIG_FILE, "status": "ok", "version": "cfg-v2"}})
    elif method == "account/read":
        send({"id": rid, "result": {"account": None, "requiresOpenaiAuth": False}})
    elif method == "account/rateLimits/read":
        send({"id": rid, "result": {"rateLimits": None}})
    elif method == "thread/list":
        data = sorted(threads.values(), key=lambda t: t.get("updatedAt") or 0, reverse=True)
        send({"id": rid, "result": {"data": data, "nextCursor": None}})
    elif method == "thread/start":
        thread = threads["t1"]
        send({"id": rid, "result": {"thread": thread, "model": "m1", "cwd": thread["cwd"],
                                    "approvalPolicy": "never", "sandbox": "danger-full-access"}})
    elif method == "thread/resume":
        tid = params.get("threadId") or "t1"
        thread = threads.get(tid, threads["t1"])
        out = {"thread": dict(thread), "model": "m1", "cwd": thread["cwd"],
               "approvalPolicy": "never", "sandbox": "danger-full-access"}
        if not params.get("excludeTurns"):
            out["thread"]["turns"] = list(turns.get(tid, []))
        send({"id": rid, "result": out})
    elif method == "thread/read":
        tid = params.get("threadId") or "t1"
        thread = dict(threads.get(tid, threads["t1"]))
        thread["turns"] = list(turns.get(tid, []))
        send({"id": rid, "result": {"thread": thread}})
    elif method == "thread/turns/list":
        tid = params.get("threadId") or "t1"
        data = list(reversed(turns.get(tid, [])))
        send({"id": rid, "result": {"data": data, "nextCursor": None, "backwardsCursor": None}})
    elif method == "thread/items/list":
        send({"id": rid, "result": {"data": [], "nextCursor": None}})
    elif method == "thread/name/set":
        tid = params.get("threadId") or "t1"
        name = params.get("name") or ""
        if tid in threads:
            threads[tid]["name"] = name
        notify("thread/name/updated", {"threadId": tid, "threadName": name})
        send({"id": rid, "result": {}})
    elif method in ("thread/archive", "thread/unarchive", "thread/compact/start"):
        send({"id": rid, "result": {}})
    elif method == "thread/delete":
        send({"id": rid, "result": {}})
    elif method == "thread/fork":
        thread = dict(threads["t1"])
        send({"id": rid, "result": {"thread": thread, "model": "m1", "cwd": thread["cwd"],
                                    "approvalPolicy": "never", "sandbox": "danger-full-access"}})
    elif method == "turn/start":
        start_turn(msg)
    elif method == "turn/steer":
        send({"id": rid, "result": {}})
    elif method == "turn/interrupt":
        send({"id": rid, "result": {}})
    elif method == "skills/list":
        cwds = params.get("cwds") or ["/tmp"]
        send({"id": rid, "result": {"data": [{"cwd": cwds[0], "skills": [
            {"name": "handoff", "description": "交接现场", "path": "/tmp/SKILL.md", "scope": "user", "enabled": True},
            {"name": "handoff", "description": "duplicate", "path": "/tmp/dup/SKILL.md", "scope": "system", "enabled": True},
            {"name": "archify", "description": "画架构图", "path": "/tmp/arch/SKILL.md", "scope": "user", "enabled": True},
        ], "errors": []}]}})
    else:
        send({"id": rid, "error": {"code": -32601, "message": "unknown method " + method}})


def main():
    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        try:
            msg = json.loads(line)
        except ValueError:
            continue
        handle(msg)


if __name__ == "__main__":
    main()
