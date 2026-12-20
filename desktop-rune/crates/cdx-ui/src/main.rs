//! CDX desktop — native, local-first UI built on Rune.
//!
//! `cdx-ui` reads `cdx-contract` types through [`cdx_contract::CoreHandle`]. Production launches
//! the real in-process core; snapshot tooling uses the bundled mock core.
//!
//! Daily use: `cargo run --release -p cdx-ui`.
//! Local iteration: `cargo run --profile fast-dev -p cdx-ui`.
//! Snapshot/tree tooling: add `--features tooling`; on macOS 12 also set `RUNE_CPU_FIRST=only`.

#![forbid(unsafe_code)]

mod state;
mod theme;
mod view;

pub use state::{DialogKind, InspectorTab, MenuKind, Scene, State};

use cdx_contract::{ConnectionState, ThreadStatus};
use cdx_core::mock::MockCore;
use rune::{AppSpec, Chrome, Cx, El, Key, KeyEvent, TextEdit, Tx, Waker};

fn view(s: &State, cx: &mut Cx<State>) -> El {
    view::shell::build(s, cx)
}

/// Per-frame poll: drain core events and run the mock agent's scripted reply timer.
fn setup(s: &mut State, waker: Waker) {
    s.setup(waker);
}

fn poll(s: &mut State, now: f64, tx: &mut Tx) -> bool {
    let mut changed = s.poll_core();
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

fn on_key(s: &mut State, ev: &KeyEvent, tx: &mut Tx) -> bool {
    if ev.is_command('k') {
        s.sidebar_open = true;
        s.search.focused = true;
        tx.focus("sidebar-search", true);
        return true;
    }
    if ev.is_command('i') {
        s.inspector_open = !s.inspector_open;
        return true;
    }
    if ev.key == Key::Escape {
        if s.dialog.is_some() {
            s.dialog = None;
            return true;
        }
        if s.menu.is_some() {
            s.menu = None;
            return true;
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
    .on_close(|s: &mut State, _| s.shutdown())
    .run();
}

#[cfg(test)]
mod interaction_tests;
#[cfg(test)]
mod state_tests;
