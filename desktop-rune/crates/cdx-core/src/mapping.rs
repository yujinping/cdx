//! `codex app-server` JSON → `cdx-contract` mapping.
//!
//! The app-server speaks JSON-RPC 2.0 (newline-delimited); its payloads are flat, strongly
//! typed objects whose field names are mostly camelCase with a few snake_case legacy shapes.
//! This module is intentionally tolerant: unknown fields and unknown item types are ignored,
//! missing optional fields fall back to safe defaults, and both camelCase and snake_case
//! spellings of the common fields are accepted.
//!
//! Only `std`, `serde_json` and `cdx-contract` are used, so the module has no dependency on the
//! transport/actor layers and can be unit-tested in isolation.
//!
//! ## Identity maps
//!
//! Contract [`Item`]s carry no id, while app-server items do (`item.id`). Every mapped turn
//! therefore returns [`MappedTurn::item_ids`] — `(app-server item id, index in turn.items)` —
//! and [`MappedThread::item_ids`] — `(app-server item id, flat index across
//! thread.turns[*].items)`. Use [`item_at`] / [`item_at_mut`] with the flat index to reach the
//! contract item so streaming `item/started`, `item/completed` and deltas can upsert by id.

use std::collections::HashSet;
use std::time::{SystemTime, UNIX_EPOCH};

use cdx_contract::{
    ApprovalDecision, ApprovalKind, DiffLine, DiffLineKind, FileDiff, Hunk, ImageRef, Item, ItemId,
    Thread, ThreadId, ThreadStatus, ThreadSummary, Turn, TurnId, TurnStatus, UserInputAnswer,
    WorkspaceId,
};
use serde_json::{json, Map, Value};

// ---------------------------------------------------------------------------
// Mapped result types
// ---------------------------------------------------------------------------

/// One mapped turn plus the app-server item id index for `turn.items`.
#[derive(Clone, Debug, PartialEq)]
pub struct MappedTurn {
    pub turn: Turn,
    /// `(app-server item id, index in `turn.items`)` for every mapped item.
    ///
    /// Pure-text `userMessage` items are not contract items (their text lives in
    /// [`Turn::user`]) and are therefore absent from this list.
    pub item_ids: Vec<(ItemId, usize)>,
}

impl MappedTurn {
    /// Index of the contract item that came from app-server item `id`.
    pub fn item_index(&self, id: &str) -> Option<usize> {
        self.item_ids
            .iter()
            .find(|(item_id, _)| item_id.as_str() == id)
            .map(|(_, index)| *index)
    }
}

/// A whole thread plus the app-server item id index and the `thread/turns/list` cursor.
#[derive(Clone, Debug, PartialEq)]
pub struct MappedThread {
    pub thread: Thread,
    /// `(app-server item id, flat index across `thread.turns[*].items`)`.
    pub item_ids: Vec<(ItemId, usize)>,
    /// Opaque `nextCursor` for loading earlier turns (from `thread/turns/list`).
    pub cursor: Option<String>,
}

impl MappedThread {
    /// Flat index (across all turns) of the contract item that came from app-server item `id`.
    pub fn item_index(&self, id: &str) -> Option<usize> {
        self.item_ids
            .iter()
            .find(|(item_id, _)| item_id.as_str() == id)
            .map(|(_, index)| *index)
    }
}

/// Result of mapping one raw app-server item.
#[derive(Clone, Debug, PartialEq)]
pub enum MappedItem {
    /// An item with a contract counterpart.
    Item(ItemId, Item),
    /// A pure-text `userMessage`: no contract process item, the text belongs in `Turn.user`.
    UserText { id: ItemId, text: String },
    /// Unsupported or unknown item (plan, webSearch, MCP tool calls, …): ignore silently.
    Ignored,
}

/// Text and images extracted from a `userMessage` item.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct UserMessageParts {
    pub text: String,
    pub images: Vec<ImageRef>,
}

/// Presentation data extracted from an approval reverse-request.
#[derive(Clone, Debug, PartialEq)]
pub struct ApprovalInfo {
    pub kind: ApprovalKind,
    pub command: String,
    pub detail: String,
}

// ---------------------------------------------------------------------------
// Small JSON accessors
// ---------------------------------------------------------------------------

/// First present, non-null field among `names`.
fn field<'a>(value: &'a Value, names: &[&str]) -> Option<&'a Value> {
    let obj = value.as_object()?;
    for name in names {
        if let Some(v) = obj.get(*name) {
            if !v.is_null() {
                return Some(v);
            }
        }
    }
    None
}

fn str_field<'a>(value: &'a Value, names: &[&str]) -> Option<&'a str> {
    field(value, names).and_then(Value::as_str)
}

fn i64_field(value: &Value, names: &[&str]) -> Option<i64> {
    let v = field(value, names)?;
    v.as_i64()
        .or_else(|| v.as_u64().and_then(|n| i64::try_from(n).ok()))
        .or_else(|| v.as_f64().map(|f| f as i64))
}

/// A thread object may arrive bare (Thread) or wrapped as `{"thread": {...}}` (thread/read,
/// thread/resume, thread/start results, thread/started params).
fn thread_obj(value: &Value) -> Option<&Value> {
    value.as_object()?;
    if let Some(inner) = value.get("thread") {
        if inner.is_object() {
            return Some(inner);
        }
    }
    Some(value)
}

fn thread_title(thread: &Value) -> String {
    if let Some(name) = str_field(thread, &["name"]) {
        let name = name.trim();
        if !name.is_empty() {
            return name.to_string();
        }
    }
    if let Some(preview) = str_field(thread, &["preview"]) {
        let preview = preview.trim();
        if !preview.is_empty() {
            return preview.chars().take(80).collect();
        }
    }
    "新会话".to_string()
}

