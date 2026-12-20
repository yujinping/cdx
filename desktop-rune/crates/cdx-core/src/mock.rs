//! `MockCore` — an in-memory [`CoreHandle`] for UI-first development and tests.
//!
//! It owns a [`StateSnapshot`] plus the full [`Thread`]s, answers the handful of commands the
//! UI-first slice needs, and queues plain [`Event`]s back for the UI to drain.

use std::collections::HashMap;
use std::collections::VecDeque;
use std::sync::Mutex;

use cdx_contract::*;

use crate::fixtures;

pub struct MockCore {
    inner: Mutex<Inner>,
}

struct Inner {
    snapshot: StateSnapshot,
    threads: HashMap<ThreadId, Thread>,
    events: VecDeque<Event>,
    next_turn: u32,
}

impl MockCore {
    /// The standard demo dataset (two workspaces, four threads, one rich thread).
    pub fn standard() -> Self {
        let snapshot = fixtures::snapshot();
        let mut threads = HashMap::new();
        for summary in &snapshot.threads {
            if let Some(thread) = fixtures::thread(&summary.id) {
                threads.insert(summary.id.clone(), thread);
            }
        }
        Self::with_state(snapshot, threads)
    }

    /// An empty core: no workspaces, no threads (the UI's empty state).
    pub fn empty() -> Self {
        Self::with_state(StateSnapshot::default(), HashMap::new())
    }

    pub fn with_state(snapshot: StateSnapshot, threads: HashMap<ThreadId, Thread>) -> Self {
        Self { inner: Mutex::new(Inner { snapshot, threads, events: VecDeque::new(), next_turn: 1 }) }
    }

    /// Queue an event without a command (scripted events in tests, streaming demos).
    pub fn emit(&self, event: Event) {
        self.inner.lock().expect("mock core poisoned").events.push_back(event);
    }

    /// Events waiting in the queue.
    pub fn pending(&self) -> usize {
        self.inner.lock().expect("mock core poisoned").events.len()
    }

    fn lock(&self) -> std::sync::MutexGuard<'_, Inner> {
        self.inner.lock().expect("mock core poisoned")
    }

    /// Demo choreography: finish the newest running turn with a scripted agent reply.
    /// The UI calls this from its poll timer so the mock feels alive; a real core streams
    /// these items through `ItemDelta` / `ItemUpdated` instead.
    pub fn finish_turn(&self, thread_id: &ThreadId) {
        let mut inner = self.lock();
        let Some(thread) = inner.threads.get_mut(thread_id) else {
            return;
        };
        let Some(turn) = thread.turns.iter_mut().rev().find(|t| t.status == TurnStatus::Running) else {
            return;
        };
        turn.items.extend([
            Item::Reasoning {
                text: "先读 contract 的 Command/Event，再核对时间线里每个 Item 的渲染分支。".into(),
            },
            Item::AgentMessage {
                text: "已收到。下面是这次改动的小结：\n\n- 输入框支持 **⌘↵** 发送\n- 审批卡点击后立即换成结果消息\n- 右栏「更改」按时间线顺序列出改动文件\n".into(),
            },
            Item::CommandExecution {
                command: "cargo test --workspace".into(),
                output: "test result: ok. 21 passed; 0 failed".into(),
                exit: Some(0),
                running: false,
            },
        ]);
        turn.status = TurnStatus::Completed;
        thread.status = ThreadStatus::Idle;
        let thread = thread.clone();
        inner.events.push_back(Event::ThreadStatusChanged {
            thread_id: thread.id.clone(),
            status: thread.status,
        });
        inner.events.push_back(Event::ThreadChanged { thread });
    }
}

impl Default for MockCore {
    fn default() -> Self {
        Self::standard()
    }
}

