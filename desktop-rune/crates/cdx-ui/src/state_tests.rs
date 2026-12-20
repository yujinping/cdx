//! Event-driven state tests using a scripted in-memory core.

use std::collections::VecDeque;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};

use cdx_contract::{
    ActionId, ApprovalDecision, Command, ConnectionState, CoreHandle, Event, FileDiff, FileNode,
    Item, ItemId, StateSnapshot, Thread, ThreadId, ThreadStatus, ThreadSummary, Turn, TurnId,
    TurnStatus, Workspace, WorkspaceId,
};
use rune::{TextEdit, Waker};

use crate::state::{FilePreview, InspectorTab, Scene, State, WakeSlot, FILE_PREVIEW_LIMIT};

#[derive(Default)]
struct ScriptedInner {
    sent: Vec<Command>,
    events: VecDeque<Event>,
}

struct ScriptedCore {
    inner: Mutex<ScriptedInner>,
}

impl ScriptedCore {
    fn new() -> Arc<Self> {
        Arc::new(Self { inner: Mutex::new(ScriptedInner::default()) })
    }

    fn push(&self, event: Event) {
        self.inner.lock().unwrap().events.push_back(event);
    }

    fn sent(&self) -> Vec<Command> {
        self.inner.lock().unwrap().sent.clone()
    }

    fn clear_sent(&self) {
        self.inner.lock().unwrap().sent.clear();
    }
}

impl CoreHandle for ScriptedCore {
    fn send(&self, cmd: Command) {
        self.inner.lock().unwrap().sent.push(cmd);
    }

    fn drain(&self) -> Vec<Event> {
        self.inner.lock().unwrap().events.drain(..).collect()
    }
}

fn ws() -> Workspace {
    Workspace::new("ws-one", "One", "/tmp/ws-one")
}

fn summary(id: &str, workspace_id: &str) -> ThreadSummary {
    ThreadSummary {
        id: ThreadId::new(id),
        workspace_id: WorkspaceId::new(workspace_id),
        title: format!("Thread {id}"),
        status: ThreadStatus::Idle,
        updated_at: "刚刚".into(),
        unread: false,
        branch: None,
        activity_at_ms: 0,
    }
}

fn thread(id: &str, workspace_id: &str) -> Thread {
    Thread {
        id: ThreadId::new(id),
        workspace_id: WorkspaceId::new(workspace_id),
        title: format!("Thread {id}"),
        turns: vec![Turn {
            id: TurnId::new("turn-1"),
            user: None,
            items: Vec::new(),
            status: TurnStatus::Running,
        }],
        status: ThreadStatus::Running,
        git: None,
    }
}

fn command_action(command: &Command) -> ActionId {
    match command {
        Command::WorkspaceAdd { action_id, .. }
        | Command::ThreadCreate { action_id, .. }
        | Command::ThreadFork { action_id, .. }
        | Command::ReadFile { action_id, .. }
        | Command::GitDiff { action_id, .. }
        | Command::WorkspacePinRequest { action_id, .. }
        | Command::WorkspaceReorder { action_id, .. }
        | Command::SettingsUpdate { action_id, .. }
        | Command::ThreadListPage { action_id, .. }
        | Command::ThreadRead { action_id, .. } => action_id.clone(),
        other => panic!("command has no action id: {other:?}"),
    }
}

fn ready_snapshot() -> StateSnapshot {
    StateSnapshot {
        workspaces: vec![ws()],
        threads: vec![summary("t1", "ws-one"), summary("t2", "ws-one")],
        connection: ConnectionState::Connected,
        ..StateSnapshot::default()
    }
}

fn opened_state(core: &Arc<ScriptedCore>) -> State {
    let mut state = State::new(core.clone(), Scene::Main);
    core.push(Event::Ready(ready_snapshot()));
    assert!(state.poll_core());
    core.push(Event::ThreadChanged { thread: thread("t1", "ws-one") });
    assert!(state.poll_core());
    core.clear_sent();
    state
}

fn opened_two_workspace_state(core: &Arc<ScriptedCore>) -> State {
    let mut state = State::new(core.clone(), Scene::Main);
    core.push(Event::Ready(ready_snapshot_two()));
    assert!(state.poll_core());
    core.push(Event::ThreadChanged { thread: thread("t1", "ws-one") });
    assert!(state.poll_core());
    core.clear_sent();
    state
}

#[test]
fn ready_is_async_and_auto_opens_the_first_thread() {
    let core = ScriptedCore::new();
    let mut state = State::new(core.clone(), Scene::Main);

    assert!(matches!(core.sent().as_slice(), [Command::Bootstrap]));
    assert_eq!(state.active_thread, None, "no hard-coded thread before Ready");
    assert!(state.thread_is_empty());

    core.push(Event::Ready(ready_snapshot()));
    assert!(state.poll_core());

    assert_eq!(state.active_thread, Some(ThreadId::new("t1")));
    assert_eq!(state.active_ws, Some(WorkspaceId::new("ws-one")));
    assert!(core.sent().iter().any(|cmd| matches!(cmd, Command::ThreadOpen { id } if id.0 == "t1")));
    assert!(state.thread_is_empty(), "the transcript waits for ThreadChanged");
}

#[test]
fn active_thread_items_stream_and_can_be_removed() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);

    core.push(Event::ItemUpserted {
        thread_id: ThreadId::new("t1"),
        turn_id: TurnId::new("turn-1"),
        item_id: ItemId::new("i1"),
        item: Item::AgentMessage { text: "hel".into() },
    });
    core.push(Event::ItemDelta {
        thread_id: ThreadId::new("t1"),
        item_id: ItemId::new("i1"),
        delta: "lo".into(),
    });
    assert!(state.poll_core());

    let items = &state.thread.as_ref().unwrap().turns[0].items;
    assert!(matches!(&items[0], Item::AgentMessage { text } if text == "hello"));

    core.push(Event::ItemRemoved {
        thread_id: ThreadId::new("t1"),
        turn_id: TurnId::new("turn-1"),
        item_id: ItemId::new("i1"),
    });
    assert!(state.poll_core());
    assert!(state.thread.as_ref().unwrap().turns[0].items.is_empty());
}