// ---------------------------------------------------------------------------
// Time
// ---------------------------------------------------------------------------

/// Current Unix time in seconds.
pub fn now_unix_secs() -> i64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_secs() as i64)
        .unwrap_or(0)
}

/// Current Unix time in milliseconds.
pub fn now_unix_millis() -> i64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_millis() as i64)
        .unwrap_or(0)
}

fn timestamp_ms(value: i64) -> i64 {
    if value > 0 && value < 1_000_000_000_000 {
        value.saturating_mul(1000)
    } else {
        value.max(0)
    }
}

/// Greatest of updated/created/first-message timestamps, normalized to milliseconds.
pub fn thread_activity_ms(thread: &Value) -> i64 {
    ["updatedAt", "updated_at", "createdAt", "created_at", "firstMessageAt", "first_message_at"]
        .iter()
        .filter_map(|name| i64_field(thread, &[name]))
        .map(timestamp_ms)
        .max()
        .unwrap_or(0)
}

/// Chinese relative label: `刚刚` / `N 分钟前` / `N 小时前` / `N 天前`.
///
/// Both arguments are Unix timestamps; values that look like milliseconds (`> 10^12`) are
/// normalized to seconds so mixed inputs (ms timestamp, seconds clock) still work.
pub fn relative_time(updated_at: i64, now: i64) -> String {
    let updated = if updated_at > 1_000_000_000_000 { updated_at / 1000 } else { updated_at };
    let now = if now > 1_000_000_000_000 { now / 1000 } else { now };
    let diff = now.saturating_sub(updated);
    if diff < 60 {
        return "刚刚".to_string();
    }
    if diff < 3600 {
        return format!("{} 分钟前", diff / 60);
    }
    if diff < 86_400 {
        return format!("{} 小时前", diff / 3600);
    }
    format!("{} 天前", diff / 86_400)
}

// ---------------------------------------------------------------------------
// Status mapping
// ---------------------------------------------------------------------------

/// Map a `ThreadStatus` object (`{"type":"active","activeFlags":[…]}`) — or a bare type
/// string — to the contract status.
///
/// `active` + `waitingOnApproval` → WaitingApproval, `active` + `waitingOnUserInput` →
/// WaitingInput, `active` → Running, `idle`/`notLoaded` → Idle, `systemError` → Error.
pub fn map_thread_status(value: &Value) -> ThreadStatus {
    match value {
        Value::String(kind) => thread_status_from_kind(kind, &[]),
        Value::Object(_) => {
            if let Some(kind) = str_field(value, &["type"]) {
                let flags: Vec<&str> = field(value, &["activeFlags", "active_flags"])
                    .and_then(Value::as_array)
                    .map(|flags| flags.iter().filter_map(Value::as_str).collect())
                    .unwrap_or_default();
                thread_status_from_kind(kind, &flags)
            } else if let Some(inner) = field(value, &["status"]) {
                map_thread_status(inner)
            } else {
                ThreadStatus::Idle
            }
        }
        _ => ThreadStatus::Idle,
    }
}

fn thread_status_from_kind(kind: &str, active_flags: &[&str]) -> ThreadStatus {
    match kind {
        "active" => {
            if active_flags.iter().any(|f| *f == "waitingOnApproval" || *f == "waiting_on_approval") {
                ThreadStatus::WaitingApproval
            } else if active_flags.iter().any(|f| *f == "waitingOnUserInput" || *f == "waiting_on_user_input")
            {
                ThreadStatus::WaitingInput
            } else {
                ThreadStatus::Running
            }
        }
        "systemError" | "system_error" => ThreadStatus::Error,
        // idle, notLoaded and anything unknown are not live.
        _ => ThreadStatus::Idle,
    }
}

/// Map the protocol's `TurnStatus` string (`inProgress`, `completed`, `interrupted`,
/// `failed`). Unknown states are treated as terminal (`Completed`) so a turn never stays
/// stuck running.
pub fn map_turn_status(value: &str) -> TurnStatus {
    match value {
        "inProgress" | "in_progress" | "running" => TurnStatus::Running,
        "interrupted" | "cancelled" | "canceled" => TurnStatus::Cancelled,
        "failed" | "error" => TurnStatus::Failed,
        _ => TurnStatus::Completed,
    }
}

// ---------------------------------------------------------------------------
// Thread summary / list
// ---------------------------------------------------------------------------

/// `unread` from a `ThreadReadState` (`firstUnread != null`).
pub fn map_unread(read_state: Option<&Value>) -> bool {
    match read_state {
        Some(Value::Bool(b)) => *b,
        Some(Value::Object(obj)) => match obj.get("firstUnread").or_else(|| obj.get("first_unread")) {
            Some(Value::Null) | None => false,
            Some(_) => true,
        },
        _ => false,
    }
}

/// Map a thread object (or `{"thread": {...}}` wrapper) to a sidebar summary using the
/// system clock.
pub fn map_thread_meta(value: &Value, workspace_id: WorkspaceId) -> Option<ThreadSummary> {
    map_thread_meta_at(value, workspace_id, now_unix_secs())
}

