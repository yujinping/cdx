//! Headless `Runtime` interaction tests: pointer clicks, keys, responsive breakpoints and the
//! mock-core round trip. These run on the CPU runtime (no GPU needed).

use cdx_contract::{Item, TurnStatus};
use cdx_core::mock::MockCore;
use rune::{Env, Key, KeyEvent, Mods, Runtime, TextEdit, Tx};

use crate::state::{DialogKind, MenuKind, Scene, State};
use crate::view;

fn runtime(state: State) -> Runtime<State> {
    let mut rt = Runtime::new(state, view, (1280.0, 800.0), Env::new(true, 1.0));
    rt.frame(0.0);
    rt
}

fn chord(c: char) -> KeyEvent {
    KeyEvent { key: Key::Command(c), mods: Mods { cmd: true, ..Mods::default() } }
}

fn approval_resolved(rt: &Runtime<State>, needle: &str) -> bool {
    rt.state
        .thread
        .as_ref()
        .into_iter()
        .flat_map(|t| t.turns.iter())
        .flat_map(|turn| turn.items.iter())
        .any(|item| matches!(item, Item::AgentMessage { text } if text.contains(needle)))
}

fn click_approval(key: &str, needle: &str) {
    let mut rt = runtime(State::new(MockCore::standard(), Scene::Main));
    assert!(rt.find("approval-allow").is_some(), "approval card renders");
    rt.click(key);
    rt.state.pump();
    rt.invalidate();
    rt.frame(0.0);
    assert!(rt.find("approval-allow").is_none(), "card is replaced after the decision");
    assert!(approval_resolved(&rt, needle), "decision {needle} is reflected in the transcript");
}

#[test]
fn approval_allow_button_resolves_the_card() {
    click_approval("approval-allow", "已允许");
}

#[test]
fn approval_always_button_resolves_the_card() {
    click_approval("approval-always", "已允许");
}

#[test]
fn approval_reject_button_resolves_the_card() {
    click_approval("approval-reject", "已拒绝");
}

#[test]
fn composer_sends_and_the_mock_reply_finishes_the_turn() {
    let mut rt = runtime(crate::state::main_state());
    rt.state.composer = TextEdit::new("帮我看下右栏");
    rt.frame(0.0);
    rt.click("composer-send");
    assert_eq!(rt.state.composer.text, "", "composer clears after send");

    rt.state.pump();
    rt.frame(0.0);
    let turn = rt.state.thread.as_ref().unwrap().turns.last().unwrap();
    assert_eq!(turn.status, TurnStatus::Running);
    assert!(rt.state.needs_mock_reply());

    rt.state.reply_at = Some(1.0);
    assert!(rt.state.tick(1.0));
    rt.state.pump();
    rt.frame(0.0);
    let turn = rt.state.thread.as_ref().unwrap().turns.last().unwrap();
    assert_eq!(turn.status, TurnStatus::Completed);
    assert!(turn.items.iter().any(|item| matches!(item, Item::AgentMessage { .. })));
}

#[test]
fn add_workspace_dialog_adds_a_workspace() {
    let mut rt = runtime(crate::state::main_state());
    let before = rt.state.snapshot.workspaces.len();
    rt.click("ws-add");
    rt.frame(0.0);
    assert_eq!(rt.state.dialog, Some(DialogKind::AddWorkspace));

    rt.state.dialog_input = TextEdit::new("/tmp/cdx-new-workspace");
    rt.frame(0.0);
    rt.click("dialog-confirm");
    rt.state.pump();
    rt.frame(0.0);
    assert!(rt.state.dialog.is_none());
    assert_eq!(rt.state.snapshot.workspaces.len(), before + 1);
    assert!(rt.state.snapshot.workspaces.iter().any(|w| w.path == "/tmp/cdx-new-workspace"));
}

#[test]
fn command_i_toggles_the_inspector() {
    let mut state = crate::state::main_state();
    let mut tx = Tx::at(0.0);
    assert!(crate::on_key(&mut state, &chord('i'), &mut tx));
    assert!(!state.inspector_open);
    let mut rt = runtime(state);
    assert!(rt.find("inspector").is_none());

    assert!(crate::on_key(&mut rt.state, &chord('i'), &mut tx));
    assert!(rt.state.inspector_open);
    rt.invalidate();
    rt.frame(0.0);
    assert!(rt.find("inspector").is_some());
}

#[test]
fn command_k_focuses_the_search_box() {
    let mut state = crate::state::main_state();
    let mut tx = Tx::at(0.0);
    assert!(crate::on_key(&mut state, &chord('k'), &mut tx));
    assert!(state.search.focused);
    let focus = tx.requested().focus().expect("⌘K asks the runtime to focus the search box");
    assert_eq!(focus.key, "sidebar-search");
    assert!(focus.ring);
}

#[test]
fn escape_closes_dialog_then_menu() {
    let mut state = crate::state::main_state();
    state.dialog = Some(DialogKind::AddWorkspace);
    state.menu = Some(MenuKind::Model);
    let esc = KeyEvent { key: Key::Escape, mods: Mods::default() };
    let mut tx = Tx::at(0.0);

    assert!(crate::on_key(&mut state, &esc, &mut tx));
    assert!(state.dialog.is_none(), "first Escape closes the dialog");
    assert_eq!(state.menu, Some(MenuKind::Model), "menu stays until the next Escape");

    assert!(crate::on_key(&mut state, &esc, &mut tx));
    assert!(state.menu.is_none());
    assert!(!crate::on_key(&mut state, &esc, &mut tx), "nothing left to close");
}

#[test]
fn poll_schedules_a_wake_and_tick_finishes_the_mock_reply() {
    let mut state = crate::state::main_state();
    state.composer = TextEdit::new("写个测试");
    assert!(state.send_composer());
    state.pump();
    assert!(state.needs_mock_reply());

    let mut tx = Tx::at(10.0);
    crate::poll(&mut state, 10.0, &mut tx);
    assert_eq!(state.reply_at, Some(11.4));
    assert_eq!(tx.requested().next_wake(), Some(std::time::Duration::from_millis(1400)));

    assert!(!crate::poll(&mut state, 10.5, &mut tx));
    let mut tx = Tx::at(11.4);
    assert!(crate::poll(&mut state, 11.4, &mut tx));
    assert_eq!(state.reply_at, None);
    let turn = state.thread.as_ref().unwrap().turns.last().unwrap();
    assert_eq!(turn.status, TurnStatus::Completed);
}

#[test]
fn responsive_breakpoints_drop_sidebar_then_inspector() {
    let mut rt = runtime(crate::state::main_state());
    rt.set_viewport((1280.0, 800.0), 1.0);
    rt.frame(0.0);
    assert!(rt.find("sidebar").is_some());
    assert!(rt.find("inspector").is_some());

    rt.set_viewport((1000.0, 800.0), 1.0);
    rt.frame(0.0);
    assert!(rt.find("sidebar").is_none());
    assert!(rt.find("sidebar-rail").is_some());
    assert!(rt.find("inspector").is_some());

    rt.set_viewport((700.0, 800.0), 1.0);
    rt.frame(0.0);
    assert!(rt.find("inspector").is_none());

    rt.set_viewport((1280.0, 800.0), 1.0);
    rt.frame(0.0);
    assert!(rt.find("sidebar").is_some());
    assert!(rt.find("inspector").is_some());
}
