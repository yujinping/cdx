#!/usr/bin/env python3
"""e2e/fake-codex/fake_codex.py — 独立假 codex app-server（E2E 用）。

从 internal/web/server_test.go 的 fakeCodex 抽出并扩展：stdin 每行读一个
JSON-RPC 消息，stdout 每行写一个 JSON-RPC 消息。把 CODEX_BIN 指向本文件，
真实 cdx 守护进程就能在没有真 codex 的情况下跑完整 UI 流程。

环境变量：
  FAKE_SCENARIO   default | slow | plain | error | command ，控制 turn/start 行为（默认 default）
  FAKE_DELAY      slow 场景每块 delta 之间的间隔秒数（默认 0.2）
  FAKE_MARKER     收到对 server request 的应答时，把应答 JSON 写到该文件
  FAKE_CONFIG_FILE / FAKE_BATCH  config/read、config/batchWrite 的落盘路径
  FAKE_ROLLOUT=1  同时把每轮消息写成 Codex rollout JSONL（供 /api/thread-search 扫描）；
                  目录取 CODEX_HOME（默认 ~/.codex），仅 E2E 里显式开启，避免写脏真实目录
  CDX_STATE_DIR   若存在，每轮 turn/start 先读动态控制文件：
                    <CDX_STATE_DIR>/fake-scenario  覆盖 FAKE_SCENARIO
                    <CDX_STATE_DIR>/fake-delay     覆盖 FAKE_DELAY
                    <CDX_STATE_DIR>/fake-resume-error  非空时拒绝带 modelProvider 的 thread/resume
                  并把收到的每条请求（method+params）追加到 <CDX_STATE_DIR>/fake-rpc.jsonl。

provider 目录：modelProvider/list 返回 A/B 两个 provider；model/list 按 modelProvider
返回各自目录（A: shared/only-a，B: shared/only-b，两个 shared 不合并）。线程记录
model/modelProvider：thread/start、thread/resume 只按收到的 params 与
params.config 记录，不推断 provider —— 顶层 modelProvider 优先，其次
config.model_provider，两者都没收到就不写；config.model_providers 的 provider
键记到 thread.modelProviders；响应顶层 modelProvider 与 thread 记录一致。
t1 属于 A，t2 是没有 provider 的旧线程。

turn/start 场景：
  default  流式回答「收到」，随后向客户端发审批请求（server request id 从 900 递增，
           命令 curl http://example.com）；收到 /api/respond 的应答后补发
           item/completed 与 turn/completed（accept* → completed，其它 → declined）。
  slow     把回答拆成 8 块流式输出（每块间隔 FAKE_DELAY 秒），不请求审批，
           最后 item/completed + turn/completed。
  plain    快速回答「收到，已处理」，不请求审批（E2E 里不想触发审批时使用）。
  error    turn/start 直接返回 JSON-RPC error（code -32000），不产生任何事件。
  command  先输出一个 commandExecution 项（item/started + outputDelta +
           item/completed，命令 echo hi，输出 "hi\\n"），再输出回答文本，最后
           turn/completed。

每轮都会先发 item/completed(userMessage)，让界面和真 codex 一样显示用户消息并
支持编辑重发。thread/start 每次分配新会话；thread/fork 按 lastTurnId 复制历史。
"""
import datetime
import json
import os
import select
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
CONTROL_DIR = os.environ.get("CDX_STATE_DIR", "")
ROLLOUT = os.environ.get("FAKE_ROLLOUT", "") == "1"
CODEX_HOME = os.environ.get("CODEX_HOME", "")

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
        "model": "shared",
        "modelProvider": "A",
    },
    "t2": {
        "id": "t2",
        "name": "第二个会话",
        "preview": "第二个会话",
        "cwd": "/tmp",
        "updatedAt": 2,
        "createdAt": 2,
        "status": {"type": "idle"},
        "model": "shared",
    },
}


