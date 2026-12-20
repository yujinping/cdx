//! Actor-level tests against a scripted in-memory app-server.

use cdx_contract::*;
use cdx_core::transport::{memory_pair, MemoryBus, TransportPair};
use cdx_core::{Config, Core};
use serde_json::{Value, json};
use std::fs;
use std::path::Path;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use tempfile::TempDir;

struct Harness {
    core: Arc<Core>,
    buses: Arc<Mutex<Vec<Arc<MemoryBus>>>>,
    _dir: TempDir,
}

impl Harness {
    fn start(workspace: Option<&str>) -> Self {
        let dir = tempfile::tempdir().unwrap();
        if let Some(ws) = workspace {
            fs::write(
                dir.path().join("workspaces.json"),
                json!({
                    "version": 2,
                    "workspaces": [{"path": ws, "addedAt": 1}],
                    "hidden": []
                })
                .to_string(),
            )
            .unwrap();
        }
        let buses: Arc<Mutex<Vec<Arc<MemoryBus>>>> = Arc::new(Mutex::new(Vec::new()));
        let slot = buses.clone();
        let factory = Arc::new(move || {
            let (bus, reader, writer) = memory_pair();
            slot.lock().unwrap().push(bus);
            Ok(TransportPair {
                reader: Box::new(reader),
                writer: Box::new(writer),
            })
        });
        let core = Core::spawn(Config {
            state_dir: Some(dir.path().to_path_buf()),
            home: Some(dir.path().to_path_buf()),
            transport_connector: Some(factory),
            backoff_base: Duration::from_millis(20),
            backoff_max: Duration::from_millis(100),
            request_timeout: Duration::from_secs(2),
            ..Config::default()
        })
        .unwrap();
        Self { core, buses, _dir: dir }
    }

    fn state_dir(&self) -> &Path {
        self._dir.path()
    }

    fn bus(&self) -> Arc<MemoryBus> {
        let deadline = Instant::now() + Duration::from_secs(2);
        loop {
            if let Some(bus) = self.buses.lock().unwrap().last().cloned() {
                return bus;
            }
            assert!(Instant::now() < deadline, "connector was not invoked");
            std::thread::sleep(Duration::from_millis(5));
        }
    }

    fn bus_count(&self) -> usize {
        self.buses.lock().unwrap().len()
    }

    fn request(&self, timeout_ms: u64) -> Option<Value> {
        let bus = self.bus();
        let line = bus.recv_sent(Duration::from_millis(timeout_ms))?;
        Some(serde_json::from_str(&line).unwrap())
    }

    fn respond(&self, req: &Value, result: Value) {
        self.bus().push_incoming(
            &json!({"jsonrpc":"2.0","id":req["id"],"result":result}).to_string(),
        );
    }

    fn handshake(&self) {
        let init = self.request(1000).expect("initialize request");
        assert_eq!(init["method"], "initialize");
        self.respond(&init, json!({}));
    }

    fn drain_until(&self, needle: &str) -> Vec<Event> {
        let deadline = Instant::now() + Duration::from_secs(2);
        let mut out = Vec::new();
        loop {
            out.extend(self.core.drain());
            if out.iter().any(|e| format!("{e:?}").contains(needle)) {
                return out;
            }
            assert!(Instant::now() < deadline, "timed out waiting for {needle}; got {out:?}");
            std::thread::sleep(Duration::from_millis(5));
        }
    }

    fn drain_for(&self, window: Duration) -> Vec<Event> {
        let deadline = Instant::now() + window;
        let mut out = Vec::new();
        loop {
            out.extend(self.core.drain());
            if Instant::now() >= deadline {
                return out;
            }
            std::thread::sleep(Duration::from_millis(5));
        }
    }

    /// Bootstrap + initialize + empty thread list -> Ready.
    fn bootstrap_ready(&self, threads: Value) {
        self.core.send(Command::Bootstrap);
        self.handshake();
        let list = self.request(1000).expect("thread/list request");
        assert_eq!(list["method"], "thread/list");
        self.respond(&list, json!({"data": threads, "nextCursor": null}));
        let _ = self.drain_until("Ready");
    }

    /// Open thread `id` (resume + one empty turns page), assuming cwd `ws`.
    fn open_thread(&self, id: &str, ws: &str, title: &str) -> Vec<Event> {
        self.core.send(Command::ThreadOpen { id: id.into() });
        let resume = self.request(1000).expect("thread/resume");
        assert_eq!(resume["method"], "thread/resume");
        self.respond(&resume, json!({"thread": summary(id, ws, title)}));
        let turns = self.request(1000).expect("thread/turns/list");
        assert_eq!(turns["method"], "thread/turns/list");
        self.respond(&turns, json!({"data": [], "nextCursor": null}));
        self.drain_until("ThreadChanged")
    }
}

