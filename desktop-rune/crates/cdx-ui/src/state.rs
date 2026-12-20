//! UI state: the single mutable model the views read, plus the bridge to the core.

use std::collections::HashSet;
use std::sync::Arc;

use cdx_contract::{
    ApprovalDecision, Command, ConnectionState, CoreHandle, Event, FileNode, PermissionMode,
    StateSnapshot, Thread, ThreadId, TurnStatus, WorkspaceId,
};
use cdx_core::fixtures;
use cdx_core::mock::MockCore;
use rune::TextEdit;

/// Top-level scene of the main column (drives whole-transcript states and `--scene` snapshots).
#[derive(Clone, Copy, PartialEq, Eq, Debug)]
pub enum Scene {
    Main,
    Loading,
    Empty,
    Error,
}

/// Which right-hand inspector page is showing.
#[derive(Clone, Copy, PartialEq, Eq, Debug)]
pub enum InspectorTab {
    Files,
    Changes,
    Overview,
}

/// Which modal is open.
#[derive(Clone, Copy, PartialEq, Eq, Debug)]
pub enum DialogKind {
    AddWorkspace,
    NewThread,
}

/// Which popover menu is open above the composer.
#[derive(Clone, Copy, PartialEq, Eq, Debug)]
pub enum MenuKind {
    Permission,
    Model,
}

pub struct State {
    pub core: Arc<MockCore>,
    pub snapshot: StateSnapshot,
    pub connection: ConnectionState,
    pub active_ws: Option<WorkspaceId>,
    pub active_thread: Option<ThreadId>,
    pub thread: Option<Thread>,
    pub search: TextEdit,
    pub composer: TextEdit,
    pub scene: Scene,
    /// `None` follows the system appearance; `Some(dark)` pins it.
    pub theme_override: Option<bool>,
    pub sidebar_open: bool,
    pub inspector_open: bool,
    /// Left sidebar width in points (dragged via the sidebar resizer).
    pub sidebar_width: f32,
    /// Right inspector width in points (dragged via the inspector resizer).
    pub inspector_width: f32,
    pub inspector_tab: InspectorTab,
    pub dialog: Option<DialogKind>,
    pub dialog_input: TextEdit,
    pub toast: Option<String>,
    /// File tree root children (from core `FilesChanged` / fixtures).
    pub files: Vec<FileNode>,
    pub expanded: HashSet<String>,
    pub selected_file: Option<String>,
    pub permission: PermissionMode,
    pub model: String,
    pub menu: Option<MenuKind>,
    /// When the mock core should finish the turn the user just sent (seconds since start).
    pub reply_at: Option<f64>,
}

impl State {
    pub fn new(core: MockCore, scene: Scene) -> Self {
        let mut s = State {
            core: Arc::new(core),
            snapshot: StateSnapshot::default(),
            connection: ConnectionState::Connecting,
            active_ws: None,
            active_thread: None,
            thread: None,
            search: TextEdit::new(""),
            composer: TextEdit::new(""),
            scene,
            theme_override: None,
            sidebar_open: true,
            inspector_open: true,
            sidebar_width: 264.0,
            inspector_width: 304.0,
            inspector_tab: InspectorTab::Files,
            dialog: None,
            dialog_input: TextEdit::new("~/workspace/yujinping.top/cdx"),
            toast: None,
            files: Vec::new(),
            expanded: HashSet::new(),
            selected_file: None,
            permission: PermissionMode::WorkspaceWrite,
            model: "gpt-5-codex".to_owned(),
            menu: None,
            reply_at: None,
        };
        s.bootstrap();
        s
    }

    fn bootstrap(&mut self) {
        self.dispatch(Command::Bootstrap);
        self.pump();
        match self.scene {
            Scene::Main => {
                let want = ThreadId::new("th-rune-ui");
                let id = if self.snapshot.threads.iter().any(|t| t.id == want) {
                    want
                } else if let Some(first) = self.snapshot.threads.first() {
                    first.id.clone()
                } else {
                    return;
                };
                self.open_thread(id);
                self.pump();
                self.load_files();
            }
            Scene::Loading => {}
            Scene::Empty => {}
            Scene::Error => {
                self.connection = ConnectionState::Disconnected;
            }
        }
    }

    fn load_files(&mut self) {
        let root = fixtures::file_tree();
        for node in &root.children {
            if node.is_dir {
                self.expand_all(node);
            }
        }
        self.files = root.children;
        self.selected_file = Some("desktop-rune/crates/cdx-ui/src/view/timeline.rs".to_owned());
    }

    fn expand_all(&mut self, node: &FileNode) {
        self.expanded.insert(node.path.clone());
        for child in &node.children {
            if child.is_dir {
                self.expand_all(child);
            }
        }
    }

    /// Queue a command for the core.
    pub fn dispatch(&mut self, cmd: Command) {
        self.core.send(cmd);
    }