#[test]
fn one_poll_applies_at_most_512_events_and_keeps_the_rest() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);

    for n in 0..600 {
        core.push(Event::ItemUpserted {
            thread_id: ThreadId::new("t1"),
            turn_id: TurnId::new("turn-1"),
            item_id: ItemId::new(format!("i-{n}")),
            item: Item::AgentMessage { text: n.to_string() },
        });
    }

    assert!(state.poll_core());
    assert_eq!(state.thread.as_ref().unwrap().turns[0].items.len(), 512);
    assert!(state.has_pending_events());

    assert!(state.poll_core());
    assert_eq!(state.thread.as_ref().unwrap().turns[0].items.len(), 600);
    assert!(!state.has_pending_events());
}

#[test]
fn threads_changed_merges_workspace_pages_and_replaces_global_lists() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);

    core.push(Event::ThreadsChanged {
        workspace_id: None,
        threads: vec![summary("a", "ws-one"), summary("b", "ws-two")],
    });
    state.poll_core();
    assert_eq!(state.snapshot.threads.len(), 2);

    core.push(Event::ThreadsChanged {
        workspace_id: Some(WorkspaceId::new("ws-one")),
        threads: vec![summary("c", "ws-one")],
    });
    state.poll_core();

    let ids: Vec<&str> = state.snapshot.threads.iter().map(|s| s.id.as_str()).collect();
    assert!(ids.contains(&"c"));
    assert!(ids.contains(&"b"));
    assert!(!ids.contains(&"a"));
}

#[test]
fn files_changed_is_merged_lazily_for_the_current_workspace_only() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);

    core.push(Event::FilesChanged {
        workspace_id: WorkspaceId::new("other"),
        root: FileNode::dir("other", "/tmp/other", vec![FileNode::file("x", "/tmp/other/x")]),
    });
    state.poll_core();
    assert!(state.files_root.is_none(), "other workspace roots are ignored");

    core.push(Event::FilesChanged {
        workspace_id: WorkspaceId::new("ws-one"),
        root: FileNode::dir(
            "ws-one",
            "/tmp/ws-one",
            vec![FileNode::dir("src", "/tmp/ws-one/src", Vec::new())],
        ),
    });
    state.poll_core();
    let src = state.files_root.as_ref().unwrap().children[0].clone();

    core.push(Event::FilesChanged {
        workspace_id: WorkspaceId::new("ws-one"),
        root: FileNode::dir(
            "src",
            "/tmp/ws-one/src",
            vec![FileNode::file("main.rs", "/tmp/ws-one/src/main.rs")],
        ),
    });
    state.poll_core();

    let src = state
        .files_root
        .as_ref()
        .unwrap()
        .children
        .iter()
        .find(|n| n.path == src.path)
        .unwrap();
    assert_eq!(src.children.len(), 1);
    assert_eq!(src.children[0].name, "main.rs");
}

#[test]
fn non_active_thread_stream_does_not_replace_the_visible_thread() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    let original = state.thread.clone();

    core.push(Event::ItemUpserted {
        thread_id: ThreadId::new("t2"),
        turn_id: TurnId::new("turn-x"),
        item_id: ItemId::new("secret"),
        item: Item::AgentMessage { text: "not visible".into() },
    });
    state.poll_core();

    assert_eq!(state.thread, original);
}

#[test]
fn approval_events_do_not_reopen_the_thread_and_submit_once() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);

    core.push(Event::ApprovalRequested {
        thread_id: ThreadId::new("t1"),
        request_id: "req-1".into(),
        command: "rm -rf build".into(),
    });
    state.poll_core();
    assert!(core.sent().is_empty(), "approval is already in the timeline; no ThreadOpen");
    assert!(state.pending_requests.contains("req-1"));

    state.respond_approval("req-1", ApprovalDecision::Allow);
    state.respond_approval("req-1", ApprovalDecision::Reject);
    let approvals: Vec<_> = core
        .sent()
        .into_iter()
        .filter(|cmd| matches!(cmd, Command::RespondApproval { .. }))
        .collect();
    assert_eq!(approvals.len(), 1, "repeated clicks dispatch one response");

    core.push(Event::RequestResolved { request_id: "req-1".into() });
    state.poll_core();
    assert!(!state.pending_requests.contains("req-1"));
}

#[test]
fn setup_installs_the_waker_and_drop_sends_shutdown() {
    let core = ScriptedCore::new();
    let wake = WakeSlot::new();
    let mut state = State::new_with_wake(core.clone(), Scene::Main, wake.clone());
    let hits = Arc::new(AtomicUsize::new(0));
    let counter = hits.clone();
    state.setup(Arc::new(move || {
        counter.fetch_add(1, Ordering::SeqCst);
    }) as Waker);

    assert_eq!(hits.load(Ordering::SeqCst), 1, "setup asks for one initial drain");
    wake.wake();
    assert_eq!(hits.load(Ordering::SeqCst), 2);

    core.clear_sent();
    drop(state);
    assert!(core.sent().iter().any(|cmd| matches!(cmd, Command::Shutdown)));
}

fn ready_snapshot_two() -> StateSnapshot {
    StateSnapshot {
        workspaces: vec![
            ws(),
            Workspace::new("ws-two", "Two", "/tmp/ws-two"),
        ],
        threads: vec![
            summary("t1", "ws-one"),
            summary("t2", "ws-two"),
        ],
        connection: ConnectionState::Connected,
        ..StateSnapshot::default()
    }
}