fn summary(id: &str, ws: &str, title: &str) -> Value {
    json!({
        "id": id,
        "cwd": ws,
        "name": title,
        "updatedAt": 1_700_000_000,
        "status": {"type": "idle"},
        "gitInfo": {"branch": "master"}
    })
}

#[test]
fn bootstrap_loads_workspaces_and_thread_summaries() {
    let ws = std::env::temp_dir().to_string_lossy().to_string();
    let h = Harness::start(Some(&ws));
    h.core.send(Command::Bootstrap);
    h.handshake();
    let list = h.request(1000).expect("thread/list request");
    assert_eq!(list["method"], "thread/list");
    h.respond(&list, json!({"data": [summary("th-1", &ws, "已有会话")], "nextCursor": null}));
    let events = h.drain_until("Ready");
    let snapshot = events
        .iter()
        .find_map(|e| match e {
            Event::Ready(snapshot) => Some(snapshot),
            _ => None,
        })
        .unwrap();
    assert_eq!(snapshot.connection, ConnectionState::Connected);
    assert_eq!(snapshot.workspaces.len(), 1);
    assert_eq!(snapshot.workspaces[0].thread_count, 1);
    assert_eq!(snapshot.threads[0].title, "已有会话");
}

#[test]
fn thread_open_streams_items_and_turn_completion() {
    let ws = std::env::temp_dir().to_string_lossy().to_string();
    let h = Harness::start(Some(&ws));
    h.core.send(Command::Bootstrap);
    h.handshake();
    let list = h.request(1000).unwrap();
    h.respond(&list, json!({"data": [summary("th-1", &ws, "会话")], "nextCursor": null}));
    let _ = h.drain_until("Ready");

    h.core.send(Command::ThreadOpen { id: "th-1".into() });
    let resume = h.request(1000).unwrap();
    assert_eq!(resume["method"], "thread/resume");
    h.respond(&resume, json!({"thread": summary("th-1", &ws, "会话"), "model": "gpt-5", "approvalPolicy": "on-request"}));
    let turns = h.request(1000).unwrap();
    assert_eq!(turns["method"], "thread/turns/list");
    h.respond(&turns, json!({"data": [], "nextCursor": null}));
    let _ = h.drain_until("ThreadChanged");

    h.bus().push_incoming(
        &json!({"jsonrpc":"2.0","method":"turn/started","params":{"threadId":"th-1","turn":{"id":"turn-1","status":"inProgress","items":[]}}}).to_string(),
    );
    let _ = h.drain_until("TurnStarted");
    h.bus().push_incoming(
        &json!({"jsonrpc":"2.0","method":"item/agentMessage/delta","params":{"threadId":"th-1","turnId":"turn-1","itemId":"item-1","delta":"你"}}).to_string(),
    );
    let delta_events = h.drain_until("ItemDelta");
    assert!(delta_events.iter().any(|e| matches!(e, Event::ItemUpserted { item_id, .. } if item_id.as_str() == "item-1")));
    h.bus().push_incoming(
        &json!({"jsonrpc":"2.0","method":"turn/completed","params":{"threadId":"th-1","turn":{"id":"turn-1","status":"completed","items":[{"type":"agentMessage","id":"item-1","text":"你好"}]}}}).to_string(),
    );
    let done = h.drain_until("TurnEnded");
    assert!(done.iter().any(|e| matches!(e, Event::TurnEnded { status: TurnStatus::Completed, .. })));
}

#[test]
fn queued_message_starts_after_current_turn_completes() {
    let ws = std::env::temp_dir().to_string_lossy().to_string();
    let h = Harness::start(Some(&ws));
    h.core.send(Command::Bootstrap);
    h.handshake();
    let list = h.request(1000).unwrap();
    h.respond(&list, json!({"data": [summary("th-1", &ws, "会话")], "nextCursor": null}));
    let _ = h.drain_until("Ready");
    h.core.send(Command::ThreadOpen { id: "th-1".into() });
    let resume = h.request(1000).unwrap();
    h.respond(&resume, json!({"thread": summary("th-1", &ws, "会话")}));
    let turns = h.request(1000).unwrap();
    h.respond(&turns, json!({"data": [], "nextCursor": null}));
    let _ = h.drain_until("ThreadChanged");

    h.core.send(Command::SendMessage { thread_id: "th-1".into(), text: "一".into(), images: vec![] });
    let first = h.request(1000).expect("first turn/start");
    assert_eq!(first["method"], "turn/start");
    h.respond(&first, json!({"turn": {"id": "turn-1", "status": "inProgress", "items": []}}));
    h.core.send(Command::SendMessage { thread_id: "th-1".into(), text: "二".into(), images: vec![] });
    assert!(h.request(150).is_none(), "second message must wait for first turn");
    h.bus().push_incoming(
        &json!({"jsonrpc":"2.0","method":"turn/completed","params":{"threadId":"th-1","turn":{"id":"turn-1","status":"completed","items":[]}}}).to_string(),
    );
    let second = h.request(1000).expect("second turn/start after completion");
    assert_eq!(second["method"], "turn/start");
    assert_eq!(second["params"]["threadId"], "th-1");
}

