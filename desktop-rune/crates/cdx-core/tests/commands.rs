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

    fn respond_error(&self, req: &Value, message: &str) {
        self.bus().push_incoming(
            &json!({"jsonrpc":"2.0","id":req["id"],"error":{"code":-32000,"message":message}})
                .to_string(),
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

    h.core.send(Command::WorkspaceAdd { path: ws.clone(), action_id: "ui-add".into() });
    let events = h.drain_until("WorkspaceAdded");
    assert!(events.iter().any(|e| matches!(e, Event::WorkspaceAdded { action_id, workspace }
        if action_id.as_str() == "ui-add" && workspace.path == ws)));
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
    h.core.send(Command::WorkspaceAdd { path: "/definitely/not/here-cdx".into(), action_id: "ui-add-bad".into() });
    let events = h.drain_until("Error");
    assert!(events.iter().any(|e| matches!(e, Event::Error { action_id: Some(action_id), message }
        if action_id.as_str() == "ui-add-bad" && message.contains("不存在"))));

    // Re-adding an existing path is still a successful, correlated operation.
    h.core.send(Command::WorkspaceAdd { path: ws.clone(), action_id: "ui-add-duplicate".into() });
    let events = h.drain_until("WorkspaceAdded");
    assert!(events.iter().any(|e| matches!(e, Event::WorkspaceAdded { action_id, workspace }
        if action_id.as_str() == "ui-add-duplicate" && workspace.path == ws)));
    let refresh = h.request(1000).expect("duplicate add still refreshes threads");
    h.respond(&refresh, json!({"data": [], "nextCursor": null}));
    let _ = h.drain_for(Duration::from_millis(20));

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

    h.core.send(Command::ThreadCreate { workspace_id: WorkspaceId::new(ws.clone()), action_id: "ui-create".into() });
    let req = h.request(1000).expect("thread/start");
    assert_eq!(req["method"], "thread/start");
    assert_eq!(req["params"]["cwd"], ws);
    h.respond(
        &req,
        json!({"thread": {"id": "th-new", "cwd": ws, "status": {"type": "idle"}}}),
    );
    let events = h.drain_until("ThreadChanged");
    assert!(events.iter().any(|e| matches!(e, Event::ThreadChanged { thread } if thread.id.as_str() == "th-new")));
    assert!(events.iter().any(|e| matches!(e, Event::ThreadCreated { action_id, thread }
        if action_id.as_str() == "ui-create" && thread.id.as_str() == "th-new")));
    assert!(events.iter().any(|e| matches!(e, Event::ThreadsChanged { threads, .. }
        if threads.iter().any(|t| t.id.as_str() == "th-new"))));

    h.core.send(Command::ThreadFork { id: "th-new".into(), action_id: "ui-fork".into() });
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
    assert!(events.iter().any(|e| matches!(e, Event::ThreadCreated { action_id, thread }
        if action_id.as_str() == "ui-fork" && thread.id.as_str() == "th-fork")));
    assert!(events.iter().any(|e| matches!(e, Event::ThreadsChanged { threads, .. }
        if threads.iter().any(|t| t.id.as_str() == "th-fork"))));
}

#[test]
fn failed_create_and_fork_keep_their_action_ids() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    h.bootstrap_ready(json!([]));

    h.core.send(Command::ThreadCreate {
        workspace_id: WorkspaceId::new(ws.clone()),
        action_id: "ui-create-failed".into(),
    });
    let create = h.request(1000).expect("thread/start");
    assert_eq!(create["method"], "thread/start");
    h.respond_error(&create, "create rejected");
    let events = h.drain_until("Error");
    assert!(events.iter().any(|event| matches!(
        event,
        Event::Error { action_id: Some(action_id), message }
            if action_id.as_str() == "ui-create-failed" && message.contains("create rejected")
    )));

    h.core.send(Command::ThreadFork {
        id: "th-source".into(),
        action_id: "ui-fork-failed".into(),
    });
    let fork = h.request(1000).expect("thread/fork");
    assert_eq!(fork["method"], "thread/fork");
    h.respond_error(&fork, "fork rejected");
    let events = h.drain_until("Error");
    assert!(events.iter().any(|event| matches!(
        event,
        Event::Error { action_id: Some(action_id), message }
            if action_id.as_str() == "ui-fork-failed" && message.contains("fork rejected")
    )));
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
    assert!(events.iter().any(|e| matches!(e, Event::Error { message, .. } if message.contains("没有正在运行"))));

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
    assert!(events.iter().any(|e| matches!(e, Event::Error { message, .. } if message.contains("多个问题"))));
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

    h.core.send(Command::ReadFile { path: format!("{ws}/hello.txt"), action_id: "ui-read".into() });
    let events = h.drain_until("FileRead");
    assert!(events.iter().any(|e| matches!(
        e,
        Event::FileRead { action_id, content: Some(content), binary: false, .. }
            if action_id.as_str() == "ui-read" && content == "你好"
    )));

    h.core.send(Command::ReadFile { path: "/etc/hosts".into(), action_id: "ui-read-bad".into() });
    let events = h.drain_until("Error");
    assert!(events.iter().any(|e| matches!(e, Event::Error { action_id: Some(action_id), message }
        if action_id.as_str() == "ui-read-bad" && message.contains("工作区"))));

    h.core.send(Command::GitStatus { workspace_id: WorkspaceId::new(ws.clone()) });
    let events = h.drain_until("GitStatusLoaded");
    assert!(events.iter().any(|e| matches!(e, Event::GitStatusLoaded { status: None, .. })));

    h.core.send(Command::GitDiff { workspace_id: WorkspaceId::new(ws.clone()), path: "hello.txt".into(), action_id: "ui-diff".into() });
    let events = h.drain_until("Error");
    assert!(events.iter().any(|e| matches!(e, Event::Error { action_id: Some(action_id), message }
        if action_id.as_str() == "ui-diff" && message.contains("Git"))));

    // A worker-side read failure keeps the same ActionId instead of becoming a generic error.
    h.core.send(Command::ReadFile { path: format!("{ws}/missing.txt"), action_id: "ui-read-missing".into() });
    let events = h.drain_until("Error");
    assert!(events.iter().any(|e| matches!(e, Event::Error { action_id: Some(action_id), .. }
        if action_id.as_str() == "ui-read-missing")));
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
fn a_late_fork_stays_in_the_list_without_stealing_focus_from_a_newer_open() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    h.bootstrap_ready(json!([summary("th-1", &ws, "源"), summary("th-2", &ws, "新打开")]));

    h.core.send(Command::ThreadFork { id: "th-1".into(), action_id: "ui-fork".into() });
    let fork = h.request(1000).expect("thread/fork");
    assert_eq!(fork["method"], "thread/fork");

    // A newer explicit open wins while the fork is still in flight.
    h.core.send(Command::ThreadOpen { id: "th-2".into() });
    let resume = h.request(1000).expect("resume th-2");
    assert_eq!(resume["method"], "thread/resume");
    h.respond(&resume, json!({"thread": summary("th-2", &ws, "新打开")}));
    let turns = h.request(1000).expect("turns/list th-2");
    assert_eq!(turns["params"]["threadId"], "th-2");
    h.respond(&turns, json!({"data": [], "nextCursor": null}));
    let opened = h.drain_until("ThreadChanged");
    assert!(opened.iter().any(|event| matches!(
        event,
        Event::ThreadChanged { thread } if thread.id.as_str() == "th-2"
    )));

    // The older fork may still finish and be listed, but it cannot switch the active thread.
    h.respond(
        &fork,
        json!({"thread": {"id": "th-late-fork", "cwd": ws, "name": "迟到分叉", "status": {"type": "idle"}}}),
    );
    let fork_turns = h.request(1000).expect("turns/list th-late-fork");
    assert_eq!(fork_turns["params"]["threadId"], "th-late-fork");
    h.respond(&fork_turns, json!({"data": [], "nextCursor": null}));
    let events = h.drain_until("ThreadCreated");
    assert!(events.iter().any(|event| matches!(
        event,
        Event::ThreadCreated { action_id, thread }
            if action_id.as_str() == "ui-fork" && thread.id.as_str() == "th-late-fork"
    )));
    assert!(events.iter().any(|event| matches!(
        event,
        Event::ThreadsChanged { threads, .. }
            if threads.iter().any(|thread| thread.id.as_str() == "th-late-fork")
    )));
    assert!(
        !events.iter().any(|event| matches!(
            event,
            Event::ThreadChanged { thread } if thread.id.as_str() == "th-late-fork"
        )),
        "the stale fork must not request a transcript switch: {events:?}"
    );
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
    assert!(events.iter().any(|e| matches!(e, Event::Error { message, .. } if message.contains("模型"))));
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

// ---------------------------------------------------------------------------
// Workspace tree / pagination parity (spec 2026-12-20-rune-workspace-tree-go-parity)
// ---------------------------------------------------------------------------

fn make_workspace_dirs(count: usize) -> (TempDir, Vec<String>) {
    let dir = tempfile::tempdir().unwrap();
    let mut paths = Vec::new();
    for index in 0..count {
        let path = dir.path().join(format!("proj-{index}"));
        fs::create_dir_all(&path).unwrap();
        paths.push(fs::canonicalize(&path).unwrap().to_string_lossy().to_string());
    }
    (dir, paths)
}

#[test]
fn bootstrap_fetches_one_page_and_reports_the_next_cursor() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    h.core.send(Command::Bootstrap);
    h.handshake();
    let list = h.request(1000).expect("thread/list");
    assert_eq!(list["method"], "thread/list");
    assert_eq!(list["params"]["limit"], 50);
    assert_eq!(list["params"]["archived"], false);
    assert_eq!(list["params"]["cursor"], Value::Null);
    assert_eq!(list["params"]["searchTerm"], Value::Null);
    h.respond(
        &list,
        json!({"data": [summary("th-1", &ws, "第一页")], "nextCursor": "cur-2"}),
    );
    assert!(
        h.request(200).is_none(),
        "bootstrap must not pre-fetch more pages (spec 3.7)"
    );
    let events = h.drain_until("Ready");
    let snapshot = events
        .iter()
        .find_map(|event| match event {
            Event::Ready(snapshot) => Some(snapshot),
            _ => None,
        })
        .unwrap();
    assert_eq!(snapshot.next_cursor.as_deref(), Some("cur-2"));
    assert_eq!(snapshot.pinned_max, 3);
    assert_eq!(snapshot.attention_read_limit, 3);
}

