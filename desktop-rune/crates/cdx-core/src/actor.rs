//! The core actor: serializes commands, owns persisted workspace state, thread caches and the
//! connection to `codex app-server`. RPC calls run on short-lived worker threads so the actor
//! keeps serving notifications and approvals while a request is in flight.

use crate::client::{AppServer, RpcIncoming};
use crate::files::{self, FileReadData};
use crate::git;
use crate::handle::{Core, EventQueue};
use crate::mapping::{self, ApprovalInfo, MappedItem, MappedThread, MappedTurn};
use crate::persist::{self, Store, WorkspaceRecord, WorkspaceState};
use crate::protocol::JsonRpcId;
use crate::transport;
use crate::Config;
use cdx_contract::*;
use serde_json::{json, Map, Value};
use std::collections::{HashMap, HashSet, VecDeque};
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::mpsc::{self, Receiver, RecvTimeoutError, Sender};
use std::sync::Arc;
use std::thread;
use std::time::{Duration, Instant};

const CODEX_PATH_PREFIX: &str = "/usr/local/bin:/opt/homebrew/bin:/usr/bin:/bin";
const FORK_TIMEOUT: Duration = Duration::from_secs(60);
const COMPACT_TIMEOUT: Duration = Duration::from_secs(60);
const LIST_LIMIT: u32 = 100;
const LIST_MAX_PAGES: usize = 5;
const LIST_MAX_ITEMS: usize = 500;
const OPEN_TURNS_LIMIT: u32 = 40;

// ---------------------------------------------------------------------------
// Messages between the handle, worker threads and the actor
// ---------------------------------------------------------------------------

pub(crate) enum CoreMsg {
    Command(Command),
    Incoming { generation: u64, event: RpcIncoming },
    Connected { generation: u64, result: Result<Arc<AppServer>, String> },
    OpDone { generation: u64, result: OpResult },
    Local(LocalResult),
}

pub(crate) enum ListPurpose {
    Bootstrap,
    Reconnect,
    Refresh { workspace_id: Option<WorkspaceId> },
    Search,
}

pub(crate) enum OpResult {
    Listed { purpose: ListPurpose, result: Result<Value, String> },
    Opened { thread_id: ThreadId, open_gen: u64, result: Result<Value, String> },
    LoadedEarlier { thread_id: ThreadId, result: Result<Value, String> },
    Created { workspace_id: WorkspaceId, result: Result<Value, String> },
    Renamed { thread_id: ThreadId, title: String, result: Result<(), String> },
    Archived { thread_id: ThreadId, result: Result<(), String> },
    Deleted { thread_id: ThreadId, result: Result<(), String> },
    Forked { source: ThreadId, result: Result<Value, String> },
    Compacted { thread_id: ThreadId, result: Result<(), String> },
    TurnStarted { thread_id: ThreadId, result: Result<Option<TurnId>, String> },
    Interrupted { thread_id: ThreadId, result: Result<(), String> },
}

pub(crate) enum LocalResult {
    GitStatus { workspace_id: WorkspaceId, result: Result<Option<GitStatus>, String> },
    GitDiff { workspace_id: WorkspaceId, path: String, result: Result<FileDiff, String> },
    ListedFiles { workspace_id: WorkspaceId, result: Result<FileNode, String> },
    ReadFile { result: Result<FileReadData, String> },
}

// ---------------------------------------------------------------------------
// Core::spawn
// ---------------------------------------------------------------------------

impl Core {
    /// Start the actor thread and return the handle. `Bootstrap` starts the connection.
    pub fn spawn(config: Config) -> Result<Arc<Core>, String> {
        let (tx, rx) = mpsc::channel::<CoreMsg>();
        let events = Arc::new(EventQueue::new(config.notifier.clone()));
        let tx_actor = tx.clone();
        let events_actor = events.clone();
        let join = thread::Builder::new()
            .name("cdx-core-actor".into())
            .spawn(move || {
                let mut actor = Actor::new(config, tx_actor, events_actor);
                actor.run(rx);
            })
            .map_err(|err| format!("启动 core 线程失败：{err}"))?;
        Ok(Arc::new(Core::new(tx, events, join)))
    }
}

// ---------------------------------------------------------------------------
// Actor state
// ---------------------------------------------------------------------------

struct ActiveThread {
    thread: Thread,
    cursor: Option<String>,
    /// `app-server item id -> (turn index, item index)`.
    item_pos: HashMap<ItemId, (usize, usize)>,
}

impl ActiveThread {
    fn from_mapped(mapped: MappedThread) -> Self {
        let mut active = Self {
            thread: mapped.thread,
            cursor: mapped.cursor,
            item_pos: HashMap::new(),
        };
        for (id, flat) in mapped.item_ids {
            if let Some(pos) = flat_to_turn_item(&active.thread.turns, flat) {
                active.item_pos.insert(id, pos);
            }
        }
        active
    }

    fn from_thread(thread: Thread) -> Self {
        Self { thread, cursor: None, item_pos: HashMap::new() }
    }

    fn turn_index(&self, turn_id: &TurnId) -> Option<usize> {
        self.thread.turns.iter().position(|turn| turn.id == *turn_id)
    }

    fn ensure_turn(&mut self, turn_id: &TurnId) -> usize {
        if let Some(index) = self.turn_index(turn_id) {
            return index;
        }
        self.thread.turns.push(Turn {
            id: turn_id.clone(),
            user: None,
            items: Vec::new(),
            status: TurnStatus::Running,
        });
        self.thread.turns.len() - 1
    }

    fn upsert_item(&mut self, turn_id: &TurnId, item_id: &ItemId, item: Item) {
        if let Some(&(ti, ii)) = self.item_pos.get(item_id) {
            if let Some(slot) = self
                .thread
                .turns
                .get_mut(ti)
                .and_then(|turn| turn.items.get_mut(ii))
            {
                *slot = item;
                return;
            }
        }
        let ti = self.ensure_turn(turn_id);
        let turn = &mut self.thread.turns[ti];
        turn.items.push(item);
        let ii = turn.items.len() - 1;
        self.item_pos.insert(item_id.clone(), (ti, ii));
    }

    fn append_delta(&mut self, item_id: &ItemId, delta: &str) -> bool {
        let Some(&(ti, ii)) = self.item_pos.get(item_id) else {
            return false;
        };
        let Some(item) = self
            .thread
            .turns
            .get_mut(ti)
            .and_then(|turn| turn.items.get_mut(ii))
        else {
            return false;
        };
        match item {
            Item::AgentMessage { text }
            | Item::Reasoning { text }
            | Item::UserMessage { text, .. } => text.push_str(delta),
            Item::CommandExecution { output, .. } => output.push_str(delta),
            _ => {}
        }
        true
    }

    fn remove_item(&mut self, item_id: &ItemId) {
        let Some((ti, ii)) = self.item_pos.remove(item_id) else {
            return;
        };
        if let Some(turn) = self.thread.turns.get_mut(ti) {
            if ii < turn.items.len() {
                turn.items.remove(ii);
            }
        }
        for (_, (t, i)) in self.item_pos.iter_mut() {
            if *t == ti && *i > ii {
                *i -= 1;
            }
        }
    }
}

fn flat_to_turn_item(turns: &[Turn], mut flat: usize) -> Option<(usize, usize)> {
    for (ti, turn) in turns.iter().enumerate() {
        if flat < turn.items.len() {
            return Some((ti, flat));
        }
        flat -= turn.items.len();
    }
    None
}

#[derive(Default)]
struct ThreadRuntime {
    base_status: Option<ThreadStatus>,
    running: bool,
    running_turn: Option<String>,
    pending_user: Option<String>,
    queue: VecDeque<QueuedMessage>,
    model: Option<String>,
    permission: Option<PermissionMode>,
    cwd: Option<String>,
}

struct QueuedMessage {
    text: String,
    images: Vec<ImageRef>,
}

enum PendingKind {
    Approval(ApprovalInfo),
    UserInput { question_ids: Vec<String>, prompt: String },
}

struct PendingRequest {
    request_id: String,
    raw_id: JsonRpcId,
    method: String,
    params: Value,
    thread_id: Option<ThreadId>,
    kind: PendingKind,
    /// Synthetic `Item` inserted into the active thread, if any.
    item: Option<(TurnId, ItemId)>,
}

struct Actor {
    config: Config,
    tx: Sender<CoreMsg>,
    events: Arc<EventQueue>,
    store: Store,
    workspace_state: WorkspaceState,
    workspace_names: HashMap<String, String>,
    discovered: Vec<String>,
    // connection
    app: Option<Arc<AppServer>>,
    connected: bool,
    connecting: bool,
    generation: u64,
    boot_started: bool,
    boot_done: bool,
    shutting_down: bool,
    reconnect_attempt: u32,
    reconnect_at: Option<Instant>,
    // data
    summaries: Vec<ThreadSummary>,
    active: Option<ActiveThread>,
    active_id: Option<ThreadId>,
    open_gen: u64,
    runtime: HashMap<ThreadId, ThreadRuntime>,
    pending_requests: HashMap<String, PendingRequest>,
    pending_seq: u64,
    temp_files: Vec<PathBuf>,
    temp_image_seq: u64,
}

impl Actor {
    fn new(config: Config, tx: Sender<CoreMsg>, events: Arc<EventQueue>) -> Self {
        let home = config.home_dir();
        let state_dir = config.state_dir();
        let store = Store::new(state_dir, home);
        Self {
            config,
            tx,
            events,
            store,
            workspace_state: WorkspaceState::default(),
            workspace_names: HashMap::new(),
            discovered: Vec::new(),
            app: None,
            connected: false,
            connecting: false,
            generation: 0,
            boot_started: false,
            boot_done: false,
            shutting_down: false,
            reconnect_attempt: 0,
            reconnect_at: None,
            summaries: Vec::new(),
            active: None,
            active_id: None,
            open_gen: 0,
            runtime: HashMap::new(),
            pending_requests: HashMap::new(),
            pending_seq: 0,
            temp_files: Vec::new(),
            temp_image_seq: 0,
        }
    }

    // -- loop ---------------------------------------------------------------

    fn run(&mut self, rx: Receiver<CoreMsg>) {
        loop {
            let msg = match self.reconnect_at {
                Some(at) => {
                    let wait = at.saturating_duration_since(Instant::now());
                    match rx.recv_timeout(wait.max(Duration::from_millis(1))) {
                        Ok(msg) => Some(msg),
                        Err(RecvTimeoutError::Timeout) => None,
                        Err(RecvTimeoutError::Disconnected) => break,
                    }
                }
                None => match rx.recv() {
                    Ok(msg) => Some(msg),
                    Err(_) => break,
                },
            };
            if let Some(msg) = msg {
                self.handle(msg);
            }
            if self.shutting_down {
                break;
            }
            self.tick();
        }
        self.cleanup();
    }

    fn tick(&mut self) {
        if let Some(at) = self.reconnect_at {
            if Instant::now() >= at {
                self.reconnect_at = None;
                self.start_connect();
            }
        }
    }

    fn cleanup(&mut self) {
        if let Some(app) = self.app.take() {
            app.close();
        }
        for path in self.temp_files.drain(..) {
            let _ = fs::remove_file(path);
        }
    }

