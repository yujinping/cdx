//! UI state: the single mutable model the views read, plus the bridge to the core.

use std::collections::{HashMap, HashSet, VecDeque};
use std::path::PathBuf;
use std::sync::{Arc, Mutex};

use cdx_contract::{
    ApprovalDecision, Command, ConnectionState, CoreHandle, Event, FileDiff, FileNode,
    Item, ItemId, PermissionMode, StateSnapshot, Thread, ThreadId, ThreadSummary,
    Turn, TurnId, TurnStatus, WorkspaceId,
};

use crate::preferences::UiPreferences;
use crate::workspace_tree::{SessionLimit, WorkspaceSort, WorkspaceViewMode};
use cdx_core::fixtures;
use cdx_core::mock::MockCore;
use rune::{TextEdit, Waker};

/// The most events one frame may apply. Remaining events stay in this state and wake the next
/// frame, keeping a fast token stream from blocking input, layout or painting for unbounded time.
pub const EVENT_BUDGET: usize = 512;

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
    RenameThread,
    Confirm,
}

/// Which popover menu is open above the composer.
#[derive(Clone, PartialEq, Eq, Debug)]
pub enum MenuKind {
    Permission,
    Model,
    WorkspaceView,
    Workspace(WorkspaceId),
    Thread(ThreadId),
    Inspector,
}

/// Destructive or expensive actions that wait for the unified confirmation dialog.
#[derive(Clone, PartialEq, Eq, Debug)]
pub enum ConfirmAction {
    RemoveWorkspace(WorkspaceId),
    DeleteThread(ThreadId),
    CompactThread(ThreadId),
}

/// Holds the Rune waker until runtime setup installs it. The core can be constructed before the
/// runtime exists; events that arrive in that window are picked up by the first frame.
pub struct WakeSlot {
    waker: Mutex<Option<Waker>>,
}

impl WakeSlot {
    pub fn new() -> Arc<Self> {
        Arc::new(Self { waker: Mutex::new(None) })
    }

    pub fn install(&self, waker: Waker) {
        *self.waker.lock().expect("waker slot poisoned") = Some(waker.clone());
        // A producer may have enqueued an event before setup ran, when no waker was installed.
        // One initial wake guarantees the first frame drains that event.
        waker();
    }

    pub fn wake(&self) {
        if let Some(waker) = self.waker.lock().expect("waker slot poisoned").as_ref() {
            waker();
        }
    }
}

#[derive(Clone, Debug, PartialEq)]
pub struct FilePreview {
    pub path: String,
    pub content: Option<String>,
    pub binary: bool,
    pub size: u64,
}

#[derive(Clone, Debug, PartialEq)]
pub struct GitDiffPreview {
    pub workspace_id: WorkspaceId,
    pub path: String,
    pub diff: FileDiff,
}

pub struct State {
    pub core: Arc<dyn CoreHandle>,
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
    /// Lazily loaded file tree root for the selected workspace.
    pub files_root: Option<FileNode>,
    pub files_workspace: Option<WorkspaceId>,
    pub expanded: HashSet<String>,
    pub selected_file: Option<String>,
    pub file_preview: Option<FilePreview>,
    pub git_diff_preview: Option<GitDiffPreview>,
    pub permission: PermissionMode,
    pub model: String,
    pub menu: Option<MenuKind>,
    pub limit_submenu_open: bool,
    pub workspace_view: WorkspaceViewMode,
    pub workspace_sort: WorkspaceSort,
    pub session_limit: SessionLimit,
    pub workspace_expanded: HashMap<String, bool>,
    /// Most recently opened/completed threads shown in the attention view (newest last).
    pub attention_read_queue: Vec<ThreadId>,
    /// `None` keeps test and snapshot modes from touching the user's state directory.
    pub prefs_path: Option<PathBuf>,
    prefs_warning_shown: bool,
    pub rename_input: TextEdit,
    pub rename_target: Option<ThreadId>,
    pub confirm_dialog: Option<ConfirmAction>,
    /// Request ids that still need a UI answer. The approval cards disable their buttons while a
    /// request is being submitted and re-enable only if the core rejects the submission.
    pub pending_requests: HashSet<String>,
    submitted_requests: HashSet<String>,
    pending_events: VecDeque<Event>,
    active_item_index: HashMap<ItemId, (usize, usize)>,
    awaiting_new_thread: bool,
    awaiting_new_workspace: bool,
    /// Mock/snapshot modes use the bundled demo fixtures and simulated reply timer.
    demo_fixtures: bool,
    wake: Arc<WakeSlot>,
    mock_core: Option<Arc<MockCore>>,
    shutting_down: bool,
    /// When the mock core should finish the turn the user just sent (seconds since start).
    pub reply_at: Option<f64>,
}