#[test]
fn thread_list_page_carries_query_archived_and_cursor() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    h.bootstrap_ready(json!([]));

    h.core.send(Command::ThreadListPage {
        workspace_id: None,
        query: "  登录  ".into(),
        archived: true,
        cursor: Some("cur-1".into()),
        append: true,
        action_id: "ui-page".into(),
    });
    let req = h.request(1000).expect("thread/list page");
    assert_eq!(req["method"], "thread/list");
    assert_eq!(req["params"]["limit"], 50);
    assert_eq!(req["params"]["searchTerm"], "登录");
    assert_eq!(req["params"]["archived"], true);
    assert_eq!(req["params"]["cursor"], "cur-1");
    h.respond(
        &req,
        json!({"data": [summary("th-2", &ws, "登录会话")], "nextCursor": "cur-2"}),
    );
    let events = h.drain_until("ThreadsPage");
    assert!(events.iter().any(|event| matches!(
        event,
        Event::ThreadsPage {
            action_id,
            replace: false,
            archived: true,
            cursor,
            next_cursor,
            threads,
            ..
        } if action_id.as_str() == "ui-page"
            && cursor.as_deref() == Some("cur-1")
            && next_cursor.as_deref() == Some("cur-2")
            && threads.iter().any(|thread| thread.id.as_str() == "th-2")
    )));
}

