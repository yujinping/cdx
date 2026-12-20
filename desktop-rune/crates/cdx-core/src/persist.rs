//! Persistent workspace state shared with the Go/web server.
//!
//! `workspaces.json` stays byte-compatible with the Go `WorkspaceState` v2
//! schema (`version`, `workspaces[{path,addedAt,pinned,pinnedAt}]`, `hidden`).
//! Desktop-only display names live in `rune-state.json` so the Go file keeps
//! its original shape.

use cdx_contract::WorkspaceId;
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value};
use std::collections::{BTreeMap, HashMap, HashSet};
use std::fs::{self, OpenOptions};
use std::io::Write;
use std::path::{Component, Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::{SystemTime, UNIX_EPOCH};

pub const WORKSPACES_VERSION: u32 = 2;
const RUNE_STATE_VERSION: u32 = 1;
const WORKSPACES_FILE: &str = "workspaces.json";
const RUNE_STATE_FILE: &str = "rune-state.json";
const SETTINGS_FILE: &str = "settings.json";
const SETTINGS_VERSION: u32 = 1;
pub const DEFAULT_PINNED_MAX: i32 = 3;
pub const DEFAULT_ATTENTION_READ_LIMIT: i32 = 3;

static TEMP_COUNTER: AtomicU64 = AtomicU64::new(0);

/// One workspace entry as persisted in `workspaces.json` (Go schema v2).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct WorkspaceRecord {
    pub path: String,
    #[serde(default)]
    pub added_at: i64,
    #[serde(default)]
    pub pinned: bool,
    #[serde(default)]
    pub pinned_at: i64,
}

impl WorkspaceRecord {
    pub fn new(path: impl Into<String>, added_at: i64) -> Self {
        Self {
            path: path.into(),
            added_at,
            pinned: false,
            pinned_at: 0,
        }
    }
}

/// In-memory representation of `workspaces.json` v2.
#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct WorkspaceState {
    pub version: u32,
    #[serde(default)]
    pub workspaces: Vec<WorkspaceRecord>,
    #[serde(default)]
    pub hidden: Vec<String>,
}

impl Default for WorkspaceState {
    fn default() -> Self {
        Self {
            version: WORKSPACES_VERSION,
            workspaces: Vec::new(),
            hidden: Vec::new(),
        }
    }
}

/// Read-only view of one saved workspace, shared with the desktop UI.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct WorkspaceView {
    pub path: String,
    pub added_at: i64,
    pub exists: bool,
    pub pinned: bool,
    pub pinned_at: i64,
}

/// Full state returned by a successful workspace mutation.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct WorkspaceChange {
    pub state: WorkspaceState,
    pub path: String,
    pub evicted: usize,
}

/// The two workspace-sidebar settings that live in the Go-compatible
/// `settings.json` file. Other keys in that file belong to the web app and
/// are preserved by [`Store::save_settings`].
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct SharedSettings {
    pub pinned_max: i32,
    pub attention_read_limit: i32,
}

impl Default for SharedSettings {
    fn default() -> Self {
        Self {
            pinned_max: DEFAULT_PINNED_MAX,
            attention_read_limit: DEFAULT_ATTENTION_READ_LIMIT,
        }
    }
}

/// Owns the state directory for workspace metadata and desktop-only state.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Store {
    pub state_dir: PathBuf,
    pub home: PathBuf,
}

impl Store {
    pub fn new(state_dir: impl Into<PathBuf>, home: impl Into<PathBuf>) -> Self {
        Self {
            state_dir: state_dir.into(),
            home: home.into(),
        }
    }

    pub fn workspaces_path(&self) -> PathBuf {
        self.state_dir.join(WORKSPACES_FILE)
    }

    pub fn rune_state_path(&self) -> PathBuf {
        self.state_dir.join(RUNE_STATE_FILE)
    }

    pub fn settings_path(&self) -> PathBuf {
        self.state_dir.join(SETTINGS_FILE)
    }