def provider_model(model, provider, default=False):
    return {"id": model, "model": model, "displayName": model,
            "description": "%s 的 %s" % (provider, model), "hidden": False,
            "isDefault": default, "defaultReasoningEffort": "high",
            "supportedReasoningEfforts": [{"reasoningEffort": "high"}]}


PROVIDER_MODELS = {
    "A": [provider_model("shared", "A", default=True), provider_model("only-a", "A")],
    "B": [provider_model("shared", "B"), provider_model("only-b", "B")],
}
next_thread = [3]
turns = {}          # threadId -> [turn, ...]（按完成先后）
next_turn = [1]
next_req = [900]    # server request id（第一条审批仍是 900，兼容 harness_test）
pending = {}        # server request id -> 上下文（default 场景的审批）
active_turns = []   # 进行中的流式回合（slow / plain），由事件循环按 nextAt 推进
pending_interrupts = []  # 已被 turn/interrupt 打断、稍后补发 turn/completed 的回合


def send(obj):
    sys.stdout.write(json.dumps(obj, ensure_ascii=False) + "\n")
    sys.stdout.flush()


def notify(method, params):
    send({"method": method, "params": params})


def item_completed(thread_id, turn_id, item):
    notify("item/completed", {"threadId": thread_id, "turnId": turn_id, "item": item})


def read_control(name, cast=str):
    if not CONTROL_DIR:
        return None
    path = os.path.join(CONTROL_DIR, name)
    try:
        with open(path, encoding="utf-8") as f:
            raw = f.read().strip()
    except OSError:
        return None
    if not raw:
        return None
    try:
        return cast(raw)
    except (TypeError, ValueError):
        return None


def write_control(name, obj):
    """把最近一次回合的输入写到控制文件，供 E2E 断言附件（localImage）确实发出。"""
    if not CONTROL_DIR:
        return
    try:
        with open(os.path.join(CONTROL_DIR, name), "w", encoding="utf-8") as f:
            json.dump(obj, f, ensure_ascii=False)
    except OSError:
        pass


def log_rpc(method, params):
    """把收到的请求追加到 jsonl，供 E2E 断言调用顺序与参数形状。"""
    if not CONTROL_DIR:
        return
    try:
        with open(os.path.join(CONTROL_DIR, "fake-rpc.jsonl"), "a", encoding="utf-8") as f:
            f.write(json.dumps({"method": method, "params": params}, ensure_ascii=False) + "\n")
    except OSError:
        pass


def current_scenario():
    return read_control("fake-scenario") or SCENARIO


def current_delay():
    value = read_control("fake-delay", float)
    return DELAY if value is None else value


def now_iso():
    return datetime.datetime.now(datetime.timezone.utc).isoformat()


def rollout_path(thread_id):
    if not (ROLLOUT and CODEX_HOME) or not thread_id:
        return ""
    day = time.strftime("%Y/%m/%d")
    folder = os.path.join(CODEX_HOME, "sessions", day)
    return os.path.join(folder, "rollout-e2e-%s.jsonl" % thread_id)


def write_rollout(thread_id, turn_id, items):
    """把一轮消息写成 Codex rollout 行，供 /api/thread-search 扫描。"""
    path = rollout_path(thread_id)
    if not path:
        return
    lines = []
    if not os.path.exists(path):
        lines.append({"timestamp": now_iso(), "type": "session_meta", "payload": {"id": thread_id}})
    for item in items:
        kind = item.get("type")
        role_item = {"userMessage": "UserMessage", "agentMessage": "AgentMessage"}.get(kind)
        if not role_item:
            continue
        if kind == "userMessage":
            content = item.get("content") or []
        else:
            content = [{"type": "text", "text": item.get("text") or ""}]
        text = "".join(p.get("text") or "" for p in content if p.get("type") == "text")
        if not text.strip():
            continue
        lines.append({
            "timestamp": now_iso(),
            "type": "event_msg",
            "payload": {
                "type": "item_completed",
                "turn_id": turn_id,
                "item": {
                    "type": role_item,
                    "id": item.get("id") or "",
                    "content": [{"type": "text", "text": text}],
                },
            },
        })
    if not lines:
        return
    try:
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "a", encoding="utf-8") as f:
            for line in lines:
                f.write(json.dumps(line, ensure_ascii=False) + "\n")
    except OSError:
        pass