#[test]
fn reset_page_keeps_the_current_thread_and_running_threads() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    h.bootstrap_ready(json!([
        summary("th-1", &ws, "当前"),
        summary("th-run", &ws, "运行中"),
        summary("th-old", &ws, "旧会话")
    ]));
    h.open_thread("th-1", &ws, "当前");
    h.core.send(Command::SendMessage {
        thread_id: "th-run".into(),
        text: "后台任务".into(),
        images: vec![],
    });
    let turn_start = h.request(1000).expect("turn/start");
    assert_eq!(turn_start["method"], "turn/start");
    h.respond(&turn_start, json!({"turn": {"id": "turn-run"}}));
    let _ = h.drain_for(Duration::from_millis(30));

    h.core.send(Command::ThreadListPage {
        workspace_id: None,
        query: "旧".into(),
        archived: false,
        cursor: None,
        append: false,
        action_id: "ui-reset".into(),
    });
    let req = h.request(1000).expect("reset page");
    assert_eq!(req["params"]["searchTerm"], "旧");
    assert_eq!(req["params"]["cursor"], Value::Null);
    // The server's search result only contains unrelated threads.
    h.respond(
        &req,
        json!({"data": [summary("th-match", &ws, "旧会话")], "nextCursor": null}),
    );
    let events = h.drain_until("ThreadsPage");
    let page = events
        .iter()
        .find_map(|event| match event {
            Event::ThreadsPage { replace, threads, .. } => Some((*replace, threads.clone())),
            _ => None,
        })
        .unwrap();
    assert!(page.0, "reset replaces the list");
    let ids: Vec<String> = page.1.iter().map(|t| t.id.0.clone()).collect();
    assert!(ids.contains(&"th-1".to_owned()), "current thread survives a reset");
    assert!(ids.contains(&"th-run".to_owned()), "running thread survives a reset");
    assert!(ids.contains(&"th-match".to_owned()));
    assert!(!ids.contains(&"th-old".to_owned()), "stale threads are dropped");
}

