//! Small, best-effort UI preference file stored next to the core state.

use std::collections::HashMap;
use std::path::Path;

use crate::state::InspectorTab;
use crate::workspace_tree::{SessionLimit, WorkspaceSort, WorkspaceViewMode};

#[derive(Clone, Debug, PartialEq)]
pub struct UiPreferences {
    pub view_mode: WorkspaceViewMode,
    pub sort: WorkspaceSort,
    pub session_limit: SessionLimit,
    pub workspace_expanded: HashMap<String, bool>,
    pub sidebar_open: bool,
    pub inspector_open: bool,
    pub inspector_tab: InspectorTab,
}

impl Default for UiPreferences {
    fn default() -> Self {
        Self {
            view_mode: WorkspaceViewMode::Tree,
            sort: WorkspaceSort::Updated,
            session_limit: SessionLimit::default(),
            workspace_expanded: HashMap::new(),
            sidebar_open: true,
            inspector_open: true,
            inspector_tab: InspectorTab::Files,
        }
    }
}

impl UiPreferences {
    pub fn load(path: &Path) -> Self {
        let Ok(raw) = std::fs::read(path) else {
            return Self::default();
        };
        let stored: StoredPreferences = match serde_json::from_slice(&raw) {
            Ok(stored) => stored,
            Err(_) => return Self::default(),
        };
        if stored.version != 1 {
            return Self::default();
        }
        let defaults = Self::default();
        let view_mode = match stored.view_mode.as_deref() {
            Some("workspace") => WorkspaceViewMode::Workspace,
            Some("attention") => WorkspaceViewMode::Attention,
            Some("tree") => WorkspaceViewMode::Tree,
            _ => defaults.view_mode,
        };
        let sort = match stored.sort.as_deref() {
            Some("name") => WorkspaceSort::Name,
            Some("updated") => WorkspaceSort::Updated,
            _ => defaults.sort,
        };
        let session_limit = stored
            .session_limit
            .map(|limit| SessionLimit::new(limit.enabled, limit.count))
            .unwrap_or(defaults.session_limit);
        let inspector_tab = match stored.inspector_tab.as_deref() {
            Some("changes") => InspectorTab::Changes,
            Some("overview") => InspectorTab::Overview,
            Some("files") => InspectorTab::Files,
            _ => defaults.inspector_tab,
        };
        let workspace_expanded = stored
            .workspace_expanded
            .unwrap_or_default()
            .into_iter()
            .map(|(path, expanded)| (crate::workspace_tree::normalize_path(&path), expanded))
            .collect();
        Self {
            view_mode,
            sort,
            session_limit,
            workspace_expanded,
            sidebar_open: stored.sidebar_open.unwrap_or(defaults.sidebar_open),
            inspector_open: stored.inspector_open.unwrap_or(defaults.inspector_open),
            inspector_tab,
        }
    }

    pub fn save(&self, path: &Path) -> Result<(), String> {
        if let Some(parent) = path.parent() {
            std::fs::create_dir_all(parent)
                .map_err(|err| format!("创建界面偏好目录失败：{err}"))?;
        }
        let stored = StoredPreferencesOut {
            version: 1,
            view_mode: Some(match self.view_mode {
                WorkspaceViewMode::Workspace => "workspace",
                WorkspaceViewMode::Tree => "tree",
                WorkspaceViewMode::Attention => "attention",
            }),
            sort: Some(match self.sort {
                WorkspaceSort::Updated => "updated",
                WorkspaceSort::Name => "name",
            }),
            session_limit: Some(StoredSessionLimit {
                enabled: self.session_limit.enabled,
                count: self.session_limit.count,
            }),
            workspace_expanded: Some(self.workspace_expanded.clone()),
            sidebar_open: Some(self.sidebar_open),
            inspector_open: Some(self.inspector_open),
            inspector_tab: Some(match self.inspector_tab {
                InspectorTab::Files => "files",
                InspectorTab::Changes => "changes",
                InspectorTab::Overview => "overview",
            }),
        };
        let mut payload = serde_json::to_vec_pretty(&stored)
            .map_err(|err| format!("序列化界面偏好失败：{err}"))?;
        payload.push(b'\n');
        atomic_write(path, &payload)
    }
}

#[derive(serde::Deserialize)]
struct StoredPreferences {
    #[serde(default)]
    version: u32,
    #[serde(default)]
    view_mode: Option<String>,
    #[serde(default)]
    sort: Option<String>,
    #[serde(default)]
    session_limit: Option<StoredSessionLimit>,
    #[serde(default)]
    workspace_expanded: Option<HashMap<String, bool>>,
    #[serde(default)]
    sidebar_open: Option<bool>,
    #[serde(default)]
    inspector_open: Option<bool>,
    #[serde(default)]
    inspector_tab: Option<String>,
}