def finish_turn(thread_id, turn_id, items, status="completed", error=None):
    turn = {"id": turn_id, "status": status, "items": items}
    if error is not None:
        turn["error"] = error
    turns.setdefault(thread_id, []).append(turn)
    if thread_id in threads:
        threads[thread_id]["updatedAt"] = time.time()
        threads[thread_id]["status"] = {"type": "idle"}
    write_rollout(thread_id, turn_id, items)
    notify("turn/completed", {"threadId": thread_id, "turn": turn})


def input_text(params):
    parts = []
    raw = params.get("input") or []
    if isinstance(raw, str):
        return raw
    for part in raw:
        if isinstance(part, dict) and part.get("type") == "text":
            parts.append(str(part.get("text") or ""))
    return "".join(parts)


def user_item(thread_id, turn_id, text):
    return {"type": "userMessage", "id": "u-" + turn_id,
            "content": [{"type": "text", "text": text}]}


def register_stream_turn(thread_id, turn_id, user, chunks, delay):
    """把流式回合挂到事件循环：每块 delta 间隔 delay 秒，期间仍可处理 turn/interrupt。"""
    active_turns.append({
        "threadId": thread_id,
        "turnId": turn_id,
        "answerId": "a-" + turn_id,
        "chunks": list(chunks),
        "idx": 0,
        "delay": max(0.0, float(delay or 0.0)),
        "nextAt": time.monotonic(),
        "user": user,
        "text": "",
    })


def complete_active_turn(at):
    item = {"type": "agentMessage", "id": at["answerId"], "text": at["text"]}
    item_completed(at["threadId"], at["turnId"], item)
    if at in active_turns:
        active_turns.remove(at)
    finish_turn(at["threadId"], at["turnId"], [at["user"], item])


def pump():
    """推进进行中的流式回合与被中断回合的收尾。"""
    now = time.monotonic()
    for at in list(active_turns):
        if now < at["nextAt"]:
            continue
        if at["idx"] >= len(at["chunks"]):
            complete_active_turn(at)
            continue
        chunk = at["chunks"][at["idx"]]
        at["idx"] += 1
        at["text"] += chunk
        notify("item/agentMessage/delta", {
            "threadId": at["threadId"], "turnId": at["turnId"], "itemId": at["answerId"], "delta": chunk,
        })
        if at["idx"] >= len(at["chunks"]):
            complete_active_turn(at)
        else:
            at["nextAt"] = now + at["delay"]
    for pi in list(pending_interrupts):
        if now >= pi["due"]:
            pending_interrupts.remove(pi)
            at = pi["at"]
            item = {"type": "agentMessage", "id": at["answerId"], "text": at["text"]}
            item_completed(at["threadId"], at["turnId"], item)
            finish_turn(at["threadId"], at["turnId"], [at["user"], item], status="interrupted")


def next_due():
    dues = [at["nextAt"] for at in active_turns] + [pi["due"] for pi in pending_interrupts]
    return min(dues) if dues else None


def interrupt_turn(turn_id, thread_id):
    """turn/interrupt：立即停掉流式回合，稍后（约 0.15s）补发 turn/completed。

    延迟补发模拟真实 codex 的异步中断，也保证客户端 stop() 收到应答后
    先清空排队消息，再处理 turn/completed。
    """
    for at in list(active_turns):
        if turn_id and at["turnId"] != turn_id:
            continue
        if thread_id and at["threadId"] != thread_id:
            continue
        active_turns.remove(at)
        pending_interrupts.append({"at": at, "due": time.monotonic() + 0.15})
        return True
    return False


