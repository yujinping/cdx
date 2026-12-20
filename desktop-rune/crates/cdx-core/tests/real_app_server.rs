//! Opt-in smoke test against the locally installed `codex app-server`.
//!
//! Run with:
//! `cargo test -p cdx-core --test real_app_server -- --ignored --nocapture`
//!
//! All state, Codex home and the workspace live in a temporary directory.

use cdx_contract::{Command, ConnectionState, CoreHandle, Event};
use cdx_core::{Config, Core};
use serde_json::json;
use std::collections::{BTreeSet, VecDeque};
use std::fs;
use std::path::PathBuf;
use std::process::Command as Process;
use std::sync::Arc;
use std::time::{Duration, Instant};

struct Events {
    core: Arc<Core>,
    queue: VecDeque<Event>,
}

impl Events {
    fn new(core: Arc<Core>) -> Self {
        Self { core, queue: VecDeque::new() }
    }

    fn wait_for(&mut self, timeout: Duration, what: &str, mut pred: impl FnMut(&Event) -> bool) -> Event {
        let deadline = Instant::now() + timeout;
        loop {
            self.queue.extend(self.core.drain());
            if let Some(position) = self.queue.iter().position(&mut pred) {
                return self.queue.remove(position).unwrap();
            }
            assert!(
                Instant::now() < deadline,
                "timed out waiting for {what}; queued events: {:?}",
                self.queue
            );
            std::thread::sleep(Duration::from_millis(20));
        }
    }
}

fn codex_binary() -> PathBuf {
    if let Some(path) = std::env::var_os("CDX_CODEX_BIN") {
        return PathBuf::from(path);
    }
    let local = PathBuf::from(std::env::var_os("HOME").unwrap_or_default()).join(".local/bin/codex");
    if local.is_file() {
        return local;
    }
    let output = Process::new("which").arg("codex").output().expect("find codex in PATH");
    assert!(output.status.success(), "codex CLI not found; set CDX_CODEX_BIN");
    PathBuf::from(String::from_utf8(output.stdout).unwrap().trim())
}

#[cfg(target_os = "macos")]
fn app_server_pids() -> BTreeSet<u32> {
    let output = Process::new("pgrep").args(["-f", "codex.*app-server"]).output();
    let Ok(output) = output else {
        return BTreeSet::new();
    };
    String::from_utf8_lossy(&output.stdout)
        .lines()
        .filter_map(|line| line.trim().parse::<u32>().ok())
        .collect()
}

#[test]
#[ignore = "launches the locally installed codex app-server"]
fn real_app_server_thread_lifecycle_and_shutdown() {
    let root = tempfile::tempdir().unwrap();
    let state_dir = root.path().join("state");
    let codex_home = root.path().join("codex-home");
    let workspace = root.path().join("workspace");
    fs::create_dir_all(&state_dir).unwrap();
    fs::create_dir_all(&codex_home).unwrap();
    fs::create_dir_all(&workspace).unwrap();
    let workspace = fs::canonicalize(&workspace).unwrap();

    fs::write(
        state_dir.join("workspaces.json"),
        json!({
            "version": 2,
            "workspaces": [{"path": workspace.to_string_lossy(), "addedAt": 1}],
            "hidden": []
        })
        .to_string(),
    )
    .unwrap();

    #[cfg(target_os = "macos")]
    let before_pids = app_server_pids();

    let bin = codex_binary();
    eprintln!("using codex binary: {}", bin.display());
    let core = Core::spawn(Config {
        codex_bin: Some(bin),
        codex_home: Some(codex_home),
        state_dir: Some(state_dir),
        home: Some(root.path().to_path_buf()),
        request_timeout: Duration::from_secs(30),
        backoff_base: Duration::from_millis(100),
        backoff_max: Duration::from_millis(500),
        ..Config::default()
    })
    .unwrap();
    let mut events = Events::new(core.clone());

    core.send(Command::Bootstrap);
    let ready = events.wait_for(Duration::from_secs(45), "connected Ready", |event| {
        matches!(
            event,
            Event::Ready(snapshot) if snapshot.connection == ConnectionState::Connected
        )
    });
    let Event::Ready(snapshot) = ready else { unreachable!() };
    let ws_id = snapshot
        .workspaces
        .first()
        .map(|ws| ws.id.clone())
        .expect("workspace loaded from workspaces.json");

    core.send(Command::ThreadCreate { workspace_id: ws_id.clone(), action_id: "ui-create".into() });
    let created = events.wait_for(Duration::from_secs(30), "created thread", |event| {
        matches!(event, Event::ThreadChanged { thread } if thread.workspace_id == ws_id)
    });
    let Event::ThreadChanged { thread: first } = created else { unreachable!() };
    let first_id = first.id.clone();

    let renamed_title = format!("CDX smoke {}", std::process::id());
    core.send(Command::ThreadRename { id: first_id.clone(), title: renamed_title.clone() });
    events.wait_for(Duration::from_secs(30), "renamed thread summary", |event| {
        matches!(
            event,
            Event::ThreadsChanged { threads, .. }
                if threads.iter().any(|summary| summary.id == first_id && summary.title == renamed_title)
        )
    });

    core.send(Command::ThreadArchive { id: first_id.clone() });
    events.wait_for(Duration::from_secs(30), "archived thread removal", |event| {
        matches!(event, Event::ThreadRemoved { id } if id == &first_id)
    });

    core.send(Command::ThreadCreate { workspace_id: ws_id.clone(), action_id: "ui-create".into() });
    let created = events.wait_for(Duration::from_secs(30), "second created thread", |event| {
        matches!(event, Event::ThreadChanged { thread } if thread.workspace_id == ws_id && thread.id != first_id)
    });
    let Event::ThreadChanged { thread: second } = created else { unreachable!() };
    let second_id = second.id.clone();
    core.send(Command::ThreadDelete { id: second_id.clone() });
    events.wait_for(Duration::from_secs(30), "deleted thread removal", |event| {
        matches!(event, Event::ThreadRemoved { id } if id == &second_id)
    });

    core.send(Command::Shutdown);
    events.wait_for(Duration::from_secs(10), "disconnected after shutdown", |event| {
        matches!(event, Event::ConnectionState { state: ConnectionState::Disconnected })
    });
    drop(events);
    drop(core);

    #[cfg(target_os = "macos")]
    {
        let deadline = Instant::now() + Duration::from_secs(5);
        loop {
            let leftovers: Vec<u32> = app_server_pids().difference(&before_pids).copied().collect();
            if leftovers.is_empty() {
                break;
            }
            assert!(
                Instant::now() < deadline,
                "codex app-server child processes still alive: {leftovers:?}"
            );
            std::thread::sleep(Duration::from_millis(100));
        }
    }
}