    fn handle(&mut self, msg: CoreMsg) {
        match msg {
            CoreMsg::Command(cmd) => self.handle_command(cmd),
            CoreMsg::Incoming { generation, event } => {
                if generation == self.generation {
                    self.handle_incoming(event);
                }
            }
            CoreMsg::Connected { generation, result } => {
                if generation == self.generation {
                    self.handle_connected(result);
                } else if let Ok(app) = result {
                    app.close();
                }
            }
            CoreMsg::OpDone { generation, result } => {
                if generation == self.generation {
                    self.handle_op_done(result);
                }
            }
            CoreMsg::Local(result) => self.handle_local(result),
        }
    }

    // -- emitting -----------------------------------------------------------

    fn emit(&self, event: Event) {
        self.events.push(event);
    }

    fn emit_error(&self, message: impl Into<String>) {
        self.emit(Event::Error { message: message.into() });
    }

    fn emit_workspaces(&mut self) {
        let workspaces = self.build_workspaces();
        self.emit(Event::WorkspacesChanged { workspaces });
    }

    // -- commands -----------------------------------------------------------

    fn handle_command(&mut self, cmd: Command) {
        if self.shutting_down && !matches!(cmd, Command::Shutdown) {
            return;
        }
        match cmd {
            Command::Bootstrap => self.cmd_bootstrap(),
            Command::WorkspaceList => self.emit_workspaces(),
            Command::WorkspaceAdd { path } => self.cmd_workspace_add(path),
            Command::WorkspaceRemove { id } => self.cmd_workspace_remove(id),
            Command::WorkspaceRename { id, name } => self.cmd_workspace_rename(&id, name),
            Command::WorkspacePin { id, pinned } => self.cmd_workspace_pin(&id, pinned),
            Command::ThreadList { workspace_id, query } => {
                let cwd = workspace_id.as_ref().map(|id| id.0.clone());
                self.spawn_list(
                    ListPurpose::Refresh { workspace_id },
                    cwd,
                    Some(query),
                    true,
                );
            }
            Command::ThreadOpen { id } => self.open_thread(id),
            Command::ThreadLoadEarlier { id, count } => self.cmd_load_earlier(id, count),
            Command::ThreadCreate { workspace_id } => self.cmd_thread_create(workspace_id),
            Command::ThreadRename { id, title } => self.cmd_thread_rename(id, title),
            Command::ThreadArchive { id } => self.cmd_thread_archive(id, false),
            Command::ThreadDelete { id } => self.cmd_thread_archive(id, true),
            Command::ThreadFork { id } => self.cmd_thread_fork(id),
            Command::ThreadCompact { id } => self.cmd_thread_compact(id),
            Command::SendMessage { thread_id, text, images } => {
                self.cmd_send_message(thread_id, text, images)
            }
            Command::Interrupt { thread_id } => self.cmd_interrupt(thread_id),
            Command::RespondApproval { request_id, decision } => {
                self.cmd_respond_approval(request_id, decision)
            }
            Command::RespondUserInput { request_id, answer } => {
                self.cmd_respond_user_input(request_id, answer)
            }
            Command::RespondUserInputAnswers { request_id, answers, skipped } => {
                self.cmd_respond_user_input_answers(request_id, answers, skipped)
            }
            Command::SetPermissionMode { thread_id, mode } => {
                self.runtime.entry(thread_id).or_default().permission = Some(mode);
            }
            Command::SetModel { thread_id, model } => {
                let model = model.trim().to_owned();
                if model.is_empty() {
                    self.emit_error("模型不能为空");
                    return;
                }
                self.runtime.entry(thread_id).or_default().model = Some(model);
            }
            Command::GitStatus { workspace_id } => self.cmd_git_status(workspace_id),
            Command::GitDiff { workspace_id, path } => self.cmd_git_diff(workspace_id, path),
            Command::ListFiles { root, dir } => self.cmd_list_files(root, dir),
            Command::ReadFile { path } => self.cmd_read_file(path),
            Command::SearchThreads { query } => {
                self.spawn_list(ListPurpose::Search, None, Some(query), true);
            }
            Command::Shutdown => self.do_shutdown(),
            _ => {}
        }
    }

    fn cmd_bootstrap(&mut self) {
        if self.boot_started {
            if self.boot_done {
                let snapshot = self.snapshot();
                self.emit(Event::Ready(snapshot));
            }
            return;
        }
        self.boot_started = true;
        self.workspace_state = self.store.load_workspaces();
        self.workspace_names = self.store.load_names();
        self.emit(Event::ConnectionState { state: ConnectionState::Connecting });
        self.start_connect();
    }

    fn do_shutdown(&mut self) {
        if self.shutting_down {
            return;
        }
        self.shutting_down = true;
        self.reconnect_at = None;
        self.connecting = false;
        if let Some(app) = self.app.take() {
            app.close();
        }
        let pending: Vec<PendingRequest> = self.pending_requests.drain().map(|(_, p)| p).collect();
        for request in pending {
            self.finish_pending(request);
        }
        self.emit(Event::ConnectionState { state: ConnectionState::Disconnected });
    }

    // -- connection ---------------------------------------------------------

    fn start_connect(&mut self) {
        if self.connecting || self.shutting_down || self.app.is_some() {
            return;
        }
        self.connecting = true;
        self.generation += 1;
        let generation = self.generation;
        let tx = self.tx.clone();
        let config = self.config.clone();
        let _ = thread::Builder::new()
            .name("cdx-core-connect".into())
            .spawn(move || {
                let result = connect_and_handshake(&config, generation, tx.clone());
                let _ = tx.send(CoreMsg::Connected { generation, result });
            });
    }

    fn handle_connected(&mut self, result: Result<Arc<AppServer>, String>) {
        self.connecting = false;
        if self.shutting_down {
            if let Ok(app) = result {
                app.close();
            }
            return;
        }
        match result {
            Ok(app) => {
                self.app = Some(app);
                self.connected = true;
                self.reconnect_attempt = 0;
                self.reconnect_at = None;
                self.emit(Event::ConnectionState { state: ConnectionState::Connected });
                if self.boot_done {
                    self.spawn_list(ListPurpose::Reconnect, None, None, false);
                } else {
                    self.spawn_list(ListPurpose::Bootstrap, None, None, false);
                }
            }
            Err(message) => {
                self.emit_error(format!("连接 codex app-server 失败：{message}"));
                if !self.boot_done {
                    self.boot_done = true;
                    let snapshot = self.snapshot();
                    self.emit(Event::Ready(snapshot));
                }
                self.schedule_reconnect();
            }
        }
    }

    fn schedule_reconnect(&mut self) {
        if self.shutting_down || self.reconnect_at.is_some() {
            return;
        }
        let base = self.config.backoff_base.as_millis().max(1) as u64;
        let max = self.config.backoff_max.as_millis().max(1) as u64;
        let shift = self.reconnect_attempt.min(20);
        let delay = base.saturating_mul(1u64 << shift).min(max);
        self.reconnect_at = Some(Instant::now() + Duration::from_millis(delay));
        self.reconnect_attempt += 1;
    }

    fn handle_incoming(&mut self, event: RpcIncoming) {
        match event {
            RpcIncoming::Notification { method, params } => self.on_notification(&method, &params),
            RpcIncoming::ServerRequest { id, method, params } => {
                self.on_server_request(id, method, params)
            }
            RpcIncoming::ProtocolError { message } => {
                self.emit_error(format!("codex app-server 协议错误：{message}"));
            }
            RpcIncoming::Closed { reason } => self.on_disconnected(reason),
        }
    }

    fn on_disconnected(&mut self, reason: String) {
        if self.shutting_down {
            return;
        }
        self.connected = false;
        self.connecting = false;
        if let Some(app) = self.app.take() {
            app.close();
        }
        self.emit(Event::ConnectionState { state: ConnectionState::Disconnected });
        let pending: Vec<PendingRequest> = self.pending_requests.drain().map(|(_, p)| p).collect();
        for request in pending {
            self.finish_pending(request);
        }
        let thread_ids: Vec<ThreadId> = self.runtime.keys().cloned().collect();
        for tid in thread_ids {
            if let Some(rt) = self.runtime.get_mut(&tid) {
                rt.running = false;
                rt.running_turn = None;
            }
            self.refresh_thread_status(&tid);
        }
        if !reason.is_empty() {
            self.emit_error(format!("与 codex app-server 的连接已断开：{reason}"));
        }
        self.schedule_reconnect();
    }

    // -- thread listing -----------------------------------------------------

    fn spawn_list(
        &mut self,
        purpose: ListPurpose,
        cwd: Option<String>,
        query: Option<String>,
        report_error: bool,
    ) {
        let Some(app) = self.app.clone() else {
            if report_error {
                self.emit_error("尚未连接 codex app-server，无法刷新会话");
            }
            return;
        };
        let tx = self.tx.clone();
        let generation = self.generation;
        let timeout = self.config.request_timeout;
        let _ = thread::Builder::new()
            .name("cdx-core-list".into())
            .spawn(move || {
                let base = list_params(cwd.as_deref(), query.as_deref());
                let result = fetch_threads(&app, base, timeout);
                let _ = tx.send(CoreMsg::OpDone {
                    generation,
                    result: OpResult::Listed { purpose, result },
                });
            });
    }

    fn on_listed(&mut self, purpose: ListPurpose, result: Result<Value, String>) {
        match purpose {
            ListPurpose::Bootstrap => match result {
                Ok(value) => {
                    self.apply_thread_list(None, &value);
                    self.boot_done = true;
                    let snapshot = self.snapshot();
                    self.emit(Event::Ready(snapshot));
                    self.emit_workspaces();
                    let threads = self.summaries.clone();
                    self.emit(Event::ThreadsChanged { workspace_id: None, threads });
                }
                Err(message) => {
                    self.emit_error(format!("加载会话列表失败：{message}"));
                    self.boot_done = true;
                    let snapshot = self.snapshot();
                    self.emit(Event::Ready(snapshot));
                }
            },
            ListPurpose::Reconnect => match result {
                Ok(value) => {
                    self.apply_thread_list(None, &value);
                    self.emit_workspaces();
                    let threads = self.summaries.clone();
                    self.emit(Event::ThreadsChanged { workspace_id: None, threads });
                    if let Some(id) = self.active_id.clone() {
                        self.open_thread(id);
                    }
                }
                Err(message) => self.emit_error(format!("刷新会话列表失败：{message}")),
            },
            ListPurpose::Refresh { workspace_id } => match result {
                Ok(value) => {
                    self.apply_thread_list(workspace_id.as_ref(), &value);
                    self.emit_workspaces();
                    let threads = self.threads_for(workspace_id.as_ref());
                    self.emit(Event::ThreadsChanged { workspace_id, threads });
                }
                Err(message) => self.emit_error(format!("加载会话列表失败：{message}")),
            },
            ListPurpose::Search => match result {
                Ok(value) => {
                    let threads = self.map_threads(&value);
                    for summary in &threads {
                        self.upsert_summary(summary.clone());
                    }
                    self.emit_workspaces();
                    self.emit(Event::ThreadsChanged { workspace_id: None, threads });
                }
                Err(message) => self.emit_error(format!("搜索会话失败：{message}")),
            },
        }
    }

    fn map_threads(&mut self, value: &Value) -> Vec<ThreadSummary> {
        let now = mapping::now_unix_secs();
        let home = self.config.home_dir();
        let configured: Vec<String> =
            self.workspace_state.workspaces.iter().map(|w| w.path.clone()).collect();
        let discovered = self.discovered.clone();
        let threads = mapping::map_thread_list(
            value,
            |cwd| resolve_workspace_id(cwd, &home, &configured, &discovered),
            now,
        );
        let hidden: HashSet<String> = self.workspace_state.hidden.iter().cloned().collect();
        for summary in &threads {
            let ws = summary.workspace_id.0.clone();
            if !ws.is_empty()
                && !configured.contains(&ws)
                && !hidden.contains(&ws)
                && !self.discovered.contains(&ws)
            {
                self.discovered.push(ws);
            }
        }
        threads
    }