#[test]
fn approval_request_roundtrips_original_json_id() {
    let h = Harness::start(None);
    h.core.send(Command::Bootstrap);
    h.handshake();
    let list = h.request(1000).unwrap();
    h.respond(&list, json!({"data": [], "nextCursor": null}));
    let _ = h.drain_until("Ready");
    h.bus().push_incoming(
        &json!({"jsonrpc":"2.0","id":77,"method":"item/commandExecution/requestApproval","params":{"threadId":"th-1","turnId":"turn-1","itemId":"i1","command":"cargo test","reason":"需要运行测试"}}).to_string(),
    );
    let events = h.drain_until("ApprovalRequested");
    let request_id = events
        .iter()
        .find_map(|e| match e {
            Event::ApprovalRequested { request_id, .. } => Some(request_id.clone()),
            _ => None,
        })
        .unwrap();
    h.core.send(Command::RespondApproval { request_id: request_id.clone(), decision: ApprovalDecision::AllowAlways });
    let response = h.request(1000).expect("approval response");
    assert_eq!(response["id"], 77);
    assert_eq!(response["result"]["decision"], "acceptForSession");
    let after = h.drain_until("RequestResolved");
    assert!(after.iter().any(|e| matches!(e, Event::RequestResolved { request_id: r } if r == &request_id)));
}

fn turn_json(id: &str, text: &str) -> Value {
    json!({
        "id": id,
        "status": "completed",
        "items": [{"type": "agentMessage", "id": format!("item-{id}"), "text": text}]
    })
}

fn workspace_fixture() -> (TempDir, String) {
    let dir = tempfile::tempdir().unwrap();
    let project = dir.path().join("project");
    fs::create_dir_all(&project).unwrap();
    let ws = fs::canonicalize(&project).unwrap().to_string_lossy().to_string();
    (dir, ws)
}

#[test]
fn workspace_commands_add_rename_pin_and_remove() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(None);
    h.bootstrap_ready(json!([]));

    h.core.send(Command::WorkspaceAdd { path: ws.clone() });
    let refresh = h.request(1000).expect("thread/list refresh for added workspace");
    assert_eq!(refresh["method"], "thread/list");
    assert_eq!(refresh["params"]["cwd"], ws);
    h.respond(&refresh, json!({"data": [], "nextCursor": null}));
    let events = h.drain_until("WorkspacesChanged");
    assert!(events.iter().any(|e| matches!(e, Event::WorkspacesChanged { workspaces }
        if workspaces.iter().any(|w| w.path == ws && w.name == "project"))));
    let saved: Value =
        serde_json::from_str(&fs::read_to_string(h.state_dir().join("workspaces.json")).unwrap()).unwrap();
    assert_eq!(saved["workspaces"][0]["path"], ws);

    // non-existent directory is rejected
    h.core.send(Command::WorkspaceAdd { path: "/definitely/not/here-cdx".into() });
    let events = h.drain_until("Error");
    assert!(events.iter().any(|e| matches!(e, Event::Error { message } if message.contains("不存在"))));

    let id = WorkspaceId::new(ws.clone());
    h.core.send(Command::WorkspaceRename { id: id.clone(), name: "我的项目".into() });
    let events = h.drain_until("WorkspacesChanged");
    assert!(events.iter().any(|e| matches!(e, Event::WorkspacesChanged { workspaces }
        if workspaces.iter().any(|w| w.name == "我的项目"))));
    let names: Value =
        serde_json::from_str(&fs::read_to_string(h.state_dir().join("rune-state.json")).unwrap()).unwrap();
    assert_eq!(names["workspaceNames"][ws.as_str()], "我的项目");

    h.core.send(Command::WorkspacePin { id: id.clone(), pinned: true });
    let events = h.drain_until("WorkspacesChanged");
    assert!(events.iter().any(|e| matches!(e, Event::WorkspacesChanged { workspaces }
        if workspaces.iter().any(|w| w.pinned && w.path == ws))));

    h.core.send(Command::WorkspaceRemove { id: id.clone() });
    let events = h.drain_until("WorkspacesChanged");
    assert!(events.iter().any(|e| matches!(e, Event::WorkspacesChanged { workspaces }
        if workspaces.iter().all(|w| w.path != ws))));
    let saved: Value =
        serde_json::from_str(&fs::read_to_string(h.state_dir().join("workspaces.json")).unwrap()).unwrap();
    assert!(saved["hidden"].as_array().unwrap().iter().any(|value| value == &ws));
}