/// Deterministic variant of [`map_thread_meta`] with an injected `now` (Unix seconds).
pub fn map_thread_meta_at(value: &Value, workspace_id: WorkspaceId, now: i64) -> Option<ThreadSummary> {
    let thread = thread_obj(value)?;
    let id = str_field(thread, &["id"]).filter(|id| !id.is_empty())?;
    let status = thread
        .get("status")
        .map(map_thread_status)
        .unwrap_or(ThreadStatus::Idle);
    let timestamp = i64_field(
        thread,
        &["updatedAt", "updated_at", "recencyAt", "recency_at", "createdAt", "created_at"],
    );
    let updated_at = match timestamp {
        Some(ts) if ts > 0 => relative_time(ts, now),
        _ => String::new(),
    };
    let branch = field(thread, &["gitInfo", "git_info"])
        .and_then(|git| str_field(git, &["branch"]))
        .filter(|branch| !branch.is_empty())
        .map(str::to_owned);
    let unread = thread
        .get("readState")
        .or_else(|| thread.get("read_state"))
        .map(|state| map_unread(Some(state)))
        .unwrap_or(false);
    Some(ThreadSummary {
        id: ThreadId::new(id),
        workspace_id,
        title: thread_title(thread),
        status,
        updated_at,
        unread,
        branch,
        activity_at_ms: thread_activity_ms(thread),
    })
}

/// Map a `thread/list` response (`{"data": [Thread, …], "readStates": {id: ThreadReadState}}`)
/// — or a bare array of threads — into summaries.
///
/// `workspace_of` resolves a thread's normalized `cwd` to its workspace id; `now` is Unix
/// seconds used for the relative `updated_at` label. `readStates[threadId].firstUnread`
/// drives `unread`.
pub fn map_thread_list(
    response: &Value,
    workspace_of: impl Fn(&str) -> WorkspaceId,
    now: i64,
) -> Vec<ThreadSummary> {
    let entries: &[Value] = match response {
        Value::Array(items) => items.as_slice(),
        _ => match response.get("data").and_then(Value::as_array) {
            Some(items) => items.as_slice(),
            None => return Vec::new(),
        },
    };
    let read_states = response
        .get("readStates")
        .or_else(|| response.get("read_states"))
        .and_then(Value::as_object);
    let mut out = Vec::with_capacity(entries.len());
    for entry in entries {
        let Some(thread) = thread_obj(entry) else { continue };
        let cwd = str_field(thread, &["cwd"]).unwrap_or("");
        let Some(mut meta) = map_thread_meta_at(thread, workspace_of(cwd), now) else { continue };
        let id = meta.id.as_str().to_owned();
        if let Some(state) = read_states.and_then(|states| states.get(&id)) {
            meta.unread = map_unread(Some(state));
        }
        out.push(meta);
    }
    out
}

// ---------------------------------------------------------------------------
// Items
// ---------------------------------------------------------------------------

/// Normalize an app-server item, unwrapping the optional `{ "item": {...} }` wrapper some
/// older `ThreadListItem` payloads use.
fn item_obj(value: &Value) -> &Value {
    if let Some(obj) = value.as_object() {
        if !obj.contains_key("type") {
            if let Some(inner) = obj.get("item") {
                if inner.is_object() {
                    return inner;
                }
            }
        }
    }
    value
}

fn item_kind(value: &Value) -> Option<&str> {
    str_field(value, &["type"])
}

fn item_id(value: &Value) -> Option<ItemId> {
    str_field(value, &["id"]).filter(|id| !id.is_empty()).map(ItemId::new)
}

/// Map one raw app-server item to a contract [`Item`] (or `None` when it has no contract
/// counterpart, e.g. pure-text `userMessage` or unknown item types).
pub fn map_item(value: &Value) -> Option<(ItemId, Item)> {
    match map_thread_item(value) {
        MappedItem::Item(id, item) => Some((id, item)),
        _ => None,
    }
}

/// Like [`map_item`] but distinguishes pure-text `userMessage` (which belongs in
/// `Turn.user`) and ignored items.
pub fn map_thread_item(value: &Value) -> MappedItem {
    let value = item_obj(value);
    if !value.is_object() {
        return MappedItem::Ignored;
    }
    let Some(kind) = item_kind(value) else { return MappedItem::Ignored };
    let Some(id) = item_id(value) else { return MappedItem::Ignored };
    match kind {
        "userMessage" | "user_message" => {
            let parts = user_message_parts(value).unwrap_or_default();
            if parts.images.is_empty() {
                MappedItem::UserText { id, text: parts.text }
            } else {
                MappedItem::Item(
                    id,
                    Item::UserMessage { text: parts.text, images: parts.images },
                )
            }
        }
        "agentMessage" | "agent_message" => {
            let text = str_field(value, &["text"]).unwrap_or("").to_string();
            MappedItem::Item(id, Item::AgentMessage { text })
        }
        "reasoning" => MappedItem::Item(id, Item::Reasoning { text: reasoning_text(value) }),
        "commandExecution" | "command_execution" => {
            let command = command_text(value);
            let output = str_field(value, &["aggregatedOutput", "aggregated_output", "output"])
                .unwrap_or("")
                .to_string();
            let exit = i64_field(value, &["exitCode", "exit_code", "exit"])
                .and_then(|code| i32::try_from(code).ok());
            let status = str_field(value, &["status"]).unwrap_or("");
            let running = status == "inProgress" || status == "in_progress";
            MappedItem::Item(
                id,
                Item::CommandExecution { command, output, exit, running },
            )
        }
        "fileChange" | "file_change" => {
            let files = value.get("changes").map(map_file_changes).unwrap_or_default();
            MappedItem::Item(id, Item::FileChange { files })
        }
        // plan, contextCompaction, webSearch, mcpToolCall, dynamicToolCall, sleep, …
        _ => MappedItem::Ignored,
    }
}

fn command_text(value: &Value) -> String {
    match value.get("command") {
        Some(Value::String(s)) => s.clone(),
        Some(Value::Array(parts)) => parts
            .iter()
            .filter_map(|p| p.as_str())
            .collect::<Vec<_>>()
            .join(" "),
        _ => str_field(value, &["command", "cmd"]).unwrap_or("").to_string(),
    }
}