#[test]
fn workspace_rows_toggle_without_switching_and_open_thread_expands_ancestors() {
    let core = ScriptedCore::new();
    let mut state = State::new(core.clone(), Scene::Main);
    core.push(Event::Ready(ready_snapshot_two()));
    state.poll_core();

    assert_eq!(state.active_ws, Some(WorkspaceId::new("ws-one")));
    assert!(state.is_workspace_expanded("/tmp/ws-one"));

    state.toggle_workspace_node("/tmp/ws-one");
    assert!(!state.is_workspace_expanded("/tmp/ws-one"));
    assert_eq!(
        state.active_ws,
        Some(WorkspaceId::new("ws-one")),
        "collapsing a row never changes the active workspace"
    );

    state.open_thread(ThreadId::new("t2"));
    assert_eq!(state.active_ws, Some(WorkspaceId::new("ws-two")));
    assert!(state.is_workspace_expanded("/tmp/ws-two"));
}

#[test]
fn create_thread_in_expands_without_switching_until_the_matching_created_event() {
    let core = ScriptedCore::new();
    let mut state = State::new(core.clone(), Scene::Main);
    core.push(Event::Ready(ready_snapshot_two()));
    state.poll_core();
    core.push(Event::ThreadChanged { thread: thread("t1", "ws-one") });
    state.poll_core();
    core.clear_sent();

    state.create_thread_in(WorkspaceId::new("ws-two"));
    let action_id = command_action(&core.sent().last().expect("ThreadCreate sent"));
    assert_eq!(state.active_ws, Some(WorkspaceId::new("ws-one")));
    assert_eq!(state.active_thread, Some(ThreadId::new("t1")));
    assert!(state.is_workspace_expanded("/tmp/ws-two"));

    let created = thread("t-new", "ws-two");
    core.push(Event::ThreadCreated { action_id, thread: created.clone() });
    assert!(state.poll_core());
    assert_eq!(state.active_ws, Some(WorkspaceId::new("ws-two")));
    assert_eq!(state.active_thread, Some(created.id.clone()));
    assert_eq!(state.thread, Some(created));
    assert_eq!(state.files_workspace, Some(WorkspaceId::new("ws-two")));
}

#[test]
fn view_preferences_are_saved_and_reloaded_from_the_state_directory() {
    let dir = tempfile::tempdir().unwrap();
    let path = crate::preferences::prefs_path(dir.path());
    let core = ScriptedCore::new();
    let mut state = State::new(core.clone(), Scene::Main);
    core.push(Event::Ready(ready_snapshot()));
    state.poll_core();
    state.install_preferences_path(path.clone());
    state.set_workspace_view(crate::workspace_tree::WorkspaceViewMode::Attention);
    state.set_workspace_sort(crate::workspace_tree::WorkspaceSort::Name);
    state.set_session_limit(crate::workspace_tree::SessionLimit::new(true, 15));
    state.toggle_workspace_node("/tmp/ws-one");
    state.set_sidebar_open(false);
    state.set_inspector_open(false);
    state.set_inspector_tab(InspectorTab::Overview);

    let mut reloaded = State::new(ScriptedCore::new(), Scene::Main);
    reloaded.install_preferences_path(path);
    assert_eq!(reloaded.workspace_view, crate::workspace_tree::WorkspaceViewMode::Attention);
    assert_eq!(reloaded.workspace_sort, crate::workspace_tree::WorkspaceSort::Name);
    assert_eq!(reloaded.session_limit, crate::workspace_tree::SessionLimit::new(true, 15));
    assert!(!reloaded.is_workspace_expanded("/tmp/ws-one"));
    assert!(!reloaded.sidebar_open);
    assert!(!reloaded.inspector_open);
    assert_eq!(reloaded.inspector_tab, InspectorTab::Overview);
}

#[test]
fn workspace_and_thread_actions_dispatch_only_after_confirmation() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);

    state.start_rename_thread(ThreadId::new("t1"));
    state.rename_input = TextEdit::new("Renamed thread");
    state.confirm_rename_thread();
    assert!(core.sent().iter().any(|cmd| matches!(cmd, Command::ThreadRename { title, .. } if title == "Renamed thread")));

    core.clear_sent();
    state.request_delete_thread(ThreadId::new("t2"));
    assert!(state.confirm_dialog.is_some());
    state.cancel_action_dialog();
    assert!(core.sent().is_empty());
    state.request_delete_thread(ThreadId::new("t2"));
    state.confirm_action();
    assert!(core.sent().iter().any(|cmd| matches!(cmd, Command::ThreadDelete { id } if id.0 == "t2")));

    core.clear_sent();
    state.fork_thread(ThreadId::new("t1"));
    assert!(core.sent().iter().any(|cmd| matches!(cmd, Command::ThreadFork { id, .. } if id.0 == "t1")));

    core.clear_sent();
    state.request_compact_thread(ThreadId::new("t1"));
    state.confirm_action();
    assert!(core.sent().iter().any(|cmd| matches!(cmd, Command::ThreadCompact { id } if id.0 == "t1")));

    core.clear_sent();
    state.request_remove_workspace(WorkspaceId::new("ws-one"));
    state.confirm_action();
    assert!(core.sent().iter().any(|cmd| matches!(cmd, Command::WorkspaceRemove { id } if id.0 == "ws-one")));
}

#[test]
fn opening_unread_threads_and_finishing_the_current_turn_feed_the_read_queue() {
    let core = ScriptedCore::new();
    let mut state = State::new(core.clone(), Scene::Main);
    let mut snap = ready_snapshot();
    snap.threads[1].unread = true;
    core.push(Event::Ready(snap));
    state.poll_core();
    state.open_thread(ThreadId::new("t2"));
    assert_eq!(state.attention_read_queue.last(), Some(&ThreadId::new("t2")));
    assert!(!state.snapshot.threads.iter().find(|t| t.id.0 == "t2").unwrap().unread);

    state.open_thread(ThreadId::new("t1"));
    core.push(Event::TurnEnded {
        thread_id: ThreadId::new("t1"),
        turn_id: TurnId::new("turn-1"),
        status: TurnStatus::Completed,
    });
    state.poll_core();
    assert_eq!(state.attention_read_queue.last(), Some(&ThreadId::new("t1")));
}