def start_turn(msg):
    rid = msg.get("id")
    params = msg.get("params") or {}
    thread_id = params.get("threadId") or "t1"
    turn_id = "turn%d" % next_turn[0]
    next_turn[0] += 1
    scenario = current_scenario()
    delay = current_delay()
    text = input_text(params)
    write_control("fake-last-turn.json", {
        "threadId": thread_id, "turnId": turn_id, "input": params.get("input"),
    })

    if thread_id in threads:
        threads[thread_id]["status"] = {"type": "active"}
        threads[thread_id]["updatedAt"] = time.time()

    if scenario == "error":
        send({"id": rid, "error": {"code": -32000, "message": "fake codex 出错（FAKE_SCENARIO=error）"}})
        return

    send({"id": rid, "result": {"turn": {"id": turn_id, "status": "inProgress", "items": []}}})
    notify("turn/started", {"threadId": thread_id, "turn": {"id": turn_id, "status": "inProgress"}})
    user = user_item(thread_id, turn_id, text)
    item_completed(thread_id, turn_id, user)

    if scenario == "slow":
        register_stream_turn(thread_id, turn_id, user,
                             ["收到", "，", "这", "是", "慢", "速", "流", "式回答"], delay)
        return

    if scenario == "plain":
        register_stream_turn(thread_id, turn_id, user, ["收到", "，", "已处理"], min(delay, 0.05))
        return

    if scenario == "command":
        cmd = {"type": "commandExecution", "id": "c-" + turn_id, "command": "echo hi",
               "status": "inProgress", "aggregatedOutput": ""}
        notify("item/started", {"threadId": thread_id, "turnId": turn_id, "item": cmd})
        notify("item/commandExecution/outputDelta", {
            "threadId": thread_id, "turnId": turn_id, "itemId": cmd["id"], "delta": "hi\n",
        })
        cmd_done = dict(cmd, status="completed", aggregatedOutput="hi\n", exitCode=0, durationMs=12)
        item_completed(thread_id, turn_id, cmd_done)
        answer = {"type": "agentMessage", "id": "a-" + turn_id, "text": "命令已执行"}
        notify("item/agentMessage/delta", {
            "threadId": thread_id, "turnId": turn_id, "itemId": answer["id"], "delta": "命令已执行",
        })
        item_completed(thread_id, turn_id, answer)
        finish_turn(thread_id, turn_id, [user, cmd_done, answer])
        return

    # default：流式回答「收到」，随后发审批请求等客户端回应。
    answer_id = "a-" + turn_id
    notify("item/agentMessage/delta", {
        "threadId": thread_id, "turnId": turn_id, "itemId": answer_id, "delta": "收到",
    })
    answer = {"type": "agentMessage", "id": answer_id, "text": "收到"}
    item_completed(thread_id, turn_id, answer)
    req_id = next_req[0]
    next_req[0] += 1
    pending[req_id] = {"threadId": thread_id, "turnId": turn_id, "user": user, "answer": answer}
    send({"id": req_id, "method": "item/commandExecution/requestApproval",
          "params": {"threadId": thread_id, "turnId": turn_id, "itemId": "c-" + turn_id,
                     "command": "curl http://example.com", "cwd": "/tmp", "reason": "network"}})


def handle_response(msg):
    """处理客户端对我们（假 codex）发出的 server request 的应答。"""
    rid = msg.get("id")
    try:
        key = int(rid)
    except (TypeError, ValueError):
        key = rid
    ctx = pending.pop(key, None)
    if not ctx:
        return
    try:
        with open(MARKER, "w", encoding="utf-8") as f:
            f.write(json.dumps(msg, ensure_ascii=False))
    except OSError:
        pass
    result = msg.get("result") or {}
    decision = result.get("decision") if isinstance(result, dict) else None
    accepted = isinstance(decision, str) and decision.startswith("accept")
    cmd = {"type": "commandExecution", "id": "c-" + ctx["turnId"], "command": "curl http://example.com",
           "status": "completed" if accepted else "declined",
           "aggregatedOutput": "example.com\n" if accepted else "",
           "exitCode": 0 if accepted else None}
    item_completed(ctx["threadId"], ctx["turnId"], cmd)
    finish_turn(ctx["threadId"], ctx["turnId"], [ctx["user"], ctx["answer"], cmd])