/// Reasoning prefers the visible `summary`; falls back to `content`, then a bare `text`.
fn reasoning_text(value: &Value) -> String {
    for key in ["summary", "content", "text"] {
        if let Some(v) = value.get(key) {
            let text = join_text(v);
            if !text.is_empty() {
                return text;
            }
        }
    }
    String::new()
}

fn join_text(value: &Value) -> String {
    match value {
        Value::String(s) => s.clone(),
        Value::Array(items) => items
            .iter()
            .map(|item| match item {
                Value::String(s) => s.clone(),
                Value::Object(_) => str_field(item, &["text"]).unwrap_or("").to_string(),
                _ => String::new(),
            })
            .filter(|s| !s.is_empty())
            .collect::<Vec<_>>()
            .join("\n"),
        Value::Object(_) => str_field(value, &["text", "summary_text", "content"])
            .unwrap_or("")
            .to_string(),
        _ => String::new(),
    }
}

/// Extract text and images from a `userMessage` item (or its raw `content` array/string).
pub fn user_message_parts(value: &Value) -> Option<UserMessageParts> {
    let mut parts = UserMessageParts::default();
    match value {
        Value::String(text) => {
            parts.text = text.clone();
            Some(parts)
        }
        Value::Array(items) => {
            collect_user_inputs(items, &mut parts);
            Some(parts)
        }
        Value::Object(_) => {
            match value.get("content") {
                Some(Value::Array(items)) => collect_user_inputs(items, &mut parts),
                Some(Value::String(text)) => parts.text = text.clone(),
                Some(inner @ Value::Object(_)) => {
                    collect_user_inputs(std::slice::from_ref(inner), &mut parts);
                }
                _ => {
                    if let Some(text) = str_field(value, &["text"]) {
                        parts.text = text.to_string();
                    }
                }
            }
            Some(parts)
        }
        _ => None,
    }
}

fn collect_user_inputs(items: &[Value], parts: &mut UserMessageParts) {
    let mut texts: Vec<String> = Vec::new();
    for item in items {
        match item {
            Value::String(text) => texts.push(text.clone()),
            Value::Object(_) => {
                let kind = str_field(item, &["type"]).unwrap_or("text");
                match kind {
                    "text" | "input_text" => {
                        if let Some(text) = str_field(item, &["text"]) {
                            texts.push(text.to_string());
                        }
                    }
                    "localImage" | "local_image" | "input_image" => {
                        if let Some(path) = str_field(item, &["path"]) {
                            parts.images.push(ImageRef {
                                name: file_name(path),
                                src: path.to_string(),
                            });
                        } else if let Some(src) = image_src(item) {
                            parts.images.push(ImageRef { name: image_name(item), src });
                        }
                    }
                    "image" => {
                        if let Some(src) = image_src(item) {
                            parts.images.push(ImageRef { name: image_name(item), src });
                        }
                    }
                    // mention/skill/audio inputs have no contract representation.
                    _ => {}
                }
            }
            _ => {}
        }
    }
    if !texts.is_empty() {
        let joined = texts.join("\n");
        if parts.text.is_empty() {
            parts.text = joined;
        } else {
            parts.text.push('\n');
            parts.text.push_str(&joined);
        }
    }
}

fn image_src(item: &Value) -> Option<String> {
    for key in ["url", "data_url", "dataUrl", "image_url", "imageUrl", "path"] {
        if let Some(v) = item.get(key) {
            if let Some(s) = v.as_str() {
                if !s.is_empty() {
                    return Some(s.to_string());
                }
            }
            if let Some(s) = v.get("url").and_then(Value::as_str) {
                if !s.is_empty() {
                    return Some(s.to_string());
                }
            }
        }
    }
    None
}

fn image_name(item: &Value) -> String {
    str_field(item, &["name", "fileName", "file_name"])
        .filter(|name| !name.is_empty())
        .unwrap_or("图片")
        .to_string()
}

fn file_name(path: &str) -> String {
    let trimmed = path.trim_end_matches(['/', '\\']);
    let name = trimmed.rsplit(['/', '\\']).next().unwrap_or("");
    if name.is_empty() { "图片".to_string() } else { name.to_string() }
}

// ---------------------------------------------------------------------------
// File changes / unified diff parsing
// ---------------------------------------------------------------------------

/// Map a `changes` payload (array of `{path, kind, diff}` or the legacy `{path: FileChange}`
/// object map) to parsed [`FileDiff`] values.
pub fn map_file_changes(changes: &Value) -> Vec<FileDiff> {
    let mut out = Vec::new();
    match changes {
        Value::Array(items) => {
            for item in items {
                if !item.is_object() {
                    continue;
                }
                let Some(path) = str_field(item, &["path"]).filter(|p| !p.is_empty()) else {
                    continue;
                };
                let diff = file_change_diff(item);
                out.push(parse_file_diff(path, &diff));
            }
        }
        Value::Object(map) => {
            for (path, entry) in map {
                if !entry.is_object() {
                    continue;
                }
                let diff = file_change_diff(entry);
                out.push(parse_file_diff(path, &diff));
            }
        }
        _ => {}
    }
    out
}

fn file_change_diff(entry: &Value) -> String {
    if let Some(diff) = str_field(entry, &["diff", "unified_diff", "unifiedDiff"]) {
        return diff.to_string();
    }
    // Legacy v1 FileChange: `{type: "add"|"delete"|"update", content?}` without a diff.
    let kind = match entry.get("kind").or_else(|| entry.get("type")) {
        Some(Value::String(s)) => s.as_str(),
        Some(Value::Object(obj)) => obj.get("type").and_then(Value::as_str).unwrap_or(""),
        _ => "",
    };
    let content = str_field(entry, &["content"]).unwrap_or("");
    match kind {
        "add" if !content.is_empty() => synthesize_add_diff(content),
        "delete" if !content.is_empty() => synthesize_delete_diff(content),
        _ => String::new(),
    }
}

