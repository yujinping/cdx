//! UI state: the single mutable model the views read, plus the bridge to the core.

use std::collections::{HashMap, HashSet, VecDeque};
use std::path::PathBuf;
use std::sync::{Arc, Mutex};

use cdx_contract::{
    ActionId, ApprovalDecision, Command, ConnectionState, CoreHandle, Event, FileDiff, FileNode,
    Item, ItemId, PermissionMode, StateSnapshot, Thread, ThreadId, ThreadSummary,
    Turn, TurnId, TurnStatus, Workspace, WorkspaceId,
};

use crate::preferences::UiPreferences;
use crate::workspace_tree::{
    build_workspace_nodes, build_workspace_nodes_visible, has_expanded_workspace, tree_parent_path,
    SessionLimit, TreeParent, WorkspaceSort, WorkspaceViewMode, WorkspaceVisibility,
};
use crate::workspace_order;
use cdx_core::fixtures;
use cdx_core::mock::MockCore;
use rune::{TextEdit, Waker};

/// The most events one frame may apply. Remaining events stay in this state and wake the next
/// frame, keeping a fast token stream from blocking input, layout or painting for unbounded time.
pub const EVENT_BUDGET: usize = 512;

/// The UI retains and renders at most this many bytes of one text file preview.
pub const FILE_PREVIEW_LIMIT: usize = 256 * 1024;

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
    WorkspacePath(String),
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
    /// The retained text is a safe UTF-8 prefix of a larger file.
    pub truncated: bool,
}

#[derive(Clone, Debug, PartialEq, Eq)]
struct PendingThreadActivation {
    action_id: ActionId,
    workspace_id: WorkspaceId,
}

#[derive(Clone, Debug, PartialEq, Eq)]
struct PendingWorkspaceAdd {
    action_id: ActionId,
}

/// A local side effect that must go through Rune's transaction, never a direct platform call.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum PlatformRequest {
    Copy(String),
    OpenTerminal(String),
    Reveal(String),
    SaveFile { filename: String, content: String },
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum ExportFormat {
    Markdown,
    Json,
}