#[derive(serde::Serialize, serde::Deserialize)]
struct StoredSessionLimit {
    #[serde(default)]
    enabled: bool,
    #[serde(default = "default_session_count")]
    count: usize,
}

fn default_session_count() -> usize {
    10
}

#[derive(serde::Serialize)]
struct StoredPreferencesOut {
    version: u32,
    view_mode: Option<&'static str>,
    sort: Option<&'static str>,
    session_limit: Option<StoredSessionLimit>,
    workspace_expanded: Option<HashMap<String, bool>>,
    sidebar_open: Option<bool>,
    inspector_open: Option<bool>,
    inspector_tab: Option<&'static str>,
}

static TEMP_COUNTER: std::sync::atomic::AtomicU64 = std::sync::atomic::AtomicU64::new(0);

fn atomic_write(path: &Path, payload: &[u8]) -> Result<(), String> {
    use std::io::Write;

    let nonce = TEMP_COUNTER.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
    let temp = path.with_extension(format!("json.tmp-{}-{nonce}", std::process::id()));
    let result = (|| -> Result<(), String> {
        let mut file = std::fs::File::create(&temp)
            .map_err(|err| format!("创建临时界面偏好文件失败：{err}"))?;
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            file.set_permissions(std::fs::Permissions::from_mode(0o600))
                .map_err(|err| format!("设置界面偏好权限失败：{err}"))?;
        }
        file.write_all(payload).map_err(|err| format!("写入界面偏好失败：{err}"))?;
        file.sync_all().map_err(|err| format!("落盘界面偏好失败：{err}"))?;
        drop(file);
        std::fs::rename(&temp, path).map_err(|err| format!("替换界面偏好文件失败：{err}"))?;
        Ok(())
    })();
    if result.is_err() {
        let _ = std::fs::remove_file(&temp);
    }
    result
}

pub fn prefs_path(state_dir: &Path) -> std::path::PathBuf {
    state_dir.join("rune-ui-prefs.json")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn defaults_match_the_web_ui() {
        let prefs = UiPreferences::default();
        assert_eq!(prefs.view_mode, WorkspaceViewMode::Tree);
        assert_eq!(prefs.sort, WorkspaceSort::Updated);
        assert_eq!(prefs.session_limit, SessionLimit::new(false, 10));
        assert!(prefs.sidebar_open);
        assert!(prefs.inspector_open);
        assert_eq!(prefs.inspector_tab, InspectorTab::Files);
    }

    #[test]
    fn round_trips_the_preference_file() {
        let dir = tempfile::tempdir().unwrap();
        let path = prefs_path(dir.path());
        let mut prefs = UiPreferences::default();
        prefs.view_mode = WorkspaceViewMode::Attention;
        prefs.sort = WorkspaceSort::Name;
        prefs.session_limit = SessionLimit::new(true, 15);
        prefs.workspace_expanded.insert("/a".into(), false);
        prefs.sidebar_open = false;
        prefs.inspector_open = false;
        prefs.inspector_tab = InspectorTab::Changes;

        prefs.save(&path).unwrap();
        assert_eq!(UiPreferences::load(&path), prefs);
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            assert_eq!(std::fs::metadata(&path).unwrap().permissions().mode() & 0o777, 0o600);
        }
    }

    #[test]
    fn invalid_values_fall_back_to_defaults() {
        let dir = tempfile::tempdir().unwrap();
        let path = prefs_path(dir.path());
        std::fs::write(
            &path,
            r#"{"version":1,"view_mode":"bogus","sort":"bogus","session_limit":{"enabled":true,"count":7},"inspector_tab":"bogus"}"#,
        )
        .unwrap();
        let prefs = UiPreferences::load(&path);
        assert_eq!(prefs.view_mode, WorkspaceViewMode::Tree);
        assert_eq!(prefs.sort, WorkspaceSort::Updated);
        assert_eq!(prefs.session_limit, SessionLimit::new(true, 10));
        assert_eq!(prefs.inspector_tab, InspectorTab::Files);
        assert!(prefs.sidebar_open);
    }

    #[test]
    fn corrupt_or_missing_files_use_defaults() {
        let dir = tempfile::tempdir().unwrap();
        let path = prefs_path(dir.path());
        assert_eq!(UiPreferences::load(&path), UiPreferences::default());
        std::fs::write(&path, b"{broken").unwrap();
        assert_eq!(UiPreferences::load(&path), UiPreferences::default());
    }

    #[test]
    fn saving_creates_the_parent_directory() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("nested").join("rune-ui-prefs.json");
        UiPreferences::default().save(&path).unwrap();
        assert!(path.exists());
        assert!(std::fs::read_dir(path.parent().unwrap()).unwrap().all(|entry| {
            !entry.unwrap().file_name().to_string_lossy().contains(".tmp-")
        }));
    }
}