    fn apply_thread_list(&mut self, workspace_id: Option<&WorkspaceId>, value: &Value) {
        let mut incoming = self.map_threads(value);
        if let Some(ws) = workspace_id {
            incoming.retain(|summary| summary.workspace_id == *ws);
            self.summaries.retain(|summary| summary.workspace_id != *ws);
        } else {
            self.summaries.clear();
        }
        self.summaries.extend(incoming);
    }

    fn upsert_summary(&mut self, summary: ThreadSummary) {
        if let Some(existing) = self.summaries.iter_mut().find(|s| s.id == summary.id) {
            *existing = summary;
        } else {
            self.summaries.push(summary);
        }
    }

    fn threads_for(&self, workspace_id: Option<&WorkspaceId>) -> Vec<ThreadSummary> {
        match workspace_id {
            Some(ws) => self
                .summaries
                .iter()
                .filter(|summary| summary.workspace_id == *ws)
                .cloned()
                .collect(),
            None => self.summaries.clone(),
        }
    }

    // -- workspaces ---------------------------------------------------------

    fn build_workspaces(&self) -> Vec<Workspace> {
        let mut out = Vec::new();
        let mut seen: HashSet<String> = HashSet::new();
        for record in &self.workspace_state.workspaces {
            if self.workspace_state.hidden.contains(&record.path) {
                continue;
            }
            let name = self
                .workspace_names
                .get(&record.path)
                .map(|s| s.trim().to_owned())
                .filter(|s| !s.is_empty())
                .unwrap_or_else(|| dir_name(&record.path));
            out.push(Workspace {
                id: WorkspaceId(record.path.clone()),
                name,
                path: record.path.clone(),
                pinned: record.pinned,
                thread_count: self.count_threads(&record.path),
            });
            seen.insert(record.path.clone());
        }
        for path in &self.discovered {
            if seen.contains(path) || self.workspace_state.hidden.contains(path) {
                continue;
            }
            out.push(Workspace {
                id: WorkspaceId(path.clone()),
                name: dir_name(path),
                path: path.clone(),
                pinned: false,
                thread_count: self.count_threads(path),
            });
        }
        out
    }

    fn count_threads(&self, workspace_id: &str) -> usize {
        self.summaries
            .iter()
            .filter(|summary| summary.workspace_id.0 == workspace_id)
            .count()
    }

    fn snapshot(&self) -> StateSnapshot {
        let connection = if self.connected {
            ConnectionState::Connected
        } else if self.connecting {
            ConnectionState::Connecting
        } else {
            ConnectionState::Disconnected
        };
        StateSnapshot {
            workspaces: self.build_workspaces(),
            threads: self.summaries.clone(),
            connection,
        }
    }

    fn workspace_for_cwd(&mut self, cwd: &str, fallback_thread: &ThreadId) -> WorkspaceId {
        if cwd.trim().is_empty() {
            if let Some(summary) = self.summaries.iter().find(|s| s.id == *fallback_thread) {
                return summary.workspace_id.clone();
            }
            if let Some(active) = &self.active {
                if active.thread.id == *fallback_thread {
                    return active.thread.workspace_id.clone();
                }
            }
            return WorkspaceId::default();
        }
        let home = self.config.home_dir();
        let configured: Vec<String> =
            self.workspace_state.workspaces.iter().map(|w| w.path.clone()).collect();
        let workspace = resolve_workspace_id(cwd, &home, &configured, &self.discovered);
        let ws = workspace.0.clone();
        if !ws.is_empty()
            && !configured.contains(&ws)
            && !self.workspace_state.hidden.contains(&ws)
            && !self.discovered.contains(&ws)
        {
            self.discovered.push(ws);
        }
        workspace
    }

    fn cmd_workspace_add(&mut self, raw: String) {
        let home = self.config.home_dir();
        let path = persist::normalize_path(&raw, &home);
        if path.is_empty() {
            self.emit_error("工作区路径无效");
            return;
        }
        if !Path::new(&path).is_dir() {
            self.emit_error(format!("工作区目录不存在：{path}"));
            return;
        }
        self.workspace_state.hidden.retain(|hidden| hidden != &path);
        if !self.workspace_state.workspaces.iter().any(|w| w.path == path) {
            self.workspace_state.workspaces.push(WorkspaceRecord {
                path: path.clone(),
                added_at: mapping::now_unix_secs(),
                pinned: false,
                pinned_at: 0,
            });
        }
        if let Err(err) = self.store.save_workspaces(&self.workspace_state) {
            self.emit_error(format!("保存工作区失败：{err}"));
        }
        let ws = WorkspaceId(path.clone());
        self.emit_workspaces();
        self.spawn_list(
            ListPurpose::Refresh { workspace_id: Some(ws) },
            Some(path),
            None,
            false,
        );
    }

    fn cmd_workspace_remove(&mut self, id: WorkspaceId) {
        let path = id.0.clone();
        self.workspace_state.workspaces.retain(|w| w.path != path);
        if !path.is_empty() && !self.workspace_state.hidden.contains(&path) {
            self.workspace_state.hidden.push(path.clone());
        }
        self.workspace_names.remove(&path);
        if let Err(err) = self.store.save_workspaces(&self.workspace_state) {
            self.emit_error(format!("保存工作区失败：{err}"));
        }
        let _ = self.store.save_names(&self.workspace_names);
        self.discovered.retain(|d| d != &path);
        let removed: Vec<ThreadId> = self
            .summaries
            .iter()
            .filter(|summary| summary.workspace_id == id)
            .map(|summary| summary.id.clone())
            .collect();
        self.summaries.retain(|summary| summary.workspace_id != id);
        for thread_id in &removed {
            if self.active_id.as_ref() == Some(thread_id) {
                self.active = None;
                self.active_id = None;
            }
            self.pending_requests.retain(|_, pending| pending.thread_id.as_ref() != Some(thread_id));
            self.runtime.remove(thread_id);
        }
        self.emit(Event::ThreadsChanged { workspace_id: Some(id), threads: Vec::new() });
        for thread_id in removed {
            self.emit(Event::ThreadRemoved { id: thread_id });
        }
        self.emit_workspaces();
    }

    fn cmd_workspace_rename(&mut self, id: &WorkspaceId, name: String) {
        let name = name.trim().to_owned();
        if name.is_empty() {
            self.workspace_names.remove(&id.0);
        } else {
            self.workspace_names.insert(id.0.clone(), name);
        }
        if let Err(err) = self.store.save_names(&self.workspace_names) {
            self.emit_error(format!("保存工作区名称失败：{err}"));
        }
        self.emit_workspaces();
    }

    fn cmd_workspace_pin(&mut self, id: &WorkspaceId, pinned: bool) {
        if let Some(record) = self.workspace_state.workspaces.iter_mut().find(|w| w.path == id.0) {
            record.pinned = pinned;
            record.pinned_at = if pinned { mapping::now_unix_secs() } else { 0 };
        }
        let (pinned_list, rest): (Vec<_>, Vec<_>) = self
            .workspace_state
            .workspaces
            .iter()
            .cloned()
            .partition(|record| record.pinned);
        self.workspace_state.workspaces = pinned_list.into_iter().chain(rest).collect();
        if let Err(err) = self.store.save_workspaces(&self.workspace_state) {
            self.emit_error(format!("保存工作区失败：{err}"));
        }
        self.emit_workspaces();
    }

    // -- thread operations --------------------------------------------------

    fn open_thread(&mut self, id: ThreadId) {
        self.open_gen += 1;
        let open_gen = self.open_gen;
        let Some(app) = self.app.clone() else {
            self.emit_error("尚未连接 codex app-server，无法打开会话");
            return;
        };
        let tx = self.tx.clone();
        let generation = self.generation;
        let timeout = self.config.request_timeout;
        let _ = thread::Builder::new()
            .name("cdx-core-open".into())
            .spawn(move || {
                let result = open_thread_rpc(&app, &id, timeout);
                let _ = tx.send(CoreMsg::OpDone {
                    generation,
                    result: OpResult::Opened { thread_id: id, open_gen, result },
                });
            });
    }

    fn on_opened(&mut self, thread_id: ThreadId, open_gen: u64, result: Result<Value, String>) {
        if open_gen != self.open_gen {
            return;
        }
        let value = match result {
            Ok(value) => value,
            Err(message) => {
                self.emit_error(format!("打开会话失败：{message}"));
                return;
            }
        };
        let meta = value.get("meta").cloned().unwrap_or(Value::Null);
        let page = value.get("page").cloned().unwrap_or(Value::Null);
        let cwd = meta
            .pointer("/thread/cwd")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_owned();
        let ws = self.workspace_for_cwd(&cwd, &thread_id);
        let Some(mapped) = mapping::map_thread_page(&meta, &page, ws.clone()) else {
            self.emit_error("打开会话失败：无法解析会话数据");
            return;
        };
        self.apply_resume_settings(&thread_id, &meta);
        if let Some(thread_meta) = meta.get("thread") {
            let now = mapping::now_unix_secs();
            if let Some(summary) = mapping::map_thread_meta_at(thread_meta, ws.clone(), now) {
                self.upsert_summary(summary);
                self.emit(Event::ThreadsChanged {
                    workspace_id: Some(ws.clone()),
                    threads: self.threads_for(Some(&ws)),
                });
            }
        }
        let mut active = ActiveThread::from_mapped(mapped);
        let base = active.thread.status;
        active.thread.status = self.effective_status(&thread_id, base);
        let status = active.thread.status;
        let thread = active.thread.clone();
        self.active_id = Some(thread_id.clone());
        self.active = Some(active);
        self.inject_pending_items();
        self.emit(Event::ThreadChanged { thread });
        self.emit(Event::ThreadStatusChanged { thread_id, status });
        self.cmd_git_status(ws);
    }

    fn apply_resume_settings(&mut self, thread_id: &ThreadId, meta: &Value) {
        let runtime = self.runtime.entry(thread_id.clone()).or_default();
        if let Some(model) = meta.get("model").and_then(Value::as_str).filter(|m| !m.is_empty()) {
            runtime.model = Some(model.to_owned());
        }
        if let Some(permission) = parse_permission(meta) {
            runtime.permission = Some(permission);
        }
        if let Some(cwd) = meta.pointer("/thread/cwd").and_then(Value::as_str) {
            runtime.cwd = Some(cwd.to_owned());
        }
    }

    fn cmd_load_earlier(&mut self, id: ThreadId, count: u32) {
        let Some(active) = &self.active else {
            self.emit_error("尚未打开会话，无法加载更早的消息");
            return;
        };
        if active.thread.id != id {
            self.emit_error("请先打开该会话再加载更早的消息");
            return;
        }
        let Some(cursor) = active.cursor.clone() else {
            self.emit_error("没有更早的消息了");
            return;
        };
        let Some(app) = self.app.clone() else {
            self.emit_error("尚未连接 codex app-server");
            return;
        };
        let tx = self.tx.clone();
        let generation = self.generation;
        let timeout = self.config.request_timeout;
        let limit = count.clamp(1, 100);
        let _ = thread::Builder::new()
            .name("cdx-core-earlier".into())
            .spawn(move || {
                let result = app
                    .call_blocking(
                        "thread/turns/list",
                        json!({
                            "threadId": id.as_str(),
                            "limit": limit,
                            "sortDirection": "desc",
                            "cursor": cursor,
                            "itemsView": "full"
                        }),
                        timeout,
                    )
                    .map_err(|err| err.message);
                let _ = tx.send(CoreMsg::OpDone {
                    generation,
                    result: OpResult::LoadedEarlier { thread_id: id, result },
                });
            });
    }