impl State {
    /// Construct a state around any core. Startup is event-driven: no snapshot or thread is
    /// assumed to exist until the core emits `Ready`.
    pub fn new(core: Arc<dyn CoreHandle>, scene: Scene) -> Self {
        Self::new_with_wake(core, scene, WakeSlot::new())
    }

    pub fn new_with_wake(core: Arc<dyn CoreHandle>, scene: Scene, wake: Arc<WakeSlot>) -> Self {
        let mut s = State {
            core,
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
            files_root: None,
            files_workspace: None,
            expanded: HashSet::new(),
            selected_file: None,
            file_preview: None,
            git_diff_preview: None,
            permission: PermissionMode::WorkspaceWrite,
            model: "gpt-5-codex".to_owned(),
            menu: None,
            limit_submenu_open: false,
            workspace_view: WorkspaceViewMode::default(),
            workspace_sort: WorkspaceSort::default(),
            session_limit: SessionLimit::default(),
            workspace_expanded: HashMap::new(),
            attention_read_queue: Vec::new(),
            prefs_path: None,
            prefs_warning_shown: false,
            rename_input: TextEdit::new(""),
            rename_target: None,
            confirm_dialog: None,
            pending_requests: HashSet::new(),
            submitted_requests: HashSet::new(),
            pending_events: VecDeque::new(),
            active_item_index: HashMap::new(),
            awaiting_new_thread: false,
            awaiting_new_workspace: false,
            demo_fixtures: false,
            wake,
            mock_core: None,
            shutting_down: false,
            reply_at: None,
        };
        s.bootstrap();
        s
    }

    /// Build the in-memory demo state used by interaction tests and snapshot tooling.
    pub fn new_mock(core: MockCore, scene: Scene) -> Self {
        let mock = Arc::new(core);
        let core: Arc<dyn CoreHandle> = mock.clone();
        let mut state = Self::new_with_wake(core, scene, WakeSlot::new());
        state.mock_core = Some(mock);
        state.demo_fixtures = true;
        state.pump();
        if scene == Scene::Error {
            state.connection = ConnectionState::Disconnected;
        }
        state
    }

    fn bootstrap(&mut self) {
        self.dispatch(Command::Bootstrap);
        if self.scene == Scene::Error {
            self.connection = ConnectionState::Disconnected;
        }
    }

    /// Install the runtime waker used by the core's event notifier.
    pub fn setup(&mut self, waker: Waker) {
        self.wake.install(waker);
    }

    /// Queue a command for the core.
    pub fn dispatch(&mut self, cmd: Command) {
        self.core.send(cmd);
    }

    /// Send shutdown once. The core itself is idempotent; this also avoids duplicate sends from
    /// an explicit close hook followed by `Drop`.
    pub fn shutdown(&mut self) {
        if self.shutting_down {
            return;
        }
        self.shutting_down = true;
        self.dispatch(Command::Shutdown);
    }

    /// Load preferences from the core state directory. Production calls this once at startup;
    /// tests and snapshot modes leave `prefs_path` unset and never touch the user directory.
    pub fn install_preferences_path(&mut self, path: PathBuf) {
        let prefs = UiPreferences::load(&path);
        self.workspace_view = prefs.view_mode;
        self.workspace_sort = prefs.sort;
        self.session_limit = prefs.session_limit;
        self.workspace_expanded = prefs.workspace_expanded;
        self.sidebar_open = prefs.sidebar_open;
        self.inspector_open = prefs.inspector_open;
        self.inspector_tab = prefs.inspector_tab;
        self.prefs_path = Some(path);
    }

    fn save_preferences(&mut self) {
        let Some(path) = self.prefs_path.as_ref() else {
            return;
        };
        let prefs = UiPreferences {
            view_mode: self.workspace_view,
            sort: self.workspace_sort,
            session_limit: self.session_limit,
            workspace_expanded: self.workspace_expanded.clone(),
            sidebar_open: self.sidebar_open,
            inspector_open: self.inspector_open,
            inspector_tab: self.inspector_tab,
        };
        if let Err(message) = prefs.save(path) {
            if !self.prefs_warning_shown {
                self.toast = Some(message);
                self.prefs_warning_shown = true;
            }
        }
    }

    pub fn set_workspace_view(&mut self, mode: WorkspaceViewMode) {
        if self.workspace_view != mode {
            self.workspace_view = mode;
            self.save_preferences();
        }
        self.menu = None;
        self.limit_submenu_open = false;
    }

    pub fn set_workspace_sort(&mut self, sort: WorkspaceSort) {
        if self.workspace_sort != sort {
            self.workspace_sort = sort;
            self.save_preferences();
        }
        self.menu = None;
        self.limit_submenu_open = false;
    }