#[test]
fn page_failure_reports_the_action_id_without_a_page_event() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    h.bootstrap_ready(json!([]));
    h.core.send(Command::ThreadListPage {
        workspace_id: None,
        query: String::new(),
        archived: false,
        cursor: Some("cur-1".into()),
        append: true,
        action_id: "ui-fail".into(),
    });
    let req = h.request(1000).expect("page request");
    h.respond_error(&req, "boom");
    let events = h.drain_until("Error");
    assert!(events.iter().any(|event| matches!(
        event,
        Event::Error { action_id: Some(action_id), message }
            if action_id.as_str() == "ui-fail" && message.contains("加载会话失败")
    )));
    assert!(!events.iter().any(|event| matches!(event, Event::ThreadsPage { .. })));
}

#[test]
fn pinned_max_evicts_the_oldest_pin_and_reports_it() {
    let (_guard, paths) = make_workspace_dirs(4);
    let h = Harness::start(None);
    let state = json!({
        "version": 2,
        "workspaces": paths.iter().map(|p| json!({"path": p, "addedAt": 1})).collect::<Vec<_>>(),
        "hidden": []
    });
    fs::write(h.state_dir().join("workspaces.json"), state.to_string()).unwrap();
    h.bootstrap_ready(json!([]));

    for (index, path) in paths.iter().enumerate() {
        let action = format!("ui-pin-{index}");
        h.core.send(Command::WorkspacePinRequest {
            id: WorkspaceId::new(path.clone()),
            pinned: true,
            action_id: action.clone().into(),
        });
        let events = h.drain_until("WorkspaceOpsApplied");
        let applied = events
            .iter()
            .find_map(|event| match event {
                Event::WorkspaceOpsApplied { action_id, evicted, workspaces, .. }
                    if action_id.as_str() == action =>
                {
                    Some((*evicted, workspaces.clone()))
                }
                _ => None,
            })
            .unwrap();
        if index < 3 {
            assert_eq!(applied.0, 0);
        } else {
            assert_eq!(applied.0, 1, "the fourth pin evicts the oldest pin");
        }
        assert_eq!(applied.1.iter().filter(|w| w.pinned).count(), 3.min(index + 1));
        assert_eq!(applied.1[0].path, *path, "the newest pin sits at the top");
    }

    // Unpin puts the row right after the remaining pinned block.
    h.core.send(Command::WorkspacePinRequest {
        id: WorkspaceId::new(paths[3].clone()),
        pinned: false,
        action_id: "ui-unpin".into(),
    });
    let events = h.drain_until("WorkspaceOpsApplied");
    assert!(events.iter().any(|event| matches!(
        event,
        Event::WorkspaceOpsApplied { action_id, unpinned: 1, workspaces, .. }
            if action_id.as_str() == "ui-unpin"
                && workspaces[2].path == paths[3]
                && !workspaces[2].pinned
    )));
}