    fn on_loaded_earlier(&mut self, thread_id: ThreadId, result: Result<Value, String>) {
        let page = match result {
            Ok(page) => page,
            Err(message) => {
                self.emit_error(format!("加载更早消息失败：{message}"));
                return;
            }
        };
        let Some(active) = self.active.as_mut() else {
            return;
        };
        if active.thread.id != thread_id {
            return;
        }
        let ws = active.thread.workspace_id.clone();
        let existing = active.thread.clone();
        let Some((turns, new_item_ids)) = mapping::map_thread_turns(&page, ws, Some(&existing))
        else {
            return;
        };
        let existing_len = existing.turns.len();
        let added_turns = turns.len().saturating_sub(existing_len);
        for (_, (ti, _)) in active.item_pos.iter_mut() {
            *ti += added_turns;
        }
        active.thread.turns = turns;
        for (item_id, flat) in new_item_ids {
            if let Some(pos) = flat_to_turn_item(&active.thread.turns, flat) {
                active.item_pos.insert(item_id, pos);
            }
        }
        active.cursor = page
            .get("nextCursor")
            .and_then(Value::as_str)
            .filter(|cursor| !cursor.is_empty())
            .map(str::to_owned);
        let thread = active.thread.clone();
        self.emit(Event::ThreadChanged { thread });
    }

    fn cmd_thread_create(&mut self, workspace_id: WorkspaceId) {
        let cwd = workspace_id.0.clone();
        if cwd.trim().is_empty() {
            self.emit_error("缺少工作区");
            return;
        }
        let Some(app) = self.app.clone() else {
            self.emit_error("尚未连接 codex app-server，无法新建会话");
            return;
        };
        let tx = self.tx.clone();
        let generation = self.generation;
        let timeout = self.config.request_timeout;
        let _ = thread::Builder::new()
            .name("cdx-core-create".into())
            .spawn(move || {
                let result = app
                    .call_blocking("thread/start", json!({ "cwd": cwd }), timeout)
                    .map_err(|err| err.message);
                let _ = tx.send(CoreMsg::OpDone {
                    generation,
                    result: OpResult::Created { workspace_id, result },
                });
            });
    }

    fn on_created(&mut self, workspace_id: WorkspaceId, result: Result<Value, String>) {
        let value = match result {
            Ok(value) => value,
            Err(message) => {
                self.emit_error(format!("新建会话失败：{message}"));
                return;
            }
        };
        let thread_value = value.get("thread").cloned().unwrap_or_else(|| value.clone());
        let Some(mut thread) = mapping::map_thread(&thread_value, workspace_id.clone()) else {
            self.emit_error("新建会话失败：无法解析会话数据");
            return;
        };
        if thread.title.trim().is_empty() {
            thread.title = "新会话".to_owned();
        }
        let now = mapping::now_unix_secs();
        let mut summary = mapping::map_thread_meta_at(&thread_value, workspace_id.clone(), now)
            .unwrap_or(ThreadSummary {
                id: thread.id.clone(),
                workspace_id: workspace_id.clone(),
                title: thread.title.clone(),
                status: thread.status,
                updated_at: "刚刚".to_owned(),
                unread: false,
                branch: None,
            });
        summary.title = thread.title.clone();
        self.upsert_summary(summary);
        self.apply_resume_settings(&thread.id, &value);
        self.runtime.entry(thread.id.clone()).or_default().permission = Some(PermissionMode::WorkspaceWrite);
        self.emit(Event::ThreadsChanged {
            workspace_id: Some(workspace_id.clone()),
            threads: self.threads_for(Some(&workspace_id)),
        });
        self.emit_workspaces();
        self.active_id = Some(thread.id.clone());
        self.active = Some(ActiveThread::from_thread(thread.clone()));
        self.emit(Event::ThreadChanged { thread });
    }

    fn cmd_thread_rename(&mut self, id: ThreadId, title: String) {
        let Some(app) = self.app.clone() else {
            self.emit_error("尚未连接 codex app-server");
            return;
        };
        let tx = self.tx.clone();
        let generation = self.generation;
        let timeout = self.config.request_timeout;
        let thread_id = id.clone();
        let _ = thread::Builder::new()
            .name("cdx-core-rename".into())
            .spawn(move || {
                let result = app
                    .call_blocking(
                        "thread/name/set",
                        json!({ "threadId": thread_id.as_str(), "name": title }),
                        timeout,
                    )
                    .map(|_| ())
                    .map_err(|err| err.message);
                let _ = tx.send(CoreMsg::OpDone {
                    generation,
                    result: OpResult::Renamed { thread_id, title, result },
                });
            });
    }

    fn on_renamed(&mut self, thread_id: ThreadId, title: String, result: Result<(), String>) {
        match result {
            Ok(()) => {
                let mut ws = None;
                if let Some(summary) = self.summaries.iter_mut().find(|s| s.id == thread_id) {
                    summary.title = title.clone();
                    ws = Some(summary.workspace_id.clone());
                }
                if let Some(active) = self.active.as_mut() {
                    if active.thread.id == thread_id {
                        active.thread.title = title;
                        let thread = active.thread.clone();
                        self.emit(Event::ThreadChanged { thread });
                    }
                }
                if let Some(workspace_id) = ws {
                    self.emit(Event::ThreadsChanged {
                        workspace_id: Some(workspace_id.clone()),
                        threads: self.threads_for(Some(&workspace_id)),
                    });
                }
            }
            Err(message) => self.emit_error(format!("重命名会话失败：{message}")),
        }
    }

    fn cmd_thread_archive(&mut self, id: ThreadId, delete: bool) {
        let Some(app) = self.app.clone() else {
            self.emit_error("尚未连接 codex app-server");
            return;
        };
        let tx = self.tx.clone();
        let generation = self.generation;
        let timeout = self.config.request_timeout;
        let thread_id = id.clone();
        let method = if delete { "thread/delete" } else { "thread/archive" };
        let _ = thread::Builder::new()
            .name("cdx-core-archive".into())
            .spawn(move || {
                let result = app
                    .call_blocking(method, json!({ "threadId": thread_id.as_str() }), timeout)
                    .map(|_| ())
                    .map_err(|err| err.message);
                let op = if delete {
                    OpResult::Deleted { thread_id, result }
                } else {
                    OpResult::Archived { thread_id, result }
                };
                let _ = tx.send(CoreMsg::OpDone { generation, result: op });
            });
    }

    fn on_archived(&mut self, thread_id: ThreadId, result: Result<(), String>, delete: bool) {
        match result {
            Ok(()) => {
                let label = if delete { "删除" } else { "归档" };
                let _ = label;
                let mut ws = None;
                if let Some(pos) = self.summaries.iter().position(|s| s.id == thread_id) {
                    let summary = self.summaries.remove(pos);
                    ws = Some(summary.workspace_id);
                }
                if self.active_id.as_ref() == Some(&thread_id) {
                    self.active = None;
                    self.active_id = None;
                }
                self.runtime.remove(&thread_id);
                if let Some(workspace_id) = ws {
                    self.emit(Event::ThreadsChanged {
                        workspace_id: Some(workspace_id.clone()),
                        threads: self.threads_for(Some(&workspace_id)),
                    });
                    self.emit_workspaces();
                }
                self.emit(Event::ThreadRemoved { id: thread_id });
            }
            Err(message) => {
                let label = if delete { "删除" } else { "归档" };
                self.emit_error(format!("{label}会话失败：{message}"));
            }
        }
    }

    fn cmd_thread_fork(&mut self, id: ThreadId) {
        let Some(app) = self.app.clone() else {
            self.emit_error("尚未连接 codex app-server");
            return;
        };
        let tx = self.tx.clone();
        let generation = self.generation;
        let timeout = self.config.request_timeout;
        let source = id.clone();
        let _ = thread::Builder::new()
            .name("cdx-core-fork".into())
            .spawn(move || {
                let result = fork_rpc(&app, &source, timeout);
                let _ = tx.send(CoreMsg::OpDone { generation, result: OpResult::Forked { source, result } });
            });
    }

    fn on_forked(&mut self, source: ThreadId, result: Result<Value, String>) {
        let value = match result {
            Ok(value) => value,
            Err(message) => {
                self.emit_error(format!("分叉会话失败：{message}"));
                return;
            }
        };
        let meta = value.get("meta").cloned().unwrap_or(Value::Null);
        let page = value.get("page").cloned().unwrap_or(Value::Null);
        let cwd = meta
            .pointer("/thread/cwd")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_owned();
        let ws = self.workspace_for_cwd(&cwd, &source);
        let Some(mapped) = mapping::map_thread_page(&meta, &page, ws.clone()) else {
            self.emit_error("分叉会话失败：无法解析会话数据");
            return;
        };
        if let Some(thread_meta) = meta.get("thread") {
            let now = mapping::now_unix_secs();
            if let Some(summary) = mapping::map_thread_meta_at(thread_meta, ws.clone(), now) {
                self.upsert_summary(summary);
            }
        }
        self.emit(Event::ThreadsChanged {
            workspace_id: Some(ws.clone()),
            threads: self.threads_for(Some(&ws)),
        });
        self.emit_workspaces();
        let thread_id = mapped.thread.id.clone();
        let active = ActiveThread::from_mapped(mapped);
        self.active_id = Some(thread_id);
        self.active = Some(active);
        let thread = self.active.as_ref().map(|a| a.thread.clone());
        if let Some(thread) = thread {
            self.emit(Event::ThreadChanged { thread });
        }
    }

    fn cmd_thread_compact(&mut self, id: ThreadId) {
        let Some(app) = self.app.clone() else {
            self.emit_error("尚未连接 codex app-server");
            return;
        };
        let tx = self.tx.clone();
        let generation = self.generation;
        let thread_id = id.clone();
        let _ = thread::Builder::new()
            .name("cdx-core-compact".into())
            .spawn(move || {
                let result = app
                    .call_blocking(
                        "thread/compact/start",
                        json!({ "threadId": thread_id.as_str() }),
                        COMPACT_TIMEOUT,
                    )
                    .map(|_| ())
                    .map_err(|err| err.message);
                let _ = tx.send(CoreMsg::OpDone {
                    generation,
                    result: OpResult::Compacted { thread_id, result },
                });
            });
    }

    fn on_compacted(&mut self, _thread_id: ThreadId, result: Result<(), String>) {
        if let Err(message) = result {
            self.emit_error(format!("压缩会话失败：{message}"));
        }
    }

    // -- messaging ----------------------------------------------------------

    fn is_running(&self, thread_id: &ThreadId) -> bool {
        self.runtime.get(thread_id).map(|rt| rt.running).unwrap_or(false)
    }

    fn cmd_send_message(&mut self, thread_id: ThreadId, text: String, images: Vec<ImageRef>) {
        if self.is_running(&thread_id) {
            self.runtime
                .entry(thread_id)
                .or_default()
                .queue
                .push_back(QueuedMessage { text, images });
            return;
        }
        self.start_turn(thread_id, text, images);
    }