fn synthesize_add_diff(content: &str) -> String {
    let lines: Vec<&str> = content.lines().collect();
    if lines.is_empty() {
        return String::new();
    }
    let mut out = format!("@@ -0,0 +1,{} @@\n", lines.len());
    for line in lines {
        out.push('+');
        out.push_str(line);
        out.push('\n');
    }
    out
}

fn synthesize_delete_diff(content: &str) -> String {
    let lines: Vec<&str> = content.lines().collect();
    if lines.is_empty() {
        return String::new();
    }
    let mut out = format!("@@ -1,{} +0,0 @@\n", lines.len());
    for line in lines {
        out.push('-');
        out.push_str(line);
        out.push('\n');
    }
    out
}

/// Parse one file's unified diff into a [`FileDiff`].
///
/// * `@@` hunk headers set the starting old/new line numbers; `Add` lines only carry
///   `new_line`, `Del` lines only `old_line`, `Ctx` lines carry both.
/// * `\ No newline at end of file` and other in-hunk markers are skipped.
/// * Diffs containing a `Binary files … differ` / `Binary file …` / `GIT binary patch` marker
///   (or a NUL byte) become `binary = true` with no hunks and zero counts.
/// * A diff without hunks yields zero counts and `hunks = []`.
pub fn parse_file_diff(path: &str, diff: &str) -> FileDiff {
    let mut resolved_path = path.to_string();
    if resolved_path.is_empty() {
        if let Some(from_diff) = path_from_diff(diff) {
            resolved_path = from_diff;
        }
    }
    if is_binary_diff(diff) {
        return FileDiff { path: resolved_path, added: 0, removed: 0, binary: true, hunks: Vec::new() };
    }

    let mut hunks: Vec<Hunk> = Vec::new();
    let mut current: Option<Hunk> = None;
    let mut old_ln: u32 = 0;
    let mut new_ln: u32 = 0;
    let mut added: u32 = 0;
    let mut removed: u32 = 0;

    for raw in diff.lines() {
        let line = raw.strip_suffix('\r').unwrap_or(raw);
        if line.starts_with("@@") {
            if let Some(hunk) = current.take() {
                hunks.push(hunk);
            }
            if let Some((old_start, new_start)) = parse_hunk_header(line) {
                old_ln = old_start;
                new_ln = new_start;
                current = Some(Hunk { header: line.trim_end().to_string(), lines: Vec::new() });
            }
            continue;
        }
        if line.starts_with("diff --git ")
            || line.starts_with("diff --cc ")
            || line.starts_with("diff --combined ")
        {
            if let Some(hunk) = current.take() {
                hunks.push(hunk);
            }
            continue;
        }
        let Some(hunk) = current.as_mut() else { continue };
        if let Some(rest) = line.strip_prefix('+') {
            hunk.lines.push(DiffLine {
                kind: DiffLineKind::Add,
                old_line: None,
                new_line: Some(new_ln),
                text: rest.to_string(),
            });
            new_ln = new_ln.saturating_add(1);
            added = added.saturating_add(1);
        } else if let Some(rest) = line.strip_prefix('-') {
            hunk.lines.push(DiffLine {
                kind: DiffLineKind::Del,
                old_line: Some(old_ln),
                new_line: None,
                text: rest.to_string(),
            });
            old_ln = old_ln.saturating_add(1);
            removed = removed.saturating_add(1);
        } else if let Some(rest) = line.strip_prefix(' ') {
            hunk.lines.push(DiffLine {
                kind: DiffLineKind::Ctx,
                old_line: Some(old_ln),
                new_line: Some(new_ln),
                text: rest.to_string(),
            });
            old_ln = old_ln.saturating_add(1);
            new_ln = new_ln.saturating_add(1);
        } else if line.is_empty() {
            // Some producers strip the single space of an empty context line.
            hunk.lines.push(DiffLine {
                kind: DiffLineKind::Ctx,
                old_line: Some(old_ln),
                new_line: Some(new_ln),
                text: String::new(),
            });
            old_ln = old_ln.saturating_add(1);
            new_ln = new_ln.saturating_add(1);
        }
        // "\ No newline at end of file" and anything else inside a hunk is ignored.
    }
    if let Some(hunk) = current.take() {
        hunks.push(hunk);
    }

    FileDiff { path: resolved_path, added, removed, binary: false, hunks }
}

fn is_binary_diff(diff: &str) -> bool {
    if diff.contains('\0') {
        return true;
    }
    diff.lines().any(|raw| {
        let line = raw.strip_suffix('\r').unwrap_or(raw);
        line.starts_with("Binary files ") || line.starts_with("Binary file ") || line == "GIT binary patch"
    })
}

fn path_from_diff(diff: &str) -> Option<String> {
    for raw in diff.lines() {
        let line = raw.strip_suffix('\r').unwrap_or(raw);
        if let Some(rest) = line.strip_prefix("+++ ") {
            let p = rest.trim();
            if !p.is_empty() && p != "/dev/null" {
                return Some(p.strip_prefix("b/").unwrap_or(p).to_string());
            }
        }
        if let Some(rest) = line.strip_prefix("--- ") {
            let p = rest.trim();
            if !p.is_empty() && p != "/dev/null" {
                return Some(p.strip_prefix("a/").unwrap_or(p).to_string());
            }
        }
    }
    None
}

