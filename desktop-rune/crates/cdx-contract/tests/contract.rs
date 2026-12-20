//! Contract v1 tests: JSON round-trips for every Command/Event variant, fixture compatibility,
//! and the small domain helpers the UI reads.

use cdx_contract::*;

fn roundtrip_command(cmd: Command) {
    let json = serde_json::to_string(&cmd).expect("command serializes");
    let back: Command = serde_json::from_str(&json).expect("command deserializes");
    assert_eq!(cmd, back, "roundtrip: {json}");
}

fn roundtrip_event(ev: Event) {
    let json = serde_json::to_string(&ev).expect("event serializes");
    let back: Event = serde_json::from_str(&json).expect("event deserializes");
    assert_eq!(ev, back, "roundtrip: {json}");
}

#[test]
fn every_command_roundtrips() {
    let ws = WorkspaceId::new("ws-1");
    let th = ThreadId::new("th-1");
    let cmds = vec![
        Command::Bootstrap,
        Command::WorkspaceList,
        Command::WorkspaceAdd { path: "/tmp/demo".into(), action_id: "ui-test".into() },
        Command::WorkspaceRemove { id: ws.clone() },
        Command::WorkspaceRename { id: ws.clone(), name: "cdx".into() },
        Command::WorkspacePin { id: ws.clone(), pinned: true },
        Command::WorkspacePinRequest { id: ws.clone(), pinned: true, action_id: "ui-test".into() },
        Command::WorkspaceReorder {
            paths: vec!["/tmp/demo".into(), "/tmp/other".into()],
            action_id: "ui-test".into(),
        },
        Command::SettingsUpdate {
            pinned_max: Some(5),
            attention_read_limit: Some(0),
            action_id: "ui-test".into(),
        },
        Command::ThreadList { workspace_id: Some(ws.clone()), query: "rune".into() },
        Command::ThreadListPage {
            workspace_id: Some(ws.clone()),
            query: "rune".into(),
            archived: true,
            cursor: Some("cur-1".into()),
            append: true,
            action_id: "ui-test".into(),
        },
        Command::ThreadRead { id: th.clone(), action_id: "ui-test".into() },
        Command::ThreadOpen { id: th.clone() },
        Command::ThreadLoadEarlier { id: th.clone(), count: 20 },
        Command::ThreadCreate { workspace_id: ws.clone(), action_id: "ui-test".into() },
        Command::ThreadRename { id: th.clone(), title: "新标题".into() },
        Command::ThreadArchive { id: th.clone() },
        Command::ThreadDelete { id: th.clone() },
        Command::ThreadFork { id: th.clone(), action_id: "ui-test".into() },
        Command::ThreadCompact { id: th.clone() },
        Command::SendMessage { thread_id: th.clone(), text: "你好".into(), images: vec![] },
        Command::Interrupt { thread_id: th.clone() },
        Command::RespondApproval { request_id: "req-1".into(), decision: ApprovalDecision::AllowAlways },
        Command::RespondUserInput { request_id: "req-2".into(), answer: "A".into() },
        Command::RespondUserInputAnswers {
            request_id: "req-3".into(),
            answers: vec![UserInputAnswer { id: "q1".into(), answers: vec!["A".into(), "B".into()] }],
            skipped: false,
        },
        Command::SetPermissionMode { thread_id: th.clone(), mode: PermissionMode::WorkspaceWrite },
        Command::SetModel { thread_id: th.clone(), model: "gpt-5".into() },
        Command::GitStatus { workspace_id: ws.clone() },
        Command::GitDiff { workspace_id: ws.clone(), path: "src/lib.rs".into(), action_id: "ui-test".into() },
        Command::ListFiles { root: "/tmp".into(), dir: "".into() },
        Command::ReadFile { path: "Cargo.toml".into(), action_id: "ui-test".into() },
        Command::SearchThreads { query: "审批".into() },
        Command::Shutdown,
    ];
    for c in cmds {
        roundtrip_command(c);
    }
}