    fn start_turn(&mut self, thread_id: ThreadId, text: String, images: Vec<ImageRef>) {
        let Some(app) = self.app.clone() else {
            self.emit_error("尚未连接 codex app-server，无法发送消息");
            return;
        };
        {
            let runtime = self.runtime.entry(thread_id.clone()).or_default();
            runtime.running = true;
            runtime.running_turn = None;
            runtime.pending_user = Some(text.clone());
        }
        let params = self.build_turn_params(&thread_id, &text, &images);
        let tx = self.tx.clone();
        let generation = self.generation;
        let timeout = self.config.request_timeout;
        let tid = thread_id.clone();
        let _ = thread::Builder::new()
            .name("cdx-core-turn".into())
            .spawn(move || {
                let result = turn_start_rpc(&app, &tid, params, timeout);
                let _ = tx.send(CoreMsg::OpDone {
                    generation,
                    result: OpResult::TurnStarted { thread_id: tid, result },
                });
            });
    }

    fn build_turn_params(&mut self, thread_id: &ThreadId, text: &str, images: &[ImageRef]) -> Value {
        let runtime = self.runtime.get(thread_id);
        let permission = runtime.and_then(|rt| rt.permission).unwrap_or(PermissionMode::WorkspaceWrite);
        let model = runtime.and_then(|rt| rt.model.clone());
        let cwd = runtime
            .and_then(|rt| rt.cwd.clone())
            .or_else(|| self.thread_workspace_path(thread_id));
        let (_, approval, sandbox_policy) = permission_fields(permission);
        let mut input: Vec<Value> = Vec::new();
        if !text.is_empty() {
            input.push(json!({ "type": "text", "text": text, "text_elements": [] }));
        }
        for image in images {
            if let Some(path) = self.resolve_image_path(image) {
                input.push(json!({ "type": "localImage", "path": path }));
            }
        }
        let mut params = Map::new();
        params.insert("threadId".into(), json!(thread_id.as_str()));
        params.insert("input".into(), Value::Array(input));
        params.insert("approvalPolicy".into(), json!(approval));
        params.insert("sandboxPolicy".into(), sandbox_policy);
        if let Some(model) = model.filter(|m| !m.is_empty()) {
            params.insert("model".into(), json!(model));
        }
        if let Some(cwd) = cwd.filter(|c| !c.is_empty()) {
            params.insert("cwd".into(), json!(cwd));
        }
        Value::Object(params)
    }

    fn resolve_image_path(&mut self, image: &ImageRef) -> Option<String> {
        let src = image.src.trim();
        if src.is_empty() {
            return None;
        }
        if src.starts_with("data:") {
            return self.save_data_url_image(src);
        }
        Some(src.to_owned())
    }

    fn save_data_url_image(&mut self, src: &str) -> Option<String> {
        let rest = src.strip_prefix("data:")?;
        let (meta, payload) = rest.split_once(',')?;
        if !meta.contains("base64") {
            return None;
        }
        let mime = meta.split(';').next().unwrap_or("");
        let ext = match mime {
            "image/png" => "png",
            "image/jpeg" | "image/jpg" => "jpg",
            "image/webp" => "webp",
            "image/gif" => "gif",
            _ => "bin",
        };
        use base64::Engine;
        let bytes = base64::engine::general_purpose::STANDARD
            .decode(payload.trim())
            .ok()?;
        self.temp_image_seq += 1;
        let path = std::env::temp_dir().join(format!(
            "cdx-rune-{}-{}.{}",
            std::process::id(),
            self.temp_image_seq,
            ext
        ));
        #[cfg(unix)]
        {
            use std::io::Write;
            use std::os::unix::fs::OpenOptionsExt;
            let mut file = fs::OpenOptions::new()
                .write(true)
                .create(true)
                .truncate(true)
                .mode(0o600)
                .open(&path)
                .ok()?;
            file.write_all(&bytes).ok()?;
        }
        #[cfg(not(unix))]
        {
            fs::write(&path, &bytes).ok()?;
        }
        self.temp_files.push(path.clone());
        Some(path.to_string_lossy().into_owned())
    }

    fn thread_workspace_path(&self, thread_id: &ThreadId) -> Option<String> {
        if let Some(active) = &self.active {
            if active.thread.id == *thread_id && !active.thread.workspace_id.0.is_empty() {
                return Some(active.thread.workspace_id.0.clone());
            }
        }
        self.summaries
            .iter()
            .find(|summary| summary.id == *thread_id)
            .map(|summary| summary.workspace_id.0.clone())
            .filter(|path| !path.is_empty())
    }

    fn on_turn_started_op(&mut self, thread_id: ThreadId, result: Result<Option<TurnId>, String>) {
        match result {
            Ok(turn_id) => {
                let runtime = self.runtime.entry(thread_id.clone()).or_default();
                runtime.running = true;
                if let Some(id) = &turn_id {
                    runtime.running_turn = Some(id.0.clone());
                }
                if let Some(turn_id) = turn_id {
                    self.ensure_running_turn(&thread_id, &turn_id);
                }
                self.refresh_thread_status(&thread_id);
            }
            Err(message) => {
                if let Some(runtime) = self.runtime.get_mut(&thread_id) {
                    runtime.running = false;
                    runtime.running_turn = None;
                    runtime.pending_user = None;
                }
                self.emit_error(format!("发送消息失败：{message}"));
                self.refresh_thread_status(&thread_id);
            }
        }
    }

    fn ensure_running_turn(&mut self, thread_id: &ThreadId, turn_id: &TurnId) {
        let pending_user = self
            .runtime
            .get_mut(thread_id)
            .and_then(|runtime| runtime.pending_user.take());
        let mut changed = None;
        if let Some(active) = self.active.as_mut() {
            if active.thread.id == *thread_id {
                let existed = active.turn_index(turn_id).is_some();
                let index = active.ensure_turn(turn_id);
                let turn = &mut active.thread.turns[index];
                turn.status = TurnStatus::Running;
                if turn.user.is_none() {
                    turn.user = pending_user;
                }
                if !existed {
                    changed = Some(active.thread.clone());
                }
            }
        }
        if let Some(thread) = changed {
            self.emit(Event::ThreadChanged { thread });
        }
    }

    fn cmd_interrupt(&mut self, thread_id: ThreadId) {
        let turn_id = self
            .runtime
            .get(&thread_id)
            .and_then(|runtime| runtime.running_turn.clone());
        let Some(turn_id) = turn_id else {
            self.emit_error("当前没有正在运行的回合");
            return;
        };
        let Some(app) = self.app.clone() else {
            self.emit_error("尚未连接 codex app-server");
            return;
        };
        let tx = self.tx.clone();
        let generation = self.generation;
        let timeout = self.config.request_timeout;
        let tid = thread_id.clone();
        let _ = thread::Builder::new()
            .name("cdx-core-interrupt".into())
            .spawn(move || {
                let result = app
                    .call_blocking(
                        "turn/interrupt",
                        json!({ "threadId": tid.as_str(), "turnId": turn_id }),
                        timeout,
                    )
                    .map(|_| ())
                    .map_err(|err| err.message);
                let _ = tx.send(CoreMsg::OpDone {
                    generation,
                    result: OpResult::Interrupted { thread_id: tid, result },
                });
            });
    }

    fn on_interrupted(&mut self, _thread_id: ThreadId, result: Result<(), String>) {
        if let Err(message) = result {
            self.emit_error(format!("中断回合失败：{message}"));
        }
    }

    // -- approvals & user input ---------------------------------------------

    fn on_server_request(&mut self, id: JsonRpcId, method: String, params: Value) {
        let thread_id = params_thread_id(&params);
        let turn_id = params_turn_id(&params);
        if let Some(info) = mapping::map_approval_request(&method, &params) {
            self.register_pending(
                id,
                method,
                params,
                thread_id,
                turn_id,
                PendingKind::Approval(info),
            );
            return;
        }
        if method == "item/tool/requestUserInput" {
            let question_ids = mapping::user_input_question_ids(&params);
            let prompt = mapping::user_input_prompt(&params);
            self.register_pending(
                id,
                method,
                params,
                thread_id,
                turn_id,
                PendingKind::UserInput { question_ids, prompt },
            );
            return;
        }
        if let Some(app) = &self.app {
            let _ = app.respond_error(&id, -32601, "CDX 暂不支持该请求");
        }
        self.emit_error(format!("暂不支持的 app-server 请求：{method}"));
    }

    fn register_pending(
        &mut self,
        raw_id: JsonRpcId,
        method: String,
        params: Value,
        thread_id: Option<ThreadId>,
        turn_id: Option<TurnId>,
        kind: PendingKind,
    ) {
        self.pending_seq += 1;
        let request_id = format!("req-{}-{}", self.generation, self.pending_seq);
        let item = match &kind {
            PendingKind::Approval(info) => Item::ApprovalRequest {
                id: request_id.clone(),
                kind: info.kind,
                command: info.command.clone(),
                detail: info.detail.clone(),
            },
            PendingKind::UserInput { prompt, .. } => Item::UserInputRequest {
                id: request_id.clone(),
                prompt: prompt.clone(),
            },
        };
        let mut inserted = None;
        if let (Some(tid), Some(active)) = (&thread_id, self.active.as_mut()) {
            if active.thread.id == *tid {
                let turn = match &turn_id {
                    Some(turn_id) if active.turn_index(turn_id).is_some() => turn_id.clone(),
                    _ => active
                        .thread
                        .turns
                        .last()
                        .map(|turn| turn.id.clone())
                        .unwrap_or_else(|| TurnId::new("pending")),
                };
                let item_id = ItemId::new(request_id.clone());
                active.upsert_item(&turn, &item_id, item.clone());
                inserted = Some((turn.clone(), item_id.clone()));
                self.emit(Event::ItemUpserted {
                    thread_id: tid.clone(),
                    turn_id: turn,
                    item_id,
                    item: item.clone(),
                });
            }
        }
        match &kind {
            PendingKind::Approval(info) => self.emit(Event::ApprovalRequested {
                thread_id: thread_id.clone().unwrap_or_default(),
                request_id: request_id.clone(),
                command: info.command.clone(),
            }),
            PendingKind::UserInput { prompt, .. } => self.emit(Event::UserInputRequested {
                thread_id: thread_id.clone().unwrap_or_default(),
                request_id: request_id.clone(),
                prompt: prompt.clone(),
            }),
        }
        self.pending_requests.insert(
            request_id.clone(),
            PendingRequest {
                request_id,
                raw_id,
                method,
                params,
                thread_id: thread_id.clone(),
                kind,
                item: inserted,
            },
        );
        if let Some(tid) = &thread_id {
            self.refresh_thread_status(tid);
        }
    }

    fn cmd_respond_approval(&mut self, request_id: String, decision: ApprovalDecision) {
        let Some(pending) = self.pending_requests.remove(&request_id) else {
            self.emit_error(format!("未知或已处理的请求：{request_id}"));
            return;
        };
        if !matches!(pending.kind, PendingKind::Approval(_)) {
            self.pending_requests.insert(request_id.clone(), pending);
            self.emit_error(format!("请求 {request_id} 不是审批请求"));
            return;
        }
        if let Some(app) = &self.app {
            let value = mapping::map_approval_response(&pending.method, &pending.params, decision);
            let _ = app.respond(&pending.raw_id, value);
        }
        self.finish_pending(pending);
    }