#[test]
fn reorder_persists_the_submitted_order_and_replies_with_a_ack() {
    let (_guard, paths) = make_workspace_dirs(3);
    let h = Harness::start(None);
    fs::write(
        h.state_dir().join("workspaces.json"),
        json!({
            "version": 2,
            "workspaces": paths.iter().map(|p| json!({"path": p, "addedAt": 1})).collect::<Vec<_>>(),
            "hidden": []
        })
        .to_string(),
    )
    .unwrap();
    h.bootstrap_ready(json!([]));

    let reordered = vec![paths[2].clone(), paths[0].clone(), paths[1].clone()];
    h.core.send(Command::WorkspaceReorder {
        paths: reordered.clone(),
        action_id: "ui-order".into(),
    });
    let events = h.drain_until("WorkspaceOpsApplied");
    let applied = events
        .iter()
        .find_map(|event| match event {
            Event::WorkspaceOpsApplied { action_id, workspaces, .. }
                if action_id.as_str() == "ui-order" =>
            {
                Some(workspaces.clone())
            }
            _ => None,
        })
        .unwrap();
    let actual: Vec<String> = applied.iter().map(|w| w.path.clone()).collect();
    assert_eq!(actual, reordered);
}

#[test]
fn settings_update_persists_and_trims_pins_while_keeping_unknown_fields() {
    let (_guard, paths) = make_workspace_dirs(3);
    let h = Harness::start(None);
    fs::write(
        h.state_dir().join("workspaces.json"),
        json!({
            "version": 2,
            "workspaces": [
                {"path": paths[0], "addedAt": 1, "pinned": true, "pinnedAt": 100},
                {"path": paths[1], "addedAt": 2, "pinned": true, "pinnedAt": 200},
                {"path": paths[2], "addedAt": 3, "pinned": true, "pinnedAt": 300}
            ],
            "hidden": []
        })
        .to_string(),
    )
    .unwrap();
    fs::write(
        h.state_dir().join("settings.json"),
        json!({"version": 1, "pinnedMax": 3, "attentionReadLimit": 3, "theme": "dark", "future": {"x": 1}})
            .to_string(),
    )
    .unwrap();
    h.bootstrap_ready(json!([]));

    h.core.send(Command::SettingsUpdate {
        pinned_max: Some(1),
        attention_read_limit: Some(0),
        action_id: "ui-settings".into(),
    });
    let events = h.drain_until("WorkspaceOpsApplied");
    let applied = events
        .iter()
        .find_map(|event| match event {
            Event::WorkspaceOpsApplied {
                action_id,
                pinned_max,
                attention_read_limit,
                unpinned,
                workspaces,
                ..
            } if action_id.as_str() == "ui-settings" => {
                Some((*pinned_max, *attention_read_limit, *unpinned, workspaces.clone()))
            }
            _ => None,
        })
        .unwrap();
    assert_eq!(applied.0, 1);
    assert_eq!(applied.1, 0);
    assert_eq!(applied.2, 2, "two older pins are trimmed");
    assert_eq!(applied.3.iter().filter(|w| w.pinned).count(), 1);
    assert_eq!(applied.3.iter().find(|w| w.pinned).unwrap().path, paths[2]);

    let settings: Value =
        serde_json::from_str(&fs::read_to_string(h.state_dir().join("settings.json")).unwrap())
            .unwrap();
    assert_eq!(settings["pinnedMax"], 1);
    assert_eq!(settings["attentionReadLimit"], 0);
    assert_eq!(settings["theme"], "dark", "unknown Go fields survive");
    assert_eq!(settings["future"]["x"], 1);

    let saved: Value =
        serde_json::from_str(&fs::read_to_string(h.state_dir().join("workspaces.json")).unwrap())
            .unwrap();
    assert_eq!(
        saved["workspaces"]
            .as_array()
            .unwrap()
            .iter()
            .filter(|w| w["pinned"] == true)
            .count(),
        1
    );
}