#[test]
fn thread_rename_archive_and_delete() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    h.bootstrap_ready(json!([summary("th-1", &ws, "旧名")]));

    h.core.send(Command::ThreadRename { id: "th-1".into(), title: "新名".into() });
    let req = h.request(1000).expect("thread/name/set");
    assert_eq!(req["method"], "thread/name/set");
    assert_eq!(req["params"]["threadId"], "th-1");
    assert_eq!(req["params"]["name"], "新名");
    h.respond(&req, json!({}));
    let events = h.drain_until("ThreadsChanged");
    assert!(events.iter().any(|e| matches!(e, Event::ThreadsChanged { threads, .. }
        if threads.iter().any(|t| t.id.as_str() == "th-1" && t.title == "新名"))));

    h.core.send(Command::ThreadArchive { id: "th-1".into() });
    let req = h.request(1000).expect("thread/archive");
    assert_eq!(req["method"], "thread/archive");
    assert_eq!(req["params"]["threadId"], "th-1");
    h.respond(&req, json!({}));
    let events = h.drain_until("ThreadRemoved");
    assert!(events.iter().any(|e| matches!(e, Event::ThreadRemoved { id } if id.as_str() == "th-1")));

    h.core.send(Command::ThreadList {
        workspace_id: Some(WorkspaceId::new(ws.clone())),
        query: String::new(),
    });
    let req = h.request(1000).expect("thread/list");
    h.respond(&req, json!({"data": [summary("th-2", &ws, "待删")], "nextCursor": null}));
    let _ = h.drain_until("ThreadsChanged");

    h.core.send(Command::ThreadDelete { id: "th-2".into() });
    let req = h.request(1000).expect("thread/delete");
    assert_eq!(req["method"], "thread/delete");
    assert_eq!(req["params"]["threadId"], "th-2");
    h.respond(&req, json!({}));
    let events = h.drain_until("ThreadRemoved");
    assert!(events.iter().any(|e| matches!(e, Event::ThreadRemoved { id } if id.as_str() == "th-2")));
}

#[test]
fn thread_create_and_fork() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    h.bootstrap_ready(json!([]));

    h.core.send(Command::ThreadCreate { workspace_id: WorkspaceId::new(ws.clone()) });
    let req = h.request(1000).expect("thread/start");
    assert_eq!(req["method"], "thread/start");
    assert_eq!(req["params"]["cwd"], ws);
    h.respond(
        &req,
        json!({"thread": {"id": "th-new", "cwd": ws, "status": {"type": "idle"}}}),
    );
    let events = h.drain_until("ThreadChanged");
    assert!(events.iter().any(|e| matches!(e, Event::ThreadChanged { thread } if thread.id.as_str() == "th-new")));
    assert!(events.iter().any(|e| matches!(e, Event::ThreadsChanged { threads, .. }
        if threads.iter().any(|t| t.id.as_str() == "th-new"))));

    h.core.send(Command::ThreadFork { id: "th-new".into() });
    let req = h.request(1000).expect("thread/fork");
    assert_eq!(req["method"], "thread/fork");
    assert_eq!(req["params"]["threadId"], "th-new");
    h.respond(
        &req,
        json!({"thread": {"id": "th-fork", "cwd": ws, "name": "分叉", "status": {"type": "idle"}}}),
    );
    let req = h.request(1000).expect("thread/turns/list for fork");
    assert_eq!(req["method"], "thread/turns/list");
    assert_eq!(req["params"]["threadId"], "th-fork");
    h.respond(&req, json!({"data": [], "nextCursor": null}));
    let events = h.drain_until("ThreadChanged");
    assert!(events.iter().any(|e| matches!(e, Event::ThreadChanged { thread } if thread.id.as_str() == "th-fork")));
    assert!(events.iter().any(|e| matches!(e, Event::ThreadsChanged { threads, .. }
        if threads.iter().any(|t| t.id.as_str() == "th-fork"))));
}