    /// Load `workspaces.json`. Missing/unreadable/corrupt files fall back to an
    /// empty v2 state instead of failing UI startup. The stored spelling is
    /// preserved so a symlink alias remains addressable; output views collapse
    /// canonical equivalents later.
    pub fn load_workspaces(&self) -> WorkspaceState {
        let default = WorkspaceState::default();
        let raw = match fs::read(self.workspaces_path()) {
            Ok(raw) => raw,
            Err(_) => return default,
        };
        let parsed: RawWorkspaceState = match serde_json::from_slice(&raw) {
            Ok(parsed) => parsed,
            Err(_) => return default,
        };

        let workspaces: Vec<WorkspaceRecord> = parsed
            .workspaces
            .unwrap_or_default()
            .into_iter()
            .filter(|record| !record.path.trim().is_empty())
            .collect();

        let mut hidden_seen = HashSet::new();
        let hidden = parsed
            .hidden
            .unwrap_or_default()
            .into_iter()
            .filter(|entry| !entry.is_empty())
            .filter(|entry| hidden_seen.insert(entry.clone()))
            .collect();

        WorkspaceState {
            version: WORKSPACES_VERSION,
            workspaces: partition_pinned(&workspaces),
            hidden,
        }
    }

    /// Atomically persist `workspaces.json` as v2, mode 0600.
    pub fn save_workspaces(&self, state: &WorkspaceState) -> Result<(), String> {
        self.ensure_state_dir()?;
        let file = WorkspacesFile {
            version: WORKSPACES_VERSION,
            workspaces: &state.workspaces,
            hidden: &state.hidden,
        };
        let mut payload = serde_json::to_vec_pretty(&file)
            .map_err(|err| format!("序列化工作区状态失败：{err}"))?;
        payload.push(b'\n');
        atomic_write(&self.workspaces_path(), &payload)
    }

    /// Whether two spellings denote the same directory, resolving symlinks
    /// when possible and falling back to a lexical absolute path.
    pub fn same_workspace(&self, left: &str, right: &str) -> bool {
        if left.trim().is_empty() || right.trim().is_empty() {
            return false;
        }
        if left == right {
            return true;
        }
        normalize_path(left, &self.home) == normalize_path(right, &self.home)
    }

    /// Whether a raw workspace spelling is hidden, including symlink aliases
    /// of an entry stored under another spelling.
    pub fn is_hidden(&self, state: &WorkspaceState, path: &str) -> bool {
        state
            .hidden
            .iter()
            .any(|hidden| self.same_workspace(hidden, path))
    }

    /// Output workspace views: canonical-equivalent duplicates are collapsed,
    /// first spelling wins, and existence is recomputed on every call.
    pub fn workspace_views(&self, state: &WorkspaceState) -> Vec<WorkspaceView> {
        let mut seen = HashSet::new();
        let mut out = Vec::with_capacity(state.workspaces.len());
        for workspace in &state.workspaces {
            let key = normalize_path(&workspace.path, &self.home);
            if !seen.insert(key) {
                continue;
            }
            out.push(WorkspaceView {
                path: workspace.path.clone(),
                added_at: workspace.added_at,
                exists: Path::new(&workspace.path).is_dir(),
                pinned: workspace.pinned,
                pinned_at: workspace.pinned_at,
            });
        }
        out
    }

    pub fn workspace_views_and_hidden(
        &self,
        state: &WorkspaceState,
    ) -> (Vec<WorkspaceView>, Vec<String>) {
        let mut seen = HashSet::new();
        let hidden = state
            .hidden
            .iter()
            .filter(|entry| !entry.is_empty())
            .filter(|entry| seen.insert((*entry).clone()))
            .cloned()
            .collect();
        (self.workspace_views(state), hidden)
    }