#[derive(Clone, Debug, PartialEq, Eq)]
struct PendingExport {
    action_id: ActionId,
    format: ExportFormat,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
enum RemovalKind {
    Archive,
    Delete,
}

#[derive(Clone, Debug, PartialEq, Eq)]
struct PendingRemoval {
    id: ThreadId,
    kind: RemovalKind,
}

#[derive(Clone, Debug, PartialEq, Eq)]
struct PendingSettings {
    action_id: ActionId,
    previous_pinned_max: usize,
    previous_attention_read_limit: usize,
    previous_read_queue: Vec<ThreadId>,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct DragWorkspace {
    pub path: String,
    pub parent: Option<String>,
    pub pinned: bool,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct WorkspaceDropState {
    pub target: String,
    pub after: bool,
    pub allowed: bool,
}

/// Result of the search debounce timer for this frame.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct SearchTick {
    pub dispatched: bool,
    pub wake_after: Option<f64>,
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
    pub(crate) file_request: Option<ActionId>,
    pub file_preview_error: Option<String>,
    pub(crate) git_diff_request: Option<ActionId>,
    pub git_diff_preview_error: Option<String>,
    pub permission: PermissionMode,
    pub model: String,
    pub menu: Option<MenuKind>,
    /// Window point for a context menu opened by a secondary press.
    pub menu_point: Option<(f32, f32)>,
    pub limit_submenu_open: bool,
    /// Open state of the two sidebar settings dropdowns in the inspector overview.
    pub pinned_max_select: rune_kit::SelectState,
    pub attention_read_limit_select: rune_kit::SelectState,
    pub workspace_view: WorkspaceViewMode,
    pub workspace_sort: WorkspaceSort,
    pub session_limit: SessionLimit,
    pub workspace_expanded: HashMap<String, bool>,
    /// Most recently opened/completed threads shown in the attention view (newest last).
    pub attention_read_queue: Vec<ThreadId>,
    pub pinned_max: usize,
    pub attention_read_limit: usize,
    pub archived_view: bool,
    pub switching_thread: Option<ThreadId>,
    pub threads_loading: bool,
    /// Whether the sidebar list viewport was within 120 pt of its bottom on the last report.
    pub scroll_near_bottom: bool,
    pub drag: Option<DragWorkspace>,
    pub workspace_drop: Option<WorkspaceDropState>,
    pub pending_platform: VecDeque<PlatformRequest>,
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
    pending_thread_activation: Option<PendingThreadActivation>,
    pending_workspace_add: Option<PendingWorkspaceAdd>,
    pending_workspace_remove: Option<WorkspaceId>,
    pending_pin: Option<(ActionId, bool)>,
    pending_reorder: Option<ActionId>,
    pub(crate) reorder_snapshot: Option<Vec<Workspace>>,
    pending_settings: Option<PendingSettings>,
    pending_export: Option<PendingExport>,
    pending_removal: Option<PendingRemoval>,
    thread_page_action: Option<ActionId>,
    search_applied: String,
    search_pending: String,
    search_due: Option<f64>,
    action_seq: u64,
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
            file_request: None,
            file_preview_error: None,
            git_diff_request: None,
            git_diff_preview_error: None,
            permission: PermissionMode::WorkspaceWrite,
            model: "gpt-5-codex".to_owned(),
            menu: None,
            menu_point: None,
            limit_submenu_open: false,
            pinned_max_select: rune_kit::SelectState::default(),
            attention_read_limit_select: rune_kit::SelectState::default(),
            workspace_view: WorkspaceViewMode::default(),
            workspace_sort: WorkspaceSort::default(),
            session_limit: SessionLimit::default(),
            workspace_expanded: HashMap::new(),
            attention_read_queue: Vec::new(),
            pinned_max: 3,
            attention_read_limit: 3,
            archived_view: false,
            switching_thread: None,
            threads_loading: false,
            scroll_near_bottom: false,
            drag: None,
            workspace_drop: None,
            pending_platform: VecDeque::new(),
            prefs_path: None,
            prefs_warning_shown: false,
            rename_input: TextEdit::new(""),
            rename_target: None,
            confirm_dialog: None,
            pending_requests: HashSet::new(),
            submitted_requests: HashSet::new(),
            pending_events: VecDeque::new(),
            active_item_index: HashMap::new(),
            pending_thread_activation: None,
            pending_workspace_add: None,
            pending_workspace_remove: None,
            pending_pin: None,
            pending_reorder: None,
            reorder_snapshot: None,
            pending_settings: None,
            pending_export: None,
            pending_removal: None,
            thread_page_action: None,
            search_applied: String::new(),
            search_pending: String::new(),
            search_due: None,
            action_seq: 0,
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

    /// Close any open menu overlay (including its limit submenu and context-menu point) without
    /// touching dialogs. Rune's modal focus machine returns focus to the trigger when the menu
    /// element unmounts on the next commit.
    pub fn dismiss_menu(&mut self) {
        self.menu = None;
        self.limit_submenu_open = false;
        self.menu_point = None;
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

    fn next_action_id(&mut self) -> ActionId {
        self.action_seq = self.action_seq.saturating_add(1);
        ActionId::new(format!("ui-{}", self.action_seq))
    }

    fn clear_file_selection_state(&mut self) {
        self.files_root = None;
        self.files_workspace = None;
        self.expanded.clear();
        self.selected_file = None;
        self.file_preview = None;
        self.file_preview_error = None;
        self.file_request = None;
        self.git_diff_preview = None;
        self.git_diff_preview_error = None;
        self.git_diff_request = None;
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

    /// Replace both file and diff selection state. The inspector uses one selected path across
    /// both tabs, so a new selection must not retain the other tab's payload or in-flight request.
    fn reset_preview_selection(&mut self, path: String) {
        self.selected_file = Some(path);
        self.file_preview = None;
        self.file_preview_error = None;
        self.file_request = None;
        self.git_diff_preview = None;
        self.git_diff_preview_error = None;
        self.git_diff_request = None;
    }

    /// Select a file and ask the core for its content. Each selection has a fresh action id, and
    /// only the matching response can populate the preview.
    pub fn select_file(&mut self, path: String) {
        self.reset_preview_selection(path.clone());
        if self.demo_fixtures {
            return;
        }
        let action_id = self.next_action_id();
        self.file_request = Some(action_id.clone());
        self.dispatch(Command::ReadFile { path, action_id });
    }

    /// Select a changed file and request its diff from Git.
    pub fn select_changed_file(&mut self, path: String) {
        self.reset_preview_selection(path.clone());
        let Some(ws) = self.active_ws.clone() else {
            return;
        };
        if self.demo_fixtures {
            return;
        }
        let action_id = self.next_action_id();
        self.git_diff_request = Some(action_id.clone());
        self.dispatch(Command::GitDiff { workspace_id: ws, path, action_id });
    }

    fn workspace_root_for_active_files(&self) -> Option<String> {
        let ws = self.files_workspace.as_ref()?;
        self.snapshot.workspaces.iter().find(|w| &w.id == ws).map(|w| w.path.clone())
    }

    fn record_read(&mut self, id: ThreadId) {
        self.attention_read_queue = crate::workspace_tree::enqueue_read(
            &self.attention_read_queue,
            &id,
            self.attention_read_limit,
        );
    }

    /// Open a conversation explicitly. This cancels any older create/fork waiting to focus.
    pub fn open_thread(&mut self, id: ThreadId) {
        self.pending_thread_activation = None;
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
        let changed = self.active_thread.as_ref() != Some(&id) || self.thread.is_none();
        self.active_thread = Some(id.clone());
        if changed {
            self.switching_thread = Some(id.clone());
        }
        self.thread = None;
        self.active_item_index.clear();
        self.scene = Scene::Main;
        self.dispatch(Command::ThreadOpen { id });
    }

    /// Apply a complete thread snapshot atomically. The returned thread workspace is
    /// authoritative, so a fork from another workspace always brings the file tree with it.
    fn activate_thread(&mut self, thread: &Thread, expand_workspace: bool) {
        let workspace_changed = self.active_ws.as_ref() != Some(&thread.workspace_id);
        self.active_ws = Some(thread.workspace_id.clone());
        if workspace_changed {
            self.clear_file_selection_state();
            self.load_files();
        }
        if expand_workspace {
            if let Some(path) = self
                .snapshot
                .workspaces
                .iter()
                .find(|workspace| workspace.id == thread.workspace_id)
                .map(|workspace| workspace.path.clone())
            {
                self.expand_workspace_path(&path);
            }
        }
        self.active_thread = Some(thread.id.clone());
        if self.switching_thread.as_ref() == Some(&thread.id) {
            self.switching_thread = None;
        }
        self.active_item_index.clear();
        self.remember_pending(thread);
        self.thread = Some(thread.clone());
        self.scene = Scene::Main;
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

    /// Create a thread in a specific workspace. The old transcript and active workspace remain
    /// untouched until the matching `ThreadCreated` activates the new thread.
    pub fn create_thread_in(&mut self, workspace_id: WorkspaceId) {
        self.expand_workspace(&workspace_id);
        let action_id = self.next_action_id();
        self.pending_thread_activation = Some(PendingThreadActivation {
            action_id: action_id.clone(),
            workspace_id: workspace_id.clone(),
        });
        self.dispatch(Command::ThreadCreate { workspace_id, action_id });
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
                self.pending_workspace_remove = Some(id.clone());
                self.dispatch(Command::WorkspaceRemove { id });
            }
            ConfirmAction::DeleteThread(id) => {
                self.pending_removal = Some(PendingRemoval {
                    id: id.clone(),
                    kind: RemovalKind::Delete,
                });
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
        let workspace_id = self
            .snapshot
            .threads
            .iter()
            .find(|thread| thread.id == id)
            .map(|thread| thread.workspace_id.clone())
            .or_else(|| {
                self.thread
                    .as_ref()
                    .filter(|thread| thread.id == id)
                    .map(|thread| thread.workspace_id.clone())
            })
            .unwrap_or_default();
        self.expand_workspace(&workspace_id);
        let action_id = self.next_action_id();
        self.pending_thread_activation = Some(PendingThreadActivation {
            action_id: action_id.clone(),
            workspace_id,
        });
        self.dispatch(Command::ThreadFork { id, action_id });
    }

    pub fn archive_thread(&mut self, id: ThreadId) {
        self.menu = None;
        self.pending_removal = Some(PendingRemoval { id: id.clone(), kind: RemovalKind::Archive });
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
        let action_id = self.next_action_id();
        self.pending_pin = Some((action_id.clone(), !pinned));
        self.dispatch(Command::WorkspacePinRequest { id, pinned: !pinned, action_id });
    }

    pub fn workspace_path(&self, id: &WorkspaceId) -> Option<String> {
        self.snapshot
            .workspaces
            .iter()
            .find(|workspace| &workspace.id == id)
            .map(|workspace| workspace.path.clone())
    }

    /// Absolute path of the workspace that currently owns the active conversation.
    pub fn active_workspace_path(&self) -> Option<&str> {
        crate::workspace_tree::active_workspace_path(
            &self.snapshot.workspaces,
            self.active_ws.as_ref(),
        )
    }

    /// Query that the server-side thread list is currently filtered by.
    pub fn applied_search_query(&self) -> &str {
        &self.search_applied
    }

    /// Enable the per-workspace session limit (keeping the view menu open) and switch the menu
    /// to its second-level count panel.
    pub fn open_session_limit_panel(&mut self) {
        if !self.session_limit.enabled {
            let next = SessionLimit::new(true, self.session_limit.count);
            if self.session_limit != next {
                self.session_limit = next;
                self.save_preferences();
            }
        }
        self.limit_submenu_open = true;
    }

    /// Derive the payload for a saved workspace row drag. Synthetic and unsaved nodes return
    /// `None` and are therefore not draggable.
    pub fn drag_payload_for(&self, path: &str) -> Option<DragWorkspace> {
        let workspace = self.snapshot.workspaces.iter().find(|w| w.path == path)?;
        Some(DragWorkspace {
            path: path.to_owned(),
            parent: self.tree_parent_of(path),
            pinned: workspace.pinned,
        })
    }

    fn tree_parent_of(&self, path: &str) -> Option<String> {
        let roots = build_workspace_nodes(
            &self.snapshot.workspaces,
            &[],
            WorkspaceViewMode::Tree,
            self.workspace_sort,
            self.session_limit,
            "",
            None,
        );
        match tree_parent_path(&roots, path) {
            TreeParent::Child(parent) => Some(parent),
            _ => None,
        }
    }

    fn same_parent_as_drag(&self, target: &str) -> bool {
        let Some(drag) = &self.drag else { return false };
        if target == drag.path {
            return true;
        }
        self.snapshot.workspaces.iter().any(|w| w.path == target)
            && self.tree_parent_of(target) == drag.parent
    }

    /// Whether a workspace row can accept the active drag at this insertion side.
    pub fn workspace_drop_allowed(&self, target: &str, after: bool) -> bool {
        let _ = after;
        let Some(drag) = &self.drag else { return false };
        let Some(source) = self.snapshot.workspaces.iter().find(|w| w.path == drag.path) else {
            return false;
        };
        let Some(candidate) = self.snapshot.workspaces.iter().find(|w| w.path == target) else {
            return false;
        };
        source.pinned == candidate.pinned && self.same_parent_as_drag(target)
    }

    /// Record the hovered drop target for the active drag.
    pub fn hover_workspace_drop(&mut self, target: &str, after: bool) {
        if self.drag.is_none() {
            return;
        }
        let allowed = self.workspace_drop_allowed(target, after);
        let next = WorkspaceDropState { target: target.to_owned(), after, allowed };
        if self.workspace_drop.as_ref() != Some(&next) {
            self.workspace_drop = Some(next);
        }
    }

    pub fn leave_workspace_drop(&mut self, target: &str) {
        if self.workspace_drop.as_ref().is_some_and(|drop| drop.target == target) {
            self.workspace_drop = None;
        }
    }

    /// Finish a drag without dropping: clear both the payload and the pending insertion marker.
    pub fn end_workspace_drag(&mut self) {
        self.drag = None;
        self.workspace_drop = None;
    }

    /// Drop the active workspace drag onto `target` (`after` = lower half). Reorders optimistically
    /// through [`State::reorder_workspaces`] and returns whether a move was issued.
    pub fn drop_workspace(&mut self, target: &str, after: bool) -> bool {
        let Some(drag) = self.drag.clone() else { return false };
        let allowed = self.workspace_drop_allowed(target, after);
        self.drag = None;
        self.workspace_drop = None;
        if !allowed || drag.path == target {
            return false;
        }
        let list = &self.snapshot.workspaces;
        let from = list.iter().position(|w| w.path == drag.path);
        let to = list.iter().position(|w| w.path == target);
        let (Some(from), Some(to)) = (from, to) else { return false };
        match workspace_order::move_workspace(list, from as i64, to as i64, after) {
            Ok(moved) => {
                let paths: Vec<String> = moved.into_iter().map(|workspace| workspace.path).collect();
                self.reorder_workspaces(paths);
                true
            }
            Err(_) => false,
        }
    }

    /// Apply a validated same-block workspace move optimistically and persist it. The request's
    /// action id lets a failed write restore the exact pre-drag order.
    pub fn reorder_workspaces(&mut self, paths: Vec<String>) {
        let next = workspace_order::reorder_workspaces(&self.snapshot.workspaces, &paths);
        let before = std::mem::replace(&mut self.snapshot.workspaces, next);
        self.reorder_snapshot = Some(before);
        let action_id = self.next_action_id();
        self.pending_reorder = Some(action_id.clone());
        self.dispatch(Command::WorkspaceReorder { paths, action_id });
    }

    pub fn set_pinned_max(&mut self, value: usize) {
        let next = value.clamp(1, 9);
        if next == self.pinned_max {
            return;
        }
        self.dispatch_settings(Some(next), None);
    }

    pub fn set_attention_read_limit(&mut self, value: usize) {
        let next = value.min(9);
        if next == self.attention_read_limit {
            return;
        }
        self.dispatch_settings(None, Some(next));
    }

    fn dispatch_settings(&mut self, pinned_max: Option<usize>, attention_read_limit: Option<usize>) {
        let previous_read_queue = self.attention_read_queue.clone();
        let previous_pinned_max = self.pinned_max;
        let previous_attention_read_limit = self.attention_read_limit;
        if let Some(value) = pinned_max {
            self.pinned_max = value;
        }
        if let Some(value) = attention_read_limit {
            self.attention_read_limit = value;
            self.attention_read_queue =
                crate::workspace_tree::trim_read_queue(&self.attention_read_queue, value);
        }
        let action_id = self.next_action_id();
        self.pending_settings = Some(PendingSettings {
            action_id: action_id.clone(),
            previous_pinned_max,
            previous_attention_read_limit,
            previous_read_queue,
        });
        self.dispatch(Command::SettingsUpdate {
            pinned_max,
            attention_read_limit,
            action_id,
        });
    }

    pub fn refresh_threads(&mut self) {
        self.menu = None;
        self.limit_submenu_open = false;
        let query = self.search.text.trim().to_owned();
        self.search_pending = query.clone();
        self.search_applied = query;
        self.search_due = None;
        self.dispatch_thread_page(false);
    }

    pub fn set_archived_view(&mut self, archived: bool) {
        if self.archived_view == archived {
            return;
        }
        self.archived_view = archived;
        self.menu = None;
        self.limit_submenu_open = false;
        self.dispatch_thread_page(false);
    }

    fn dispatch_thread_page(&mut self, append: bool) -> Option<ActionId> {
        let action_id = self.next_action_id();
        self.thread_page_action = Some(action_id.clone());
        self.threads_loading = true;
        self.dispatch(Command::ThreadListPage {
            workspace_id: None,
            query: if append { self.search_applied.clone() } else { self.search_pending.clone() },
            archived: self.archived_view,
            cursor: if append { self.snapshot.next_cursor.clone() } else { None },
            append,
            action_id: action_id.clone(),
        });
        Some(action_id)
    }

    pub fn load_more_threads(&mut self) -> bool {
        if self.threads_loading || !self.can_load_more_threads() {
            return false;
        }
        let Some(cursor) = self.snapshot.next_cursor.clone() else {
            return false;
        };
        let action_id = self.next_action_id();
        self.thread_page_action = Some(action_id.clone());
        self.threads_loading = true;
        self.dispatch(Command::ThreadListPage {
            workspace_id: None,
            query: self.search_applied.clone(),
            archived: self.archived_view,
            cursor: Some(cursor),
            append: true,
            action_id,
        });
        true
    }

    fn can_load_more_threads(&self) -> bool {
        if self.snapshot.next_cursor.is_none() {
            return false;
        }
        if self.workspace_view == WorkspaceViewMode::Attention {
            return true;
        }
        let active = crate::workspace_tree::active_workspace_path(
            &self.snapshot.workspaces,
            self.active_ws.as_ref(),
        );
        let visibility = WorkspaceVisibility {
            hidden: &self.snapshot.hidden,
            current_workspace: active,
            ignore_hidden: !self.search_applied.is_empty() || self.archived_view,
        };
        let nodes = build_workspace_nodes_visible(
            &self.snapshot.workspaces,
            &self.snapshot.threads,
            self.workspace_view,
            self.workspace_sort,
            self.session_limit,
            "",
            self.active_thread.as_ref(),
            &visibility,
        );
        has_expanded_workspace(&nodes, &|path| self.is_workspace_expanded(path))
    }

    /// Arm, advance or fire the 280 ms trailing-edge search debounce.
    pub fn poll_search(&mut self, now: f64) -> SearchTick {
        let current = self.search.text.trim().to_owned();
        if current != self.search_pending {
            self.search_pending = current;
            if self.search_pending.is_empty() {
                self.search_due = None;
                if !self.search_applied.is_empty() {
                    self.search_applied.clear();
                    self.dispatch_thread_page(false);
                    return SearchTick { dispatched: true, wake_after: None };
                }
            } else if self.search_pending != self.search_applied {
                self.search_due = Some(now + 0.28);
            } else {
                self.search_due = None;
            }
        }
        if self.search_due.is_some_and(|due| now >= due) {
            self.search_due = None;
            if self.search_pending != self.search_applied {
                self.search_applied = self.search_pending.clone();
                self.dispatch_thread_page(false);
                return SearchTick { dispatched: true, wake_after: None };
            }
        }
        SearchTick { dispatched: false, wake_after: self.search_due }
    }

    /// Closing search clears the query immediately and asks the UI to return focus to its button.
    pub fn close_search(&mut self) {
        self.search = TextEdit::new("");
        let changed = !self.search_applied.is_empty() || !self.search_pending.is_empty();
        self.search_pending.clear();
        self.search_applied.clear();
        self.search_due = None;
        if changed {
            self.dispatch_thread_page(false);
        }
    }

    pub fn copy_workspace_path(&mut self, id: &WorkspaceId) {
        if let Some(path) = self.workspace_path(id) {
            self.copy_path_text(path);
        }
    }

    pub fn open_workspace_terminal(&mut self, id: &WorkspaceId) {
        if let Some(path) = self.workspace_path(id) {
            self.open_terminal_path(path);
        }
    }

    pub fn reveal_workspace(&mut self, id: &WorkspaceId) {
        if let Some(path) = self.workspace_path(id) {
            self.reveal_path(path);
        }
    }

    pub fn copy_path_text(&mut self, path: String) {
        self.pending_platform.push_back(PlatformRequest::Copy(path));
        self.toast = Some("已复制绝对路径".into());
        self.menu = None;
    }

    pub fn open_terminal_path(&mut self, path: String) {
        self.pending_platform.push_back(PlatformRequest::OpenTerminal(path));
        self.menu = None;
    }

    pub fn reveal_path(&mut self, path: String) {
        self.pending_platform.push_back(PlatformRequest::Reveal(path));
        self.menu = None;
    }

    pub fn copy_resume_command(&mut self, id: ThreadId) {
        let text = format!("codex resume {}", id.0);
        self.pending_platform.push_back(PlatformRequest::Copy(text.clone()));
        self.toast = Some(format!("已复制：{text}"));
        self.menu = None;
    }

    pub fn export_thread(&mut self, id: ThreadId, format: ExportFormat) {
        self.menu = None;
        let action_id = self.next_action_id();
        self.pending_export = Some(PendingExport { action_id: action_id.clone(), format });
        self.dispatch(Command::ThreadRead { id, action_id });
    }

    /// Thread ids in the exact visual order of the currently expanded sidebar list.
    pub fn visible_thread_order(&self) -> Vec<ThreadId> {
        if self.workspace_view == WorkspaceViewMode::Attention {
            return crate::workspace_tree::build_attention_groups_with_limit(
                &self.snapshot.threads,
                "",
                self.active_thread.as_ref(),
                &self.attention_read_queue,
                self.workspace_sort,
                self.attention_read_limit,
            )
            .into_iter()
            .flat_map(|group| group.thread_ids)
            .collect();
        }
        let active = crate::workspace_tree::active_workspace_path(
            &self.snapshot.workspaces,
            self.active_ws.as_ref(),
        );
        let visibility = WorkspaceVisibility {
            hidden: &self.snapshot.hidden,
            current_workspace: active,
            ignore_hidden: !self.search_applied.is_empty() || self.archived_view,
        };
        let roots = build_workspace_nodes_visible(
            &self.snapshot.workspaces,
            &self.snapshot.threads,
            self.workspace_view,
            self.workspace_sort,
            self.session_limit,
            "",
            self.active_thread.as_ref(),
            &visibility,
        );
        fn walk(s: &State, nodes: &[crate::workspace_tree::WorkspaceNode], out: &mut Vec<ThreadId>) {
            for node in nodes {
                if !s.is_workspace_expanded(&node.path) {
                    continue;
                }
                walk(s, &node.children, out);
                out.extend(node.threads.iter().cloned());
            }
        }
        let mut out = Vec::new();
        walk(self, &roots, &mut out);
        out
    }

    pub fn switch_adjacent_thread(&mut self, delta: isize) -> bool {
        let order = self.visible_thread_order();
        let Some(current) = self.active_thread.as_ref() else {
            return false;
        };
        let Some(index) = order.iter().position(|id| id == current) else {
            return false;
        };
        let Some(next) = index.checked_add_signed(delta).and_then(|i| order.get(i)).cloned() else {
            return false;
        };
        self.open_thread(next);
        true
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
        let action_id = self.next_action_id();
        self.pending_workspace_add = Some(PendingWorkspaceAdd { action_id: action_id.clone() });
        self.dispatch(Command::WorkspaceAdd { path, action_id });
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
                self.pinned_max = self.snapshot.pinned_max.clamp(1, 9);
                self.attention_read_limit = self.snapshot.attention_read_limit.min(9);
                self.attention_read_queue = crate::workspace_tree::trim_read_queue(
                    &self.attention_read_queue,
                    self.attention_read_limit,
                );
                self.threads_loading = false;
                self.thread_page_action = None;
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
                self.snapshot.workspaces = workspaces;
                if let Some(removed) = self.pending_workspace_remove.clone() {
                    if !self.snapshot.workspaces.iter().any(|w| w.id == removed) {
                        self.pending_workspace_remove = None;
                        self.toast = Some(
                            "已从工作区移除，不会删除文件夹；会话仍在历史里".into(),
                        );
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
            Event::WorkspaceAdded { action_id, workspace } => {
                let matched = self
                    .pending_workspace_add
                    .as_ref()
                    .is_some_and(|pending| pending.action_id == action_id);
                if matched {
                    self.pending_workspace_add = None;
                    // Only the path returned by core may become a persisted expansion.
                    self.expand_workspace_path(&workspace.path);
                }
                true
            }
            Event::WorkspaceOpsApplied {
                action_id,
                workspaces,
                hidden,
                pinned_max,
                attention_read_limit,
                evicted,
                unpinned,
            } => {
                self.snapshot.workspaces = workspaces;
                self.snapshot.hidden = hidden;
                self.snapshot.pinned_max = pinned_max;
                self.snapshot.attention_read_limit = attention_read_limit;
                self.pinned_max = pinned_max.clamp(1, 9);
                self.attention_read_limit = attention_read_limit.min(9);
                self.attention_read_queue = crate::workspace_tree::trim_read_queue(
                    &self.attention_read_queue,
                    self.attention_read_limit,
                );
                if self
                    .pending_pin
                    .as_ref()
                    .is_some_and(|(pending, _)| pending == &action_id)
                {
                    self.pending_pin = None;
                    if evicted > 0 {
                        self.toast = Some("已置顶，自动取消 1 个较早的置顶".into());
                    }
                }
                if self.pending_reorder.as_ref() == Some(&action_id) {
                    self.pending_reorder = None;
                    self.reorder_snapshot = None;
                }
                if self
                    .pending_settings
                    .as_ref()
                    .is_some_and(|pending| pending.action_id == action_id)
                {
                    self.pending_settings = None;
                    if unpinned > 0 {
                        self.toast = Some(format!("已取消 {unpinned} 个较早的置顶"));
                    }
                }
                true
            }
            Event::ThreadsPage {
                action_id,
                cursor,
                next_cursor,
                threads,
                replace,
                ..
            } => {
                if self.thread_page_action.as_ref() != Some(&action_id) {
                    return false;
                }
                self.thread_page_action = None;
                self.threads_loading = false;
                if replace {
                    let mut merged = Vec::new();
                    let active = self.active_thread.as_ref();
                    for summary in &self.snapshot.threads {
                        if active == Some(&summary.id) || summary.status.is_active() {
                            upsert_summary_merge(&mut merged, summary.clone());
                        }
                    }
                    for summary in threads {
                        upsert_summary_merge(&mut merged, summary);
                    }
                    self.snapshot.threads = merged;
                } else {
                    for summary in threads {
                        upsert_summary_merge(&mut self.snapshot.threads, summary);
                    }
                    // A server that repeats the same cursor must not create a hot loop on the
                    // next scroll frame.
                    if next_cursor == cursor {
                        self.snapshot.next_cursor = None;
                        return true;
                    }
                }
                let cursor_changed = self.snapshot.next_cursor.as_deref() != next_cursor.as_deref();
                self.snapshot.next_cursor = next_cursor;
                // Go queues `requestAnimationFrame(maybeLoadMoreThreads)` after a successful
                // append: if the viewport is still within 120 pt of the bottom/near it (and the
                // cursor moved), keep filling instead of waiting for another scroll event.
                if !replace && cursor_changed && self.scroll_near_bottom {
                    self.load_more_threads();
                }
                true
            }
            Event::ThreadReadLoaded { action_id, thread } => {
                let Some(pending) = self
                    .pending_export
                    .take()
                    .filter(|pending| pending.action_id == action_id)
                else {
                    return false;
                };
                self.queue_export(thread, pending.format);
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
            Event::ThreadCreated { action_id, thread } => {
                self.upsert_summary_from_thread(&thread);
                let pending = self
                    .pending_thread_activation
                    .as_ref()
                    .is_some_and(|pending| pending.action_id == action_id);
                if !pending {
                    return true;
                }
                let activated = self.pending_thread_activation.take().expect("matched above");
                // The request workspace is only a hint; a mapping may return another workspace.
                // Keep its row expanded if it is still known, then activate with the returned one.
                if let Some(path) = self
                    .snapshot
                    .workspaces
                    .iter()
                    .find(|workspace| workspace.id == activated.workspace_id)
                    .map(|workspace| workspace.path.clone())
                {
                    self.expand_workspace_path(&path);
                }
                self.activate_thread(&thread, true);
                true
            }
            Event::ThreadChanged { thread } => {
                if self.active_thread.as_ref() != Some(&thread.id) {
                    return false;
                }
                if self.switching_thread.as_ref() == Some(&thread.id) {
                    self.switching_thread = None;
                }
                self.upsert_summary_from_thread(&thread);
                let expand_workspace = self.thread.as_ref().is_none_or(|current| current.id != thread.id);
                self.activate_thread(&thread, expand_workspace);
                true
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
                if state == ConnectionState::Disconnected {
                    self.pending_thread_activation = None;
                    self.pending_workspace_add = None;
                    if self.file_request.take().is_some() {
                        self.file_preview = None;
                        self.file_preview_error = Some("连接已断开，无法读取文件".into());
                    }
                    if self.git_diff_request.take().is_some() {
                        self.git_diff_preview = None;
                        self.git_diff_preview_error = Some("连接已断开，无法读取文件改动".into());
                    }
                }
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
            Event::FileRead { action_id, path, content, binary, size } => {
                if self.file_request.as_ref() != Some(&action_id)
                    || self.selected_file.as_deref() != Some(path.as_str())
                {
                    return false;
                }
                self.file_request = None;
                self.file_preview_error = None;
                let (content, truncated) = if binary {
                    (None, false)
                } else if let Some(content) = content {
                    let (content, truncated) = bound_text_preview(content, FILE_PREVIEW_LIMIT);
                    (Some(content), truncated)
                } else {
                    (None, false)
                };
                self.file_preview = Some(FilePreview { path, content, binary, size, truncated });
                true
            }
            Event::GitStatusLoaded { workspace_id, status } => {
                if let Some(thread) = self.thread.as_mut().filter(|t| t.workspace_id == workspace_id) {
                    thread.git = status;
                }
                true
            }
            Event::GitDiffLoaded { action_id, workspace_id, path, diff } => {
                if self.git_diff_request.as_ref() != Some(&action_id)
                    || self.active_ws.as_ref() != Some(&workspace_id)
                    || self.selected_file.as_deref() != Some(path.as_str())
                {
                    return false;
                }
                self.git_diff_request = None;
                self.git_diff_preview_error = None;
                self.git_diff_preview = Some(GitDiffPreview { workspace_id, path, diff });
                true
            }
            Event::ThreadRemoved { id } => {
                self.snapshot.threads.retain(|t| t.id != id);
                self.attention_read_queue.retain(|seen| seen != &id);
                if self.active_thread.as_ref() == Some(&id) {
                    self.active_thread = None;
                    self.thread = None;
                    self.switching_thread = None;
                    self.active_item_index.clear();
                    self.scene = Scene::Main;
                }
                if self
                    .pending_removal
                    .as_ref()
                    .is_some_and(|pending| pending.id == id)
                {
                    let pending = self.pending_removal.take().expect("matched above");
                    self.toast = Some(
                        match pending.kind {
                            RemovalKind::Archive => "已归档",
                            RemovalKind::Delete => "已删除",
                        }
                        .into(),
                    );
                }
                true
            }
            Event::Error { action_id, message } => {
                let mut specialized_toast: Option<&'static str> = None;
                if let Some(action_id) = action_id.as_ref() {
                    if self.thread_page_action.as_ref() == Some(action_id) {
                        self.thread_page_action = None;
                        self.threads_loading = false;
                        specialized_toast = Some("加载会话失败");
                    }
                    if self.pending_reorder.as_ref() == Some(action_id) {
                        self.pending_reorder = None;
                        if let Some(previous) = self.reorder_snapshot.take() {
                            self.snapshot.workspaces = previous;
                        }
                        specialized_toast = Some("排序保存失败");
                    }
                    if self
                        .pending_settings
                        .as_ref()
                        .is_some_and(|pending| &pending.action_id == action_id)
                    {
                        let pending = self.pending_settings.take().expect("matched above");
                        self.pinned_max = pending.previous_pinned_max;
                        self.attention_read_limit = pending.previous_attention_read_limit;
                        self.attention_read_queue = pending.previous_read_queue;
                        specialized_toast = Some("保存设置失败");
                    }
                    if self
                        .pending_pin
                        .as_ref()
                        .is_some_and(|(pending, _)| pending == action_id)
                    {
                        self.pending_pin = None;
                    }
                    if self
                        .pending_export
                        .as_ref()
                        .is_some_and(|pending| &pending.action_id == action_id)
                    {
                        self.pending_export = None;
                    }
                }
                if message.contains("打开会话失败") {
                    self.switching_thread = None;
                }
                if message.contains("归档会话失败") || message.contains("删除会话失败") {
                    self.pending_removal = None;
                }
                if let Some(action_id) = action_id {
                    if self
                        .pending_thread_activation
                        .as_ref()
                        .is_some_and(|pending| pending.action_id == action_id)
                    {
                        self.pending_thread_activation = None;
                    }
                    if self
                        .pending_workspace_add
                        .as_ref()
                        .is_some_and(|pending| pending.action_id == action_id)
                    {
                        self.pending_workspace_add = None;
                    }
                    if self.file_request.as_ref() == Some(&action_id) {
                        self.file_request = None;
                        self.file_preview = None;
                        self.file_preview_error = Some(message.clone());
                    }
                    if self.git_diff_request.as_ref() == Some(&action_id) {
                        self.git_diff_request = None;
                        self.git_diff_preview = None;
                        self.git_diff_preview_error = Some(message.clone());
                    }
                }
                self.toast = Some(specialized_toast.map(str::to_owned).unwrap_or(message));
                true
            }
            // `ItemUpdated` legacy and pending events are handled above. Unknown additive event
            // variants are deliberately ignored rather than panicking an older UI.
            _ => false,
        }
    }

    fn queue_export(&mut self, thread: Thread, format: ExportFormat) {
        let workspace = self.workspace_path(&thread.workspace_id).unwrap_or_default();
        let title = if thread.title.trim().is_empty() {
            "Codex 会话".to_owned()
        } else {
            thread.title.clone()
        };
        let stamp = now_rfc3339_utc();
        let (filename, content, label) = match format {
            ExportFormat::Markdown => {
                let id = thread.id.0.clone();
                let short: String = id.chars().take(8).collect();
                (
                    format!("codex-{short}.md"),
                    export_markdown(&thread, &title, &workspace, &stamp),
                    "已导出 Markdown",
                )
            }
            ExportFormat::Json => {
                let filename = format!("{}.json", export_filename_stem(&title));
                let content = export_json(&thread, &stamp);
                (filename, content, "已导出 JSON")
            }
        };
        self.pending_platform.push_back(PlatformRequest::SaveFile { filename, content });
        self.toast = Some(label.into());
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
                activity_at_ms: now_unix_millis(),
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

fn upsert_summary_merge(list: &mut Vec<ThreadSummary>, incoming: ThreadSummary) {
    let Some(existing) = list.iter_mut().find(|item| item.id == incoming.id) else {
        list.push(incoming);
        return;
    };
    let old = existing.clone();
    let incoming_newer = incoming.activity_at_ms >= old.activity_at_ms;
    existing.activity_at_ms = old.activity_at_ms.max(incoming.activity_at_ms);
    if incoming_newer {
        if !incoming.title.trim().is_empty() {
            existing.title = incoming.title;
        }
        existing.updated_at = incoming.updated_at;
        if !incoming.branch.as_deref().unwrap_or("").is_empty() {
            existing.branch = incoming.branch;
        }
    }
    if incoming.status.is_active() {
        existing.status = incoming.status;
    } else if !old.status.is_active() && incoming_newer {
        existing.status = incoming.status;
    }
    existing.unread = old.unread || incoming.unread;
    if !incoming.workspace_id.0.is_empty() {
        existing.workspace_id = incoming.workspace_id;
    }
}

fn export_filename_stem(title: &str) -> String {
    let cleaned: String = title
        .chars()
        .map(|c| if matches!(c, '\\' | '/' | ':' | '*' | '?' | '"' | '<' | '>' | '|') { '_' } else { c })
        .take(60)
        .collect();
    let cleaned = cleaned.trim();
    if cleaned.is_empty() { "codex".to_owned() } else { cleaned.to_owned() }
}

fn export_markdown(thread: &Thread, title: &str, workspace: &str, stamp: &str) -> String {
    let mut lines = vec![
        format!("# {title}"),
        String::new(),
        format!("- 目录：{workspace}"),
        format!("- 会话：{}", thread.id.0),
        format!("- 导出：{stamp}"),
        String::new(),
    ];
    for turn in &thread.turns {
        for item in &turn.items {
            match item {
                Item::UserMessage { text, .. } => {
                    lines.push("## 你".into());
                    lines.push(String::new());
                    lines.push(text.clone());
                    lines.push(String::new());
                }
                Item::AgentMessage { text } => {
                    lines.push("## Codex".into());
                    lines.push(String::new());
                    lines.push(text.clone());
                    lines.push(String::new());
                }
                Item::Reasoning { text } if !text.is_empty() => {
                    lines.push("<details><summary>思考过程</summary>".into());
                    lines.push(String::new());
                    lines.push(text.clone());
                    lines.push(String::new());
                    lines.push("</details>".into());
                    lines.push(String::new());
                }
                Item::CommandExecution { command, output, .. } => {
                    lines.push("### 命令".into());
                    lines.push(String::new());
                    lines.push("```bash".into());
                    lines.push(command.clone());
                    lines.push("```".into());
                    lines.push(String::new());
                    if !output.is_empty() {
                        lines.push("```text".into());
                        lines.push(output.clone());
                        lines.push("```".into());
                        lines.push(String::new());
                    }
                }
                Item::FileChange { files } => {
                    for file in files {
                        lines.push(format!("### 文件：{}", file.path));
                        lines.push(String::new());
                        lines.push("```diff".into());
                        for hunk in &file.hunks {
                            lines.push(hunk.header.clone());
                            for line in &hunk.lines {
                                let prefix = match line.kind {
                                    cdx_contract::DiffLineKind::Add => "+",
                                    cdx_contract::DiffLineKind::Del => "-",
                                    cdx_contract::DiffLineKind::Ctx => " ",
                                };
                                lines.push(format!("{prefix}{}", line.text));
                            }
                        }
                        lines.push("```".into());
                        lines.push(String::new());
                    }
                }
                Item::Error { message } => {
                    lines.push("### 错误".into());
                    lines.push(String::new());
                    lines.push(message.clone());
                    lines.push(String::new());
                }
                _ => {}
            }
        }
    }
    lines.join("\n")
}

fn export_json(thread: &Thread, stamp: &str) -> String {
    let mut value = serde_json::to_value(thread).unwrap_or(serde_json::Value::Null);
    if let serde_json::Value::Object(map) = &mut value {
        map.insert("exportedAt".into(), serde_json::Value::String(stamp.to_owned()));
    }
    serde_json::to_string_pretty(&value).unwrap_or_else(|_| "{}".into())
}

fn now_rfc3339_utc() -> String {
    let secs = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_secs() as i64)
        .unwrap_or(0);
    let days = secs.div_euclid(86_400);
    let day_secs = secs.rem_euclid(86_400);
    let (year, month, day) = civil_from_days(days);
    format!(
        "{year:04}-{month:02}-{day:02}T{:02}:{:02}:{:02}Z",
        day_secs / 3600,
        (day_secs % 3600) / 60,
        day_secs % 60
    )
}

fn civil_from_days(days: i64) -> (i64, u32, u32) {
    let z = days + 719_468;
    let era = if z >= 0 { z } else { z - 146_096 } / 146_097;
    let doe = z - era * 146_097;
    let yoe = (doe - doe / 1460 + doe / 36_524 - doe / 146_096) / 365;
    let y = yoe + era * 400;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let d = doy - (153 * mp + 2) / 5 + 1;
    let m = mp + if mp < 10 { 3 } else { -9 };
    ((y + i64::from(m <= 2)), m as u32, d as u32)
}

fn now_unix_millis() -> i64 {
    std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_millis() as i64)
        .unwrap_or(0)
}

fn bound_text_preview(content: String, limit: usize) -> (String, bool) {
    if content.len() <= limit {
        return (content, false);
    }
    let mut end = limit;
    while end > 0 && !content.is_char_boundary(end) {
        end -= 1;
    }
    // Copying the prefix releases the larger allocation held by the core response.
    (content[..end].to_owned(), true)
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