def thread_payload(thread):
    out = {"thread": {k: v for k, v in thread.items() if k not in ("model", "modelProvider")},
           "model": thread.get("model") or "shared", "cwd": thread.get("cwd") or "/tmp",
           "approvalPolicy": "never", "sandbox": "danger-full-access"}
    if thread.get("modelProvider"):
        out["modelProvider"] = thread["modelProvider"]
    return out


def record_thread_model_layer(thread, params):
    """按 thread/start、thread/resume 收到的 params 记录模型层，不推断 provider。

    顶层 modelProvider 优先，其次 params.config.model_provider；两者都没收到时
    不写 modelProvider（假 app-server 不替客户端猜端点）。config.model_providers
    只按收到的键记录到 thread.modelProviders，供 thread 响应与 E2E 核对模型层。
    """
    config = params.get("config") if isinstance(params.get("config"), dict) else {}
    provider = params.get("modelProvider") or config.get("model_provider") or ""
    if provider:
        thread["modelProvider"] = provider
    providers = config.get("model_providers")
    if isinstance(providers, dict) and providers:
        thread["modelProviders"] = sorted(str(key) for key in providers.keys())
    model = params.get("model") or config.get("model")
    if model:
        thread["model"] = model


def handle(msg):
    if "method" not in msg:
        handle_response(msg)
        return
    rid = msg.get("id")
    method = msg["method"]
    params = msg.get("params") or {}
    log_rpc(method, params)

    if method == "initialize":
        send({"id": rid, "result": {"userAgent": "fake-codex/1", "codexHome": CODEX_HOME or "/tmp/fake-home",
                                    "platformFamily": "unix", "platformOs": "macos"}})
    elif method == "modelProvider/list":
        send({"id": rid, "result": {"data": [
            {"id": "A", "name": "Provider A", "isDefault": True},
            {"id": "B", "name": "Provider B", "isDefault": False},
        ]}})
    elif method == "model/list":
        provider = params.get("modelProvider")
        if provider in PROVIDER_MODELS:
            data = list(PROVIDER_MODELS[provider])
        else:
            data = PROVIDER_MODELS["A"] + PROVIDER_MODELS["B"] + [
                {"id": "m2", "model": "m2", "displayName": "Hidden", "hidden": True},
            ]
        send({"id": rid, "result": {"data": data}})
    elif method == "config/read":
        send({"id": rid, "result": {
            "config": {"model": "shared", "model_provider": "A",
                       "model_providers": {"A": {"env_key": "FAKE_A_KEY"},
                                           "B": {"env_key": "FAKE_B_KEY"}}},
            "layers": [{"name": {"type": "user", "file": CONFIG_FILE}, "version": "cfg-v1"}],
            "origins": {}}})
    elif method == "config/batchWrite":
        try:
            with open(BATCH_FILE, "w", encoding="utf-8") as f:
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
        tid = "t%d" % next_thread[0]
        next_thread[0] += 1
        now = time.time()
        thread = {
            "id": tid,
            "name": "",
            "preview": "",
            "cwd": params.get("cwd") or "/tmp",
            "updatedAt": now,
            "createdAt": now,
            "status": {"type": "idle"},
            "model": "shared",
        }
        record_thread_model_layer(thread, params)
        threads[tid] = thread
        send({"id": rid, "result": thread_payload(thread)})
    elif method == "thread/resume":
        tid = params.get("threadId") or "t1"
        thread = threads.get(tid)
        if not thread:
            send({"id": rid, "error": {"code": -32001, "message": "thread not found: %s" % tid}})
            return
        config = params.get("config") if isinstance(params.get("config"), dict) else {}
        provider = params.get("modelProvider") or config.get("model_provider") or ""
        if provider:
            if read_control("fake-resume-error"):
                send({"id": rid, "error": {"code": -32002,
                                           "message": "fake resume 拒绝 provider %s" % provider}})
                return
        record_thread_model_layer(thread, params)
        out = thread_payload(thread)
        if not params.get("excludeTurns"):
            out["thread"]["turns"] = list(turns.get(tid, []))
        send({"id": rid, "result": out})
    elif method == "thread/read":
        tid = params.get("threadId") or "t1"
        thread = threads.get(tid)
        if not thread:
            send({"id": rid, "error": {"code": -32001, "message": "thread not found: %s" % tid}})
            return
        out = dict(thread)
        out["turns"] = list(turns.get(tid, []))
        send({"id": rid, "result": {"thread": out}})
    elif method == "thread/turns/list":
        tid = params.get("threadId") or "t1"
        if tid not in threads:
            send({"id": rid, "error": {"code": -32001, "message": "thread not found: %s" % tid}})
            return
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
        tid = params.get("threadId") or ""
        threads.pop(tid, None)
        turns.pop(tid, None)
        send({"id": rid, "result": {}})
    elif method == "thread/fork":
        src = params.get("threadId") or "t1"
        base = threads.get(src)
        if not base:
            send({"id": rid, "error": {"code": -32001, "message": "thread not found: %s" % src}})
            return
        last_turn = params.get("lastTurnId")
        tid = "t%d" % next_thread[0]
        next_thread[0] += 1
        now = time.time()
        thread = dict(base, id=tid, updatedAt=now, createdAt=now)
        threads[tid] = thread
        copied = []
        if last_turn:
            for t in turns.get(src, []):
                copied.append(t)
                if t.get("id") == last_turn:
                    break
        if copied:
            turns[tid] = [dict(t) for t in copied]
        send({"id": rid, "result": thread_payload(thread)})
    elif method == "turn/start":
        start_turn(msg)
    elif method == "turn/steer":
        send({"id": rid, "result": {}})
    elif method == "turn/interrupt":
        send({"id": rid, "result": {}})
        interrupt_turn(params.get("turnId") or "", params.get("threadId") or "")
    elif method == "skills/list":
        cwds = params.get("cwds") or ["/tmp"]
        send({"id": rid, "result": {"data": [{"cwd": cwds[0], "skills": [
            {"name": "handoff", "description": "交接现场", "path": "/tmp/SKILL.md", "scope": "user", "enabled": True},
            {"name": "handoff", "description": "duplicate", "path": "/tmp/dup/SKILL.md", "scope": "system", "enabled": True},
            {"name": "archify", "description": "画架构图", "path": "/tmp/arch/SKILL.md", "scope": "user", "enabled": True},
        ], "errors": []}]}})
    else:
        send({"id": rid, "error": {"code": -32601, "message": "unknown method " + method}})


def dispatch(raw):
    line = raw.decode("utf-8", "replace").strip()
    if not line:
        return
    try:
        msg = json.loads(line)
    except ValueError:
        return
    handle(msg)


def main():
    fd = sys.stdin.fileno()
    buf = b""
    eof = False
    while True:
        pump()
        if eof and not active_turns and not pending_interrupts:
            break
        nl = buf.find(b"\n")
        if nl >= 0:
            raw, buf = buf[:nl], buf[nl + 1:]
            dispatch(raw)
            continue
        due = next_due()
        timeout = None if due is None else max(0.0, min(0.05, due - time.monotonic()))
        try:
            r, _, _ = select.select([fd], [], [], timeout)
        except InterruptedError:
            continue
        if not r:
            continue
        chunk = os.read(fd, 65536)
        if not chunk:
            eof = True
            continue
        buf += chunk


if __name__ == "__main__":
    main()