    /// Add a real directory. Existing canonical equivalents are not duplicated
    /// or reordered; every equivalent hidden alias is cleared. A failed
    /// validation or write leaves both the input state and disk untouched.
    pub fn add_workspace(
        &self,
        state: &WorkspaceState,
        raw_path: &str,
    ) -> Result<WorkspaceChange, String> {
        if raw_path.trim().is_empty() {
            return Err("缺少 path".into());
        }
        let target = normalize_path(raw_path, &self.home);
        if !Path::new(&target).is_dir() {
            return Err("操作失败：不是一个存在的目录".into());
        }
        let mut next = state.clone();
        let exists = next
            .workspaces
            .iter()
            .any(|workspace| self.same_workspace(&workspace.path, &target));
        if !exists {
            next.workspaces
                .push(WorkspaceRecord::new(target.clone(), now_unix_millis()));
        }
        next.hidden
            .retain(|hidden| !self.same_workspace(hidden, &target));
        self.save_workspaces(&next)?;
        Ok(WorkspaceChange {
            state: next,
            path: target,
            evicted: 0,
        })
    }

    /// Remove only the saved list entries. Both the canonical spelling and
    /// the raw UI spelling are remembered as hidden; session history is never
    /// part of this persistence layer and is therefore untouched.
    pub fn remove_workspace(
        &self,
        state: &WorkspaceState,
        raw_path: &str,
    ) -> Result<WorkspaceChange, String> {
        if raw_path.trim().is_empty() {
            return Err("缺少 path".into());
        }
        let target = normalize_path(raw_path, &self.home);
        let alias = clean_abs_path(raw_path, &self.home);
        let mut next = state.clone();
        next.workspaces
            .retain(|workspace| !self.same_workspace(&workspace.path, &target));
        for hidden in [target.as_str(), alias.as_str()] {
            if hidden.is_empty() || next.hidden.iter().any(|entry| entry == hidden) {
                continue;
            }
            next.hidden.push(hidden.to_owned());
        }
        self.save_workspaces(&next)?;
        Ok(WorkspaceChange {
            state: next,
            path: target,
            evicted: 0,
        })
    }

    /// Pin at the top of the pinned block, evicting the oldest pin when the
    /// configured maximum is full. Pinning an already pinned item is idempotent.
    pub fn pin_workspace(
        &self,
        state: &WorkspaceState,
        raw_path: &str,
        max: i32,
        now_ms: i64,
    ) -> Result<WorkspaceChange, String> {
        if raw_path.trim().is_empty() {
            return Err("缺少 path".into());
        }
        let target = normalize_path(raw_path, &self.home);
        if !Path::new(&target).is_dir() {
            return Err("操作失败：不是一个存在的目录".into());
        }
        // Canonical-equivalent records all denote this workspace. Go replaces
        // them with the single pinned entry, so capture every match up front
        // and exclude them from the remaining pinned/unpinned blocks.
        let matching: HashSet<usize> = state
            .workspaces
            .iter()
            .enumerate()
            .filter(|(_, workspace)| self.same_workspace(&workspace.path, &target))
            .map(|(index, _)| index)
            .collect();
        let found = matching.iter().copied().min();
        if found.is_some_and(|index| state.workspaces[index].pinned) {
            return Ok(WorkspaceChange {
                state: state.clone(),
                path: target,
                evicted: 0,
            });
        }

        let limit = clamp_pinned_max(max);
        let pinned_entries: Vec<(usize, i64)> = state
            .workspaces
            .iter()
            .enumerate()
            .filter(|(index, workspace)| workspace.pinned && !matching.contains(index))
            .map(|(index, workspace)| (index, workspace.pinned_at))
            .collect();
        let victim = if pinned_entries.len() >= limit as usize {
            pinned_entries
                .into_iter()
                .fold(None::<(usize, i64)>, |oldest, current| match oldest {
                    Some(best) if best.1 < current.1 => Some(best),
                    _ => Some(current),
                })
                .map(|(index, _)| index)
        } else {
            None
        };
        let evicted = usize::from(victim.is_some());
        let added_at = found
            .map(|index| state.workspaces[index].added_at)
            .filter(|value| *value != 0)
            .unwrap_or(now_ms);
        let entry = WorkspaceRecord {
            path: target.clone(),
            added_at,
            pinned: true,
            pinned_at: now_ms,
        };

        let mut pinned_rest = Vec::with_capacity(state.workspaces.len());
        let mut unpinned_rest = Vec::with_capacity(state.workspaces.len());
        let mut victim_entry = None;
        for (index, workspace) in state.workspaces.iter().enumerate() {
            if matching.contains(&index) {
                continue;
            }
            if Some(index) == victim {
                let mut unpinned = workspace.clone();
                unpinned.pinned = false;
                unpinned.pinned_at = 0;
                victim_entry = Some(unpinned);
                continue;
            }
            if workspace.pinned {
                pinned_rest.push(workspace.clone());
            } else {
                unpinned_rest.push(workspace.clone());
            }
        }

        let mut workspaces =
            Vec::with_capacity(state.workspaces.len() + usize::from(found.is_none()));
        workspaces.push(entry);
        workspaces.extend(pinned_rest);
        if let Some(victim_entry) = victim_entry {
            workspaces.push(victim_entry);
        }
        workspaces.extend(unpinned_rest);
        let next = WorkspaceState {
            version: WORKSPACES_VERSION,
            workspaces,
            hidden: state.hidden.clone(),
        };
        self.save_workspaces(&next)?;
        Ok(WorkspaceChange {
            state: next,
            path: target,
            evicted,
        })
    }