    pub fn set_session_limit(&mut self, limit: SessionLimit) {
        let normalized = SessionLimit::new(limit.enabled, limit.count);
        if self.session_limit != normalized {
            self.session_limit = normalized;
            self.save_preferences();
        }
        self.menu = None;
        self.limit_submenu_open = false;
    }

    pub fn set_sidebar_open(&mut self, open: bool) {
        if self.sidebar_open != open {
            self.sidebar_open = open;
            self.save_preferences();
        }
    }

    pub fn toggle_sidebar_open(&mut self) {
        self.set_sidebar_open(!self.sidebar_open);
    }

    pub fn set_inspector_open(&mut self, open: bool) {
        if self.inspector_open != open {
            self.inspector_open = open;
            self.save_preferences();
        }
    }

    pub fn toggle_inspector_open(&mut self) {
        self.set_inspector_open(!self.inspector_open);
    }

    pub fn set_inspector_tab(&mut self, tab: InspectorTab) {
        if self.inspector_tab != tab {
            self.inspector_tab = tab;
            self.save_preferences();
        }
    }

    pub fn is_workspace_expanded(&self, path: &str) -> bool {
        let active = crate::workspace_tree::active_workspace_path(
            &self.snapshot.workspaces,
            self.active_ws.as_ref(),
        );
        crate::workspace_tree::is_expanded(path, active, &self.workspace_expanded)
    }

    pub fn toggle_workspace_node(&mut self, path: &str) {
        let expanded = !self.is_workspace_expanded(path);
        self.workspace_expanded
            .insert(crate::workspace_tree::normalize_path(path), expanded);
        self.save_preferences();
    }

    fn expand_workspace_path(&mut self, path: &str) {
        crate::workspace_tree::expand_with_ancestors(path, &mut self.workspace_expanded);
        self.save_preferences();
    }

    fn expand_workspace(&mut self, id: &WorkspaceId) {
        if let Some(path) = self
            .snapshot
            .workspaces
            .iter()
            .find(|workspace| &workspace.id == id)
            .map(|workspace| workspace.path.clone())
        {
            self.expand_workspace_path(&path);
        }
    }

    fn clear_file_selection_state(&mut self) {
        self.files_root = None;
        self.files_workspace = None;
        self.expanded.clear();
        self.selected_file = None;
        self.file_preview = None;
        self.git_diff_preview = None;
    }

    /// Select a workspace and load its root directory lazily.
    pub fn select_workspace(&mut self, id: WorkspaceId) {
        let changed = self.active_ws.as_ref() != Some(&id);
        self.active_ws = Some(id);
        if changed {
            self.clear_file_selection_state();
            self.load_files();
        }
    }

    fn load_files(&mut self) {
        let Some(ws_id) = self.active_ws.clone() else {
            self.files_root = None;
            self.files_workspace = None;
            return;
        };
        if self.demo_fixtures {
            let root = fixtures::file_tree();
            for node in &root.children {
                if node.is_dir {
                    self.expand_all(node);
                }
            }
            self.files_root = Some(root);
            self.files_workspace = Some(ws_id);
            self.selected_file =
                Some("desktop-rune/crates/cdx-ui/src/view/timeline.rs".to_owned());
            return;
        }
        let Some(workspace) = self.snapshot.workspaces.iter().find(|w| w.id == ws_id) else {
            return;
        };
        self.files_workspace = Some(ws_id);
        self.dispatch(Command::ListFiles { root: workspace.path.clone(), dir: String::new() });
    }

    fn expand_all(&mut self, node: &FileNode) {
        self.expanded.insert(node.path.clone());
        for child in &node.children {
            if child.is_dir {
                self.expand_all(child);
            }
        }
    }

    /// Expand/collapse a directory. Expanding a real tree fetches only that directory; collapsed
    /// directories retain their already loaded children so reopening them is instant.
    pub fn toggle_directory(&mut self, node: &FileNode) {
        self.toggle_directory_path(&node.path);
    }

    pub fn toggle_directory_path(&mut self, path: &str) {
        if self.expanded.remove(path) {
            return;
        }
        self.expanded.insert(path.to_owned());
        if self.demo_fixtures {
            return;
        }
        let Some(root) = self.workspace_root_for_active_files() else {
            return;
        };
        let dir = relative_to_root(&root, path).unwrap_or_default();
        self.dispatch(Command::ListFiles { root, dir });
    }

    /// Select a file and ask the core for its content. The text is bounded by the core's 2 MiB
    /// read limit and only the most recently selected preview is retained in memory.
    pub fn select_file(&mut self, path: String) {
        self.selected_file = Some(path.clone());
        self.file_preview = None;
        if !self.demo_fixtures {
            self.dispatch(Command::ReadFile { path });
        }
    }