impl CoreHandle for MockCore {
    fn send(&self, cmd: Command) {
        let mut inner = self.lock();
        match cmd {
            Command::Bootstrap => {
                let snapshot = inner.snapshot.clone();
                inner.events.push_back(Event::Ready(snapshot));
            }
            Command::ThreadOpen { id } => match inner.threads.get(&id).cloned() {
                Some(thread) => inner.events.push_back(Event::ThreadChanged { thread }),
                None => inner.events.push_back(Event::Error { message: format!("未找到会话 {id}") }),
            },
            Command::SendMessage { thread_id, text, images } => {
                let turn_no = inner.next_turn;
                inner.next_turn += 1;
                if let Some(thread) = inner.threads.get_mut(&thread_id) {
                    thread.turns.push(Turn {
                        id: TurnId::new(format!("turn-{turn_no}")),
                        user: Some(text),
                        items: if images.is_empty() { Vec::new() } else { vec![Item::UserMessage { text: String::new(), images }] },
                        status: TurnStatus::Running,
                    });
                    thread.status = ThreadStatus::Running;
                    let thread = thread.clone();
                    inner.events.push_back(Event::ThreadStatusChanged { thread_id: thread.id.clone(), status: thread.status });
                    inner.events.push_back(Event::ThreadChanged { thread });
                } else {
                    inner.events.push_back(Event::Error { message: format!("未找到会话 {thread_id}") });
                }
            }
            Command::ThreadCreate { workspace_id } => {
                let id = ThreadId::new(format!("th-new-{}", inner.threads.len() + 1));
                let thread = Thread {
                    id: id.clone(),
                    workspace_id: workspace_id.clone(),
                    title: "新会话".into(),
                    turns: Vec::new(),
                    status: ThreadStatus::Idle,
                    git: None,
                };
                let summary = ThreadSummary {
                    id: id.clone(),
                    workspace_id,
                    title: thread.title.clone(),
                    status: ThreadStatus::Idle,
                    updated_at: "刚刚".into(),
                    unread: false,
                    branch: None,
                };
                inner.threads.insert(id, thread);
                inner.snapshot.threads.push(summary);
                let threads = inner.snapshot.threads.clone();
                inner.events.push_back(Event::ThreadsChanged { workspace_id: None, threads });
            }
            Command::WorkspaceAdd { path } => {
                let name = path.rsplit('/').next().unwrap_or(&path).to_owned();
                let id = WorkspaceId::new(format!("ws-new-{}", inner.snapshot.workspaces.len() + 1));
                inner.snapshot.workspaces.push(Workspace { id, name, path, pinned: false, thread_count: 0 });
                let workspaces = inner.snapshot.workspaces.clone();
                inner.events.push_back(Event::WorkspacesChanged { workspaces });
            }
            Command::RespondApproval { request_id, decision } => {
                // Resolve the pending approval in any thread and report those threads back.
                let mut changed: Vec<ThreadId> = Vec::new();
                for thread in inner.threads.values_mut() {
                    let mut resolved = false;
                    for turn in &mut thread.turns {
                        for item in &mut turn.items {
                            if let Item::ApprovalRequest { id, .. } = item {
                                if *id == request_id {
                                    let outcome = match decision {
                                        ApprovalDecision::Reject => "已拒绝",
                                        ApprovalDecision::Allow | ApprovalDecision::AllowAlways => "已允许",
                                    };
                                    *item = Item::AgentMessage { text: format!("{outcome}：{request_id}") };
                                    resolved = true;
                                }
                            }
                        }
                    }
                    if resolved {
                        thread.status = ThreadStatus::Running;
                        changed.push(thread.id.clone());
                    }
                }
                if changed.is_empty() {
                    inner.events.push_back(Event::Error { message: format!("审批请求 {request_id} 不存在") });
                } else {
                    for id in changed {
                        let thread = inner.threads.get(&id).cloned();
                        if let Some(thread) = thread {
                            inner.events.push_back(Event::ThreadStatusChanged { thread_id: thread.id.clone(), status: thread.status });
                            inner.events.push_back(Event::ThreadChanged { thread });
                        }
                    }
                }
            }
            Command::WorkspacePin { id, pinned } => {
                if let Some(ws) = inner.snapshot.workspaces.iter_mut().find(|w| w.id == id) {
                    ws.pinned = pinned;
                    let workspaces = inner.snapshot.workspaces.clone();
                    inner.events.push_back(Event::WorkspacesChanged { workspaces });
                }
            }
            Command::SearchThreads { query } => {
                let q = query.to_lowercase();
                let threads: Vec<ThreadSummary> = inner
                    .snapshot
                    .threads
                    .iter()
                    .filter(|t| q.is_empty() || t.title.to_lowercase().contains(&q))
                    .cloned()
                    .collect();
                inner.events.push_back(Event::ThreadsChanged { workspace_id: None, threads });
            }
            // Commands the UI-first slice does not exercise yet are accepted and ignored.
            _ => {}
        }
    }