    /// Unpin and place the row immediately after the remaining pinned block.
    pub fn unpin_workspace(
        &self,
        state: &WorkspaceState,
        raw_path: &str,
    ) -> Result<WorkspaceChange, String> {
        if raw_path.trim().is_empty() {
            return Err("缺少 path".into());
        }
        let target = normalize_path(raw_path, &self.home);
        let Some(index) = state
            .workspaces
            .iter()
            .position(|workspace| self.same_workspace(&workspace.path, &target))
        else {
            return Ok(WorkspaceChange {
                state: state.clone(),
                path: target,
                evicted: 0,
            });
        };
        if !state.workspaces[index].pinned {
            return Ok(WorkspaceChange {
                state: state.clone(),
                path: target,
                evicted: 0,
            });
        }
        let mut removed = state.workspaces[index].clone();
        removed.pinned = false;
        removed.pinned_at = 0;
        let mut rest = state.workspaces.clone();
        rest.remove(index);
        let pinned_count = rest.iter().filter(|workspace| workspace.pinned).count();
        let mut workspaces = Vec::with_capacity(rest.len() + 1);
        workspaces.extend(rest[..pinned_count].iter().cloned());
        workspaces.push(removed);
        workspaces.extend(rest[pinned_count..].iter().cloned());
        let next = WorkspaceState {
            version: WORKSPACES_VERSION,
            workspaces,
            hidden: state.hidden.clone(),
        };
        self.save_workspaces(&next)?;
        Ok(WorkspaceChange {
            state: next,
            path: target,
            evicted: 0,
        })
    }

    /// Reorder submitted paths by canonical equivalence. Unknown and repeated
    /// entries are ignored, uncovered saved rows are appended in their old
    /// relative order, and the pinned-block invariant is re-applied.
    pub fn reorder_workspaces(
        &self,
        state: &WorkspaceState,
        paths: &[String],
    ) -> Result<WorkspaceChange, String> {
        let mut used = vec![false; state.workspaces.len()];
        let mut ordered = Vec::with_capacity(state.workspaces.len());
        for submitted in paths {
            if submitted.is_empty() {
                continue;
            }
            if let Some((index, workspace)) =
                state
                    .workspaces
                    .iter()
                    .enumerate()
                    .find(|(index, workspace)| {
                        !used[*index] && self.same_workspace(&workspace.path, submitted)
                    })
            {
                used[index] = true;
                ordered.push(workspace.clone());
            }
        }
        for (index, workspace) in state.workspaces.iter().enumerate() {
            if !used[index] {
                ordered.push(workspace.clone());
            }
        }
        let next = WorkspaceState {
            version: WORKSPACES_VERSION,
            workspaces: partition_pinned(&ordered),
            hidden: state.hidden.clone(),
        };
        self.save_workspaces(&next)?;
        Ok(WorkspaceChange {
            state: next,
            path: String::new(),
            evicted: 0,
        })
    }