#[test]
fn every_event_roundtrips() {
    let ws = WorkspaceId::new("ws-1");
    let th = ThreadId::new("th-1");
    let turn = TurnId::new("turn-1");
    let snapshot = StateSnapshot {
        workspaces: vec![Workspace::new("ws-1", "cdx", "/tmp/cdx")],
        threads: vec![ThreadSummary {
            id: th.clone(),
            workspace_id: ws.clone(),
            title: "t".into(),
            status: ThreadStatus::Idle,
            updated_at: "刚刚".into(),
            unread: false,
            branch: Some("master".into()),
            activity_at_ms: 1_700_000_000_000,
        }],
        connection: ConnectionState::Connected,
        hidden: vec!["/tmp/hidden".into()],
        pinned_max: 3,
        attention_read_limit: 3,
        next_cursor: Some("cur-1".into()),
    };
    let events = vec![
        Event::Ready(snapshot),
        Event::WorkspacesChanged { workspaces: vec![Workspace::new("ws-1", "cdx", "/tmp/cdx")] },
        Event::WorkspaceOpsApplied {
            action_id: "ui-test".into(),
            workspaces: vec![Workspace::new("ws-1", "cdx", "/tmp/cdx")],
            hidden: vec!["/tmp/hidden".into()],
            pinned_max: 3,
            attention_read_limit: 3,
            evicted: 1,
            unpinned: 0,
        },
        Event::ThreadsPage {
            action_id: "ui-test".into(),
            workspace_id: Some(ws.clone()),
            query: "rune".into(),
            archived: false,
            cursor: Some("cur-1".into()),
            next_cursor: Some("cur-2".into()),
            threads: vec![],
            replace: true,
        },
        Event::ThreadReadLoaded { action_id: "ui-test".into(), thread: sample_thread() },
        Event::ThreadsChanged { workspace_id: Some(ws.clone()), threads: vec![] },
        Event::ThreadChanged { thread: sample_thread() },
        Event::TurnStarted { thread_id: th.clone(), turn_id: turn.clone() },
        Event::ItemDelta { thread_id: th.clone(), item_id: ItemId::new("i1"), delta: "…".into() },
        Event::ItemUpdated { thread_id: th.clone(), item: Item::AgentMessage { text: "ok".into() } },
        Event::ItemUpserted {
            thread_id: th.clone(),
            turn_id: turn.clone(),
            item_id: ItemId::new("item-1"),
            item: Item::AgentMessage { text: "ok".into() },
        },
        Event::ItemRemoved { thread_id: th.clone(), turn_id: turn.clone(), item_id: ItemId::new("item-1") },
        Event::RequestResolved { request_id: "req-1".into() },
        Event::FileRead { action_id: "ui-test".into(), path: "/tmp/cdx/README.md".into(), content: Some("# CDX".into()), binary: false, size: 5 },
        Event::GitStatusLoaded {
            workspace_id: ws.clone(),
            status: Some(GitStatus { branch: "master".into(), dirty: false, ahead: 0, behind: 0 }),
        },
        Event::GitDiffLoaded { action_id: "ui-test".into(), workspace_id: ws.clone(), path: "src/lib.rs".into(), diff: sample_file_diff() },
        Event::ThreadRemoved { id: th.clone() },
        Event::TurnEnded { thread_id: th.clone(), turn_id: turn.clone(), status: TurnStatus::Completed },
        Event::ApprovalRequested { thread_id: th.clone(), request_id: "req-1".into(), command: "cargo test".into() },
        Event::UserInputRequested { thread_id: th.clone(), request_id: "req-2".into(), prompt: "选哪个？".into() },
        Event::ThreadStatusChanged { thread_id: th.clone(), status: ThreadStatus::Running },
        Event::ConnectionState { state: ConnectionState::Disconnected },
        Event::FilesChanged { workspace_id: ws.clone(), root: FileNode::dir("cdx", ".", vec![FileNode::file("README.md", "README.md")]) },
        Event::Error { action_id: None, message: "boom".into() },
    ];
    for e in events {
        roundtrip_event(e);
    }
}