#[test]
fn file_and_diff_results_require_the_current_action_even_for_the_same_path() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);

    state.select_file("/tmp/ws-one/a.rs".into());
    let old_a = command_action(&core.sent().last().unwrap());
    state.select_file("/tmp/ws-one/b.rs".into());
    let _old_b = command_action(&core.sent().last().unwrap());
    state.select_file("/tmp/ws-one/a.rs".into());
    let fresh_a = command_action(&core.sent().last().unwrap());

    core.push(Event::FileRead {
        action_id: old_a,
        path: "/tmp/ws-one/a.rs".into(),
        content: Some("stale A".into()),
        binary: false,
        size: 7,
    });
    state.poll_core();
    assert!(state.file_preview.is_none());

    core.push(Event::FileRead {
        action_id: fresh_a,
        path: "/tmp/ws-one/a.rs".into(),
        content: Some("fresh A".into()),
        binary: false,
        size: 7,
    });
    state.poll_core();
    assert_eq!(
        state.file_preview.as_ref().and_then(|preview| preview.content.as_deref()),
        Some("fresh A")
    );

    state.select_changed_file("a.rs".into());
    let old_diff = command_action(&core.sent().last().unwrap());
    state.select_changed_file("b.rs".into());
    let _newer_diff = command_action(&core.sent().last().unwrap());
    state.select_changed_file("a.rs".into());
    let fresh_diff = command_action(&core.sent().last().unwrap());
    let diff = FileDiff { path: "a.rs".into(), added: 1, removed: 0, binary: false, hunks: Vec::new() };
    core.push(Event::GitDiffLoaded {
        action_id: old_diff,
        workspace_id: WorkspaceId::new("ws-one"),
        path: "a.rs".into(),
        diff: diff.clone(),
    });
    state.poll_core();
    assert!(state.git_diff_preview.is_none());
    core.push(Event::GitDiffLoaded {
        action_id: fresh_diff,
        workspace_id: WorkspaceId::new("ws-one"),
        path: "a.rs".into(),
        diff,
    });
    state.poll_core();
    assert!(state.git_diff_preview.is_some());
}

#[test]
fn selecting_across_inspector_tabs_drops_the_other_tabs_preview_and_pending_request() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);

    state.select_file("/tmp/ws-one/lib.rs".into());
    let old_file = command_action(&core.sent().last().unwrap());
    state.select_changed_file("lib.rs".into());
    let current_diff = command_action(&core.sent().last().unwrap());
    assert!(state.file_request.is_none());
    assert!(state.file_preview.is_none());

    core.push(Event::FileRead {
        action_id: old_file,
        path: "/tmp/ws-one/lib.rs".into(),
        content: Some("stale file".into()),
        binary: false,
        size: 10,
    });
    core.push(Event::GitDiffLoaded {
        action_id: current_diff,
        workspace_id: WorkspaceId::new("ws-one"),
        path: "lib.rs".into(),
        diff: FileDiff { path: "lib.rs".into(), added: 1, removed: 0, binary: false, hunks: Vec::new() },
    });
    state.poll_core();
    assert!(state.file_preview.is_none());
    assert!(state.git_diff_preview.is_some());

    state.select_file("/tmp/ws-one/lib.rs".into());
    assert!(state.git_diff_request.is_none());
    assert!(state.git_diff_preview.is_none());
    assert!(state.git_diff_preview_error.is_none());
}

#[test]
fn matching_read_errors_show_inline_failure_and_unrelated_errors_do_not_clear_requests() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    state.select_file("/tmp/ws-one/a.rs".into());
    let action = command_action(&core.sent().last().unwrap());

    core.push(Event::Error { action_id: None, message: "unrelated".into() });
    state.poll_core();
    assert_eq!(state.file_request.as_ref(), Some(&action));
    assert!(state.file_preview_error.is_none());

    core.push(Event::Error { action_id: Some(action), message: "permission denied".into() });
    state.poll_core();
    assert!(state.file_request.is_none());
    assert!(state.file_preview.is_none());
    assert_eq!(state.file_preview_error.as_deref(), Some("permission denied"));
}

#[test]
fn large_text_preview_is_utf8_safe_and_retains_only_the_prefix() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    state.select_file("/tmp/ws-one/large.txt".into());
    let action = command_action(&core.sent().last().unwrap());

    let mut content = "a".repeat(FILE_PREVIEW_LIMIT - 1);
    content.push('你');
    content.push_str(&"b".repeat(128));
    let original_size = content.len();
    core.push(Event::FileRead {
        action_id: action,
        path: "/tmp/ws-one/large.txt".into(),
        content: Some(content),
        binary: false,
        size: original_size as u64,
    });
    state.poll_core();

    let preview = state.file_preview.as_ref().expect("preview");
    assert!(preview.truncated);
    assert_eq!(preview.size, original_size as u64);
    let kept = preview.content.as_deref().unwrap();
    assert_eq!(kept.len(), FILE_PREVIEW_LIMIT - 1);
    assert!(kept.bytes().all(|byte| byte == b'a'));
}

#[test]
fn binary_preview_drops_payload_and_does_not_share_the_read_error_state() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    state.select_file("/tmp/ws-one/blob.bin".into());
    let action = command_action(&core.sent().last().unwrap());
    core.push(Event::FileRead {
        action_id: action,
        path: "/tmp/ws-one/blob.bin".into(),
        content: Some("must not be retained".into()),
        binary: true,
        size: 64,
    });
    state.poll_core();

    let preview = state.file_preview.as_ref().unwrap();
    assert!(preview.binary);
    assert!(preview.content.is_none());
    assert!(!preview.truncated);
    assert!(state.file_preview_error.is_none());
}