/// Parse a hunk header (`@@ -old_start[,count] +new_start[,count] @@ context`) and return
/// the starting old/new line numbers.
fn parse_hunk_header(line: &str) -> Option<(u32, u32)> {
    let rest = line.trim_start().strip_prefix("@@")?;
    let rest = rest.trim_start().strip_prefix('-')?;
    let (old_start, rest) = take_u32(rest)?;
    let rest = skip_optional_count(rest);
    let rest = rest.trim_start().strip_prefix('+')?;
    let (new_start, rest) = take_u32(rest)?;
    let rest = skip_optional_count(rest);
    if !rest.trim_start().starts_with("@@") {
        return None;
    }
    Some((old_start, new_start))
}

fn take_u32(s: &str) -> Option<(u32, &str)> {
    let end = s.find(|c: char| !c.is_ascii_digit()).unwrap_or(s.len());
    if end == 0 {
        return None;
    }
    let n: u32 = s[..end].parse().ok()?;
    Some((n, &s[end..]))
}

fn skip_optional_count(s: &str) -> &str {
    match s.strip_prefix(',') {
        Some(rest) => {
            let end = rest.find(|c: char| !c.is_ascii_digit()).unwrap_or(rest.len());
            &rest[end..]
        }
        None => s,
    }
}

// ---------------------------------------------------------------------------
// Turns / threads
// ---------------------------------------------------------------------------

/// Map one `Turn` (or `ThreadListTurn`) object to a contract turn + item id index.
///
/// `workspace_id` is accepted for API symmetry with [`map_thread`]; turns carry no
/// workspace id.
pub fn map_turn(value: &Value, _workspace_id: WorkspaceId) -> Option<MappedTurn> {
    map_turn_inner(value)
}

/// Map one `thread/turns/list` entry. The payload is a `ThreadListTurn` (same shape as
/// `Turn`); both flat items and `{ "item": {...} }` wrappers are accepted.
pub fn map_thread_list_turn(value: &Value) -> Option<MappedTurn> {
    map_turn_inner(value)
}

fn map_turn_inner(value: &Value) -> Option<MappedTurn> {
    let id = str_field(value, &["id"]).filter(|id| !id.is_empty())?;
    let status = map_turn_status(str_field(value, &["status"]).unwrap_or(""));
    let raw_items: Vec<&Value> = value
        .get("items")
        .and_then(Value::as_array)
        .map(|items| items.iter().map(item_obj).collect())
        .unwrap_or_default();

    // When a turn's user message carries images, the contract renders it as an
    // `Item::UserMessage` (text + images) and keeps `Turn.user = None`.
    let has_image_message = raw_items.iter().any(|item| {
        matches!(item_kind(item), Some("userMessage" | "user_message"))
            && user_message_parts(item).map(|p| !p.images.is_empty()).unwrap_or(false)
    });

    let mut items: Vec<Item> = Vec::new();
    let mut item_ids: Vec<(ItemId, usize)> = Vec::new();
    let mut user_texts: Vec<String> = Vec::new();

    for item in raw_items {
        match item_kind(item) {
            Some("userMessage" | "user_message") => {
                let Some(item_id) = item_id(item) else { continue };
                let parts = user_message_parts(item).unwrap_or_default();
                if parts.images.is_empty() && !has_image_message {
                    if !parts.text.is_empty() {
                        user_texts.push(parts.text);
                    }
                } else {
                    let index = items.len();
                    items.push(Item::UserMessage { text: parts.text, images: parts.images });
                    item_ids.push((item_id, index));
                }
            }
            _ => {
                if let MappedItem::Item(item_id, mapped) = map_thread_item(item) {
                    let index = items.len();
                    items.push(mapped);
                    item_ids.push((item_id, index));
                }
            }
        }
    }

    let user = if has_image_message || user_texts.is_empty() {
        None
    } else {
        Some(user_texts.join("\n\n"))
    };

    Some(MappedTurn {
        turn: Turn { id: TurnId::new(id), user, items, status },
        item_ids,
    })
}

/// Map a thread payload (`Thread` or `{"thread": Thread}`) — including any embedded `turns`
/// in the order given (chronological, as `thread/read` returns them) — to a contract
/// [`Thread`]. `git` is left `None`; the actor fills it from a local git query afterwards.
pub fn map_thread(value: &Value, workspace_id: WorkspaceId) -> Option<Thread> {
    let thread = thread_obj(value)?;
    let id = str_field(thread, &["id"]).filter(|id| !id.is_empty())?;
    let status = thread
        .get("status")
        .map(map_thread_status)
        .unwrap_or(ThreadStatus::Idle);
    let turns = thread
        .get("turns")
        .and_then(Value::as_array)
        .map(|turns| {
            let mapped: Vec<MappedTurn> = turns.iter().filter_map(map_turn_inner).collect();
            flatten_mapped_turns(&mapped).0
        })
        .unwrap_or_default();
    Some(Thread {
        id: ThreadId::new(id),
        workspace_id,
        title: thread_title(thread),
        turns,
        status,
        git: None,
    })
}