    /// Open a conversation: it becomes the active thread and the core sends the full thread.
    pub fn open_thread(&mut self, id: ThreadId) {
        if let Some(summary) = self.snapshot.threads.iter().find(|t| t.id == id) {
            self.active_ws = Some(summary.workspace_id.clone());
        }
        self.active_thread = Some(id.clone());
        self.scene = Scene::Main;
        self.dispatch(Command::ThreadOpen { id });
    }

    pub fn respond_approval(&mut self, request_id: &str, decision: ApprovalDecision) {
        self.dispatch(Command::RespondApproval { request_id: request_id.to_owned(), decision });
    }

    pub fn set_permission(&mut self, mode: PermissionMode) {
        self.permission = mode;
        if let Some(id) = self.active_thread.clone() {
            self.dispatch(Command::SetPermissionMode { thread_id: id, mode });
        }
        self.menu = None;
    }

    pub fn set_model(&mut self, model: &str) {
        self.model = model.to_owned();
        if let Some(id) = self.active_thread.clone() {
            self.dispatch(Command::SetModel { thread_id: id, model: self.model.clone() });
        }
        self.menu = None;
    }

    /// Trim, send and clear the composer. Returns whether a message was sent.
    pub fn send_composer(&mut self) -> bool {
        let text = self.composer.text.trim().to_owned();
        if text.is_empty() {
            return false;
        }
        let Some(thread_id) = self.active_thread.clone() else {
            self.toast = Some("先选择一个会话".into());
            return false;
        };
        self.dispatch(Command::SendMessage { thread_id, text, images: Vec::new() });
        self.composer = TextEdit::new("");
        true
    }

    /// The add-workspace dialog's confirm action.
    pub fn confirm_add_workspace(&mut self) {
        let path = self.dialog_input.text.trim().to_owned();
        if path.is_empty() {
            return;
        }
        self.dispatch(Command::WorkspaceAdd { path: path.clone() });
        self.dialog = None;
        self.toast = Some(format!("已添加工作区 {path}"));
    }

    /// Drain the core once, applying every event to this state.
    pub fn poll_core(&mut self) -> bool {
        let events = self.core.drain();
        if events.is_empty() {
            return false;
        }
        for ev in events {
            self.apply(ev);
        }
        true
    }

    /// Drain until the core is quiet (startup and headless tests).
    pub fn pump(&mut self) {
        for _ in 0..16 {
            if !self.poll_core() {
                break;
            }
        }
    }

    fn apply(&mut self, ev: Event) {
        match ev {
            Event::Ready(snapshot) => {
                self.connection = snapshot.connection;
                self.snapshot = snapshot;
            }
            Event::WorkspacesChanged { workspaces } => self.snapshot.workspaces = workspaces,
            Event::ThreadsChanged { threads, .. } => self.snapshot.threads = threads,
            Event::ThreadChanged { thread } => {
                if let Some(summary) = self.snapshot.threads.iter_mut().find(|t| t.id == thread.id) {
                    summary.status = thread.status;
                    summary.title = thread.title.clone();
                }
                if self.active_thread.as_ref() == Some(&thread.id) || self.thread.is_none() {
                    self.thread = Some(thread);
                }
            }
            Event::ThreadStatusChanged { thread_id, status } => {
                if let Some(summary) = self.snapshot.threads.iter_mut().find(|t| t.id == thread_id) {
                    summary.status = status;
                }
                if let Some(thread) = self.thread.as_mut() {
                    if thread.id == thread_id {
                        thread.status = status;
                    }
                }
            }
            Event::ConnectionState { state } => self.connection = state,
            Event::FilesChanged { root, .. } => self.files = root.children,
            Event::Error { message } => {
                self.toast = Some(message);
            }
            Event::ApprovalRequested { thread_id, .. } => {
                // Re-open the thread so the approval card shows up in the timeline.
                if self.active_thread.as_ref() == Some(&thread_id) {
                    self.dispatch(Command::ThreadOpen { id: thread_id });
                }
            }
            Event::UserInputRequested { thread_id, .. } => {
                if self.active_thread.as_ref() == Some(&thread_id) {
                    self.dispatch(Command::ThreadOpen { id: thread_id });
                }
            }
            _ => {}
        }
    }

    /// Whether the newest turn is a user send that the mock core should answer.
    pub fn needs_mock_reply(&self) -> bool {
        self.scene == Scene::Main
            && self.reply_at.is_none()
            && self.thread.as_ref().is_some_and(|t| {
                t.turns
                    .iter()
                    .rev()
                    .find(|turn| turn.status == TurnStatus::Running)
                    .is_some_and(|turn| turn.items.is_empty())
            })
    }

    /// Advance mock-only timers (the simulated agent reply after a send).
    pub fn tick(&mut self, now: f64) -> bool {
        let Some(due) = self.reply_at else {
            return false;
        };
        if now < due {
            return false;
        }
        self.reply_at = None;
        if let Some(thread_id) = self.active_thread.clone() {
            self.core.finish_turn(&thread_id);
        }
        true
    }
}

// Scene constructors used by `AppSpec::init` and `scenes`.
pub fn main_state() -> State {
    State::new(MockCore::standard(), Scene::Main)
}