    /// Select a changed file and request its diff from Git.
    pub fn select_changed_file(&mut self, path: String) {
        self.selected_file = Some(path.clone());
        self.git_diff_preview = None;
        let Some(ws) = self.active_ws.clone() else {
            return;
        };
        if !self.demo_fixtures {
            self.dispatch(Command::GitDiff { workspace_id: ws, path });
        }
    }

    fn workspace_root_for_active_files(&self) -> Option<String> {
        let ws = self.files_workspace.as_ref()?;
        self.snapshot.workspaces.iter().find(|w| &w.id == ws).map(|w| w.path.clone())
    }

    fn record_read(&mut self, id: ThreadId) {
        self.attention_read_queue.retain(|seen| seen != &id);
        self.attention_read_queue.push(id);
        if self.attention_read_queue.len() > 3 {
            let overflow = self.attention_read_queue.len() - 3;
            self.attention_read_queue.drain(0..overflow);
        }
    }

    /// Open a conversation: it becomes the active thread and the core sends the full thread.
    pub fn open_thread(&mut self, id: ThreadId) {
        self.open_thread_impl(id, true);
    }

    fn open_thread_impl(&mut self, id: ThreadId, expand_workspace: bool) {
        let mut workspace_path = None;
        let mut was_unread = false;
        let summary_workspace = self
            .snapshot
            .threads
            .iter()
            .find(|t| t.id == id)
            .map(|summary| summary.workspace_id.clone());
        if let Some(workspace_id) = summary_workspace {
            let workspace_changed = self.active_ws.as_ref() != Some(&workspace_id);
            self.active_ws = Some(workspace_id.clone());
            if let Some(summary) = self.snapshot.threads.iter_mut().find(|t| t.id == id) {
                was_unread = summary.unread;
                summary.unread = false;
            }
            workspace_path = self
                .snapshot
                .workspaces
                .iter()
                .find(|workspace| workspace.id == workspace_id)
                .map(|workspace| workspace.path.clone());
            if workspace_changed {
                self.clear_file_selection_state();
                self.load_files();
            }
        }
        if was_unread {
            self.record_read(id.clone());
        }
        if expand_workspace {
            if let Some(path) = workspace_path {
                self.expand_workspace_path(&path);
            }
        }
        self.active_thread = Some(id.clone());
        self.thread = None;
        self.active_item_index.clear();
        self.scene = Scene::Main;
        self.dispatch(Command::ThreadOpen { id });
    }

    /// Create a thread in the selected workspace (or the first one). A completely empty install
    /// opens the add-workspace dialog instead of showing a dead-end toast.
    pub fn create_thread(&mut self) {
        let ws = self
            .active_ws
            .clone()
            .or_else(|| self.snapshot.workspaces.first().map(|workspace| workspace.id.clone()));
        if let Some(ws) = ws {
            self.create_thread_in(ws);
        } else {
            self.dialog = Some(DialogKind::AddWorkspace);
        }
    }

    /// Create a thread in a specific workspace, making that workspace active and expanded first.
    pub fn create_thread_in(&mut self, workspace_id: WorkspaceId) {
        let workspace_changed = self.active_ws.as_ref() != Some(&workspace_id);
        self.active_ws = Some(workspace_id.clone());
        if workspace_changed {
            self.clear_file_selection_state();
            self.load_files();
        }
        self.expand_workspace(&workspace_id);
        self.awaiting_new_thread = true;
        self.dispatch(Command::ThreadCreate { workspace_id });
    }

    /// Ask for a thread rename; the dialog is prefilled with the current title.
    pub fn start_rename_thread(&mut self, id: ThreadId) {
        let title = self
            .snapshot
            .threads
            .iter()
            .find(|thread| thread.id == id)
            .map(|thread| thread.title.clone())
            .or_else(|| {
                self.thread
                    .as_ref()
                    .filter(|thread| thread.id == id)
                    .map(|thread| thread.title.clone())
            })
            .unwrap_or_default();
        self.rename_input = TextEdit::new(title);
        self.rename_input.focused = true;
        self.rename_target = Some(id);
        self.confirm_dialog = None;
        self.menu = None;
        self.dialog = Some(DialogKind::RenameThread);
    }

    pub fn confirm_rename_thread(&mut self) {
        let Some(id) = self.rename_target.take() else {
            self.dialog = None;
            return;
        };
        let title = self.rename_input.text.trim().to_owned();
        let current = self
            .snapshot
            .threads
            .iter()
            .find(|thread| thread.id == id)
            .map(|thread| thread.title.clone())
            .or_else(|| {
                self.thread
                    .as_ref()
                    .filter(|thread| thread.id == id)
                    .map(|thread| thread.title.clone())
            });
        self.dialog = None;
        if !title.is_empty() && current.as_deref() != Some(title.as_str()) {
            self.dispatch(Command::ThreadRename { id, title });
        }
    }