/// Map a whole thread payload to [`MappedThread`], picking up a turns page and cursor when
/// present:
///
/// * `{"thread": Thread}` with a non-empty `turns` array (e.g. `thread/read`): turns are kept
///   in the given chronological order, no cursor.
/// * `{"thread": meta, "turnsPage": {"data": [desc turns], "nextCursor": …}}`: the page is
///   reversed to oldest → newest and `cursor` is the page's `nextCursor`.
/// * `{"thread": meta, "data": [desc turns], "nextCursor": …}`: same as `turnsPage`.
/// * A bare thread object with no turns yields an empty turn list.
pub fn map_thread_full(value: &Value, workspace_id: WorkspaceId) -> Option<MappedThread> {
    let thread = thread_obj(value)?;
    let id = str_field(thread, &["id"]).filter(|id| !id.is_empty())?;
    let page = value.get("turnsPage").or_else(|| value.get("turns_page"));

    let embedded_turns = thread
        .get("turns")
        .and_then(Value::as_array)
        .filter(|turns| !turns.is_empty());

    let (mapped_turns, cursor) = if let Some(turns) = embedded_turns {
        let mapped: Vec<MappedTurn> = turns.iter().filter_map(map_turn_inner).collect();
        (mapped, page_cursor(value, page))
    } else if let Some(arr) = page.and_then(|p| p.get("data")).and_then(Value::as_array) {
        let mut mapped: Vec<MappedTurn> = arr.iter().filter_map(map_turn_inner).collect();
        mapped.reverse();
        (mapped, page_cursor(value, page))
    } else if let Some(arr) = value.get("data").and_then(Value::as_array) {
        let mut mapped: Vec<MappedTurn> = arr.iter().filter_map(map_turn_inner).collect();
        mapped.reverse();
        (mapped, page_cursor(value, page))
    } else {
        (Vec::new(), page_cursor(value, page))
    };

    let (turns, item_ids) = flatten_mapped_turns(&mapped_turns);
    let status = thread
        .get("status")
        .map(map_thread_status)
        .unwrap_or(ThreadStatus::Idle);
    Some(MappedThread {
        thread: Thread {
            id: ThreadId::new(id),
            workspace_id,
            title: thread_title(thread),
            turns,
            status,
            git: None,
        },
        item_ids,
        cursor,
    })
}

/// Combine a thread meta payload (from `thread/resume` / `thread/start`) with a
/// `thread/turns/list` page (desc order) into a full thread + cursor + item ids.
pub fn map_thread_page(
    thread_value: &Value,
    page: &Value,
    workspace_id: WorkspaceId,
) -> Option<MappedThread> {
    let thread = thread_obj(thread_value)?;
    let id = str_field(thread, &["id"]).filter(|id| !id.is_empty())?;
    let mut mapped = map_page_turns(page);
    mapped.reverse();
    let (turns, item_ids) = flatten_mapped_turns(&mapped);
    let status = thread
        .get("status")
        .map(map_thread_status)
        .unwrap_or(ThreadStatus::Idle);
    Some(MappedThread {
        thread: Thread {
            id: ThreadId::new(id),
            workspace_id,
            title: thread_title(thread),
            turns,
            status,
            git: None,
        },
        item_ids,
        cursor: cursor_of(page),
    })
}

/// Map a `thread/turns/list` response (or bare array of turns, desc order) into turns
/// ordered oldest → newest plus the flat item id index.
///
/// When `existing` is supplied (loading earlier history), newly fetched turns that are not
/// already present are prepended in front of `existing.turns`; turns whose id is already
/// loaded keep the existing version. `item_ids` then covers only the newly mapped turns,
/// with flat indices shifted past the prepended items.
pub fn map_thread_turns(
    data: &Value,
    _workspace_id: WorkspaceId,
    existing: Option<&Thread>,
) -> Option<(Vec<Turn>, Vec<(ItemId, usize)>)> {
    let arr = page_array(data)?;
    let mut mapped: Vec<MappedTurn> = arr.iter().filter_map(map_turn_inner).collect();
    mapped.reverse();
    let Some(existing) = existing else {
        return Some(flatten_mapped_turns(&mapped));
    };

    let existing_ids: HashSet<&str> = existing.turns.iter().map(|t| t.id.as_str()).collect();
    let mut turns: Vec<Turn> = Vec::new();
    let mut item_ids: Vec<(ItemId, usize)> = Vec::new();
    let mut flat = 0usize;
    for m in &mapped {
        if existing_ids.contains(m.turn.id.as_str()) {
            continue;
        }
        for (item_id, index) in &m.item_ids {
            item_ids.push((item_id.clone(), flat + *index));
        }
        flat += m.turn.items.len();
        turns.push(m.turn.clone());
    }
    turns.extend(existing.turns.iter().cloned());
    Some((turns, item_ids))
}

fn page_array(data: &Value) -> Option<&[Value]> {
    if let Some(arr) = data.as_array() {
        return Some(arr.as_slice());
    }
    data.get("data").and_then(Value::as_array).map(|arr| arr.as_slice())
}

fn map_page_turns(page: &Value) -> Vec<MappedTurn> {
    page.get("data")
        .and_then(Value::as_array)
        .or_else(|| page.as_array())
        .map(|arr| arr.iter().filter_map(map_turn_inner).collect())
        .unwrap_or_default()
}

fn cursor_of(value: &Value) -> Option<String> {
    str_field(value, &["nextCursor", "next_cursor"])
        .filter(|cursor| !cursor.is_empty())
        .map(str::to_owned)
}

fn page_cursor(value: &Value, page: Option<&Value>) -> Option<String> {
    page.and_then(cursor_of).or_else(|| cursor_of(value))
}

fn flatten_mapped_turns(mapped: &[MappedTurn]) -> (Vec<Turn>, Vec<(ItemId, usize)>) {
    let mut turns = Vec::with_capacity(mapped.len());
    let mut item_ids = Vec::new();
    let mut flat = 0usize;
    for m in mapped {
        for (item_id, index) in &m.item_ids {
            item_ids.push((item_id.clone(), flat + *index));
        }
        flat += m.turn.items.len();
        turns.push(m.turn.clone());
    }
    (turns, item_ids)
}

/// The contract item at a flat index across `thread.turns[*].items` (see
/// [`MappedThread::item_ids`]).
pub fn item_at(thread: &Thread, flat: usize) -> Option<&Item> {
    thread.turns.iter().flat_map(|turn| turn.items.iter()).nth(flat)
}

