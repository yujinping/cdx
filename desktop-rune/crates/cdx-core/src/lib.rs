//! `cdx-core` — the in-process service behind `cdx-ui`.
//!
//! It owns persisted workspace state, talks to `codex app-server` over JSON-RPC on stdio, and
//! exposes the UI-facing [`cdx_contract::CoreHandle`].

#![forbid(unsafe_code)]

pub mod actor;
pub mod client;
pub mod files;
pub mod fixtures;
pub mod git;
pub mod handle;
pub mod mapping;
pub mod mock;
pub mod persist;
pub mod protocol;
pub mod codex_locator;
pub mod transport;

pub use handle::{Core, Notifier};
pub use mock::MockCore;

use std::path::PathBuf;
use std::sync::Arc;
use std::time::Duration;

pub type TransportConnector = Arc<dyn Fn() -> Result<transport::TransportPair, String> + Send + Sync>;

#[derive(Clone)]
pub struct Config {
    pub codex_bin: Option<PathBuf>,
    pub codex_home: Option<PathBuf>,
    pub state_dir: Option<PathBuf>,
    pub home: Option<PathBuf>,
    pub notifier: Option<Notifier>,
    /// Test seam: when present, the actor uses this instead of spawning `codex`.
    pub transport_connector: Option<TransportConnector>,
    pub backoff_base: Duration,
    pub backoff_max: Duration,
    pub request_timeout: Duration,
}

impl Default for Config {
    fn default() -> Self {
        Self {
            codex_bin: None,
            codex_home: None,
            state_dir: None,
            home: None,
            notifier: None,
            transport_connector: None,
            backoff_base: Duration::from_secs(1),
            backoff_max: Duration::from_secs(30),
            request_timeout: Duration::from_secs(30),
        }
    }
}

impl Config {
    pub fn home_dir(&self) -> PathBuf {
        self.home
            .clone()
            .or_else(|| std::env::var_os("HOME").map(PathBuf::from))
            .unwrap_or_else(|| PathBuf::from("/"))
    }

    pub fn state_dir(&self) -> PathBuf {
        if let Some(dir) = &self.state_dir {
            return dir.clone();
        }
        if let Ok(dir) = std::env::var("CDX_STATE_DIR") {
            if !dir.trim().is_empty() {
                return PathBuf::from(dir);
            }
        }
        if let Ok(dir) = std::env::var("CODEX_WEB_STATE_DIR") {
            if !dir.trim().is_empty() {
                return PathBuf::from(dir);
            }
        }
        self.home_dir().join(".codex-web")
    }

    pub fn codex_home_dir(&self) -> PathBuf {
        self.codex_home.clone().unwrap_or_else(|| self.home_dir().join(".codex"))
    }

    pub fn codex_bin_path(&self) -> PathBuf {
        self.codex_bin.clone().unwrap_or_else(|| {
            std::env::var_os("CDX_CODEX_BIN")
                .map(PathBuf::from)
                .unwrap_or_else(|| PathBuf::from("codex"))
        })
    }
}
