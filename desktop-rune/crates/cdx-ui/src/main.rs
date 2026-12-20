//! CDX desktop — native, local-first UI built on Rune.
//!
//! `cdx-ui` reads `cdx-contract` types through [`cdx_contract::CoreHandle`]. Production launches
//! the real in-process core; snapshot tooling uses the bundled mock core.
//!
//! Daily use: `cargo run --release -p cdx-ui`.
//! Local iteration: `cargo run --profile fast-dev -p cdx-ui`.
//! Snapshot/tree tooling: add `--features tooling`; on macOS 12 also set `RUNE_CPU_FIRST=only`.

#![forbid(unsafe_code)]

mod preferences;
mod state;
mod theme;
mod view;
mod workspace_order;
mod workspace_tree;

pub use state::{DialogKind, InspectorTab, MenuKind, Scene, State};

use cdx_contract::{ConnectionState, ThreadId, ThreadStatus};
use cdx_core::mock::MockCore;
use rune::{
    AppSpec, Chrome, Cx, El, FileDialogOptions, Key, KeyEvent, OpenWithRequest, TextEdit, Tx,
    Waker,
};

use crate::state::PlatformRequest;
use crate::workspace_tree::WorkspaceViewMode;

fn view(s: &State, cx: &mut Cx<State>) -> El {
    view::shell::build(s, cx)
}

/// Per-frame poll: drain core events and run the mock agent's scripted reply timer.
fn setup(s: &mut State, waker: Waker) {
    s.setup(waker);
}

fn poll(s: &mut State, now: f64, tx: &mut Tx) -> bool {
    let mut changed = s.poll_core();
    flush_platform_requests(s, tx);
    let search = s.poll_search(now);
    changed |= search.dispatched;
    if let Some(due) = search.wake_after {
        tx.wake_at(due);
    }
    if s.has_pending_events() {
        tx.wake_after(std::time::Duration::ZERO);
    }

    if s.needs_mock_reply() {
        let due = now + 1.4;
        s.reply_at = Some(due);
        tx.wake_at(due);
    } else if let Some(due) = s.reply_at {
        if now >= due {
            changed |= s.tick(now);
            changed |= s.poll_core();
        } else {
            tx.wake_at(due);
        }
    }
    changed
}

fn flush_platform_requests(s: &mut State, tx: &mut Tx) {
    while let Some(request) = s.pending_platform.pop_front() {
        match request {
            PlatformRequest::Copy(text) => tx.copy(text),
            PlatformRequest::OpenTerminal(path) => {
                #[cfg(target_os = "macos")]
                {
                    let request = OpenWithRequest::new("/usr/bin/open", [path])
                        .arg_before("-a")
                        .arg_before("Terminal");
                    let _ = tx.open_with(request, |s: &mut State, result, _| {
                        if let Err(error) = result {
                            s.toast = Some(format!("打开终端失败：{error}"));
                        }
                    });
                }
                #[cfg(not(target_os = "macos"))]
                {
                    let _ = tx.open_paths_with("x-terminal-emulator", [path]);
                }
            }
            PlatformRequest::Reveal(path) => {
                if let Err(error) = tx.reveal_path(path) {
                    s.toast = Some(format!("无法在文件管理器中显示：{error}"));
                }
            }
            PlatformRequest::SaveFile { filename, content } => {
                let is_json = filename.ends_with(".json");
                let mut options = FileDialogOptions::new()
                    .filter(if is_json { "JSON" } else { "Markdown" }, &[if is_json { "json" } else { "md" }])
                    .confirm_label("保存");
                options.title = "导出会话".into();
                options.file_name = Some(filename);
                let label = if is_json { "已导出 JSON" } else { "已导出 Markdown" };
                tx.save_file(options, move |s: &mut State, result, _| match result {
                    Ok(Some(path)) => match std::fs::write(&path, content.as_bytes()) {
                        Ok(()) => s.toast = Some(label.into()),
                        Err(error) => s.toast = Some(format!("导出失败：{error}")),
                    },
                    Ok(None) => {}
                    Err(error) => s.toast = Some(format!("导出失败：{error}")),
                });
            }
        }
    }
}

/// Window-wide capture hook. Go/Web menus close on Tab; Rune's modal focus trap would otherwise
/// keep Tab cycling inside the open menu, so the key is consumed before focus traversal runs.
fn on_key_capture(s: &mut State, ev: &KeyEvent, _tx: &mut Tx) -> bool {
    if ev.key == Key::Tab && !ev.mods.cmd && !ev.mods.ctrl && !ev.mods.alt && s.menu.is_some() {
        s.dismiss_menu();
        return true;
    }
    false
}

/// Close transient menus when the window loses focus, matching Go/Web.
fn on_focus(s: &mut State, focused: bool, _tx: &mut Tx) {
    if !focused {
        s.dismiss_menu();
    }
}