#[test]
fn compact_and_interrupt() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    h.bootstrap_ready(json!([summary("th-1", &ws, "会话")]));
    h.open_thread("th-1", &ws, "会话");

    h.core.send(Command::ThreadCompact { id: "th-1".into() });
    let req = h.request(1000).expect("thread/compact/start");
    assert_eq!(req["method"], "thread/compact/start");
    assert_eq!(req["params"]["threadId"], "th-1");
    h.respond(&req, json!({}));

    h.core.send(Command::Interrupt { thread_id: "th-1".into() });
    let events = h.drain_until("Error");
    assert!(events.iter().any(|e| matches!(e, Event::Error { message } if message.contains("没有正在运行"))));

    h.core.send(Command::SendMessage { thread_id: "th-1".into(), text: "hi".into(), images: vec![] });
    let req = h.request(1000).expect("turn/start");
    assert_eq!(req["method"], "turn/start");
    h.respond(&req, json!({"turn": {"id": "turn-9", "status": "inProgress", "items": []}}));
    let _ = h.drain_until("ThreadChanged");

    h.core.send(Command::Interrupt { thread_id: "th-1".into() });
    let req = h.request(1000).expect("turn/interrupt");
    assert_eq!(req["method"], "turn/interrupt");
    assert_eq!(req["params"]["threadId"], "th-1");
    assert_eq!(req["params"]["turnId"], "turn-9");
    h.respond(&req, json!({}));
}

#[test]
fn user_input_requires_answers_command_for_multiple_questions() {
    let h = Harness::start(None);
    h.bootstrap_ready(json!([]));
    h.bus().push_incoming(
        &json!({
            "jsonrpc":"2.0","id":"u-1","method":"item/tool/requestUserInput",
            "params":{"threadId":"th-1","turnId":"turn-1","itemId":"i1","isBlocking":true,
                "questions":[
                    {"id":"q1","header":"H1","question":"选一个"},
                    {"id":"q2","header":"H2","question":"再选"}
                ]}
        })
        .to_string(),
    );
    let events = h.drain_until("UserInputRequested");
    let request_id = events
        .iter()
        .find_map(|event| match event {
            Event::UserInputRequested { request_id, prompt, .. } => {
                assert!(prompt.contains("选一个") && prompt.contains("再选"));
                Some(request_id.clone())
            }
            _ => None,
        })
        .expect("UserInputRequested");

    h.core.send(Command::RespondUserInput { request_id: request_id.clone(), answer: "A".into() });
    let events = h.drain_until("Error");
    assert!(events.iter().any(|e| matches!(e, Event::Error { message } if message.contains("多个问题"))));
    assert!(h.request(120).is_none(), "refused single answer must not write a response");

    h.core.send(Command::RespondUserInputAnswers {
        request_id: request_id.clone(),
        answers: vec![
            UserInputAnswer { id: "q1".into(), answers: vec!["A".into()] },
            UserInputAnswer { id: "q2".into(), answers: vec!["B".into()] },
        ],
        skipped: false,
    });
    let response = h.request(1000).expect("user input response");
    assert_eq!(response["id"], "u-1");
    assert_eq!(response["result"]["answers"]["q1"]["answers"][0], "A");
    assert_eq!(response["result"]["answers"]["q2"]["answers"][0], "B");
    let events = h.drain_until("RequestResolved");
    assert!(events.iter().any(|e| matches!(e, Event::RequestResolved { request_id: r } if r == &request_id)));

    // single-question request accepts RespondUserInput; skipped answers send an empty map
    h.bus().push_incoming(
        &json!({
            "jsonrpc":"2.0","id":42,"method":"item/tool/requestUserInput",
            "params":{"threadId":"th-1","turnId":"turn-1","itemId":"i2","isBlocking":true,
                "questions":[{"id":"q9","header":"H","question":"只有一题"}]}
        })
        .to_string(),
    );
    let events = h.drain_until("UserInputRequested");
    let request_id = events
        .iter()
        .find_map(|event| match event {
            Event::UserInputRequested { request_id, .. } => Some(request_id.clone()),
            _ => None,
        })
        .unwrap();
    h.core.send(Command::RespondUserInput { request_id: request_id.clone(), answer: "好".into() });
    let response = h.request(1000).expect("single question response");
    assert_eq!(response["id"], 42);
    assert_eq!(response["result"]["answers"]["q9"]["answers"][0], "好");

    h.bus().push_incoming(
        &json!({
            "jsonrpc":"2.0","id":43,"method":"item/tool/requestUserInput",
            "params":{"threadId":"th-1","turnId":"turn-1","itemId":"i3","isBlocking":true,
                "questions":[{"id":"q10","header":"H","question":"跳过？"}]}
        })
        .to_string(),
    );
    let events = h.drain_until("UserInputRequested");
    let request_id = events
        .iter()
        .find_map(|event| match event {
            Event::UserInputRequested { request_id, .. } => Some(request_id.clone()),
            _ => None,
        })
        .unwrap();
    h.core.send(Command::RespondUserInputAnswers {
        request_id,
        answers: vec![],
        skipped: true,
    });
    let response = h.request(1000).expect("skip response");
    assert_eq!(response["id"], 43);
    assert_eq!(response["result"]["answers"], json!({}));
}