#[test]
fn item_variants_roundtrip() {
    let items = vec![
        Item::UserMessage { text: "hi".into(), images: vec![ImageRef { name: "a.png".into(), src: "a.png".into() }] },
        Item::AgentMessage { text: "hello".into() },
        Item::Reasoning { text: "thinking".into() },
        Item::CommandExecution { command: "ls".into(), output: "a b".into(), exit: Some(0), running: false },
        Item::FileChange { files: vec![sample_file_diff()] },
        Item::ApprovalRequest { id: "r1".into(), kind: ApprovalKind::Command, command: "rm".into(), detail: "删文件".into() },
        Item::UserInputRequest { id: "r2".into(), prompt: "?".into() },
        Item::Error { message: "failed".into() },
    ];
    for item in items {
        let json = serde_json::to_string(&item).unwrap();
        let back: Item = serde_json::from_str(&json).unwrap();
        assert_eq!(item, back, "roundtrip: {json}");
    }
}

#[test]
fn thread_helpers_cover_changes() {
    let thread = sample_thread();
    assert_eq!(thread.changed_files(), 1);
    assert_eq!(thread.changed_file_list().len(), 1);
}

#[test]
fn thread_status_activity() {
    assert!(ThreadStatus::Running.is_active());
    assert!(ThreadStatus::WaitingApproval.is_active());
    assert!(!ThreadStatus::Idle.is_active());
    assert!(!ThreadStatus::Error.is_active());
}

#[test]
fn permission_mode_labels() {
    assert_eq!(PermissionMode::default(), PermissionMode::WorkspaceWrite);
    assert_eq!(PermissionMode::ReadOnly.short_label(), "只读");
    assert_eq!(PermissionMode::WorkspaceWrite.label(), "工作区内修改");
    assert_eq!(PermissionMode::FullAccess.short_label(), "完全权限");
}

pub fn sample_file_diff() -> FileDiff {
    FileDiff {
        path: "src/lib.rs".into(),
        added: 2,
        removed: 1,
        binary: false,
        hunks: vec![Hunk {
            header: "@@ -1,3 +1,4 @@".into(),
            lines: vec![
                DiffLine { kind: DiffLineKind::Ctx, old_line: Some(1), new_line: Some(1), text: "fn main() {".into() },
                DiffLine { kind: DiffLineKind::Del, old_line: Some(2), new_line: None, text: "    println!(\"old\");".into() },
                DiffLine { kind: DiffLineKind::Add, old_line: None, new_line: Some(2), text: "    println!(\"new\");".into() },
                DiffLine { kind: DiffLineKind::Add, old_line: None, new_line: Some(3), text: "}".into() },
            ],
        }],
    }
}

pub fn sample_thread() -> Thread {
    Thread {
        id: ThreadId::new("th-1"),
        workspace_id: WorkspaceId::new("ws-1"),
        title: "样例会话".into(),
        status: ThreadStatus::Running,
        git: Some(GitStatus { branch: "feat/cdx-rune-ui".into(), dirty: true, ahead: 1, behind: 0 }),
        turns: vec![Turn {
            id: TurnId::new("turn-1"),
            user: Some("帮我看看这段代码".into()),
            status: TurnStatus::Running,
            items: vec![
                Item::Reasoning { text: "先读文件".into() },
                Item::AgentMessage { text: "好的".into() },
                Item::FileChange { files: vec![sample_file_diff()] },
            ],
        }],
    }
}

#[test]
fn legacy_item_updated_still_roundtrips() {
    roundtrip_event(Event::ItemUpdated {
        thread_id: ThreadId::new("th-legacy"),
        item: Item::AgentMessage { text: "legacy".into() },
    });
}