fn on_key(s: &mut State, ev: &KeyEvent, tx: &mut Tx) -> bool {
    if ev.is_command('k') {
        s.set_sidebar_open(true);
        s.search.focused = true;
        tx.focus("sidebar-search", true);
        return true;
    }
    if ev.is_command('i') {
        s.toggle_inspector_open();
        return true;
    }
    if ev.key == Key::Escape {
        if s.dialog.is_some() || s.confirm_dialog.is_some() || s.rename_target.is_some() {
            s.cancel_action_dialog();
            return true;
        }
        if s.menu.is_some() {
            s.dismiss_menu();
            return true;
        }
        if s.search.focused || tx.focused() == Some("sidebar-search") {
            s.close_search();
            tx.focus("toolbar-search", true);
            return true;
        }
    }
    if ev.mods.alt
        && !ev.mods.cmd
        && !ev.mods.ctrl
        && s.sidebar_open
        && s.dialog.is_none()
        && s.confirm_dialog.is_none()
        && s.menu.is_none()
        && !tx.text_focused()
    {
        let delta = match ev.key {
            Key::Up => Some(-1),
            Key::Down => Some(1),
            _ => None,
        };
        if let Some(delta) = delta {
            if s.switch_adjacent_thread(delta) {
                return true;
            }
        }
    }
    false
}

// ---------------------------------------------------------------------------
// Snapshot scenes: `--scene <name>`
// ---------------------------------------------------------------------------

fn scene_light(s: &mut State) {
    s.theme_override = Some(false);
}

fn scene_dark(s: &mut State) {
    s.theme_override = Some(true);
}

fn scene_loading(s: &mut State) {
    s.scene = Scene::Loading;
    s.thread = None;
    s.inspector_tab = InspectorTab::Files;
}

fn scene_empty(s: &mut State) {
    *s = State::new_mock(MockCore::empty(), Scene::Empty);
}

fn scene_error(s: &mut State) {
    s.scene = Scene::Error;
    s.connection = ConnectionState::Disconnected;
}

fn scene_changes(s: &mut State) {
    s.inspector_tab = InspectorTab::Changes;
    s.selected_file = Some("desktop-rune/crates/cdx-ui/src/view/shell.rs".into());
}

fn scene_overview(s: &mut State) {
    s.inspector_tab = InspectorTab::Overview;
}

fn scene_dialog(s: &mut State) {
    s.dialog = Some(DialogKind::AddWorkspace);
}

fn scene_composer(s: &mut State) {
    s.composer = TextEdit::new("把右栏的 diff 也接上，顺便把审批卡做得更醒目一点");
}

fn scene_search(s: &mut State) {
    s.search = TextEdit::new("rune");
    s.search.focused = true;
}

fn scene_pending(s: &mut State) {
    s.composer = TextEdit::new("重启之后工作区为什么不见了？");
    s.composer.focused = false;
}

fn scene_new_thread(s: &mut State) {
    s.scene = Scene::Main;
    s.thread = None;
    s.active_thread = None;
}

fn scene_waiting(s: &mut State) {
    if let Some(thread) = s.thread.as_mut() {
        thread.status = ThreadStatus::WaitingApproval;
    }
}

fn scene_tree_collapsed(s: &mut State) {
    if let Some(path) = s.snapshot.workspaces.first().map(|workspace| workspace.path.clone()) {
        if s.is_workspace_expanded(&path) {
            s.toggle_workspace_node(&path);
        }
    }
}

fn scene_view_menu(s: &mut State) {
    s.menu = Some(MenuKind::WorkspaceView);
}

fn scene_attention(s: &mut State) {
    s.set_workspace_view(WorkspaceViewMode::Attention);
}

fn scene_thread_menu(s: &mut State) {
    s.menu = Some(MenuKind::Thread(ThreadId::new("th-rune-ui")));
}

fn scene_file_preview(s: &mut State) {
    s.inspector_tab = InspectorTab::Files;
    let path = "desktop-rune/crates/cdx-ui/src/theme.rs".to_owned();
    s.selected_file = Some(path.clone());
    s.file_preview = Some(crate::state::FilePreview {
        path,
        content: Some("pub fn kit(dark: bool) -> Kit {\n    Kit::neutral(dark)\n}\n".into()),
        binary: false,
        size: 58,
        truncated: false,
    });
}

const SCENES: &[(&str, fn(&mut State))] = &[
    ("main", |_| {}),
    ("light", scene_light),
    ("dark", scene_dark),
    ("loading", scene_loading),
    ("empty", scene_empty),
    ("error", scene_error),
    ("changes", scene_changes),
    ("overview", scene_overview),
    ("dialog", scene_dialog),
    ("composer", scene_composer),
    ("search", scene_search),
    ("pending", scene_pending),
    ("new-thread", scene_new_thread),
    ("waiting", scene_waiting),
    ("tree-collapsed", scene_tree_collapsed),
    ("view-menu", scene_view_menu),
    ("attention", scene_attention),
    ("thread-menu", scene_thread_menu),
    ("file-preview", scene_file_preview),
];

/// Window chrome: full-size content under a transparent titlebar, AppKit's native traffic-light
/// placement, and explicit `.window_drag()` drag regions.
fn chrome() -> Chrome {
    Chrome { full_size_content: true, traffic_lights: None, drag_regions: true }
}

fn main() {
    rune::App::new(AppSpec {
        scenes: SCENES,
        setup: Some(setup),
        poll: Some(poll),
        on_key: Some(on_key),
        min_size: Some((680.0, 520.0)),
        ..AppSpec::new("CDX", (1280.0, 800.0), state::main_state, view)
    })
    .chrome(chrome())
    .on_key_capture(on_key_capture)
    .on_focus(on_focus)
    .on_close(|s: &mut State, _| s.shutdown())
    .run();
}

#[cfg(test)]
mod interaction_tests;
#[cfg(test)]
mod state_tests;