#[test]
fn new_thread_without_any_workspace_opens_the_add_workspace_dialog() {
    let core = ScriptedCore::new();
    let mut state = State::new(core.clone(), Scene::Main);
    core.clear_sent();
    state.create_thread();
    assert_eq!(state.dialog, Some(crate::DialogKind::AddWorkspace));
    assert!(
        !core.sent().iter().any(|cmd| matches!(cmd, Command::ThreadCreate { .. })),
        "no thread is requested before a workspace exists"
    );
}

#[test]
fn archive_pin_refresh_and_rename_follow_the_contract_without_empty_writes() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);

    state.archive_thread(ThreadId::new("t1"));
    assert!(core.sent().iter().any(|cmd| matches!(cmd, Command::ThreadArchive { id } if id.0 == "t1")));

    core.clear_sent();
    state.toggle_workspace_pin(WorkspaceId::new("ws-one"));
    assert!(core.sent().iter().any(|cmd| matches!(cmd, Command::WorkspacePinRequest { id, pinned: true, .. } if id.0 == "ws-one")));

    core.clear_sent();
    state.refresh_threads();
    assert!(core.sent().iter().any(|cmd| matches!(cmd, Command::ThreadListPage { workspace_id: None, query, cursor: None, append: false, .. } if query.is_empty())));

    state.refresh_git_status();
    assert!(core.sent().iter().any(|cmd| matches!(cmd, Command::GitStatus { workspace_id } if workspace_id.0 == "ws-one")));

    core.clear_sent();
    state.start_rename_thread(ThreadId::new("t1"));
    state.rename_input = TextEdit::new("   ");
    state.confirm_rename_thread();
    state.start_rename_thread(ThreadId::new("t1"));
    state.rename_input = TextEdit::new("Thread t1");
    state.confirm_rename_thread();
    assert!(
        !core.sent().iter().any(|cmd| matches!(cmd, Command::ThreadRename { .. })),
        "empty and unchanged titles do not send a rename"
    );

    state.start_rename_thread(ThreadId::new("t1"));
    state.rename_input = TextEdit::new("  New title  ");
    state.confirm_rename_thread();
    assert!(core.sent().iter().any(|cmd| matches!(cmd, Command::ThreadRename { title, .. } if title == "New title")));
}

#[test]
fn removing_the_active_thread_clears_the_transcript() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    assert!(state.thread.is_some());

    core.push(Event::ThreadRemoved { id: ThreadId::new("t1") });
    assert!(state.poll_core());
    assert_eq!(state.active_thread, None);
    assert!(state.thread.is_none());
}

#[test]
fn startup_auto_open_does_not_override_a_persisted_collapse() {
    let core = ScriptedCore::new();
    let mut state = State::new(core.clone(), Scene::Main);
    state.workspace_expanded.insert("/tmp/ws-one".into(), false);
    core.push(Event::Ready(ready_snapshot()));
    assert!(state.poll_core());
    assert_eq!(state.active_thread, Some(ThreadId::new("t1")));
    assert!(
        !state.is_workspace_expanded("/tmp/ws-one"),
        "an explicit collapsed preference survives the automatic startup open"
    );
}

#[test]
fn added_workspace_expands_only_after_the_matching_workspace_added_event() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    let prefs_dir = tempfile::tempdir().unwrap();
    let prefs_path = crate::preferences::prefs_path(prefs_dir.path());
    state.install_preferences_path(prefs_path.clone());
    state.dialog = Some(crate::DialogKind::AddWorkspace);
    state.dialog_input = TextEdit::new("~/work/link");
    state.confirm_add_workspace();
    let action = command_action(&core.sent().last().unwrap());

    assert!(!state.is_workspace_expanded("/real/work/link"));
    assert!(!state.is_workspace_expanded("~/work/link"));
    assert!(!prefs_path.exists(), "confirmation alone must not persist expansion");

    let mut workspaces = ready_snapshot().workspaces;
    let added = Workspace::new("ws-new", "link", "/real/work/link");
    workspaces.push(added.clone());
    core.push(Event::WorkspacesChanged { workspaces });
    state.poll_core();
    assert!(
        !state.is_workspace_expanded("/real/work/link"),
        "a generic list refresh cannot satisfy the pending add"
    );

    core.push(Event::WorkspaceAdded { action_id: action, workspace: added });
    state.poll_core();
    assert!(state.is_workspace_expanded("/real/work/link"));
    assert!(state.is_workspace_expanded("/real/work"));
    assert!(prefs_path.exists(), "matching success persists the core-returned path");
}

#[test]
fn failed_workspace_add_clears_its_pending_action_without_writing_expansion() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    let prefs_dir = tempfile::tempdir().unwrap();
    let prefs_path = crate::preferences::prefs_path(prefs_dir.path());
    state.install_preferences_path(prefs_path.clone());
    state.dialog = Some(crate::DialogKind::AddWorkspace);
    state.dialog_input = TextEdit::new("/no/such/workspace");
    state.confirm_add_workspace();
    let action = command_action(&core.sent().last().unwrap());

    core.push(Event::Error { action_id: None, message: "unrelated".into() });
    state.poll_core();
    assert!(!prefs_path.exists(), "unrelated errors do not change the pending add");

    core.push(Event::Error { action_id: Some(action.clone()), message: "目录不存在".into() });
    state.poll_core();
    assert!(state.toast.as_deref().is_some_and(|message| message.contains("不存在")));
    assert!(!prefs_path.exists());
    assert!(!state.is_workspace_expanded("/no/such/workspace"));

    // Even a late success with the failed action must not resurrect the cancelled preference.
    core.push(Event::WorkspaceAdded {
        action_id: action,
        workspace: Workspace::new("ws-bad", "workspace", "/no/such/workspace"),
    });
    state.poll_core();
    assert!(!state.is_workspace_expanded("/no/such/workspace"));
}