    /// Move one row before/after another row in the same pinned block.
    pub fn move_workspace(
        &self,
        state: &WorkspaceState,
        from: usize,
        to: usize,
        after: bool,
    ) -> Result<WorkspaceChange, String> {
        let workspaces = move_records(&state.workspaces, from, to, after)?;
        let next = WorkspaceState {
            version: WORKSPACES_VERSION,
            workspaces,
            hidden: state.hidden.clone(),
        };
        self.save_workspaces(&next)?;
        Ok(WorkspaceChange {
            state: next,
            path: String::new(),
            evicted: 0,
        })
    }

    /// Read the two sidebar settings from the Go-compatible `settings.json`,
    /// falling back to defaults for missing/corrupt inputs and clamping values.
    pub fn load_settings(&self) -> SharedSettings {
        let mut out = SharedSettings::default();
        let raw = match fs::read(self.settings_path()) {
            Ok(raw) => raw,
            Err(_) => return out,
        };
        let parsed: Value = match serde_json::from_slice(&raw) {
            Ok(value) => value,
            Err(_) => return out,
        };
        let Some(object) = parsed.as_object() else {
            return out;
        };
        if let Some(value) = object.get("pinnedMax").and_then(Value::as_i64) {
            out.pinned_max = clamp_pinned_max_i64(value);
        }
        if let Some(value) = object.get("attentionReadLimit").and_then(Value::as_i64) {
            out.attention_read_limit = clamp_attention_read_limit_i64(value);
        }
        out
    }

    /// Partially merge the two sidebar settings into `settings.json`. Every
    /// other key (including unknown keys from future web releases) is kept.
    pub fn save_settings(&self, settings: &SharedSettings) -> Result<(), String> {
        let mut object = match fs::read(self.settings_path())
            .ok()
            .and_then(|raw| serde_json::from_slice::<Value>(&raw).ok())
        {
            Some(Value::Object(object)) => object,
            _ => Map::new(),
        };
        object.insert("version".into(), Value::from(SETTINGS_VERSION));
        object.insert(
            "pinnedMax".into(),
            Value::from(clamp_pinned_max(settings.pinned_max)),
        );
        object.insert(
            "attentionReadLimit".into(),
            Value::from(clamp_attention_read_limit(settings.attention_read_limit)),
        );
        let mut payload = serde_json::to_vec_pretty(&Value::Object(object))
            .map_err(|err| format!("序列化设置失败：{err}"))?;
        payload.push(b'\n');
        self.ensure_state_dir()?;
        atomic_write(&self.settings_path(), &payload)
    }

    /// Load desktop-only workspace display names (`rune-state.json`).
    pub fn load_names(&self) -> HashMap<String, String> {
        let raw = match fs::read(self.rune_state_path()) {
            Ok(raw) => raw,
            Err(_) => return HashMap::new(),
        };
        let parsed: RuneStateFile = match serde_json::from_slice(&raw) {
            Ok(parsed) => parsed,
            Err(_) => return HashMap::new(),
        };
        parsed.workspace_names.unwrap_or_default()
    }

    /// Atomically persist desktop-only workspace display names, mode 0600.
    pub fn save_names(&self, names: &HashMap<String, String>) -> Result<(), String> {
        self.ensure_state_dir()?;
        // BTreeMap makes the on-disk JSON deterministic while accepting the
        // HashMap the rest of the crate uses.
        let sorted: BTreeMap<&str, &str> = names
            .iter()
            .map(|(path, name)| (path.as_str(), name.as_str()))
            .collect();
        let file = RuneStateOut {
            version: RUNE_STATE_VERSION,
            workspace_names: sorted,
        };
        let mut payload = serde_json::to_vec_pretty(&file)
            .map_err(|err| format!("序列化工作区名称失败：{err}"))?;
        payload.push(b'\n');
        atomic_write(&self.rune_state_path(), &payload)
    }