#[test]
fn notifications_update_thread_summaries_and_status() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    h.bootstrap_ready(json!([]));

    h.bus().push_incoming(
        &json!({"jsonrpc":"2.0","method":"thread/started","params":{"thread": summary("th-9", &ws, "新会话")}})
            .to_string(),
    );
    let events = h.drain_until("ThreadsChanged");
    assert!(events.iter().any(|e| matches!(e, Event::ThreadsChanged { threads, .. }
        if threads.iter().any(|t| t.id.as_str() == "th-9"))));

    h.bus().push_incoming(
        &json!({"jsonrpc":"2.0","method":"thread/name/updated","params":{"threadId":"th-9","threadName":"改名了"}})
            .to_string(),
    );
    let events = h.drain_until("ThreadsChanged");
    assert!(events.iter().any(|e| matches!(e, Event::ThreadsChanged { threads, .. }
        if threads.iter().any(|t| t.id.as_str() == "th-9" && t.title == "改名了"))));

    h.bus().push_incoming(
        &json!({"jsonrpc":"2.0","method":"thread/readState/changed","params":{"threadId":"th-9","readState":{"firstUnread":"item-1"}}})
            .to_string(),
    );
    let events = h.drain_until("ThreadsChanged");
    assert!(events.iter().any(|e| matches!(e, Event::ThreadsChanged { threads, .. }
        if threads.iter().any(|t| t.id.as_str() == "th-9" && t.unread))));

    h.bus().push_incoming(
        &json!({"jsonrpc":"2.0","method":"thread/status/changed","params":{"threadId":"th-9","status":{"type":"active","activeFlags":[]}}})
            .to_string(),
    );
    let events = h.drain_until("ThreadStatusChanged");
    assert!(events.iter().any(|e| matches!(e, Event::ThreadStatusChanged { status: ThreadStatus::Running, .. })));

    h.bus().push_incoming(
        &json!({"jsonrpc":"2.0","method":"thread/status/changed","params":{"threadId":"th-9","status":{"type":"active","activeFlags":["waitingOnApproval"]}}})
            .to_string(),
    );
    let events = h.drain_until("ThreadStatusChanged");
    assert!(events.iter().any(|e| matches!(e, Event::ThreadStatusChanged { status: ThreadStatus::WaitingApproval, .. })));
}

#[test]
fn list_files_and_read_file_events() {
    let dir = tempfile::tempdir().unwrap();
    let project = dir.path().join("project");
    fs::create_dir_all(project.join("src")).unwrap();
    fs::write(project.join("hello.txt"), "你好").unwrap();
    let ws = fs::canonicalize(&project).unwrap().to_string_lossy().to_string();
    let h = Harness::start(Some(&ws));
    h.bootstrap_ready(json!([]));

    h.core.send(Command::ListFiles { root: ws.clone(), dir: String::new() });
    let events = h.drain_until("FilesChanged");
    let root = events
        .iter()
        .find_map(|event| match event {
            Event::FilesChanged { workspace_id, root } if workspace_id.as_str() == ws => Some(root.clone()),
            _ => None,
        })
        .expect("FilesChanged");
    assert!(root.children.iter().any(|child| child.name == "hello.txt" && !child.is_dir));
    assert!(root.children.iter().any(|child| child.name == "src" && child.is_dir));

    h.core.send(Command::ReadFile { path: format!("{ws}/hello.txt") });
    let events = h.drain_until("FileRead");
    assert!(events.iter().any(|e| matches!(e, Event::FileRead { content: Some(content), binary: false, .. } if content == "你好")));

    h.core.send(Command::ReadFile { path: "/etc/hosts".into() });
    let events = h.drain_until("Error");
    assert!(events.iter().any(|e| matches!(e, Event::Error { message } if message.contains("工作区"))));

    h.core.send(Command::GitStatus { workspace_id: WorkspaceId::new(ws.clone()) });
    let events = h.drain_until("GitStatusLoaded");
    assert!(events.iter().any(|e| matches!(e, Event::GitStatusLoaded { status: None, .. })));

    h.core.send(Command::GitDiff { workspace_id: WorkspaceId::new(ws.clone()), path: "hello.txt".into() });
    let events = h.drain_until("Error");
    assert!(events.iter().any(|e| matches!(e, Event::Error { message } if message.contains("Git"))));
}

