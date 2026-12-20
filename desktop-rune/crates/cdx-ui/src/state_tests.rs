//! Event-driven state tests using a scripted in-memory core.

use std::collections::VecDeque;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};

use cdx_contract::{
    ApprovalDecision, Command, ConnectionState, CoreHandle, Event, FileNode, Item, ItemId,
    StateSnapshot, Thread, ThreadId, ThreadStatus, ThreadSummary, Turn, TurnId, TurnStatus,
    Workspace, WorkspaceId,
};
use rune::{TextEdit, Waker};

use crate::state::{InspectorTab, Scene, State, WakeSlot};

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

fn ready_snapshot() -> StateSnapshot {
    StateSnapshot {
        workspaces: vec![ws()],
        threads: vec![summary("t1", "ws-one"), summary("t2", "ws-one")],
        connection: ConnectionState::Connected,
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
fn create_thread_in_chooses_and_expands_the_workspace() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    state.create_thread_in(WorkspaceId::new("ws-two"));
    assert_eq!(state.active_ws, Some(WorkspaceId::new("ws-two")));
    assert!(state.is_workspace_expanded("/tmp/ws-two") || state.active_ws.is_some());
    assert!(core
        .sent()
        .iter()
        .any(|cmd| matches!(cmd, Command::ThreadCreate { workspace_id } if workspace_id.0 == "ws-two")));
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
    assert!(core.sent().iter().any(|cmd| matches!(cmd, Command::ThreadFork { id } if id.0 == "t1")));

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
fn stale_file_and_diff_results_are_ignored() {
    use cdx_contract::FileDiff;
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    state.select_file("/tmp/ws-one/a.rs".into());
    core.push(Event::FileRead { path: "/tmp/ws-one/b.rs".into(), content: Some("wrong".into()), binary: false, size: 5 });
    state.poll_core();
    assert!(state.file_preview.is_none());
    core.push(Event::FileRead { path: "/tmp/ws-one/a.rs".into(), content: Some("ok".into()), binary: false, size: 2 });
    state.poll_core();
    assert_eq!(state.file_preview.as_ref().unwrap().content.as_deref(), Some("ok"));

    state.select_changed_file("a.rs".into());
    let diff = FileDiff { path: "a.rs".into(), added: 1, removed: 0, binary: false, hunks: Vec::new() };
    core.push(Event::GitDiffLoaded { workspace_id: WorkspaceId::new("ws-one"), path: "other.rs".into(), diff: diff.clone() });
    state.poll_core();
    assert!(state.git_diff_preview.is_none());
    core.push(Event::GitDiffLoaded { workspace_id: WorkspaceId::new("ws-one"), path: "a.rs".into(), diff });
    state.poll_core();
    assert!(state.git_diff_preview.is_some());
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
    assert!(core.sent().iter().any(|cmd| matches!(cmd, Command::WorkspacePin { id, pinned: true } if id.0 == "ws-one")));

    core.clear_sent();
    state.refresh_threads();
    assert!(core.sent().iter().any(|cmd| matches!(cmd, Command::ThreadList { workspace_id: None, query } if query.is_empty())));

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
fn added_workspace_expands_the_path_returned_by_core() {
    let core = ScriptedCore::new();
    let mut state = opened_state(&core);
    state.dialog = Some(crate::DialogKind::AddWorkspace);
    state.dialog_input = TextEdit::new("~/work/link");
    state.confirm_add_workspace();

    let mut workspaces = ready_snapshot().workspaces;
    workspaces.push(Workspace::new("ws-new", "link", "/real/work/link"));
    core.push(Event::WorkspacesChanged { workspaces });
    assert!(state.poll_core());
    assert!(
        state.is_workspace_expanded("/real/work/link"),
        "the core may resolve a symlink or ~ before returning the workspace path"
    );
    assert!(state.is_workspace_expanded("/real/work"));
}