#[test]
fn correlated_actions_roundtrip_with_stable_action_ids() {
    let action = ActionId::new("ui-7");
    let ws = WorkspaceId::new("ws-1");
    let th = ThreadId::new("th-1");
    let commands = [
        Command::WorkspaceAdd { path: "/tmp/demo".into(), action_id: action.clone() },
        Command::ThreadCreate { workspace_id: ws.clone(), action_id: action.clone() },
        Command::ThreadFork { id: th.clone(), action_id: action.clone() },
        Command::ReadFile { path: "README.md".into(), action_id: action.clone() },
        Command::GitDiff { workspace_id: ws.clone(), path: "src/lib.rs".into(), action_id: action.clone() },
    ];
    for command in commands {
        roundtrip_command(command);
    }

    let thread = sample_thread();
    let events = [
        Event::WorkspaceAdded { action_id: action.clone(), workspace: Workspace::new("ws-1", "cdx", "/tmp/demo") },
        Event::ThreadCreated { action_id: action.clone(), thread },
        Event::FileRead {
            action_id: action.clone(),
            path: "/tmp/cdx/README.md".into(),
            content: Some("# CDX".into()),
            binary: false,
            size: 5,
        },
        Event::GitDiffLoaded {
            action_id: action.clone(),
            workspace_id: ws,
            path: "src/lib.rs".into(),
            diff: sample_file_diff(),
        },
        Event::Error { action_id: Some(action), message: "boom".into() },
    ];
    for event in events {
        roundtrip_event(event);
    }
}

#[test]
fn legacy_snapshot_json_defaults_new_fields() {
    let legacy = r#"{
        "workspaces": [{"id": "ws-1", "name": "cdx", "path": "/tmp/cdx", "pinned": false, "thread_count": 0}],
        "threads": [{
            "id": "th-1", "workspace_id": "ws-1", "title": "t", "status": "idle",
            "updated_at": "刚刚", "unread": false, "branch": null
        }],
        "connection": "connected"
    }"#;
    let snapshot: StateSnapshot = serde_json::from_str(legacy).expect("legacy snapshot parses");
    assert_eq!(snapshot.hidden, Vec::<String>::new());
    assert_eq!(snapshot.pinned_max, 3);
    assert_eq!(snapshot.attention_read_limit, 3);
    assert_eq!(snapshot.next_cursor, None);
    assert!(snapshot.workspaces[0].exists);
    assert_eq!(snapshot.workspaces[0].added_at, 0);
    assert_eq!(snapshot.workspaces[0].pinned_at, 0);
    assert_eq!(snapshot.threads[0].activity_at_ms, 0);
}

#[test]
fn legacy_workspace_json_defaults_fields() {
    let legacy = r#"{"id":"ws-1","name":"cdx","path":"/tmp/cdx","pinned":true,"thread_count":2}"#;
    let workspace: Workspace = serde_json::from_str(legacy).unwrap();
    assert!(workspace.exists);
    assert_eq!(workspace.added_at, 0);
    assert_eq!(workspace.pinned_at, 0);
}

#[test]
fn new_fields_roundtrip_workspace_and_summary() {
    let workspace = Workspace {
        exists: false,
        added_at: 1_700_000_000_123,
        pinned_at: 1_700_000_100_456,
        ..Workspace::new("ws-1", "cdx", "/tmp/cdx")
    };
    let json = serde_json::to_string(&workspace).unwrap();
    assert_eq!(serde_json::from_str::<Workspace>(&json).unwrap(), workspace);

    let summary = ThreadSummary {
        id: ThreadId::new("th-1"),
        workspace_id: WorkspaceId::new("ws-1"),
        title: "t".into(),
        status: ThreadStatus::Running,
        updated_at: "刚刚".into(),
        unread: true,
        branch: None,
        activity_at_ms: 1_700_000_000_000,
    };
    let json = serde_json::to_string(&summary).unwrap();
    assert_eq!(serde_json::from_str::<ThreadSummary>(&json).unwrap(), summary);
}