    fn cmd_respond_user_input(&mut self, request_id: String, answer: String) {
        let question_ids = match self.pending_requests.get(&request_id) {
            Some(pending) => match &pending.kind {
                PendingKind::UserInput { question_ids, .. } => question_ids.clone(),
                _ => {
                    self.emit_error(format!("请求 {request_id} 不是用户输入请求"));
                    return;
                }
            },
            None => {
                self.emit_error(format!("未知或已处理的请求：{request_id}"));
                return;
            }
        };
        if question_ids.len() != 1 {
            self.emit_error("该请求包含多个问题，请逐题作答");
            return;
        }
        let answers = vec![UserInputAnswer {
            id: question_ids[0].clone(),
            answers: vec![answer],
        }];
        self.complete_user_input(request_id, answers, false);
    }

    fn cmd_respond_user_input_answers(
        &mut self,
        request_id: String,
        answers: Vec<UserInputAnswer>,
        skipped: bool,
    ) {
        match self.pending_requests.get(&request_id) {
            Some(pending) if matches!(pending.kind, PendingKind::UserInput { .. }) => {}
            Some(_) => {
                self.emit_error(format!("请求 {request_id} 不是用户输入请求"));
                return;
            }
            None => {
                self.emit_error(format!("未知或已处理的请求：{request_id}"));
                return;
            }
        }
        self.complete_user_input(request_id, answers, skipped);
    }

    fn complete_user_input(
        &mut self,
        request_id: String,
        answers: Vec<UserInputAnswer>,
        skipped: bool,
    ) {
        let Some(pending) = self.pending_requests.remove(&request_id) else {
            self.emit_error(format!("未知或已处理的请求：{request_id}"));
            return;
        };
        if let Some(app) = &self.app {
            let value = mapping::map_user_input_response(&pending.params, &answers, skipped);
            let _ = app.respond(&pending.raw_id, value);
        }
        self.finish_pending(pending);
    }

    fn finish_pending(&mut self, pending: PendingRequest) {
        if let Some((turn_id, item_id)) = pending.item.clone() {
            let mut removed = None;
            if let Some(active) = self.active.as_mut() {
                if pending.thread_id.as_ref() == Some(&active.thread.id) {
                    active.remove_item(&item_id);
                    removed = Some(active.thread.id.clone());
                }
            }
            if let Some(thread_id) = removed {
                self.emit(Event::ItemRemoved { thread_id, turn_id, item_id });
            }
        }
        self.emit(Event::RequestResolved { request_id: pending.request_id.clone() });
        if let Some(tid) = &pending.thread_id {
            self.refresh_thread_status(tid);
        }
    }

    fn on_server_request_resolved(&mut self, params: &Value) {
        let Some(raw) = params.get("requestId").and_then(JsonRpcId::from_value) else {
            return;
        };
        let request_id = self
            .pending_requests
            .values()
            .find(|pending| pending.raw_id == raw)
            .map(|pending| pending.request_id.clone());
        if let Some(request_id) = request_id {
            if let Some(pending) = self.pending_requests.remove(&request_id) {
                self.finish_pending(pending);
            }
        }
    }

    // -- status helpers -----------------------------------------------------

    fn effective_status(&self, thread_id: &ThreadId, base: ThreadStatus) -> ThreadStatus {
        let mut approval = false;
        let mut input = false;
        for pending in self.pending_requests.values() {
            if pending.thread_id.as_ref() == Some(thread_id) {
                match pending.kind {
                    PendingKind::Approval(_) => approval = true,
                    PendingKind::UserInput { .. } => input = true,
                }
            }
        }
        if approval {
            ThreadStatus::WaitingApproval
        } else if input {
            ThreadStatus::WaitingInput
        } else {
            base
        }
    }

    fn refresh_thread_status(&mut self, thread_id: &ThreadId) {
        let base = match self.runtime.get(thread_id) {
            Some(runtime) => runtime.base_status.unwrap_or(if runtime.running {
                ThreadStatus::Running
            } else {
                ThreadStatus::Idle
            }),
            None => ThreadStatus::Idle,
        };
        let status = self.effective_status(thread_id, base);
        if let Some(summary) = self.summaries.iter_mut().find(|s| s.id == *thread_id) {
            summary.status = status;
        }
        if let Some(active) = self.active.as_mut() {
            if active.thread.id == *thread_id {
                active.thread.status = status;
            }
        }
        self.emit(Event::ThreadStatusChanged { thread_id: thread_id.clone(), status });
    }

    fn inject_pending_items(&mut self) {
        let Some(active) = self.active.as_mut() else {
            return;
        };
        let thread_id = active.thread.id.clone();
        let mut emitted = Vec::new();
        for pending in self.pending_requests.values_mut() {
            if pending.thread_id.as_ref() != Some(&thread_id) {
                continue;
            }
            let turn = active
                .thread
                .turns
                .last()
                .map(|turn| turn.id.clone())
                .unwrap_or_else(|| TurnId::new("pending"));
            let item = match &pending.kind {
                PendingKind::Approval(info) => Item::ApprovalRequest {
                    id: pending.request_id.clone(),
                    kind: info.kind,
                    command: info.command.clone(),
                    detail: info.detail.clone(),
                },
                PendingKind::UserInput { prompt, .. } => Item::UserInputRequest {
                    id: pending.request_id.clone(),
                    prompt: prompt.clone(),
                },
            };
            let item_id = ItemId::new(pending.request_id.clone());
            active.upsert_item(&turn, &item_id, item.clone());
            pending.item = Some((turn.clone(), item_id.clone()));
            emitted.push((turn, item_id, item));
        }
        for (turn_id, item_id, item) in emitted {
            self.emit(Event::ItemUpserted { thread_id: thread_id.clone(), turn_id, item_id, item });
        }
    }

    // -- notifications ------------------------------------------------------

    fn on_notification(&mut self, method: &str, params: &Value) {
        match method {
            "thread/started" => self.on_thread_started(params),
            "thread/name/updated" => self.on_thread_name_updated(params),
            "thread/readState/changed" => self.on_thread_read_state(params),
            "thread/status/changed" => self.on_thread_status_changed(params),
            "thread/archived" | "thread/deleted" => self.on_thread_removed_note(params),
            "turn/started" => self.on_turn_started(params),
            "turn/completed" => self.on_turn_completed(params),
            "item/started" | "item/completed" => self.on_item_event(params),
            "item/agentMessage/delta" => self.on_delta(params, DeltaKind::AgentMessage),
            "item/commandExecution/outputDelta" => self.on_delta(params, DeltaKind::CommandOutput),
            "item/reasoning/summaryTextDelta" | "item/reasoning/textDelta" => {
                self.on_delta(params, DeltaKind::Reasoning)
            }
            "item/fileChange/patchUpdated" => self.on_patch_updated(params),
            "serverRequest/resolved" => self.on_server_request_resolved(params),
            "error" => self.on_error_notification(params),
            _ => {}
        }
    }

    fn on_thread_started(&mut self, params: &Value) {
        let thread = params
            .get("thread")
            .filter(|value| value.is_object())
            .cloned()
            .unwrap_or_else(|| params.clone());
        let Some(id) = thread.get("id").and_then(Value::as_str) else {
            return;
        };
        let thread_id = ThreadId::new(id);
        let cwd = thread.get("cwd").and_then(Value::as_str).unwrap_or("").to_owned();
        let ws = self.workspace_for_cwd(&cwd, &thread_id);
        let now = mapping::now_unix_secs();
        if let Some(summary) = mapping::map_thread_meta_at(&thread, ws.clone(), now) {
            self.upsert_summary(summary);
            self.emit(Event::ThreadsChanged {
                workspace_id: Some(ws.clone()),
                threads: self.threads_for(Some(&ws)),
            });
            self.emit_workspaces();
        }
    }

    fn on_thread_name_updated(&mut self, params: &Value) {
        let Some(id) = params.get("threadId").and_then(Value::as_str) else {
            return;
        };
        let name = params
            .get("threadName")
            .or_else(|| params.get("name"))
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_owned();
        let thread_id = ThreadId::new(id);
        let mut ws = None;
        if let Some(summary) = self.summaries.iter_mut().find(|s| s.id == thread_id) {
            summary.title = name.clone();
            ws = Some(summary.workspace_id.clone());
        }
        let mut active_changed = None;
        if let Some(active) = self.active.as_mut() {
            if active.thread.id == thread_id {
                active.thread.title = name;
                active_changed = Some(active.thread.clone());
            }
        }
        if let Some(thread) = active_changed {
            self.emit(Event::ThreadChanged { thread });
        }
        if let Some(workspace_id) = ws {
            self.emit(Event::ThreadsChanged {
                workspace_id: Some(workspace_id.clone()),
                threads: self.threads_for(Some(&workspace_id)),
            });
        }
    }

    fn on_thread_read_state(&mut self, params: &Value) {
        let Some(id) = params.get("threadId").and_then(Value::as_str) else {
            return;
        };
        let unread = mapping::map_unread(params.get("readState"));
        let thread_id = ThreadId::new(id);
        let mut ws = None;
        if let Some(summary) = self.summaries.iter_mut().find(|s| s.id == thread_id) {
            summary.unread = unread;
            ws = Some(summary.workspace_id.clone());
        }
        if let Some(workspace_id) = ws {
            self.emit(Event::ThreadsChanged {
                workspace_id: Some(workspace_id.clone()),
                threads: self.threads_for(Some(&workspace_id)),
            });
        }
    }

    fn on_thread_status_changed(&mut self, params: &Value) {
        let Some(id) = params.get("threadId").and_then(Value::as_str) else {
            return;
        };
        let thread_id = ThreadId::new(id);
        let base = mapping::map_thread_status(params.get("status").unwrap_or(&Value::Null));
        self.runtime.entry(thread_id.clone()).or_default().base_status = Some(base);
        self.refresh_thread_status(&thread_id);
    }

    fn on_thread_removed_note(&mut self, params: &Value) {
        let Some(id) = params.get("threadId").and_then(Value::as_str) else {
            return;
        };
        let thread_id = ThreadId::new(id);
        if let Some(pos) = self.summaries.iter().position(|s| s.id == thread_id) {
            let summary = self.summaries.remove(pos);
            if self.active_id.as_ref() == Some(&thread_id) {
                self.active = None;
                self.active_id = None;
            }
            self.emit(Event::ThreadsChanged {
                workspace_id: Some(summary.workspace_id.clone()),
                threads: self.threads_for(Some(&summary.workspace_id)),
            });
            self.emit(Event::ThreadRemoved { id: thread_id });
        }
    }

    fn on_turn_started(&mut self, params: &Value) {
        let Some(thread_id) = params_thread_id(params) else {
            return;
        };
        let Some(turn_id) = params.get("turn").and_then(|t| t.get("id")).and_then(Value::as_str)
        else {
            return;
        };
        let turn_id = TurnId::new(turn_id);
        {
            let runtime = self.runtime.entry(thread_id.clone()).or_default();
            runtime.running = true;
            if runtime.running_turn.is_none() {
                runtime.running_turn = Some(turn_id.0.clone());
            }
        }
        self.ensure_running_turn(&thread_id, &turn_id);
        self.emit(Event::TurnStarted { thread_id: thread_id.clone(), turn_id });
        self.refresh_thread_status(&thread_id);
    }

