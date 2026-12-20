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

fn now_ms() -> i64 {
    use std::time::{SystemTime, UNIX_EPOCH};
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|duration| duration.as_millis() as i64)
        .unwrap_or(0)
}

impl Inner {
    fn workspace_ops_event(&self, action_id: ActionId, evicted: usize, unpinned: usize) -> Event {
        Event::WorkspaceOpsApplied {
            action_id,
            workspaces: self.snapshot.workspaces.clone(),
            hidden: self.snapshot.hidden.clone(),
            pinned_max: self.snapshot.pinned_max,
            attention_read_limit: self.snapshot.attention_read_limit,
            evicted,
            unpinned,
        }
    }

    /// Mirror the core pin/unpin semantics for UI tests: pinned block first, oldest pin evicted
    /// when the cap is reached, unpinned rows land right after the remaining pinned block.
    fn pin_request(&mut self, id: &WorkspaceId, pinned: bool) -> (usize, usize) {
        let Some(index) = self.snapshot.workspaces.iter().position(|ws| &ws.id == id) else {
            return (0, 0);
        };
        if pinned {
            if self.snapshot.workspaces[index].pinned {
                return (0, 0);
            }
            let max = self.snapshot.pinned_max.max(1);
            let mut row = self.snapshot.workspaces.remove(index);
            row.pinned = true;
            row.pinned_at = now_ms();
            let pinned_count = self.snapshot.workspaces.iter().filter(|ws| ws.pinned).count();
            let mut evicted_row = None;
            if pinned_count >= max {
                let victim = self
                    .snapshot
                    .workspaces
                    .iter()
                    .enumerate()
                    .filter(|(_, ws)| ws.pinned)
                    .min_by_key(|(_, ws)| ws.pinned_at)
                    .map(|(index, _)| index);
                if let Some(victim) = victim {
                    let mut evicted = self.snapshot.workspaces.remove(victim);
                    evicted.pinned = false;
                    evicted.pinned_at = 0;
                    evicted_row = Some(evicted);
                }
            }
            let pinned_len = self
                .snapshot
                .workspaces
                .iter()
                .take_while(|ws| ws.pinned)
                .count();
            self.snapshot.workspaces.insert(0, row);
            let _ = pinned_len;
            if let Some(evicted) = evicted_row {
                let pinned_len = self
                    .snapshot
                    .workspaces
                    .iter()
                    .take_while(|ws| ws.pinned)
                    .count();
                self.snapshot.workspaces.insert(pinned_len, evicted);
                (1, 0)
            } else {
                (0, 0)
            }
        } else {
            if !self.snapshot.workspaces[index].pinned {
                return (0, 0);
            }
            let mut row = self.snapshot.workspaces.remove(index);
            row.pinned = false;
            row.pinned_at = 0;
            let pinned_len = self
                .snapshot
                .workspaces
                .iter()
                .take_while(|ws| ws.pinned)
                .count();
            self.snapshot.workspaces.insert(pinned_len, row);
            (0, 1)
        }
    }

    fn reorder(&mut self, paths: &[String]) {
        let mut remaining = self.snapshot.workspaces.clone();
        let mut ordered = Vec::with_capacity(remaining.len());
        for path in paths {
            if let Some(index) = remaining.iter().position(|ws| &ws.path == path) {
                ordered.push(remaining.remove(index));
            }
        }
        ordered.extend(remaining);
        let mut pinned: Vec<Workspace> = ordered.iter().filter(|ws| ws.pinned).cloned().collect();
        let unpinned: Vec<Workspace> = ordered.into_iter().filter(|ws| !ws.pinned).collect();
        pinned.extend(unpinned);
        self.snapshot.workspaces = pinned;
    }