    fn ensure_state_dir(&self) -> Result<(), String> {
        fs::create_dir_all(&self.state_dir)
            .map_err(|err| format!("创建状态目录 {} 失败：{err}", self.state_dir.display()))?;
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            let perms = fs::Permissions::from_mode(0o700);
            fs::set_permissions(&self.state_dir, perms)
                .map_err(|err| format!("设置状态目录权限失败：{err}"))?;
        }
        Ok(())
    }
}

#[derive(Deserialize)]
struct RawWorkspaceState {
    #[serde(default)]
    #[allow(dead_code)]
    version: Option<u32>,
    #[serde(default)]
    workspaces: Option<Vec<WorkspaceRecord>>,
    #[serde(default)]
    hidden: Option<Vec<String>>,
}

#[derive(Serialize)]
struct WorkspacesFile<'a> {
    version: u32,
    workspaces: &'a [WorkspaceRecord],
    hidden: &'a [String],
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct RuneStateFile {
    #[serde(default)]
    #[allow(dead_code)]
    version: Option<u32>,
    #[serde(default)]
    workspace_names: Option<HashMap<String, String>>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct RuneStateOut<'a> {
    version: u32,
    workspace_names: BTreeMap<&'a str, &'a str>,
}

/// Re-apply the persisted ordering invariant: the pinned block first, then
/// unpinned rows, preserving relative order within each block.
pub fn partition_pinned(workspaces: &[WorkspaceRecord]) -> Vec<WorkspaceRecord> {
    workspaces
        .iter()
        .filter(|workspace| workspace.pinned)
        .chain(workspaces.iter().filter(|workspace| !workspace.pinned))
        .cloned()
        .collect()
}

/// Keep the newest `max` pins (by `pinned_at`) and unpin the rest. Returns the
/// new list and how many pins were removed.
pub fn trim_pinned_to_max(
    workspaces: &[WorkspaceRecord],
    max: i32,
) -> (Vec<WorkspaceRecord>, usize) {
    let limit = clamp_pinned_max(max) as usize;
    let mut pinned_indices: Vec<usize> = workspaces
        .iter()
        .enumerate()
        .filter_map(|(index, workspace)| workspace.pinned.then_some(index))
        .collect();
    if pinned_indices.len() <= limit {
        return (workspaces.to_vec(), 0);
    }
    pinned_indices.sort_by(|left, right| {
        workspaces[*right]
            .pinned_at
            .cmp(&workspaces[*left].pinned_at)
    });
    let keep: HashSet<usize> = pinned_indices.into_iter().take(limit).collect();
    let removed = workspaces
        .iter()
        .filter(|workspace| workspace.pinned)
        .count()
        - limit;
    let mut out = Vec::with_capacity(workspaces.len());
    for (index, workspace) in workspaces.iter().enumerate() {
        if workspace.pinned && keep.contains(&index) {
            out.push(workspace.clone());
        }
    }
    for (index, workspace) in workspaces.iter().enumerate() {
        if workspace.pinned && keep.contains(&index) {
            continue;
        }
        let mut next = workspace.clone();
        if next.pinned {
            next.pinned = false;
            next.pinned_at = 0;
        }
        out.push(next);
    }
    (out, removed)
}