    fn on_turn_completed(&mut self, params: &Value) {
        let Some(thread_id) = params_thread_id(params) else {
            return;
        };
        let turn_value = params.get("turn").cloned().unwrap_or(Value::Null);
        let turn_id = TurnId::new(
            turn_value
                .get("id")
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_owned(),
        );
        let ws = self
            .thread_workspace_path(&thread_id)
            .map(WorkspaceId)
            .unwrap_or_default();
        let pending_user = self
            .runtime
            .get_mut(&thread_id)
            .and_then(|runtime| runtime.pending_user.take());
        let status = mapping::map_turn_status(
            turn_value.get("status").and_then(Value::as_str).unwrap_or(""),
        );
        if let Some(mapped) = mapping::map_turn(&turn_value, ws) {
            self.apply_completed_turn(&thread_id, mapped, pending_user);
        }
        if let Some(runtime) = self.runtime.get_mut(&thread_id) {
            runtime.running = false;
            runtime.running_turn = None;
        }
        self.emit(Event::TurnEnded {
            thread_id: thread_id.clone(),
            turn_id,
            status,
        });
        if let Some(summary) = self.summaries.iter_mut().find(|s| s.id == thread_id) {
            summary.updated_at = "刚刚".to_owned();
        }
        self.refresh_thread_status(&thread_id);
        if let Some(active) = &self.active {
            if active.thread.id == thread_id {
                let thread = active.thread.clone();
                self.emit(Event::ThreadChanged { thread });
            }
        }
        self.start_next_queued(&thread_id);
    }

    fn apply_completed_turn(
        &mut self,
        thread_id: &ThreadId,
        mapped: MappedTurn,
        pending_user: Option<String>,
    ) {
        let Some(active) = self.active.as_mut() else {
            return;
        };
        if active.thread.id != *thread_id {
            return;
        }
        let tid = mapped.turn.id.clone();
        let index = match active.turn_index(&tid) {
            Some(index) => {
                let existing = &mut active.thread.turns[index];
                if mapped.turn.user.is_some() {
                    existing.user = mapped.turn.user.clone();
                }
                if !mapped.turn.items.is_empty() {
                    existing.items = mapped.turn.items.clone();
                }
                existing.status = mapped.turn.status;
                index
            }
            None => {
                let mut turn = mapped.turn.clone();
                if turn.user.is_none() {
                    turn.user = pending_user;
                }
                active.thread.turns.push(turn);
                active.thread.turns.len() - 1
            }
        };
        active.item_pos.retain(|_, (ti, _)| *ti != index);
        for (item_id, ii) in &mapped.item_ids {
            active.item_pos.insert(item_id.clone(), (index, *ii));
        }
    }

    fn start_next_queued(&mut self, thread_id: &ThreadId) {
        let next = self
            .runtime
            .get_mut(thread_id)
            .and_then(|runtime| runtime.queue.pop_front());
        if let Some(message) = next {
            self.start_turn(thread_id.clone(), message.text, message.images);
        }
    }

    fn on_item_event(&mut self, params: &Value) {
        let Some(thread_id) = params_thread_id(params) else {
            return;
        };
        let Some(turn_id) = params_turn_id(params) else {
            return;
        };
        let Some(item_value) = params.get("item") else {
            return;
        };
        match mapping::map_thread_item(item_value) {
            MappedItem::Item(item_id, item) => {
                self.apply_item_upsert(&thread_id, &turn_id, &item_id, item);
            }
            MappedItem::UserText { text, .. } => {
                if let Some(active) = self.active.as_mut() {
                    if active.thread.id == thread_id {
                        if let Some(index) = active.turn_index(&turn_id) {
                            let turn = &mut active.thread.turns[index];
                            if turn.user.is_none() && !text.is_empty() {
                                turn.user = Some(text);
                            }
                        }
                    }
                }
            }
            MappedItem::Ignored => {}
        }
    }

    fn apply_item_upsert(
        &mut self,
        thread_id: &ThreadId,
        turn_id: &TurnId,
        item_id: &ItemId,
        item: Item,
    ) {
        let mut applied = false;
        if let Some(active) = self.active.as_mut() {
            if active.thread.id == *thread_id {
                active.upsert_item(turn_id, item_id, item.clone());
                applied = true;
            }
        }
        if applied {
            self.emit(Event::ItemUpserted {
                thread_id: thread_id.clone(),
                turn_id: turn_id.clone(),
                item_id: item_id.clone(),
                item,
            });
        }
    }

    fn on_delta(&mut self, params: &Value, kind: DeltaKind) {
        let Some(thread_id) = params_thread_id(params) else {
            return;
        };
        let Some(turn_id) = params_turn_id(params) else {
            return;
        };
        let Some(item_id) = params
            .get("itemId")
            .or_else(|| params.get("item_id"))
            .and_then(Value::as_str)
            .map(ItemId::new)
        else {
            return;
        };
        let Some(delta) = params.get("delta").and_then(Value::as_str) else {
            return;
        };
        let mut draft: Option<Item> = None;
        if let Some(active) = self.active.as_mut() {
            if active.thread.id == thread_id {
                if !active.item_pos.contains_key(&item_id) {
                    let item = match kind {
                        DeltaKind::AgentMessage => Item::AgentMessage { text: String::new() },
                        DeltaKind::CommandOutput => Item::CommandExecution {
                            command: String::new(),
                            output: String::new(),
                            exit: None,
                            running: true,
                        },
                        DeltaKind::Reasoning => Item::Reasoning { text: String::new() },
                    };
                    active.upsert_item(&turn_id, &item_id, item.clone());
                    draft = Some(item);
                }
                active.append_delta(&item_id, delta);
            }
        }
        if let Some(item) = draft {
            self.emit(Event::ItemUpserted {
                thread_id: thread_id.clone(),
                turn_id: turn_id.clone(),
                item_id: item_id.clone(),
                item,
            });
        }
        self.emit(Event::ItemDelta {
            thread_id,
            item_id,
            delta: delta.to_owned(),
        });
    }

    fn on_patch_updated(&mut self, params: &Value) {
        let Some(thread_id) = params_thread_id(params) else {
            return;
        };
        let Some(turn_id) = params_turn_id(params) else {
            return;
        };
        let Some(item_id) = params.get("itemId").and_then(Value::as_str).map(ItemId::new) else {
            return;
        };
        let files = params.get("changes").map(mapping::map_file_changes).unwrap_or_default();
        self.apply_item_upsert(&thread_id, &turn_id, &item_id, Item::FileChange { files });
    }

    fn on_error_notification(&mut self, params: &Value) {
        let message = params
            .pointer("/error/message")
            .and_then(Value::as_str)
            .or_else(|| params.get("message").and_then(Value::as_str))
            .unwrap_or("codex app-server 报告错误")
            .to_owned();
        let will_retry = params.get("willRetry").and_then(Value::as_bool).unwrap_or(false);
        if let (Some(thread_id), Some(turn_id)) =
            (params_thread_id(params), params_turn_id(params))
        {
            let item_id = ItemId::new(format!("error-{turn_id}"));
            self.apply_item_upsert(&thread_id, &turn_id, &item_id, Item::Error { message: message.clone() });
        }
        if !will_retry {
            self.emit_error(message);
        }
    }

    // -- op results ---------------------------------------------------------

    fn handle_op_done(&mut self, result: OpResult) {
        match result {
            OpResult::Listed { purpose, result } => self.on_listed(purpose, result),
            OpResult::Opened { thread_id, open_gen, result } => {
                self.on_opened(thread_id, open_gen, result)
            }
            OpResult::LoadedEarlier { thread_id, result } => {
                self.on_loaded_earlier(thread_id, result)
            }
            OpResult::Created { workspace_id, result } => self.on_created(workspace_id, result),
            OpResult::Renamed { thread_id, title, result } => {
                self.on_renamed(thread_id, title, result)
            }
            OpResult::Archived { thread_id, result } => self.on_archived(thread_id, result, false),
            OpResult::Deleted { thread_id, result } => self.on_archived(thread_id, result, true),
            OpResult::Forked { source, result } => self.on_forked(source, result),
            OpResult::Compacted { thread_id, result } => self.on_compacted(thread_id, result),
            OpResult::TurnStarted { thread_id, result } => {
                self.on_turn_started_op(thread_id, result)
            }
            OpResult::Interrupted { thread_id, result } => self.on_interrupted(thread_id, result),
        }
    }

    fn handle_local(&mut self, result: LocalResult) {
        match result {
            LocalResult::GitStatus { workspace_id, result } => match result {
                Ok(status) => {
                    if let Some(active) = self.active.as_mut() {
                        if active.thread.workspace_id == workspace_id {
                            if let Some(thread_id) = self.active_id.clone() {
                                if let Some(summary) = self.summaries.iter_mut().find(|s| s.id == thread_id) {
                                    if let Some(branch) = status.as_ref().map(|s| s.branch.clone()) {
                                        summary.branch = Some(branch);
                                    }
                                }
                            }
                        }
                    }
                    self.emit(Event::GitStatusLoaded { workspace_id, status });
                }
                Err(message) => self.emit_error(format!("读取 Git 状态失败：{message}")),
            },
            LocalResult::GitDiff { workspace_id, path, result } => match result {
                Ok(diff) => {
                    let path = if diff.path.is_empty() { path } else { diff.path.clone() };
                    self.emit(Event::GitDiffLoaded { workspace_id, path, diff });
                }
                Err(message) => self.emit_error(format!("读取文件改动失败：{message}")),
            },
            LocalResult::ListedFiles { workspace_id, result } => match result {
                Ok(root) => self.emit(Event::FilesChanged { workspace_id, root }),
                Err(message) => self.emit_error(format!("列出目录失败：{message}")),
            },
            LocalResult::ReadFile { result } => match result {
                Ok(data) => self.emit(Event::FileRead {
                    path: data.path,
                    content: data.content,
                    binary: data.binary,
                    size: data.size,
                }),
                Err(message) => self.emit_error(format!("读取文件失败：{message}")),
            },
        }
    }

    // -- local commands -----------------------------------------------------

    fn cmd_git_status(&mut self, workspace_id: WorkspaceId) {
        let root = workspace_id.0.clone();
        if root.is_empty() {
            self.emit_error("缺少工作区");
            return;
        }
        let tx = self.tx.clone();
        let _ = thread::Builder::new()
            .name("cdx-core-git".into())
            .spawn(move || {
                let result = git::git_status(&root);
                let _ = tx.send(CoreMsg::Local(LocalResult::GitStatus { workspace_id, result }));
            });
    }

    fn cmd_git_diff(&mut self, workspace_id: WorkspaceId, path: String) {
        let root = workspace_id.0.clone();
        if root.is_empty() {
            self.emit_error("缺少工作区");
            return;
        }
        let tx = self.tx.clone();
        let _ = thread::Builder::new()
            .name("cdx-core-git".into())
            .spawn(move || {
                let result = git::git_diff(&root, &path);
                let _ = tx.send(CoreMsg::Local(LocalResult::GitDiff { workspace_id, path, result }));
            });
    }

    fn cmd_list_files(&mut self, root: String, dir: String) {
        let Some(workspace_id) = self.workspace_for_root(&root) else {
            self.emit_error(format!("未知工作区目录：{root}"));
            return;
        };
        let tx = self.tx.clone();
        let _ = thread::Builder::new()
            .name("cdx-core-files".into())
            .spawn(move || {
                let result = files::list_dir(&root, &dir);
                let _ = tx.send(CoreMsg::Local(LocalResult::ListedFiles { workspace_id, result }));
            });
    }