/// Mutable [`item_at`], for streaming upserts into the active thread.
pub fn item_at_mut(thread: &mut Thread, flat: usize) -> Option<&mut Item> {
    let mut remaining = flat;
    for turn in thread.turns.iter_mut() {
        if remaining < turn.items.len() {
            return turn.items.get_mut(remaining);
        }
        remaining -= turn.items.len();
    }
    None
}

// ---------------------------------------------------------------------------
// Approval reverse requests
// ---------------------------------------------------------------------------

/// Build the JSON-RPC result for an approval reverse-request.
///
/// New methods (`item/commandExecution/requestApproval`,
/// `item/fileChange/requestApproval`): `{"decision":"accept"|"acceptForSession"|"decline"}`.
/// Legacy methods (`execCommandApproval`, `applyPatchApproval`): `{"decision": ReviewDecision}`
/// (`"approved"`, `"approved_for_session"`, `{"denied":{"rejection":""}}`), matching
/// `ExecCommandApprovalResponse.json` / the Go web server.
/// `item/permissions/requestApproval`: echoes the requested `permissions` with
/// `scope: "turn"|"session"`; Reject returns `{permissions:{},scope:"turn"}`.
pub fn map_approval_response(method: &str, params: &Value, decision: ApprovalDecision) -> Value {
    match method {
        "execCommandApproval" | "applyPatchApproval" => match decision {
            // The app-server schema wraps `ReviewDecision` in `{"decision": ...}` for the
            // legacy methods too (see `ExecCommandApprovalResponse.json`), and the Go web
            // server sends the same shape.
            ApprovalDecision::Allow => json!({"decision": "approved"}),
            ApprovalDecision::AllowAlways => json!({"decision": "approved_for_session"}),
            ApprovalDecision::Reject => json!({"decision": {"denied": {"rejection": ""}}}),
        },
        "item/permissions/requestApproval" => {
            let permissions = match decision {
                ApprovalDecision::Reject => Value::Object(Map::new()),
                _ => params
                    .get("permissions")
                    .cloned()
                    .unwrap_or_else(|| Value::Object(Map::new())),
            };
            let scope = match decision {
                ApprovalDecision::AllowAlways => "session",
                _ => "turn",
            };
            json!({"permissions": permissions, "scope": scope})
        }
        _ => {
            let decision = match decision {
                ApprovalDecision::Allow => "accept",
                ApprovalDecision::AllowAlways => "acceptForSession",
                ApprovalDecision::Reject => "decline",
            };
            json!({"decision": decision})
        }
    }
}

/// Presentation data for the synthetic `ApprovalRequest` item of an approval
/// reverse-request. Returns `None` for non-approval requests (which must be answered with
/// JSON-RPC `-32601` and surfaced as an `Error`).
pub fn map_approval_request(method: &str, params: &Value) -> Option<ApprovalInfo> {
    let detail = str_field(params, &["reason"]).unwrap_or("").to_string();
    match method {
        "item/commandExecution/requestApproval" | "execCommandApproval" => Some(ApprovalInfo {
            kind: ApprovalKind::Command,
            command: command_text(params),
            detail,
        }),
        "item/fileChange/requestApproval" => {
            let command = str_field(params, &["grantRoot"])
                .filter(|root| !root.is_empty())
                .unwrap_or("文件变更")
                .to_string();
            Some(ApprovalInfo { kind: ApprovalKind::FileChange, command, detail })
        }
        "applyPatchApproval" => {
            let paths = params
                .get("fileChanges")
                .or_else(|| params.get("file_changes"))
                .and_then(Value::as_object)
                .map(|changes| changes.keys().cloned().collect::<Vec<_>>())
                .unwrap_or_default();
            let command = if paths.is_empty() {
                "文件变更".to_string()
            } else {
                paths.join(", ")
            };
            Some(ApprovalInfo { kind: ApprovalKind::FileChange, command, detail })
        }
        "item/permissions/requestApproval" => Some(ApprovalInfo {
            kind: ApprovalKind::Other,
            command: "权限请求".to_string(),
            detail,
        }),
        _ => None,
    }
}

// ---------------------------------------------------------------------------
// User input reverse request
// ---------------------------------------------------------------------------

/// Build the JSON-RPC result for `item/tool/requestUserInput`:
/// `{"answers": {questionId: {"answers": [...]}}}`. `skipped` (and an empty answer list)
/// responds with `{"answers": {}}`.
pub fn map_user_input_response(
    _params: &Value,
    answers: &[UserInputAnswer],
    skipped: bool,
) -> Value {
    if skipped {
        return json!({"answers": {}});
    }
    let mut map = Map::new();
    for answer in answers {
        map.insert(answer.id.clone(), json!({"answers": answer.answers}));
    }
    json!({"answers": Value::Object(map)})
}

/// Question ids of an `item/tool/requestUserInput` request, in payload order.
pub fn user_input_question_ids(params: &Value) -> Vec<String> {
    params
        .get("questions")
        .and_then(Value::as_array)
        .map(|questions| {
            questions
                .iter()
                .filter_map(|q| str_field(q, &["id"]).map(str::to_owned))
                .collect()
        })
        .unwrap_or_default()
}

/// Prompt text for the synthetic `UserInputRequest` item: each question's `question` (or
/// `header`/`id` fallback) joined by newlines.
pub fn user_input_prompt(params: &Value) -> String {
    let Some(questions) = params.get("questions").and_then(Value::as_array) else {
        return String::new();
    };
    questions
        .iter()
        .filter_map(|q| {
            str_field(q, &["question"])
                .or_else(|| str_field(q, &["header"]))
                .or_else(|| str_field(q, &["id"]))
                .map(str::to_owned)
        })
        .collect::<Vec<_>>()
        .join("\n")
}