/// Pure exact-path pin helper used by tests and callers that already resolved
/// canonical identity. [`Store::pin_workspace`] adds filesystem equivalence.
pub fn pin_records(
    workspaces: &[WorkspaceRecord],
    path: &str,
    max: i32,
    now_ms: i64,
) -> (Vec<WorkspaceRecord>, usize) {
    let found = workspaces
        .iter()
        .position(|workspace| workspace.path == path);
    if found.is_some_and(|index| workspaces[index].pinned) {
        return (workspaces.to_vec(), 0);
    }
    let limit = clamp_pinned_max(max) as usize;
    let pinned_count = workspaces
        .iter()
        .filter(|workspace| workspace.pinned)
        .count();
    let victim = if pinned_count >= limit {
        oldest_pinned_index(workspaces)
    } else {
        None
    };
    let evicted = usize::from(victim.is_some());
    let added_at = found
        .map(|index| workspaces[index].added_at)
        .filter(|value| *value != 0)
        .unwrap_or(now_ms);
    let entry = WorkspaceRecord {
        path: path.to_owned(),
        added_at,
        pinned: true,
        pinned_at: now_ms,
    };
    let mut pinned_rest = Vec::new();
    let mut unpinned_rest = Vec::new();
    let mut victim_entry = None;
    for (index, workspace) in workspaces.iter().enumerate() {
        if Some(index) == found {
            continue;
        }
        if Some(index) == victim {
            let mut next = workspace.clone();
            next.pinned = false;
            next.pinned_at = 0;
            victim_entry = Some(next);
        } else if workspace.pinned {
            pinned_rest.push(workspace.clone());
        } else {
            unpinned_rest.push(workspace.clone());
        }
    }
    let mut out = Vec::with_capacity(workspaces.len() + usize::from(found.is_none()));
    out.push(entry);
    out.extend(pinned_rest);
    if let Some(victim_entry) = victim_entry {
        out.push(victim_entry);
    }
    out.extend(unpinned_rest);
    (out, evicted)
}

/// Pure exact-path unpin helper.
pub fn unpin_records(workspaces: &[WorkspaceRecord], path: &str) -> Vec<WorkspaceRecord> {
    let Some(index) = workspaces
        .iter()
        .position(|workspace| workspace.path == path)
    else {
        return workspaces.to_vec();
    };
    if !workspaces[index].pinned {
        return workspaces.to_vec();
    }
    let mut removed = workspaces[index].clone();
    removed.pinned = false;
    removed.pinned_at = 0;
    let mut rest = workspaces.to_vec();
    rest.remove(index);
    let pinned_count = rest.iter().filter(|workspace| workspace.pinned).count();
    let mut out = Vec::with_capacity(rest.len() + 1);
    out.extend(rest[..pinned_count].iter().cloned());
    out.push(removed);
    out.extend(rest[pinned_count..].iter().cloned());
    out
}

/// Move one row before/after a target inside the same pinned block.
pub fn move_records(
    workspaces: &[WorkspaceRecord],
    from: usize,
    to: usize,
    after: bool,
) -> Result<Vec<WorkspaceRecord>, String> {
    if from >= workspaces.len() || to >= workspaces.len() {
        return Err("无效的拖动位置".into());
    }
    if from == to {
        return Ok(workspaces.to_vec());
    }
    if workspaces[from].pinned != workspaces[to].pinned {
        return Err("不能跨置顶块拖动".into());
    }
    let mut out = workspaces.to_vec();
    let item = out.remove(from);
    // The target shifts left by one exactly when the source used to precede it.
    let target_index = if from < to { to - 1 } else { to };
    out.insert(target_index + usize::from(after), item);
    Ok(out)
}

pub fn clamp_pinned_max(value: i32) -> i32 {
    value.clamp(1, 9)
}

pub fn clamp_attention_read_limit(value: i32) -> i32 {
    value.clamp(0, 9)
}

fn clamp_pinned_max_i64(value: i64) -> i32 {
    if value < 1 {
        1
    } else if value > 9 {
        9
    } else {
        value as i32
    }
}

fn clamp_attention_read_limit_i64(value: i64) -> i32 {
    if value < 0 {
        0
    } else if value > 9 {
        9
    } else {
        value as i32
    }
}