    pub fn request_delete_thread(&mut self, id: ThreadId) {
        self.open_confirm(ConfirmAction::DeleteThread(id));
    }

    pub fn request_compact_thread(&mut self, id: ThreadId) {
        self.open_confirm(ConfirmAction::CompactThread(id));
    }

    pub fn request_remove_workspace(&mut self, id: WorkspaceId) {
        self.open_confirm(ConfirmAction::RemoveWorkspace(id));
    }

    fn open_confirm(&mut self, action: ConfirmAction) {
        self.menu = None;
        self.rename_target = None;
        self.confirm_dialog = Some(action);
        self.dialog = Some(DialogKind::Confirm);
    }

    pub fn cancel_action_dialog(&mut self) {
        self.confirm_dialog = None;
        self.rename_target = None;
        self.dialog = None;
    }

    pub fn confirm_action(&mut self) {
        let Some(action) = self.confirm_dialog.take() else {
            if self.dialog == Some(DialogKind::Confirm) {
                self.dialog = None;
            }
            return;
        };
        self.dialog = None;
        match action {
            ConfirmAction::RemoveWorkspace(id) => {
                self.dispatch(Command::WorkspaceRemove { id });
            }
            ConfirmAction::DeleteThread(id) => {
                self.dispatch(Command::ThreadDelete { id });
            }
            ConfirmAction::CompactThread(id) => {
                self.toast = Some("正在压缩上下文…".into());
                self.dispatch(Command::ThreadCompact { id });
            }
        }
    }

    pub fn fork_thread(&mut self, id: ThreadId) {
        self.menu = None;
        self.awaiting_new_thread = true;
        self.dispatch(Command::ThreadFork { id });
    }

    pub fn archive_thread(&mut self, id: ThreadId) {
        self.menu = None;
        self.dispatch(Command::ThreadArchive { id });
    }

    pub fn toggle_workspace_pin(&mut self, id: WorkspaceId) {
        let pinned = self
            .snapshot
            .workspaces
            .iter()
            .find(|workspace| workspace.id == id)
            .map(|workspace| workspace.pinned)
            .unwrap_or(false);
        self.menu = None;
        self.dispatch(Command::WorkspacePin { id, pinned: !pinned });
    }

    pub fn refresh_threads(&mut self) {
        self.menu = None;
        self.limit_submenu_open = false;
        self.dispatch(Command::ThreadList { workspace_id: None, query: String::new() });
    }

    pub fn refresh_files(&mut self) {
        self.menu = None;
        let Some(root) = self.workspace_root_for_active_files() else {
            return;
        };
        self.dispatch(Command::ListFiles { root, dir: String::new() });
    }

    pub fn refresh_git_status(&mut self) {
        self.menu = None;
        if let Some(workspace_id) = self.active_ws.clone() {
            self.dispatch(Command::GitStatus { workspace_id });
        }
    }

    pub(crate) fn approval_is_pending(&self, request_id: &str) -> bool {
        self.submitted_requests.contains(request_id)
    }

    pub fn respond_approval(&mut self, request_id: &str, decision: ApprovalDecision) {
        if !self.submitted_requests.insert(request_id.to_owned()) {
            return;
        }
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
        self.expand_workspace_path(&path);
        self.awaiting_new_workspace = true;
        self.dispatch(Command::WorkspaceAdd { path });
        self.dialog = None;
    }

    /// Whether more events were drained through the core but remain in the UI budget queue.
    pub fn has_pending_events(&self) -> bool {
        !self.pending_events.is_empty()
    }

    pub fn files(&self) -> &[FileNode] {
        self.files_root.as_ref().map(|root| root.children.as_slice()).unwrap_or(&[])
    }

    pub fn thread_is_empty(&self) -> bool {
        self.thread.is_none()
    }

    /// Drain and apply at most [`EVENT_BUDGET`] events. Adjacent deltas for one item are folded
    /// before they reach the state so a burst still produces at most one visual update.
    pub fn poll_core(&mut self) -> bool {
        let incoming = self.core.drain();
        if incoming.is_empty() && self.pending_events.is_empty() {
            return false;
        }
        for event in incoming {
            self.enqueue_event(event);
        }
        let mut applied = 0;
        while applied < EVENT_BUDGET {
            let Some(event) = self.pending_events.pop_front() else {
                break;
            };
            let _ = self.apply(event);
            applied += 1;
        }
        applied > 0
    }

    fn enqueue_event(&mut self, event: Event) {
        if let Event::ItemDelta { thread_id, item_id, delta } = &event {
            if let Some(Event::ItemDelta { thread_id: last_t, item_id: last_i, delta: last_d }) =
                self.pending_events.back_mut()
            {
                if last_t == thread_id && last_i == item_id {
                    last_d.push_str(delta);
                    return;
                }
            }
        }
        self.pending_events.push_back(event);
    }