#[test]
fn cross_workspace_fork_activates_the_returned_workspace_and_clears_foreign_preview() {
    let core = ScriptedCore::new();
    let mut state = opened_two_workspace_state(&core);
    state.files_root = Some(FileNode::dir("one", "/tmp/ws-one", Vec::new()));
    state.files_workspace = Some(WorkspaceId::new("ws-one"));
    state.selected_file = Some("/tmp/ws-one/old.rs".into());
    state.file_preview = Some(FilePreview {
        path: "/tmp/ws-one/old.rs".into(),
        content: Some("old".into()),
        binary: false,
        size: 3,
        truncated: false,
    });

    state.fork_thread(ThreadId::new("t2"));
    let action = command_action(&core.sent().last().unwrap());
    assert_eq!(state.active_ws, Some(WorkspaceId::new("ws-one")));
    assert!(state.file_preview.is_some(), "nothing switches before ThreadCreated");

    let forked = thread("t-fork", "ws-two");
    core.push(Event::ThreadCreated { action_id: action, thread: forked.clone() });
    assert!(state.poll_core());
    assert_eq!(state.active_ws, Some(WorkspaceId::new("ws-two")));
    assert_eq!(state.active_thread, Some(forked.id));
    assert_eq!(state.files_workspace, Some(WorkspaceId::new("ws-two")));
    assert!(state.files_root.is_none());
    assert!(state.selected_file.is_none());
    assert!(state.file_preview.is_none());
    assert!(state.git_diff_preview.is_none());
    assert!(state.is_workspace_expanded("/tmp/ws-two"));
}

#[test]
fn ordinary_thread_changed_events_never_activate_a_new_thread_or_consume_pending() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    state.create_thread_in(WorkspaceId::new("ws-one"));
    let action = command_action(&core.sent().last().unwrap());

    let mut current = thread("t1", "ws-one");
    current.title = "streamed".into();
    core.push(Event::ThreadChanged { thread: current });
    core.push(Event::ThreadChanged { thread: thread("t-existing", "ws-one") });
    state.poll_core();
    assert_eq!(state.active_thread, Some(ThreadId::new("t1")));
    assert_eq!(state.thread.as_ref().unwrap().id, ThreadId::new("t1"));

    let created = thread("t-new", "ws-one");
    core.push(Event::ThreadCreated { action_id: action, thread: created.clone() });
    state.poll_core();
    assert_eq!(state.active_thread, Some(created.id.clone()));
    assert_eq!(state.thread, Some(created));
}

#[test]
fn explicit_open_cancels_a_pending_create_and_the_late_create_only_updates_the_list() {
    let core = ScriptedCore::new();
    let mut state = opened_two_workspace_state(&core);
    state.create_thread_in(WorkspaceId::new("ws-one"));
    let create_action = command_action(&core.sent().last().unwrap());

    state.open_thread(ThreadId::new("t2"));
    assert_eq!(state.active_ws, Some(WorkspaceId::new("ws-two")));
    assert_eq!(state.active_thread, Some(ThreadId::new("t2")));
    assert!(state.thread.is_none(), "explicit open waits for its ThreadChanged");

    let late_created = thread("t-late", "ws-one");
    core.push(Event::ThreadCreated {
        action_id: create_action,
        thread: late_created.clone(),
    });
    state.poll_core();
    assert_eq!(state.active_ws, Some(WorkspaceId::new("ws-two")));
    assert_eq!(state.active_thread, Some(ThreadId::new("t2")));
    assert!(state.snapshot.threads.iter().any(|summary| summary.id == late_created.id));

    let opened = thread("t2", "ws-two");
    core.push(Event::ThreadChanged { thread: opened.clone() });
    state.poll_core();
    assert_eq!(state.thread, Some(opened));
}

#[test]
fn matching_thread_errors_clear_pending_while_unrelated_errors_do_not() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    state.create_thread_in(WorkspaceId::new("ws-one"));
    let action = command_action(&core.sent().last().unwrap());

    core.push(Event::Error { action_id: None, message: "unrelated".into() });
    state.poll_core();
    let created = thread("t-new", "ws-one");
    core.push(Event::ThreadCreated { action_id: action, thread: created.clone() });
    state.poll_core();
    assert_eq!(state.active_thread, Some(created.id));

    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    state.create_thread_in(WorkspaceId::new("ws-one"));
    let action = command_action(&core.sent().last().unwrap());
    core.push(Event::Error {
        action_id: Some(action.clone()),
        message: "cannot create".into(),
    });
    state.poll_core();
    assert_eq!(state.active_thread, Some(ThreadId::new("t1")));

    let late = thread("t-late", "ws-one");
    core.push(Event::ThreadCreated { action_id: action, thread: late });
    state.poll_core();
    assert_eq!(state.active_thread, Some(ThreadId::new("t1")), "failed action stays cancelled");
}

#[test]
fn disconnecting_clears_thread_and_workspace_waits() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    state.create_thread_in(WorkspaceId::new("ws-one"));
    let create_action = command_action(&core.sent().last().unwrap());

    core.push(Event::ConnectionState { state: ConnectionState::Disconnected });
    state.poll_core();
    let late = thread("t-late", "ws-one");
    core.push(Event::ThreadCreated { action_id: create_action, thread: late });
    state.poll_core();
    assert_eq!(state.active_thread, Some(ThreadId::new("t1")));
}


