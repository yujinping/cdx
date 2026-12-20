//! Event-driven state tests using a scripted in-memory core.

use std::collections::VecDeque;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};

use cdx_contract::{
    ApprovalDecision, Command, ConnectionState, CoreHandle, Event, FileNode, Item, ItemId,
    StateSnapshot, Thread, ThreadId, ThreadStatus, ThreadSummary, Turn, TurnId, TurnStatus,
    Workspace, WorkspaceId,
};
use rune::Waker;

use crate::state::{Scene, State, WakeSlot};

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
