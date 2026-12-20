//! `cdx-contract` — the frozen v1 contract between the CDX UI and the CDX core.
//!
//! Both live in one process: the UI sends [`Command`]s through a [`CoreHandle`] and drains
//! [`Event`]s back. No HTTP, no SSE, no JSON on the hot path. `serde` derives exist so the same
//! types can be recorded as fixtures and checked by contract tests.
//!
//! **Change rule (Ruling 2): additive only.** New optional fields or new enum variants (all
//! payload enums are `#[non_exhaustive]`) are allowed; breaking changes go back to the spec.

use serde::{Deserialize, Serialize};

macro_rules! id_type {
    ($name:ident, $doc:literal) => {
        #[doc = $doc]
        #[derive(Clone, Debug, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize, Default)]
        #[serde(transparent)]
        pub struct $name(pub String);

        impl $name {
            pub fn new(value: impl Into<String>) -> Self {
                Self(value.into())
            }
            pub fn as_str(&self) -> &str {
                &self.0
            }
            pub fn is_empty(&self) -> bool {
                self.0.is_empty()
            }
        }

        impl From<&str> for $name {
            fn from(value: &str) -> Self {
                Self(value.to_owned())
            }
        }

        impl From<String> for $name {
            fn from(value: String) -> Self {
                Self(value)
            }
        }

        impl std::fmt::Display for $name {
            fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
                f.write_str(&self.0)
            }
        }
    };
}

id_type!(WorkspaceId, "Identifier of a workspace (a folder on disk).");
id_type!(ThreadId, "Identifier of a conversation thread.");
id_type!(TurnId, "Identifier of one user→agent turn inside a thread.");
id_type!(ItemId, "Identifier of one timeline item inside a turn.");
id_type!(ActionId, "UI-generated identifier correlating a command with its completion or error.");

// ---------------------------------------------------------------------------
// Domain types
// ---------------------------------------------------------------------------

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct Workspace {
    pub id: WorkspaceId,
    pub name: String,
    /// Absolute path on disk.
    pub path: String,
    pub pinned: bool,
    pub thread_count: usize,
    /// Whether the directory currently exists on disk.
    #[serde(default = "default_true")]
    pub exists: bool,
    /// Creation time in milliseconds since the Unix epoch.
    #[serde(default)]
    pub added_at: i64,
    /// Pin time in milliseconds since the Unix epoch; zero when unpinned.
    #[serde(default)]
    pub pinned_at: i64,
}

fn default_true() -> bool { true }