#[test]
fn open_generation_discards_stale_thread_open() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    h.bootstrap_ready(json!([summary("th-1", &ws, "旧"), summary("th-2", &ws, "新")]));

    h.core.send(Command::ThreadOpen { id: "th-1".into() });
    let stale_resume = h.request(1000).expect("resume th-1");
    assert_eq!(stale_resume["method"], "thread/resume");
    h.core.send(Command::ThreadOpen { id: "th-2".into() });
    let fresh_resume = h.request(1000).expect("resume th-2");
    assert_eq!(fresh_resume["method"], "thread/resume");

    h.respond(&stale_resume, json!({"thread": summary("th-1", &ws, "旧")}));
    let stale_turns = h.request(1000).expect("turns/list th-1");
    assert_eq!(stale_turns["method"], "thread/turns/list");
    assert_eq!(stale_turns["params"]["threadId"], "th-1");
    h.respond(&stale_turns, json!({"data": [], "nextCursor": null}));
    let early = h.drain_for(Duration::from_millis(100));
    assert!(
        !early.iter().any(|e| matches!(e, Event::ThreadChanged { thread } if thread.id.as_str() == "th-1")),
        "stale ThreadOpen leaked: {early:?}"
    );

    h.respond(&fresh_resume, json!({"thread": summary("th-2", &ws, "新")}));
    let fresh_turns = h.request(1000).expect("turns/list th-2");
    assert_eq!(fresh_turns["params"]["threadId"], "th-2");
    h.respond(&fresh_turns, json!({"data": [], "nextCursor": null}));
    let events = h.drain_until("ThreadChanged");
    assert!(events.iter().any(|e| matches!(e, Event::ThreadChanged { thread } if thread.id.as_str() == "th-2")));
}

#[test]
fn load_earlier_prepends_older_turns() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    h.bootstrap_ready(json!([summary("th-1", &ws, "会话")]));

    h.core.send(Command::ThreadOpen { id: "th-1".into() });
    let resume = h.request(1000).unwrap();
    h.respond(&resume, json!({"thread": summary("th-1", &ws, "会话")}));
    let turns = h.request(1000).unwrap();
    h.respond(&turns, json!({"data": [turn_json("turn-2", "新")], "nextCursor": "cursor-1"}));
    let events = h.drain_until("ThreadChanged");
    let thread = events
        .iter()
        .find_map(|event| match event {
            Event::ThreadChanged { thread } => Some(thread.clone()),
            _ => None,
        })
        .unwrap();
    assert_eq!(thread.turns.len(), 1);
    assert_eq!(thread.turns[0].id.as_str(), "turn-2");

    h.core.send(Command::ThreadLoadEarlier { id: "th-1".into(), count: 20 });
    let req = h.request(1000).expect("thread/turns/list for earlier");
    assert_eq!(req["method"], "thread/turns/list");
    assert_eq!(req["params"]["cursor"], "cursor-1");
    assert_eq!(req["params"]["limit"], 20);
    h.respond(&req, json!({"data": [turn_json("turn-1", "旧")], "nextCursor": null}));
    let events = h.drain_until("ThreadChanged");
    let thread = events
        .iter()
        .find_map(|event| match event {
            Event::ThreadChanged { thread } if thread.id.as_str() == "th-1" => Some(thread.clone()),
            _ => None,
        })
        .unwrap();
    assert_eq!(thread.turns.len(), 2);
    assert_eq!(thread.turns[0].id.as_str(), "turn-1");
    assert_eq!(thread.turns[1].id.as_str(), "turn-2");
}