#[test]
fn snapshot_reads_pinned_max_and_read_limit_from_shared_settings() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    fs::write(
        h.state_dir().join("settings.json"),
        json!({"version": 1, "pinnedMax": 7, "attentionReadLimit": 5}).to_string(),
    )
    .unwrap();
    h.core.send(Command::Bootstrap);
    h.handshake();
    let list = h.request(1000).expect("thread/list");
    h.respond(&list, json!({"data": [], "nextCursor": null}));
    let events = h.drain_until("Ready");
    let snapshot = events
        .iter()
        .find_map(|event| match event {
            Event::Ready(snapshot) => Some(snapshot),
            _ => None,
        })
        .unwrap();
    assert_eq!(snapshot.pinned_max, 7);
    assert_eq!(snapshot.attention_read_limit, 5);
}

#[test]
fn removing_a_workspace_keeps_loaded_threads_and_the_open_conversation() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    h.bootstrap_ready(json!([summary("th-1", &ws, "还在")]));
    h.open_thread("th-1", &ws, "还在");

    h.core.send(Command::WorkspaceRemove { id: WorkspaceId::new(ws.clone()) });
    let events = h.drain_until("WorkspacesChanged");
    assert!(events.iter().any(|event| matches!(event, Event::WorkspacesChanged { .. })));
    assert!(
        !events.iter().any(|event| matches!(event, Event::ThreadRemoved { .. })),
        "removing a workspace must not delete loaded conversations"
    );
    assert!(
        !events.iter().any(|event| matches!(
            event,
            Event::ThreadsChanged { threads, .. } if threads.is_empty()
        )),
        "removing a workspace must not clear thread summaries"
    );

    // The same conversation can still be listed (e.g. during search/archived view).
    h.core.send(Command::ThreadListPage {
        workspace_id: None,
        query: "还".into(),
        archived: false,
        cursor: None,
        append: false,
        action_id: "ui-after-remove".into(),
    });
    let req = h.request(1000).expect("page after removal");
    h.respond(&req, json!({"data": [summary("th-1", &ws, "还在")], "nextCursor": null}));
    let events = h.drain_until("ThreadsPage");
    let threads = events
        .iter()
        .find_map(|event| match event {
            Event::ThreadsPage { threads, .. } => Some(threads.clone()),
            _ => None,
        })
        .unwrap();
    assert!(threads.iter().any(|thread| thread.id.as_str() == "th-1"));
}

#[test]
fn thread_read_loads_every_turn_page_without_switching_the_active_thread() {
    let (_guard, ws) = workspace_fixture();
    let h = Harness::start(Some(&ws));
    h.bootstrap_ready(json!([summary("th-1", &ws, "当前")]));
    h.open_thread("th-1", &ws, "当前");

    h.core.send(Command::ThreadRead { id: "th-9".into(), action_id: "ui-read".into() });
    let read = h.request(1000).expect("thread/read");
    assert_eq!(read["method"], "thread/read");
    assert_eq!(read["params"]["threadId"], "th-9");
    h.respond(&read, json!({"thread": summary("th-9", &ws, "导出用")}));

    let first = h.request(1000).expect("thread/turns/list");
    assert_eq!(first["method"], "thread/turns/list");
    assert_eq!(first["params"]["threadId"], "th-9");
    assert_eq!(first["params"]["sortDirection"], "asc");
    assert_eq!(first["params"]["limit"], 100);
    assert_eq!(first["params"]["itemsView"], "full");
    h.respond(&first, json!({"data": [turn_json("turn-1", "第一页")], "nextCursor": "turns-2"}));

    let second = h.request(1000).expect("second turns page");
    assert_eq!(second["params"]["cursor"], "turns-2");
    h.respond(&second, json!({"data": [turn_json("turn-2", "第二页")], "nextCursor": null}));

    let events = h.drain_until("ThreadReadLoaded");
    let loaded = events
        .iter()
        .find_map(|event| match event {
            Event::ThreadReadLoaded { action_id, thread }
                if action_id.as_str() == "ui-read" =>
            {
                Some(thread.clone())
            }
            _ => None,
        })
        .unwrap();
    assert_eq!(loaded.id.as_str(), "th-9");
    assert_eq!(loaded.title, "导出用");
    assert_eq!(loaded.turns.len(), 2);
    assert!(!events.iter().any(|event| matches!(event, Event::ThreadChanged { .. })));
}