fn oldest_pinned_index(workspaces: &[WorkspaceRecord]) -> Option<usize> {
    let mut victim = None;
    let mut oldest = 0i64;
    for (index, workspace) in workspaces.iter().enumerate() {
        if !workspace.pinned {
            continue;
        }
        if victim.is_none() || workspace.pinned_at <= oldest {
            victim = Some(index);
            oldest = workspace.pinned_at;
        }
    }
    victim
}

fn now_unix_millis() -> i64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|duration| duration.as_millis().min(i64::MAX as u128) as i64)
        .unwrap_or(0)
}

fn clean_abs_path(raw: &str, home: &Path) -> String {
    let expanded = expand_home(raw.trim(), home);
    let absolute = if expanded.is_absolute() {
        expanded
    } else {
        match std::env::current_dir() {
            Ok(cwd) => cwd.join(expanded),
            Err(_) => expanded,
        }
    };
    lexical_clean(&absolute).to_string_lossy().into_owned()
}

/// Normalize a workspace path the same way the Go store does: expand `~`,
/// make absolute, then resolve symlinks (falling back to a lexical clean when
/// the target does not exist yet).
pub fn normalize_path(raw: &str, home: &Path) -> String {
    let cleaned = clean_abs_path(raw, home);
    if cleaned.is_empty() {
        return cleaned;
    }
    match fs::canonicalize(&cleaned) {
        Ok(real) => real.to_string_lossy().into_owned(),
        Err(_) => cleaned,
    }
}

/// The workspace ID is its normalized absolute path (Ruling 2).
pub fn workspace_id_for_path(path: &str) -> WorkspaceId {
    WorkspaceId::new(path)
}

fn expand_home(raw: &str, home: &Path) -> PathBuf {
    if raw.is_empty() || raw == "~" {
        return home.to_path_buf();
    }
    if let Some(rest) = raw.strip_prefix("~/") {
        return home.join(rest.trim_start_matches('/'));
    }
    PathBuf::from(raw)
}

fn lexical_clean(path: &Path) -> PathBuf {
    let absolute = path.is_absolute();
    let mut out = PathBuf::new();
    for component in path.components() {
        match component {
            Component::Prefix(prefix) => out.push(prefix.as_os_str()),
            Component::RootDir => out.push(std::path::MAIN_SEPARATOR_STR),
            Component::CurDir => {}
            Component::ParentDir => {
                if !out.pop() && !absolute {
                    out.push("..");
                }
            }
            Component::Normal(part) => out.push(part),
        }
    }
    if out.as_os_str().is_empty() {
        PathBuf::from(".")
    } else {
        out
    }
}

fn atomic_write(target: &Path, payload: &[u8]) -> Result<(), String> {
    let parent = target
        .parent()
        .ok_or_else(|| format!("无效的目标路径：{}", target.display()))?;
    let file_name = target
        .file_name()
        .ok_or_else(|| format!("无效的目标路径：{}", target.display()))?
        .to_string_lossy();
    let nonce = TEMP_COUNTER.fetch_add(1, Ordering::Relaxed);
    let nanos = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|duration| duration.as_nanos())
        .unwrap_or(0);
    let tmp = parent.join(format!(
        "{file_name}.{}.{nanos}.{nonce}.tmp",
        std::process::id()
    ));

    let mut options = OpenOptions::new();
    options.write(true).create_new(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        options.mode(0o600);
    }
    let mut file = match options.open(&tmp) {
        Ok(file) => file,
        Err(err) => return Err(format!("创建临时文件 {} 失败：{err}", tmp.display())),
    };
    if let Err(err) = file.write_all(payload).and_then(|_| file.sync_all()) {
        drop(file);
        let _ = fs::remove_file(&tmp);
        return Err(format!("写入 {} 失败：{err}", target.display()));
    }
    drop(file);

    if let Err(err) = fs::rename(&tmp, target) {
        let _ = fs::remove_file(&tmp);
        return Err(format!("替换 {} 失败：{err}", target.display()));
    }
    Ok(())
}