#[test]
fn model_and_permission_settings_apply_to_next_turn_start() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    h.bootstrap_ready(json!([summary("th-1", &ws, "会话")]));
    h.open_thread("th-1", &ws, "会话");

    h.core.send(Command::SetModel { thread_id: "th-1".into(), model: "gpt-5-codex".into() });
    h.core.send(Command::SetPermissionMode { thread_id: "th-1".into(), mode: PermissionMode::FullAccess });
    h.core.send(Command::SendMessage { thread_id: "th-1".into(), text: "hi".into(), images: vec![] });
    let req = h.request(1000).expect("turn/start");
    assert_eq!(req["method"], "turn/start");
    assert_eq!(req["params"]["model"], "gpt-5-codex");
    assert_eq!(req["params"]["approvalPolicy"], "never");
    assert_eq!(req["params"]["sandboxPolicy"]["type"], "dangerFullAccess");
    assert_eq!(req["params"]["input"][0]["text"], "hi");
    assert_eq!(req["params"]["threadId"], "th-1");

    h.core.send(Command::SetModel { thread_id: "th-1".into(), model: "   ".into() });
    let events = h.drain_until("Error");
    assert!(events.iter().any(|e| matches!(e, Event::Error { message } if message.contains("模型"))));
}

#[test]
fn thread_list_with_workspace_and_search() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    h.bootstrap_ready(json!([]));

    h.core.send(Command::ThreadList {
        workspace_id: Some(WorkspaceId::new(ws.clone())),
        query: "修复".into(),
    });
    let req = h.request(1000).expect("thread/list");
    assert_eq!(req["method"], "thread/list");
    assert_eq!(req["params"]["cwd"], ws);
    assert_eq!(req["params"]["searchTerm"], "修复");
    h.respond(&req, json!({"data": [summary("th-1", &ws, "修复登录")], "nextCursor": null}));
    let events = h.drain_until("ThreadsChanged");
    assert!(events.iter().any(|e| matches!(e, Event::ThreadsChanged { workspace_id: Some(id), threads }
        if id.as_str() == ws && threads.iter().any(|t| t.id.as_str() == "th-1"))));

    h.core.send(Command::SearchThreads { query: "登录".into() });
    let req = h.request(1000).expect("thread/list search");
    assert_eq!(req["method"], "thread/list");
    assert_eq!(req["params"]["searchTerm"], "登录");
    h.respond(&req, json!({"data": [summary("th-2", &ws, "登录")], "nextCursor": null}));
    let events = h.drain_until("ThreadsChanged");
    assert!(events.iter().any(|e| matches!(e, Event::ThreadsChanged { workspace_id: None, threads }
        if threads.iter().any(|t| t.id.as_str() == "th-2"))));
}

#[test]
fn reconnect_refreshes_threads_and_reopens_active_thread() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    h.bootstrap_ready(json!([summary("th-1", &ws, "会话")]));
    h.open_thread("th-1", &ws, "会话");
    assert_eq!(h.bus_count(), 1);

    h.bus().close_incoming();
    let events = h.drain_until("ConnectionState");
    assert!(events.iter().any(|e| matches!(e, Event::ConnectionState { state: ConnectionState::Disconnected })));

    let deadline = Instant::now() + Duration::from_secs(2);
    while h.bus_count() < 2 {
        assert!(Instant::now() < deadline, "no reconnect attempted");
        std::thread::sleep(Duration::from_millis(10));
    }
    h.handshake();
    let events = h.drain_until("ConnectionState");
    assert!(events.iter().any(|e| matches!(e, Event::ConnectionState { state: ConnectionState::Connected })));

    let list = h.request(1000).expect("thread/list after reconnect");
    assert_eq!(list["method"], "thread/list");
    h.respond(&list, json!({"data": [summary("th-1", &ws, "会话")], "nextCursor": null}));
    let _ = h.drain_until("ThreadsChanged");

    let resume = h.request(1000).expect("thread/resume after reconnect");
    assert_eq!(resume["method"], "thread/resume");
    assert_eq!(resume["params"]["threadId"], "th-1");
    h.respond(&resume, json!({"thread": summary("th-1", &ws, "会话")}));
    let turns = h.request(1000).expect("thread/turns/list after reconnect");
    assert_eq!(turns["method"], "thread/turns/list");
    h.respond(&turns, json!({"data": [], "nextCursor": null}));
    let _ = h.drain_until("ThreadChanged");
}

#[test]
fn shutdown_disconnects_and_stops_reconnect() {
    let h = Harness::start(None);
    h.bootstrap_ready(json!([]));
    h.core.send(Command::Shutdown);
    h.core.send(Command::Shutdown);
    let events = h.drain_for(Duration::from_millis(120));
    assert!(events.iter().any(|e| matches!(e, Event::ConnectionState { state: ConnectionState::Disconnected })));

    std::thread::sleep(Duration::from_millis(150));
    assert_eq!(h.bus_count(), 1, "shutdown must not reconnect");
}