#[test]
fn search_debounces_280ms_and_clears_immediately() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    state.search = TextEdit::new("rune");

    let tick = state.poll_search(10.0);
    assert!(!tick.dispatched, "first observation only arms the debounce");
    assert_eq!(tick.wake_after, Some(10.28));
    assert!(!state.poll_search(10.27).dispatched);
    assert!(state.poll_search(10.28).dispatched);

    let commands = core.sent();
    assert!(matches!(
        commands.last(),
        Some(Command::ThreadListPage { query, archived: false, cursor: None, append: false, .. })
            if query == "rune"
    ));

    core.clear_sent();
    state.search = TextEdit::new("");
    let tick = state.poll_search(10.29);
    assert!(tick.dispatched, "clearing search resets without waiting for another debounce");
    assert!(matches!(
        core.sent().last(),
        Some(Command::ThreadListPage { query, cursor: None, append: false, .. }) if query.is_empty()
    ));
}

#[test]
fn thread_pages_append_dedupe_and_failure_keeps_the_cursor() {
    let core = ScriptedCore::new();
    let mut state = State::new(core.clone(), Scene::Main);
    let mut snap = ready_snapshot();
    snap.next_cursor = Some("c1".into());
    core.push(Event::Ready(snap));
    state.poll_core();
    core.push(Event::ThreadChanged { thread: thread("t1", "ws-one") });
    state.poll_core();
    core.clear_sent();

    assert!(state.load_more_threads());
    let action1 = command_action(core.sent().last().unwrap());
    assert!(matches!(
        core.sent().last(),
        Some(Command::ThreadListPage { cursor: Some(c1), append: true, .. }) if c1 == "c1"
    ));
    assert!(!state.load_more_threads(), "one page request is in flight at a time");

    let mut newer = summary("t3", "ws-one");
    newer.activity_at_ms = 50;
    let mut duplicate = summary("t1", "ws-one");
    duplicate.activity_at_ms = 100;
    duplicate.title = "Fresh title".into();
    core.push(cdx_contract::Event::ThreadsPage {
        action_id: action1,
        workspace_id: None,
        query: String::new(),
        archived: false,
        cursor: Some("c1".into()),
        next_cursor: Some("c2".into()),
        threads: vec![duplicate, newer],
        replace: false,
    });
    state.poll_core();
    assert_eq!(state.snapshot.next_cursor.as_deref(), Some("c2"));
    assert_eq!(state.snapshot.threads.iter().filter(|t| t.id.0 == "t1").count(), 1);
    assert_eq!(state.snapshot.threads.iter().find(|t| t.id.0 == "t1").unwrap().title, "Fresh title");

    assert!(state.load_more_threads());
    let action2 = command_action(core.sent().last().unwrap());
    core.push(cdx_contract::Event::Error { action_id: Some(action2), message: "boom".into() });
    state.poll_core();
    assert_eq!(state.snapshot.next_cursor.as_deref(), Some("c2"), "a failed page preserves the cursor");
    assert!(!state.threads_loading);
    assert_eq!(state.toast.as_deref(), Some("加载会话失败"));

    assert!(state.load_more_threads());
    let action3 = command_action(core.sent().last().unwrap());
    core.push(cdx_contract::Event::ThreadsPage {
        action_id: action3,
        workspace_id: None,
        query: String::new(),
        archived: false,
        cursor: Some("c2".into()),
        next_cursor: Some("c2".into()),
        threads: Vec::new(),
        replace: false,
    });
    state.poll_core();
    assert_eq!(state.snapshot.next_cursor, None, "an unchanged cursor never loops forever");
}

#[test]
fn workspace_ops_settings_optimism_and_rollback_follow_acknowledgements() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    state.attention_read_queue = vec![ThreadId::new("t1")];
    state.set_attention_read_limit(0);
    assert_eq!(state.attention_read_limit, 0);
    assert!(state.attention_read_queue.is_empty());
    let action = command_action(core.sent().last().unwrap());
    core.push(Event::Error { action_id: Some(action), message: "disk full".into() });
    state.poll_core();
    assert_eq!(state.attention_read_limit, 3, "a failed settings write rolls back");
    assert_eq!(state.attention_read_queue, vec![ThreadId::new("t1")]);
    assert_eq!(state.toast.as_deref(), Some("保存设置失败"));

    core.clear_sent();
    state.toggle_workspace_pin(WorkspaceId::new("ws-one"));
    let pin_action = command_action(core.sent().last().unwrap());
    let mut pinned = ws();
    pinned.pinned = true;
    pinned.pinned_at = 9;
    let mut hidden = vec!["/tmp/hidden".to_owned()];
    core.push(cdx_contract::Event::WorkspaceOpsApplied {
        action_id: pin_action,
        workspaces: vec![pinned],
        hidden: hidden.clone(),
        pinned_max: 2,
        attention_read_limit: 4,
        evicted: 1,
        unpinned: 0,
    });
    state.poll_core();
    assert!(state.snapshot.workspaces[0].pinned);
    assert_eq!(state.snapshot.hidden, hidden);
    assert_eq!(state.pinned_max, 2);
    assert_eq!(state.attention_read_limit, 4);
    assert_eq!(state.toast.as_deref(), Some("已置顶，自动取消 1 个较早的置顶"));
    hidden.clear();

    core.clear_sent();
    state.reorder_workspaces(vec!["/tmp/ws-two".into(), "/tmp/ws-one".into()]);
    let reorder_action = command_action(core.sent().last().unwrap());
    assert_eq!(state.reorder_snapshot.as_ref().unwrap()[0].id.0, "ws-one");
    core.push(Event::Error { action_id: Some(reorder_action), message: "write failed".into() });
    state.poll_core();
    assert_eq!(state.snapshot.workspaces[0].id.0, "ws-one", "failed reorder restores the snapshot");
    assert!(state.reorder_snapshot.is_none());
    assert_eq!(state.toast.as_deref(), Some("排序保存失败"));
}

#[test]
fn archive_filter_removes_the_current_thread_and_returns_to_a_new_conversation() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    state.set_archived_view(true);
    assert!(matches!(
        core.sent().last(),
        Some(Command::ThreadListPage { archived: true, cursor: None, .. })
    ));
    state.archive_thread(ThreadId::new("t1"));
    core.push(Event::ThreadRemoved { id: ThreadId::new("t1") });
    state.poll_core();
    assert!(state.active_thread.is_none());
    assert!(state.thread.is_none());
    assert!(state.snapshot.threads.iter().all(|t| t.id.0 != "t1"));
    assert_eq!(state.toast.as_deref(), Some("已归档"));
}