    /// Drain until the core is quiet (startup and headless tests).
    pub fn pump(&mut self) {
        for _ in 0..4096 {
            if !self.poll_core() {
                break;
            }
        }
    }

    fn apply(&mut self, ev: Event) -> bool {
        match ev {
            Event::Ready(snapshot) => {
                self.connection = snapshot.connection;
                self.snapshot = snapshot;
                if self.active_ws.is_none() {
                    if let Some(ws) = self.snapshot.workspaces.first() {
                        self.active_ws = Some(ws.id.clone());
                    }
                }
                self.load_files();
                if self.scene == Scene::Main && self.active_thread.is_none() {
                    let candidate = self
                        .active_ws
                        .as_ref()
                        .and_then(|ws| self.snapshot.threads.iter().find(|t| &t.workspace_id == ws))
                        .or_else(|| self.snapshot.threads.first())
                        .map(|t| t.id.clone());
                    if let Some(id) = candidate {
                        self.open_thread_impl(id, false);
                    }
                }
                true
            }
            Event::WorkspacesChanged { workspaces } => {
                let old_ids: HashSet<_> =
                    self.snapshot.workspaces.iter().map(|workspace| workspace.id.clone()).collect();
                let new_paths: Vec<String> = if self.awaiting_new_workspace {
                    workspaces
                        .iter()
                        .filter(|workspace| !old_ids.contains(&workspace.id))
                        .map(|workspace| workspace.path.clone())
                        .collect()
                } else {
                    Vec::new()
                };
                self.snapshot.workspaces = workspaces;
                if !new_paths.is_empty() {
                    self.awaiting_new_workspace = false;
                    for path in new_paths {
                        self.expand_workspace_path(&path);
                    }
                }
                if let Some(ws) = &self.active_ws {
                    if !self.snapshot.workspaces.iter().any(|w| &w.id == ws) {
                        self.active_ws = self.snapshot.workspaces.first().map(|w| w.id.clone());
                        self.clear_file_selection_state();
                        self.load_files();
                    }
                }
                true
            }
            Event::ThreadsChanged { workspace_id, threads } => {
                match workspace_id {
                    Some(ws) => {
                        self.snapshot.threads.retain(|t| t.workspace_id != ws);
                        self.snapshot.threads.extend(threads);
                    }
                    None => self.snapshot.threads = threads,
                }
                true
            }
            Event::ThreadChanged { thread } => {
                self.upsert_summary_from_thread(&thread);
                let accept_new = self.awaiting_new_thread
                    && self.active_thread.as_ref().is_none_or(|id| id != &thread.id);
                let was_other = self.active_thread.as_ref() != Some(&thread.id);
                if !was_other || accept_new {
                    self.awaiting_new_thread = false;
                    if was_other || accept_new {
                        self.expand_workspace(&thread.workspace_id);
                    }
                    self.active_thread = Some(thread.id.clone());
                    self.active_item_index.clear();
                    self.remember_pending(&thread);
                    self.thread = Some(thread);
                    true
                } else {
                    false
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
                true
            }
            Event::TurnStarted { thread_id, turn_id } => {
                let Some(thread) = self.thread.as_mut().filter(|t| t.id == thread_id) else {
                    return false;
                };
                if !thread.turns.iter().any(|t| t.id == turn_id) {
                    thread.turns.push(Turn {
                        id: turn_id,
                        user: None,
                        items: Vec::new(),
                        status: TurnStatus::Running,
                    });
                }
                true
            }
            Event::ItemUpserted { thread_id, turn_id, item_id, item } => {
                if self.thread.as_ref().is_none_or(|t| t.id != thread_id) {
                    return false;
                }
                self.upsert_active_item(turn_id, item_id, item)
            }
            Event::ItemDelta { thread_id, item_id, delta } => {
                if self.thread.as_ref().is_none_or(|t| t.id != thread_id) || delta.is_empty() {
                    return false;
                }
                let Some(&(turn_index, item_index)) = self.active_item_index.get(&item_id) else {
                    return false;
                };
                let Some(thread) = self.thread.as_mut() else {
                    return false;
                };
                let Some(item) = thread
                    .turns
                    .get_mut(turn_index)
                    .and_then(|turn| turn.items.get_mut(item_index))
                else {
                    return false;
                };
                let target = match item {
                    Item::AgentMessage { text } | Item::Reasoning { text } => text,
                    Item::CommandExecution { output, .. } => output,
                    Item::UserMessage { text, .. } => text,
                    Item::Error { message } => message,
                    _ => return false,
                };
                target.push_str(&delta);
                true
            }
            Event::ItemUpdated { thread_id, item } => {
                if self.thread.as_ref().is_none_or(|t| t.id != thread_id) {
                    return false;
                }
                let Some(thread) = self.thread.as_mut() else {
                    return false;
                };
                let Some(turn) = thread.turns.last_mut() else {
                    return false;
                };
                if let Some(existing) = turn
                    .items
                    .iter_mut()
                    .rev()
                    .find(|old| std::mem::discriminant(*old) == std::mem::discriminant(&item))
                {
                    *existing = item;
                } else {
                    turn.items.push(item);
                }
                true
            }
            Event::ItemRemoved { thread_id, item_id, .. } => {
                if self.thread.as_ref().is_none_or(|t| t.id != thread_id) {
                    return false;
                }
                let Some((turn_index, item_index)) = self.active_item_index.remove(&item_id) else {
                    return false;
                };
                let Some(thread) = self.thread.as_mut() else {
                    return false;
                };
                let Some(turn) = thread.turns.get_mut(turn_index) else {
                    return false;
                };
                if item_index >= turn.items.len() {
                    return false;
                }
                turn.items.remove(item_index);
                for (ti, ii) in self.active_item_index.values_mut() {
                    if *ti == turn_index && *ii > item_index {
                        *ii -= 1;
                    }
                }
                true
            }
            Event::TurnEnded { thread_id, turn_id, status } => {
                let is_current = self.active_thread.as_ref() == Some(&thread_id);
                if is_current {
                    self.record_read(thread_id.clone());
                }
                let Some(thread) = self.thread.as_mut().filter(|t| t.id == thread_id) else {
                    return is_current;
                };
                if let Some(turn) = thread.turns.iter_mut().find(|t| t.id == turn_id) {
                    turn.status = status;
                } else {
                    thread.turns.push(Turn {
                        id: turn_id,
                        user: None,
                        items: Vec::new(),
                        status,
                    });
                }
                true
            }
            Event::RequestResolved { request_id } => {
                self.pending_requests.remove(&request_id);
                self.submitted_requests.remove(&request_id);
                true
            }
            Event::ApprovalRequested { request_id, .. }
            | Event::UserInputRequested { request_id, .. } => {
                self.pending_requests.insert(request_id);
                true
            }
            Event::ConnectionState { state } => {
                self.connection = state;
                true
            }
            Event::FilesChanged { workspace_id, root } => {
                if self.files_workspace.as_ref() != Some(&workspace_id) {
                    return false;
                }
                let workspace_root = self.workspace_root_for_active_files();
                if workspace_root.as_deref() == Some(root.path.as_str()) {
                    self.files_root = Some(match self.files_root.take() {
                        Some(existing) => merge_file_tree(existing, root),
                        None => root,
                    });
                } else if let Some(tree) = self.files_root.as_mut() {
                    replace_directory(tree, root);
                }
                true
            }
            Event::FileRead { path, content, binary, size } => {
                if self.selected_file.as_deref() != Some(path.as_str()) {
                    return false;
                }
                self.file_preview = Some(FilePreview { path, content, binary, size });
                true
            }
            Event::GitStatusLoaded { workspace_id, status } => {
                if let Some(thread) = self.thread.as_mut().filter(|t| t.workspace_id == workspace_id) {
                    thread.git = status;
                }
                true
            }
            Event::GitDiffLoaded { workspace_id, path, diff } => {
                if self.active_ws.as_ref() != Some(&workspace_id)
                    || self.selected_file.as_deref() != Some(path.as_str())
                {
                    return false;
                }
                self.git_diff_preview = Some(GitDiffPreview { workspace_id, path, diff });
                true
            }
            Event::ThreadRemoved { id } => {
                self.snapshot.threads.retain(|t| t.id != id);
                if self.active_thread.as_ref() == Some(&id) {
                    self.active_thread = None;
                    self.thread = None;
                    self.active_item_index.clear();
                }
                true
            }
            Event::Error { message } => {
                self.toast = Some(message);
                true
            }
            // `ItemUpdated` legacy and pending events are handled above. Unknown additive event
            // variants are deliberately ignored rather than panicking an older UI.
            _ => false,
        }
    }

    fn upsert_summary_from_thread(&mut self, thread: &Thread) {
        if let Some(summary) = self.snapshot.threads.iter_mut().find(|t| t.id == thread.id) {
            summary.status = thread.status;
            summary.title = thread.title.clone();
            summary.branch = thread.git.as_ref().map(|g| g.branch.clone()).or(summary.branch.clone());
        } else {
            self.snapshot.threads.push(ThreadSummary {
                id: thread.id.clone(),
                workspace_id: thread.workspace_id.clone(),
                title: thread.title.clone(),
                status: thread.status,
                updated_at: "刚刚".into(),
                unread: false,
                branch: thread.git.as_ref().map(|g| g.branch.clone()),
            });
        }
    }

    fn remember_pending(&mut self, thread: &Thread) {
        for item in thread.turns.iter().flat_map(|turn| &turn.items) {
            match item {
                Item::ApprovalRequest { id, .. } | Item::UserInputRequest { id, .. } => {
                    self.pending_requests.insert(id.clone());
                }
                _ => {}
            }
        }
    }

    fn upsert_active_item(&mut self, turn_id: TurnId, item_id: ItemId, item: Item) -> bool {
        let Some(thread) = self.thread.as_mut() else {
            return false;
        };
        let turn_index = if let Some(index) = thread.turns.iter().position(|t| t.id == turn_id) {
            index
        } else {
            thread.turns.push(Turn {
                id: turn_id,
                user: None,
                items: Vec::new(),
                status: TurnStatus::Running,
            });
            thread.turns.len() - 1
        };
        let turn = &mut thread.turns[turn_index];
        let item_index = if let Some((ti, ii)) = self.active_item_index.get(&item_id).copied() {
            if ti == turn_index && ii < turn.items.len() {
                turn.items[ii] = item;
                ii
            } else {
                let index = turn.items.len();
                turn.items.push(item);
                index
            }
        } else if let Some(index) = turn.items.iter().position(|old| old == &item) {
            // History pages and some reconnect snapshots arrive without item ids. Avoid showing
            // the same completed item twice when its first identified update arrives.
            index
        } else {
            let index = turn.items.len();
            turn.items.push(item);
            index
        };
        self.active_item_index.insert(item_id, (turn_index, item_index));
        true
    }

    /// Whether the newest turn is a user send that the mock core should answer.
    pub fn needs_mock_reply(&self) -> bool {
        self.demo_fixtures
            && self.scene == Scene::Main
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
        if let (Some(thread_id), Some(mock)) = (self.active_thread.clone(), &self.mock_core) {
            mock.finish_turn(&thread_id);
        }
        true
    }
}

impl Drop for State {
    fn drop(&mut self) {
        self.shutdown();
    }
}

fn merge_file_tree(old: FileNode, incoming: FileNode) -> FileNode {
    if !old.is_dir || !incoming.is_dir {
        return incoming;
    }
    let old_children = old.children;
    let mut merged = incoming;
    merged.children = merged
        .children
        .into_iter()
        .map(|child| {
            if child.is_dir {
                if child.children.is_empty() {
                    if let Some(existing) =
                        old_children.iter().find(|old| old.path == child.path && old.is_dir)
                    {
                        return existing.clone();
                    }
                    child
                } else if let Some(existing) =
                    old_children.iter().find(|old| old.path == child.path && old.is_dir)
                {
                    merge_file_tree(existing.clone(), child)
                } else {
                    child
                }
            } else {
                child
            }
        })
        .collect();
    merged
}

fn replace_directory(parent: &mut FileNode, incoming: FileNode) -> bool {
    for child in &mut parent.children {
        if child.path == incoming.path && child.is_dir && incoming.is_dir {
            *child = merge_file_tree(child.clone(), incoming);
            return true;
        }
        if child.is_dir && replace_directory(child, incoming.clone()) {
            return true;
        }
    }
    false
}

fn relative_to_root(root: &str, path: &str) -> Option<String> {
    let root = root.trim_end_matches('/');
    if path == root {
        return Some(String::new());
    }
    path.strip_prefix(root)?.strip_prefix('/').map(str::to_owned)
}

/// Scene constructors used by `AppSpec::init` and `scenes`.
pub fn main_state() -> State {
    if using_tooling_snapshot() {
        return State::new_mock(MockCore::standard(), Scene::Main);
    }
    let wake = WakeSlot::new();
    let notifier = {
        let wake = wake.clone();
        Arc::new(move || wake.wake()) as cdx_core::Notifier
    };
    let config = cdx_core::Config { notifier: Some(notifier), ..Default::default() };
    let state_dir = config.state_dir();
    let core = cdx_core::Core::spawn(config)
        .unwrap_or_else(|err| panic!("无法启动 CDX core：{err}"));
    let mut state = State::new_with_wake(core, Scene::Main, wake);
    state.install_preferences_path(crate::preferences::prefs_path(&state_dir));
    state
}

fn using_tooling_snapshot() -> bool {
    std::env::args_os().skip(1).filter_map(|arg| arg.to_str().map(str::to_owned)).any(|arg| {
        matches!(arg.as_str(), "--scene" | "--snap" | "--tree" | "--plan" | "--html")
            || arg.starts_with("--scene=")
    })
}

#[cfg(test)]
pub(crate) fn test_state() -> State {
    State::new_mock(MockCore::standard(), Scene::Main)
}