    fn cmd_read_file(&mut self, path: String) {
        let Some(root) = self.workspace_root_containing(&path) else {
            self.emit_error("只能查看工作区内的文件");
            return;
        };
        let tx = self.tx.clone();
        let _ = thread::Builder::new()
            .name("cdx-core-read".into())
            .spawn(move || {
                let result = files::read_file(&root, &path);
                let _ = tx.send(CoreMsg::Local(LocalResult::ReadFile { result }));
            });
    }

    fn workspace_for_root(&self, root: &str) -> Option<WorkspaceId> {
        let home = self.config.home_dir();
        let normalized = persist::normalize_path(root, &home);
        if normalized.is_empty() {
            return None;
        }
        let known = self
            .workspace_state
            .workspaces
            .iter()
            .any(|record| record.path == normalized)
            || self.discovered.iter().any(|path| path == &normalized);
        if known {
            Some(WorkspaceId(normalized))
        } else {
            None
        }
    }

    fn workspace_root_containing(&self, path: &str) -> Option<String> {
        let home = self.config.home_dir();
        let normalized = persist::normalize_path(path, &home);
        if normalized.is_empty() {
            return None;
        }
        let mut best: Option<String> = None;
        let mut consider = |candidate: &str| {
            if normalized == candidate || normalized.starts_with(&format!("{candidate}/")) {
                if best.as_ref().map_or(true, |b| candidate.len() > b.len()) {
                    best = Some(candidate.to_owned());
                }
            }
        };
        for record in &self.workspace_state.workspaces {
            consider(&record.path);
        }
        for path in &self.discovered {
            consider(path);
        }
        best
    }
}

#[derive(Clone, Copy)]
enum DeltaKind {
    AgentMessage,
    CommandOutput,
    Reasoning,
}

// ---------------------------------------------------------------------------
// Free helpers
// ---------------------------------------------------------------------------

fn connect_and_handshake(
    config: &Config,
    generation: u64,
    tx: Sender<CoreMsg>,
) -> Result<Arc<AppServer>, String> {
    let pair = match &config.transport_connector {
        Some(connector) => connector()?,
        None => default_transport(config)?,
    };
    let (incoming_tx, incoming_rx) = mpsc::channel::<RpcIncoming>();
    let bridge_tx = tx;
    let _ = thread::Builder::new()
        .name("cdx-core-rpc-bridge".into())
        .spawn(move || {
            while let Ok(event) = incoming_rx.recv() {
                let closed = matches!(event, RpcIncoming::Closed { .. });
                if bridge_tx.send(CoreMsg::Incoming { generation, event }).is_err() {
                    break;
                }
                if closed {
                    break;
                }
            }
        });
    let app = Arc::new(AppServer::new(pair, incoming_tx));
    match app.initialize_blocking(env!("CARGO_PKG_VERSION")) {
        Ok(_) => Ok(app),
        Err(err) => {
            app.close();
            Err(format!("initialize 失败：{}", err.message))
        }
    }
}

fn default_transport(config: &Config) -> Result<transport::TransportPair, String> {
    let binary = config.codex_bin_path();
    let codex_home = config.codex_home_dir();
    let _ = fs::create_dir_all(&codex_home);
    let mut env: Vec<(String, String)> = Vec::new();
    env.push(("CODEX_HOME".into(), codex_home.to_string_lossy().into_owned()));
    let current_path = std::env::var("PATH").unwrap_or_default();
    let path = if current_path.is_empty() {
        CODEX_PATH_PREFIX.to_owned()
    } else {
        format!("{CODEX_PATH_PREFIX}:{current_path}")
    };
    env.push(("PATH".into(), path));
    if std::env::var_os("CODEX_API_KEY").is_none() {
        if let Some(key) = read_zshrc_api_key(&config.home_dir()) {
            env.push(("CODEX_API_KEY".into(), key));
        }
    }
    transport::stdio_pair(&binary.to_string_lossy(), &env)
}

fn read_zshrc_api_key(home: &Path) -> Option<String> {
    let text = fs::read_to_string(home.join(".zshrc")).ok()?;
    for line in text.lines() {
        let line = line.trim();
        let line = line.strip_prefix("export ").unwrap_or(line).trim();
        if let Some(value) = line.strip_prefix("CODEX_API_KEY=") {
            let value = value.trim().trim_matches('"').trim_matches('\'');
            if !value.is_empty() {
                return Some(value.to_owned());
            }
        }
    }
    None
}

fn list_params(cwd: Option<&str>, query: Option<&str>) -> Value {
    let mut params = Map::new();
    params.insert("limit".into(), json!(LIST_LIMIT));
    params.insert("sortKey".into(), json!("updated_at"));
    params.insert("sortDirection".into(), json!("desc"));
    params.insert("archived".into(), json!(false));
    params.insert(
        "searchTerm".into(),
        query.filter(|q| !q.is_empty()).map(|q| json!(q)).unwrap_or(Value::Null),
    );
    if let Some(cwd) = cwd.filter(|c| !c.is_empty()) {
        params.insert("cwd".into(), json!(cwd));
    }
    Value::Object(params)
}

fn fetch_threads(app: &AppServer, base: Value, timeout: Duration) -> Result<Value, String> {
    let mut all: Vec<Value> = Vec::new();
    let mut read_states = Map::new();
    let mut cursor: Option<String> = None;
    for _ in 0..LIST_MAX_PAGES {
        let mut params = base.clone();
        params["cursor"] = cursor.clone().map(Value::String).unwrap_or(Value::Null);
        let response = app
            .call_blocking("thread/list", params, timeout)
            .map_err(|err| err.message)?;
        if let Some(data) = response.get("data").and_then(Value::as_array) {
            all.extend(data.iter().cloned());
        }
        if let Some(states) = response.get("readStates").and_then(Value::as_object) {
            for (key, value) in states {
                read_states.insert(key.clone(), value.clone());
            }
        }
        if all.len() >= LIST_MAX_ITEMS {
            break;
        }
        cursor = response
            .get("nextCursor")
            .and_then(Value::as_str)
            .filter(|cursor| !cursor.is_empty())
            .map(str::to_owned);
        if cursor.is_none() {
            break;
        }
    }
    Ok(json!({ "data": all, "readStates": Value::Object(read_states) }))
}

fn open_thread_rpc(app: &AppServer, id: &ThreadId, timeout: Duration) -> Result<Value, String> {
    let meta = match app.call_blocking(
        "thread/resume",
        json!({ "threadId": id.as_str(), "excludeTurns": true }),
        timeout,
    ) {
        Ok(value) => value,
        Err(first) => app
            .call_blocking("thread/read", json!({ "threadId": id.as_str() }), timeout)
            .map_err(|second| format!("{}；{}", first.message, second.message))?,
    };
    let page = app
        .call_blocking(
            "thread/turns/list",
            json!({
                "threadId": id.as_str(),
                "limit": OPEN_TURNS_LIMIT,
                "sortDirection": "desc",
                "itemsView": "full"
            }),
            timeout,
        )
        .map_err(|err| err.message)?;
    Ok(json!({ "meta": meta, "page": page }))
}

fn fork_rpc(app: &AppServer, source: &ThreadId, timeout: Duration) -> Result<Value, String> {
    let meta = app
        .call_blocking(
            "thread/fork",
            json!({ "threadId": source.as_str(), "lastTurnId": Value::Null, "excludeTurns": true }),
            timeout.max(FORK_TIMEOUT),
        )
        .map_err(|err| err.message)?;
    let new_id = meta
        .pointer("/thread/id")
        .and_then(Value::as_str)
        .map(str::to_owned)
        .filter(|id| !id.is_empty())
        .ok_or_else(|| "thread/fork 没有返回新会话 ID".to_owned())?;
    let page = app
        .call_blocking(
            "thread/turns/list",
            json!({
                "threadId": new_id,
                "limit": OPEN_TURNS_LIMIT,
                "sortDirection": "desc",
                "itemsView": "full"
            }),
            timeout,
        )
        .map_err(|err| err.message)?;
    Ok(json!({ "meta": meta, "page": page }))
}

fn turn_start_rpc(
    app: &AppServer,
    thread_id: &ThreadId,
    params: Value,
    timeout: Duration,
) -> Result<Option<TurnId>, String> {
    let retryable = |message: &str| message.to_lowercase().contains("thread not found");
    let mut result = app.call_blocking("turn/start", params.clone(), timeout);
    if let Err(err) = &result {
        if retryable(&err.message) {
            let _ = app.call_blocking(
                "thread/resume",
                json!({ "threadId": thread_id.as_str() }),
                timeout,
            );
            result = app.call_blocking("turn/start", params, timeout);
        }
    }
    let value = result.map_err(|err| err.message)?;
    Ok(value
        .pointer("/turn/id")
        .and_then(Value::as_str)
        .map(TurnId::new))
}

fn resolve_workspace_id(
    cwd: &str,
    home: &Path,
    configured: &[String],
    discovered: &[String],
) -> WorkspaceId {
    let path = persist::normalize_path(cwd, home);
    if path.is_empty() {
        return WorkspaceId::default();
    }
    let mut best: Option<&str> = None;
    for candidate in configured.iter().chain(discovered.iter()) {
        if candidate.is_empty() {
            continue;
        }
        if path == *candidate || path.starts_with(&format!("{candidate}/")) {
            if best.map_or(true, |current| candidate.len() > current.len()) {
                best = Some(candidate.as_str());
            }
        }
    }
    match best {
        Some(path) => WorkspaceId(path.to_owned()),
        None => WorkspaceId(path),
    }
}

fn dir_name(path: &str) -> String {
    Path::new(path)
        .file_name()
        .map(|name| name.to_string_lossy().into_owned())
        .filter(|name| !name.is_empty())
        .unwrap_or_else(|| path.to_owned())
}

fn parse_permission(meta: &Value) -> Option<PermissionMode> {
    match meta.get("sandbox") {
        Some(Value::String(kind)) => match kind.as_str() {
            "read-only" => Some(PermissionMode::ReadOnly),
            "workspace-write" => Some(PermissionMode::WorkspaceWrite),
            "danger-full-access" => Some(PermissionMode::FullAccess),
            _ => None,
        },
        Some(Value::Object(_)) => match meta.pointer("/sandbox/type").and_then(Value::as_str) {
            Some("readOnly") => Some(PermissionMode::ReadOnly),
            Some("workspaceWrite") => Some(PermissionMode::WorkspaceWrite),
            Some("dangerFullAccess") => Some(PermissionMode::FullAccess),
            _ => None,
        },
        _ => None,
    }
}

fn permission_fields(mode: PermissionMode) -> (&'static str, &'static str, Value) {
    match mode {
        PermissionMode::ReadOnly => ("read-only", "on-request", json!({ "type": "readOnly" })),
        PermissionMode::WorkspaceWrite => {
            ("workspace-write", "on-request", json!({ "type": "workspaceWrite" }))
        }
        PermissionMode::FullAccess => {
            ("danger-full-access", "never", json!({ "type": "dangerFullAccess" }))
        }
    }
}

fn params_thread_id(params: &Value) -> Option<ThreadId> {
    for key in ["threadId", "thread_id", "conversationId", "conversation_id"] {
        if let Some(value) = params.get(key).and_then(Value::as_str).filter(|v| !v.is_empty()) {
            return Some(ThreadId::new(value));
        }
    }
    None
}

fn params_turn_id(params: &Value) -> Option<TurnId> {
    for key in ["turnId", "turn_id"] {
        if let Some(value) = params.get(key).and_then(Value::as_str).filter(|v| !v.is_empty()) {
            return Some(TurnId::new(value));
        }
    }
    None
}