    fn drain(&self) -> Vec<Event> {
        self.lock().events.drain(..).collect()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn drain_into(core: &MockCore) -> Vec<Event> {
        core.drain()
    }

    #[test]
    fn bootstrap_emits_ready_snapshot() {
        let core = MockCore::standard();
        assert_eq!(core.pending(), 0);
        core.send(Command::Bootstrap);
        let events = drain_into(&core);
        assert_eq!(events.len(), 1);
        match &events[0] {
            Event::Ready(snapshot) => {
                assert_eq!(snapshot.workspaces.len(), 2);
                assert_eq!(snapshot.threads.len(), 4);
                assert_eq!(snapshot.connection, ConnectionState::Connected);
            }
            other => panic!("expected Ready, got {other:?}"),
        }
        assert_eq!(core.pending(), 0, "drain empties the queue");
    }

    #[test]
    fn opening_a_thread_emits_the_full_thread() {
        let core = MockCore::standard();
        core.send(Command::ThreadOpen { id: "th-rune-ui".into() });
        let events = drain_into(&core);
        match &events[0] {
            Event::ThreadChanged { thread } => {
                assert_eq!(thread.id, ThreadId::new("th-rune-ui"));
                assert_eq!(thread.turns.len(), 2);
                assert!(!thread.changed_file_list().is_empty());
            }
            other => panic!("expected ThreadChanged, got {other:?}"),
        }
    }

    #[test]
    fn opening_a_missing_thread_reports_an_error() {
        let core = MockCore::standard();
        core.send(Command::ThreadOpen { id: "nope".into() });
        let events = drain_into(&core);
        assert!(matches!(events.as_slice(), [Event::Error { .. }]));
    }

    #[test]
    fn send_message_appends_a_running_turn() {
        let core = MockCore::standard();
        core.send(Command::SendMessage { thread_id: "th-rune-ui".into(), text: "继续".into(), images: Vec::new() });
        let events = drain_into(&core);
        let thread = events
            .iter()
            .find_map(|e| match e {
                Event::ThreadChanged { thread } => Some(thread.clone()),
                _ => None,
            })
            .expect("ThreadChanged");
        assert_eq!(thread.turns.len(), 3);
        let last = thread.turns.last().unwrap();
        assert_eq!(last.user.as_deref(), Some("继续"));
        assert_eq!(last.status, TurnStatus::Running);
        assert_eq!(thread.status, ThreadStatus::Running);
        assert!(events.iter().any(|e| matches!(e, Event::ThreadStatusChanged { status: ThreadStatus::Running, .. })));
    }

    #[test]
    fn workspace_add_emits_the_new_workspace_list() {
        let core = MockCore::standard();
        core.send(Command::WorkspaceAdd { path: "/tmp/demo-repo".into() });
        let events = drain_into(&core);
        match &events[0] {
            Event::WorkspacesChanged { workspaces } => {
                assert_eq!(workspaces.len(), 3);
                assert_eq!(workspaces[2].name, "demo-repo");
            }
            other => panic!("expected WorkspacesChanged, got {other:?}"),
        }
    }

    #[test]
    fn responding_to_an_approval_resolves_the_card() {
        let core = MockCore::standard();
        core.send(Command::RespondApproval { request_id: "req-1".into(), decision: ApprovalDecision::Allow });
        let events = drain_into(&core);
        let thread = events
            .iter()
            .find_map(|e| match e {
                Event::ThreadChanged { thread } => Some(thread.clone()),
                _ => None,
            })
            .expect("ThreadChanged");
        assert!(thread
            .turns
            .iter()
            .flat_map(|t| &t.items)
            .all(|item| !matches!(item, Item::ApprovalRequest { id, .. } if id == "req-1")));
    }

    #[test]
    fn empty_core_has_nothing() {
        let core = MockCore::empty();
        core.send(Command::Bootstrap);
        let events = drain_into(&core);
        match &events[0] {
            Event::Ready(snapshot) => {
                assert!(snapshot.workspaces.is_empty());
                assert!(snapshot.threads.is_empty());
            }
            other => panic!("expected Ready, got {other:?}"),
        }
    }

    #[test]
    fn scripted_events_are_drained_in_order() {
        let core = MockCore::standard();
        core.emit(Event::ConnectionState { state: ConnectionState::Connecting });
        core.emit(Event::Error { message: "later".into() });
        let events = drain_into(&core);
        assert!(matches!(events[0], Event::ConnectionState { state: ConnectionState::Connecting }));
        assert!(matches!(events[1], Event::Error { .. }));
    }
}