    fn trim_pins(&mut self) -> usize {
        let max = self.snapshot.pinned_max.max(1);
        let mut pinned_indices: Vec<usize> = self
            .snapshot
            .workspaces
            .iter()
            .enumerate()
            .filter_map(|(index, ws)| ws.pinned.then_some(index))
            .collect();
        if pinned_indices.len() <= max {
            return 0;
        }
        pinned_indices.sort_by(|a, b| {
            self.snapshot.workspaces[*b]
                .pinned_at
                .cmp(&self.snapshot.workspaces[*a].pinned_at)
        });
        let keep: std::collections::HashSet<usize> = pinned_indices.into_iter().take(max).collect();
        let removed = self
            .snapshot
            .workspaces
            .iter()
            .filter(|ws| ws.pinned)
            .count()
            - max;
        // Keep the pinned winners in their existing order, then the unpinned remainder.
        let mut out = Vec::with_capacity(self.snapshot.workspaces.len());
        for (index, ws) in self.snapshot.workspaces.iter().enumerate() {
            if ws.pinned && keep.contains(&index) {
                out.push(ws.clone());
            }
        }
        for (index, ws) in self.snapshot.workspaces.iter().enumerate() {
            if ws.pinned && keep.contains(&index) {
                continue;
            }
            let mut next = ws.clone();
            if next.pinned {
                next.pinned = false;
                next.pinned_at = 0;
            }
            out.push(next);
        }
        self.snapshot.workspaces = out;
        removed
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
                None => inner.events.push_back(Event::Error { action_id: None, message: format!("未找到会话 {id}") }),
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
                    inner.events.push_back(Event::Error { action_id: None, message: format!("未找到会话 {thread_id}") });
                }
            }
            Command::ThreadCreate { workspace_id, action_id } => {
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
                    workspace_id: workspace_id.clone(),
                    title: thread.title.clone(),
                    status: ThreadStatus::Idle,
                    updated_at: "刚刚".into(),
                    unread: false,
                    branch: None,
                    activity_at_ms: 0,
                };
                inner.threads.insert(id, thread.clone());
                inner.snapshot.threads.push(summary);
                let threads = inner
                    .snapshot
                    .threads
                    .iter()
                    .filter(|summary| summary.workspace_id == workspace_id)
                    .cloned()
                    .collect();
                inner.events.push_back(Event::ThreadsChanged {
                    workspace_id: Some(workspace_id),
                    threads,
                });
                inner.events.push_back(Event::ThreadCreated { action_id, thread: thread.clone() });
                inner.events.push_back(Event::ThreadChanged { thread });
            }
            Command::ThreadFork { id, action_id } => {
                if let Some(source) = inner.threads.get(&id).cloned() {
                    let new_id = ThreadId::new(format!("th-fork-{}", inner.threads.len() + 1));
                    let thread = Thread { id: new_id.clone(), title: format!("{}（副本）", source.title), ..source };
                    let summary = ThreadSummary {
                        id: new_id.clone(),
                        workspace_id: thread.workspace_id.clone(),
                        title: thread.title.clone(),
                        status: thread.status,
                        updated_at: "刚刚".into(),
                        unread: false,
                        branch: None,
                        activity_at_ms: 0,
                    };
                    inner.threads.insert(new_id, thread.clone());
                    inner.snapshot.threads.push(summary);
                    let threads = inner.snapshot.threads.clone();
                    inner.events.push_back(Event::ThreadsChanged { workspace_id: None, threads });
                    inner.events.push_back(Event::ThreadCreated { action_id, thread: thread.clone() });
                    inner.events.push_back(Event::ThreadChanged { thread });
                } else {
                    inner.events.push_back(Event::Error {
                        action_id: Some(action_id),
                        message: format!("未找到会话 {id}"),
                    });
                }
            }
            Command::WorkspaceAdd { path, action_id } => {
                let workspace = if let Some(existing) =
                    inner.snapshot.workspaces.iter().find(|workspace| workspace.path == path).cloned()
                {
                    existing
                } else {
                    let name = path.rsplit('/').next().unwrap_or(&path).to_owned();
                    let id = WorkspaceId::new(format!("ws-new-{}", inner.snapshot.workspaces.len() + 1));
                    let workspace = Workspace { id, name, path, pinned: false, thread_count: 0, exists: true, added_at: 0, pinned_at: 0 };
                    inner.snapshot.workspaces.push(workspace.clone());
                    workspace
                };
                let workspaces = inner.snapshot.workspaces.clone();
                inner.events.push_back(Event::WorkspacesChanged { workspaces });
                inner.events.push_back(Event::WorkspaceAdded { action_id, workspace });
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
                    inner.events.push_back(Event::Error { action_id: None, message: format!("审批请求 {request_id} 不存在") });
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
                    ws.pinned_at = if pinned { now_ms() } else { 0 };
                    let workspaces = inner.snapshot.workspaces.clone();
                    inner.events.push_back(Event::WorkspacesChanged { workspaces });
                }
            }
            Command::WorkspacePinRequest { id, pinned, action_id } => {
                let (evicted, unpinned) = inner.pin_request(&id, pinned);
                let event = inner.workspace_ops_event(action_id, evicted, unpinned);
                inner.events.push_back(event);
            }
            Command::WorkspaceReorder { paths, action_id } => {
                inner.reorder(&paths);
                let event = inner.workspace_ops_event(action_id, 0, 0);
                inner.events.push_back(event);
            }
            Command::SettingsUpdate { pinned_max, attention_read_limit, action_id } => {
                if let Some(value) = pinned_max {
                    inner.snapshot.pinned_max = value.clamp(1, 9);
                }
                if let Some(value) = attention_read_limit {
                    inner.snapshot.attention_read_limit = value.clamp(0, 9);
                }
                let unpinned = inner.trim_pins();
                let event = inner.workspace_ops_event(action_id, 0, unpinned);
                inner.events.push_back(event);
            }
            Command::ThreadListPage { workspace_id, query, archived, cursor, append, action_id } => {
                let q = query.trim().to_lowercase();
                let threads: Vec<ThreadSummary> = inner
                    .snapshot
                    .threads
                    .iter()
                    .filter(|thread| {
                        workspace_id.as_ref().is_none_or(|ws| &thread.workspace_id == ws)
                    })
                    .filter(|thread| {
                        q.is_empty() || thread.title.to_lowercase().contains(&q)
                    })
                    .cloned()
                    .collect();
                inner.events.push_back(Event::ThreadsPage {
                    action_id,
                    workspace_id,
                    query,
                    archived,
                    cursor,
                    next_cursor: None,
                    threads,
                    replace: !append,
                });
            }
            Command::ThreadRead { id, action_id } => {
                match inner.threads.get(&id).cloned() {
                    Some(thread) => inner.events.push_back(Event::ThreadReadLoaded { action_id, thread }),
                    None => inner.events.push_back(Event::Error {
                        action_id: Some(action_id),
                        message: format!("未找到会话 {id}"),
                    }),
                }
            }
            Command::ThreadList { workspace_id, query } => {
                let q = query.trim().to_lowercase();
                let threads: Vec<ThreadSummary> = inner
                    .snapshot
                    .threads
                    .iter()
                    .filter(|thread| {
                        workspace_id.as_ref().is_none_or(|ws| &thread.workspace_id == ws)
                    })
                    .filter(|thread| q.is_empty() || thread.title.to_lowercase().contains(&q))
                    .cloned()
                    .collect();
                inner.events.push_back(Event::ThreadsChanged { workspace_id, threads });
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
    fn thread_create_emits_a_workspace_scoped_summary_page_and_correlated_result() {
        let core = MockCore::standard();
        core.send(Command::ThreadCreate {
            workspace_id: "ws-cdx".into(),
            action_id: "ui-create".into(),
        });
        let events = drain_into(&core);
        let changed = events
            .iter()
            .find_map(|event| match event {
                Event::ThreadsChanged { workspace_id, threads } => {
                    Some((workspace_id.clone(), threads.clone()))
                }
                _ => None,
            })
            .expect("ThreadsChanged");
        assert_eq!(changed.0, Some(WorkspaceId::new("ws-cdx")));
        assert!(!changed.1.is_empty());
        assert!(changed.1.iter().all(|thread| thread.workspace_id.as_str() == "ws-cdx"));
        assert!(events.iter().any(|event| matches!(
            event,
            Event::ThreadCreated { action_id, .. } if action_id.as_str() == "ui-create"
        )));
    }

    #[test]
    fn workspace_add_emits_the_new_workspace_list() {
        let core = MockCore::standard();
        core.send(Command::WorkspaceAdd { path: "/tmp/demo-repo".into(), action_id: "ui-1".into() });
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
        core.emit(Event::Error { action_id: None, message: "later".into() });
        let events = drain_into(&core);
        assert!(matches!(events[0], Event::ConnectionState { state: ConnectionState::Connecting }));
        assert!(matches!(events[1], Event::Error { .. }));
    }
}