impl Workspace {
    pub fn new(id: impl Into<WorkspaceId>, name: impl Into<String>, path: impl Into<String>) -> Self {
        Self {
            id: id.into(),
            name: name.into(),
            path: path.into(),
            pinned: false,
            thread_count: 0,
            exists: true,
            added_at: 0,
            pinned_at: 0,
        }
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ThreadStatus {
    Idle,
    Running,
    WaitingApproval,
    WaitingInput,
    Error,
}

impl ThreadStatus {
    /// Whether a thread is doing something the sidebar should show as live.
    pub fn is_active(self) -> bool {
        matches!(self, Self::Running | Self::WaitingApproval | Self::WaitingInput)
    }
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct ThreadSummary {
    pub id: ThreadId,
    pub workspace_id: WorkspaceId,
    pub title: String,
    pub status: ThreadStatus,
    /// Presentation-ready relative label ("2 分钟前"), filled by core from the timestamp.
    pub updated_at: String,
    pub unread: bool,
    pub branch: Option<String>,
    /// Greatest of updated/created/first-message timestamps, in milliseconds.
    #[serde(default)]
    pub activity_at_ms: i64,
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct GitStatus {
    pub branch: String,
    pub dirty: bool,
    pub ahead: u32,
    pub behind: u32,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum TurnStatus {
    Running,
    Completed,
    Cancelled,
    Failed,
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct Turn {
    pub id: TurnId,
    /// The user's prompt for this turn; the first bubble of the turn's timeline.
    pub user: Option<String>,
    pub items: Vec<Item>,
    pub status: TurnStatus,
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct Thread {
    pub id: ThreadId,
    pub workspace_id: WorkspaceId,
    pub title: String,
    pub turns: Vec<Turn>,
    pub status: ThreadStatus,
    pub git: Option<GitStatus>,
}

impl Thread {
    /// Number of changed files across every `FileChange` item (inspector badge).
    pub fn changed_files(&self) -> usize {
        self.turns
            .iter()
            .flat_map(|t| &t.items)
            .map(|item| match item {
                Item::FileChange { files } => files.len(),
                _ => 0,
            })
            .sum()
    }

    /// Every file changed in this thread, in timeline order.
    pub fn changed_file_list(&self) -> Vec<&FileDiff> {
        self.turns
            .iter()
            .flat_map(|t| &t.items)
            .filter_map(|item| match item {
                Item::FileChange { files } => Some(files.iter()),
                _ => None,
            })
            .flatten()
            .collect()
    }
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct ImageRef {
    pub name: String,
    /// Path on disk, or a data URL for pasted images.
    pub src: String,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ApprovalKind {
    Command,
    FileChange,
    Network,
    Other,
}

/// One element of a turn's timeline.
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(tag = "type", rename_all = "snake_case")]
#[non_exhaustive]
pub enum Item {
    UserMessage { text: String, #[serde(default)] images: Vec<ImageRef> },
    AgentMessage { text: String },
    /// Collapsed "thinking" block.
    Reasoning { text: String },
    CommandExecution { command: String, output: String, exit: Option<i32>, running: bool },
    FileChange { files: Vec<FileDiff> },
    ApprovalRequest { id: String, kind: ApprovalKind, command: String, detail: String },
    UserInputRequest { id: String, prompt: String },
    Error { message: String },
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum DiffLineKind {
    Add,
    Del,
    Ctx,
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct DiffLine {
    pub kind: DiffLineKind,
    pub old_line: Option<u32>,
    pub new_line: Option<u32>,
    pub text: String,
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct Hunk {
    pub header: String,
    pub lines: Vec<DiffLine>,
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct FileDiff {
    pub path: String,
    pub added: u32,
    pub removed: u32,
    pub binary: bool,
    #[serde(default)]
    pub hunks: Vec<Hunk>,
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct FileNode {
    pub name: String,
    pub path: String,
    pub is_dir: bool,
    #[serde(default)]
    pub children: Vec<FileNode>,
    /// Set on changed files: additions/deletions for the tree's change badge.
    #[serde(default)]
    pub added: u32,
    #[serde(default)]
    pub removed: u32,
}

impl FileNode {
    pub fn dir(name: impl Into<String>, path: impl Into<String>, children: Vec<FileNode>) -> Self {
        Self { name: name.into(), path: path.into(), is_dir: true, children, added: 0, removed: 0 }
    }
    pub fn file(name: impl Into<String>, path: impl Into<String>) -> Self {
        Self { name: name.into(), path: path.into(), is_dir: false, children: Vec::new(), added: 0, removed: 0 }
    }
}

// ---------------------------------------------------------------------------
// Snapshot, connection, decisions
// ---------------------------------------------------------------------------

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct StateSnapshot {
    pub workspaces: Vec<Workspace>,
    pub threads: Vec<ThreadSummary>,
    pub connection: ConnectionState,
    #[serde(default)]
    pub hidden: Vec<String>,
    #[serde(default = "default_pinned_max")]
    pub pinned_max: usize,
    #[serde(default = "default_attention_read_limit")]
    pub attention_read_limit: usize,
    #[serde(default)]
    pub next_cursor: Option<String>,
}

impl Default for StateSnapshot {
    fn default() -> Self {
        Self {
            workspaces: Vec::new(),
            threads: Vec::new(),
            connection: ConnectionState::default(),
            hidden: Vec::new(),
            pinned_max: default_pinned_max(),
            attention_read_limit: default_attention_read_limit(),
            next_cursor: None,
        }
    }
}

fn default_pinned_max() -> usize { 3 }
fn default_attention_read_limit() -> usize { 3 }

#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, Serialize, Deserialize, Default)]
#[serde(rename_all = "snake_case")]
pub enum ConnectionState {
    Connecting,
    #[default]
    Connected,
    Disconnected,
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct UserInputAnswer {
    /// Question id from the app-server request.
    pub id: String,
    pub answers: Vec<String>,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ApprovalDecision {
    Allow,
    AllowAlways,
    Reject,
}

/// The three composer permission presets (mirrors the web UI's `permissions.js`).
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, Serialize, Deserialize, Default)]
#[serde(rename_all = "kebab-case")]
pub enum PermissionMode {
    ReadOnly,
    #[default]
    WorkspaceWrite,
    FullAccess,
}

impl PermissionMode {
    pub fn label(self) -> &'static str {
        match self {
            Self::ReadOnly => "仅可查看",
            Self::WorkspaceWrite => "工作区内修改",
            Self::FullAccess => "完全权限",
        }
    }

    /// Short form for the composer pill.
    pub fn short_label(self) -> &'static str {
        match self {
            Self::ReadOnly => "只读",
            Self::WorkspaceWrite => "工作区",
            Self::FullAccess => "完全权限",
        }
    }
}

// ---------------------------------------------------------------------------
// Command (UI → core)
// ---------------------------------------------------------------------------

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(tag = "type", rename_all = "snake_case")]
#[non_exhaustive]
pub enum Command {
    Bootstrap,
    WorkspaceList,
    WorkspaceAdd { path: String, action_id: ActionId },
    WorkspaceRemove { id: WorkspaceId },
    WorkspaceRename { id: WorkspaceId, name: String },
    WorkspacePin { id: WorkspaceId, pinned: bool },
    /// Correlated pin/unpin used by the desktop UI so failures can roll back optimistically.
    WorkspacePinRequest { id: WorkspaceId, pinned: bool, action_id: ActionId },
    /// Persist a full manual workspace order. The actor replies with `WorkspaceOpsApplied`.
    WorkspaceReorder { paths: Vec<String>, action_id: ActionId },
    /// Update the shared settings fields consumed by the sidebar.
    SettingsUpdate {
        #[serde(default)]
        pinned_max: Option<usize>,
        #[serde(default)]
        attention_read_limit: Option<usize>,
        action_id: ActionId,
    },
    ThreadList { workspace_id: Option<WorkspaceId>, query: String },
    /// Cursor-based server-side thread list with search and archive filtering.
    ThreadListPage {
        #[serde(default)]
        workspace_id: Option<WorkspaceId>,
        #[serde(default)]
        query: String,
        #[serde(default)]
        archived: bool,
        #[serde(default)]
        cursor: Option<String>,
        #[serde(default)]
        append: bool,
        action_id: ActionId,
    },
    /// Read the complete thread without changing the currently visible thread.
    ThreadRead { id: ThreadId, action_id: ActionId },
    ThreadOpen { id: ThreadId },
    ThreadLoadEarlier { id: ThreadId, count: u32 },
    ThreadCreate { workspace_id: WorkspaceId, action_id: ActionId },
    ThreadRename { id: ThreadId, title: String },
    ThreadArchive { id: ThreadId },
    ThreadDelete { id: ThreadId },
    ThreadFork { id: ThreadId, action_id: ActionId },
    ThreadCompact { id: ThreadId },
    SendMessage { thread_id: ThreadId, text: String, #[serde(default)] images: Vec<ImageRef> },
    Interrupt { thread_id: ThreadId },
    RespondApproval { request_id: String, decision: ApprovalDecision },
    RespondUserInput { request_id: String, answer: String },
    RespondUserInputAnswers { request_id: String, answers: Vec<UserInputAnswer>, skipped: bool },
    SetPermissionMode { thread_id: ThreadId, mode: PermissionMode },
    SetModel { thread_id: ThreadId, model: String },
    GitStatus { workspace_id: WorkspaceId },
    GitDiff { workspace_id: WorkspaceId, path: String, action_id: ActionId },
    ListFiles { root: String, dir: String },
    ReadFile { path: String, action_id: ActionId },
    SearchThreads { query: String },
    Shutdown,
}

// ---------------------------------------------------------------------------
// Event (core → UI)
// ---------------------------------------------------------------------------

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(tag = "type", rename_all = "snake_case")]
#[non_exhaustive]
pub enum Event {
    Ready(StateSnapshot),
    WorkspacesChanged { workspaces: Vec<Workspace> },
    WorkspaceAdded { action_id: ActionId, workspace: Workspace },
    /// Full authoritative result of a reorder, pin or settings update.
    WorkspaceOpsApplied {
        action_id: ActionId,
        workspaces: Vec<Workspace>,
        hidden: Vec<String>,
        pinned_max: usize,
        attention_read_limit: usize,
        #[serde(default)]
        evicted: usize,
        #[serde(default)]
        unpinned: usize,
    },
    ThreadsChanged { workspace_id: Option<WorkspaceId>, threads: Vec<ThreadSummary> },
    ThreadsPage {
        action_id: ActionId,
        #[serde(default)]
        workspace_id: Option<WorkspaceId>,
        #[serde(default)]
        query: String,
        #[serde(default)]
        archived: bool,
        #[serde(default)]
        cursor: Option<String>,
        #[serde(default)]
        next_cursor: Option<String>,
        threads: Vec<ThreadSummary>,
        replace: bool,
    },
    ThreadReadLoaded { action_id: ActionId, thread: Thread },
    ThreadChanged { thread: Thread },
    ThreadCreated { action_id: ActionId, thread: Thread },
    TurnStarted { thread_id: ThreadId, turn_id: TurnId },
    ItemDelta { thread_id: ThreadId, item_id: ItemId, delta: String },
    ItemUpdated { thread_id: ThreadId, item: Item },
    /// Stable-id replacement for streamed items. Real cores emit this instead of `ItemUpdated`.
    ItemUpserted { thread_id: ThreadId, turn_id: TurnId, item_id: ItemId, item: Item },
    ItemRemoved { thread_id: ThreadId, turn_id: TurnId, item_id: ItemId },
    RequestResolved { request_id: String },
    FileRead { action_id: ActionId, path: String, content: Option<String>, binary: bool, size: u64 },
    GitStatusLoaded { workspace_id: WorkspaceId, status: Option<GitStatus> },
    GitDiffLoaded { action_id: ActionId, workspace_id: WorkspaceId, path: String, diff: FileDiff },
    ThreadRemoved { id: ThreadId },
    TurnEnded { thread_id: ThreadId, turn_id: TurnId, status: TurnStatus },
    ApprovalRequested { thread_id: ThreadId, request_id: String, command: String },
    UserInputRequested { thread_id: ThreadId, request_id: String, prompt: String },
    ThreadStatusChanged { thread_id: ThreadId, status: ThreadStatus },
    ConnectionState { state: ConnectionState },
    FilesChanged { workspace_id: WorkspaceId, root: FileNode },
    Error { #[serde(default)] action_id: Option<ActionId>, message: String },
}

// ---------------------------------------------------------------------------
// Handle
// ---------------------------------------------------------------------------

/// The single seam between UI and core. Both directions are plain Rust values.
pub trait CoreHandle: Send + Sync + 'static {
    /// Queue a command for the core. Never blocks the caller for I/O.
    fn send(&self, cmd: Command);
    /// Take every event the core produced since the last call.
    fn drain(&self) -> Vec<Event>;
}
