//! Persistent workspace state shared with the Go/web server.
//!
//! `workspaces.json` stays byte-compatible with the Go `WorkspaceState` v2
//! schema (`version`, `workspaces[{path,addedAt,pinned,pinnedAt}]`, `hidden`).
//! Desktop-only display names live in `rune-state.json` so the Go file keeps
//! its original shape.

use cdx_contract::WorkspaceId;
use serde::{Deserialize, Serialize};
use std::collections::{BTreeMap, HashMap, HashSet};
use std::fs::{self, OpenOptions};
use std::io::Write;
use std::path::{Component, Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::{SystemTime, UNIX_EPOCH};

const WORKSPACES_VERSION: u32 = 2;
const RUNE_STATE_VERSION: u32 = 1;
const WORKSPACES_FILE: &str = "workspaces.json";
const RUNE_STATE_FILE: &str = "rune-state.json";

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

    /// Load `workspaces.json`. Missing/unreadable/corrupt files fall back to an
    /// empty v2 state instead of failing UI startup.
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

        let mut seen = HashSet::new();
        let mut workspaces = Vec::new();
        for record in parsed.workspaces.unwrap_or_default() {
            if record.path.trim().is_empty() {
                continue;
            }
            let path = normalize_path(&record.path, &self.home);
            if path.is_empty() || !seen.insert(path.clone()) {
                continue;
            }
            workspaces.push(WorkspaceRecord {
                path,
                added_at: record.added_at,
                pinned: record.pinned,
                pinned_at: record.pinned_at,
            });
        }

        // The UI contract requires pinned workspaces first, in relative order.
        let (pinned, unpinned): (Vec<_>, Vec<_>) = workspaces
            .into_iter()
            .partition(|workspace| workspace.pinned);
        let workspaces = pinned.into_iter().chain(unpinned).collect();

        let mut hidden_seen = HashSet::new();
        let mut hidden = Vec::new();
        for entry in parsed.hidden.unwrap_or_default() {
            if entry.trim().is_empty() {
                continue;
            }
            let normalized = normalize_path(&entry, &self.home);
            if hidden_seen.insert(normalized.clone()) {
                hidden.push(normalized);
            }
        }

        WorkspaceState {
            version: WORKSPACES_VERSION,
            workspaces,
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

/// Normalize a workspace path the same way the Go store does: expand `~`,
/// make absolute, then resolve symlinks (falling back to a lexical clean when
/// the target does not exist yet).
pub fn normalize_path(raw: &str, home: &Path) -> String {
    let expanded = expand_home(raw.trim(), home);
    let absolute = if expanded.is_absolute() {
        expanded
    } else {
        match std::env::current_dir() {
            Ok(cwd) => cwd.join(expanded),
            Err(_) => expanded,
        }
    };
    let cleaned = lexical_clean(&absolute);
    match fs::canonicalize(&cleaned) {
        Ok(real) => real.to_string_lossy().into_owned(),
        Err(_) => cleaned.to_string_lossy().into_owned(),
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