#[test]
fn export_reads_on_demand_and_platform_actions_are_queued_not_executed() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    state.export_thread(ThreadId::new("t2"), crate::state::ExportFormat::Markdown);
    let action = command_action(core.sent().last().unwrap());
    assert!(matches!(core.sent().last(), Some(Command::ThreadRead { id, .. }) if id.0 == "t2"));
    let mut full = thread("t2", "ws-one");
    full.title = "Exported title".into();
    full.turns[0].items.push(Item::AgentMessage { text: "hello export".into() });
    core.push(Event::ThreadReadLoaded { action_id: action, thread: full });
    state.poll_core();

    let req = state.pending_platform.front().expect("save dialog request queued");
    match req {
        crate::state::PlatformRequest::SaveFile { filename, content } => {
            assert!(filename.ends_with(".md"));
            assert!(content.contains("# Exported title"));
            assert!(content.contains("hello export"));
        }
        other => panic!("unexpected request: {other:?}"),
    }

    state.copy_resume_command(ThreadId::new("t2"));
    assert!(matches!(
        state.pending_platform.back(),
        Some(crate::state::PlatformRequest::Copy(text)) if text == "codex resume t2"
    ));
    assert_eq!(state.toast.as_deref(), Some("已复制：codex resume t2"));
}

#[test]
fn scroll_paging_needs_an_expanded_workspace_and_keeps_filling_at_the_bottom() {
    let core = ScriptedCore::new();
    let mut state = State::new(core.clone(), Scene::Main);
    let mut snap = ready_snapshot();
    snap.workspaces = vec![
        Workspace::new("ws-a", "a", "/tmp/group/a"),
        Workspace::new("ws-b", "b", "/tmp/group/b"),
    ];
    snap.threads = vec![summary("t1", "ws-a")];
    snap.next_cursor = Some("c1".into());
    core.push(Event::Ready(snap));
    state.poll_core();
    core.clear_sent();

    // Collapse the active workspace and its synthetic parent: nothing is expanded, so a scroll
    // to the bottom must not request another page.
    state.workspace_expanded.insert("/tmp/group".into(), false);
    state.workspace_expanded.insert("/tmp/group/a".into(), false);
    assert!(!state.load_more_threads(), "all-collapsed tree does not page");
    assert!(core.sent().is_empty());

    // Expanding the synthetic folder alone still exposes no sessions.
    state.workspace_expanded.insert("/tmp/group".into(), true);
    assert!(!state.load_more_threads(), "an expanded empty synthetic folder does not page");
    assert!(core.sent().is_empty());

    state.workspace_expanded.insert("/tmp/group/a".into(), true);
    assert!(state.load_more_threads(), "an expanded real workspace pages");
    let first = command_action(core.sent().last().unwrap());
    assert!(matches!(
        core.sent().last(),
        Some(Command::ThreadListPage { cursor: Some(c), append: true, .. }) if c == "c1"
    ));

    // Still within 120 pt of the bottom after an append: the next frame keeps filling.
    state.scroll_near_bottom = true;
    core.push(Event::ThreadsPage {
        action_id: first,
        workspace_id: None,
        query: String::new(),
        archived: false,
        cursor: Some("c1".into()),
        next_cursor: Some("c2".into()),
        threads: vec![summary("t2", "ws-a")],
        replace: false,
    });
    state.poll_core();
    assert_eq!(state.snapshot.next_cursor.as_deref(), Some("c2"));
    assert!(
        matches!(
            core.sent().last(),
            Some(Command::ThreadListPage { cursor: Some(c), append: true, .. }) if c == "c2"
        ),
        "the bottom-following append is queued automatically"
    );
    assert!(state.threads_loading, "the chained request is in flight");

    // Leaving the bottom stops the chain once the in-flight page lands.
    state.scroll_near_bottom = false;
    let chained = command_action(core.sent().last().unwrap());
    core.push(Event::ThreadsPage {
        action_id: chained,
        workspace_id: None,
        query: String::new(),
        archived: false,
        cursor: Some("c2".into()),
        next_cursor: Some("c3".into()),
        threads: vec![summary("t3", "ws-a")],
        replace: false,
    });
    state.poll_core();
    let sent_len = core.sent().len();
    assert_eq!(state.snapshot.next_cursor.as_deref(), Some("c3"));
    assert!(matches!(
        core.sent().last(),
        Some(Command::ThreadListPage { cursor: Some(c), append: true, .. }) if c == "c2"
    ), "no further page is dispatched after leaving the bottom");
    assert_eq!(core.sent().len(), sent_len);
}

#[test]
fn settings_ack_reports_evictions_and_lowering_the_read_cap_trims_immediately() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    state.attention_read_queue = vec![ThreadId::new("t1"), ThreadId::new("t2")];
    state.set_attention_read_limit(1);
    assert_eq!(state.attention_read_limit, 1);
    assert_eq!(
        state.attention_read_queue,
        vec![ThreadId::new("t2")],
        "lowering the cap immediately trims the read queue to the most recent entry"
    );
    let action = command_action(core.sent().last().unwrap());
    core.push(Event::WorkspaceOpsApplied {
        action_id: action,
        workspaces: vec![ws()],
        hidden: Vec::new(),
        pinned_max: 3,
        attention_read_limit: 1,
        evicted: 0,
        unpinned: 2,
    });
    state.poll_core();
    assert_eq!(state.attention_read_limit, 1);
    assert_eq!(
        state.toast.as_deref(),
        Some("已取消 2 个较早的置顶"),
        "the server-reported evictions are toasted"
    );
}
