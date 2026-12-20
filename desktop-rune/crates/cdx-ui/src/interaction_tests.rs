//! Headless `Runtime` interaction tests: pointer clicks, keys, responsive breakpoints and the
//! mock-core round trip. These run on the CPU runtime (no GPU needed).

use cdx_contract::{Item, TurnStatus};
use cdx_core::mock::MockCore;
use rune::{Env, Key, KeyEvent, Mods, Runtime, TextEdit, Tx};

use crate::state::{DialogKind, InspectorTab, MenuKind, Scene, State};
use crate::view;


/// A saved-workspace set whose POSIX volume keeps a real synthetic root (`/work/org`) with two
/// saved children, plus an unrelated saved branch. The default mock fixture sits entirely under
/// `~/`, where the single synthetic wrapper is unwrapped away.
fn state_with_synthetic_root() -> State {
    let mut state = crate::state::test_state();
    let workspace = |id: &str, name: &str, path: &str| cdx_contract::Workspace {
        id: id.into(),
        name: name.into(),
        path: path.into(),
        pinned: false,
        thread_count: 0,
        exists: true,
        added_at: 0,
        pinned_at: 0,
    };
    state.snapshot.workspaces.push(workspace("ws-org-a", "a", "/work/org/a"));
    state.snapshot.workspaces.push(workspace("ws-org-b", "b", "/work/org/b"));
    state.snapshot.workspaces.push(workspace("ws-other", "x", "/other/x"));
    // Keep the mock core's authoritative snapshot in sync with what the UI shows, so command
    // acks (reorder/pin/settings) echo the same workspace set back.
    let snapshot = state.snapshot.clone();
    State::new_mock(
        MockCore::with_state(snapshot, std::collections::HashMap::new()),
        Scene::Main,
    )
}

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
    let mut rt = runtime(State::new_mock(MockCore::standard(), Scene::Main));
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
    let mut rt = runtime(crate::state::test_state());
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
    let mut rt = runtime(crate::state::test_state());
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
    let mut state = crate::state::test_state();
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
    let mut state = crate::state::test_state();
    let mut tx = Tx::at(0.0);
    assert!(crate::on_key(&mut state, &chord('k'), &mut tx));
    assert!(state.search.focused);
    let focus = tx.requested().focus().expect("⌘K asks the runtime to focus the search box");
    assert_eq!(focus.key, "sidebar-search");
    assert!(focus.ring);
}

#[test]
fn escape_closes_dialog_then_menu() {
    let mut state = crate::state::test_state();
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
    let mut state = crate::state::test_state();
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
    let mut rt = runtime(crate::state::test_state());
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

/// Settles transitions first: a toolbar button's fill animates toward its new state, and the
/// raw element fill is the in-flight value until the transition finishes.
fn element_fill(rt: &mut Runtime<State>, key: &str) -> Option<rune::Color> {
    rt.settle_all();
    rt.frame(0.0);
    rt.elements()
        .into_iter()
        .find(|e| e.key.as_deref() == Some(key))
        .map(|e| e.fill)
}

#[test]
fn toolbar_actions_drive_existing_views() {
    let mut rt = runtime(crate::state::test_state());
    let selected_fill = crate::theme::tokens(true).layer_2;

    assert!(rt.state.inspector_open, "inspector starts open");
    assert_eq!(rt.state.inspector_tab, InspectorTab::Files);
    assert_eq!(
        element_fill(&mut rt, "toolbar-files"),
        Some(selected_fill),
        "the files tab is selected by default"
    );
    assert_ne!(element_fill(&mut rt, "toolbar-sessions"), Some(selected_fill));

    rt.click("toolbar-changes");
    assert_eq!(rt.state.inspector_tab, InspectorTab::Changes);
    assert_eq!(element_fill(&mut rt, "toolbar-changes"), Some(selected_fill));

    rt.click("toolbar-overview");
    assert_eq!(rt.state.inspector_tab, InspectorTab::Overview);
    assert_eq!(element_fill(&mut rt, "toolbar-overview"), Some(selected_fill));

    rt.click("toolbar-files");
    assert_eq!(rt.state.inspector_tab, InspectorTab::Files);

    rt.click("toolbar-sessions");
    assert!(!rt.state.inspector_open, "sessions closes the inspector");
    assert_eq!(element_fill(&mut rt, "toolbar-sessions"), Some(selected_fill));
    assert!(rt.find("inspector").is_none());

    rt.click("inspector-toggle");
    assert!(rt.state.inspector_open, "the topbar right-pane toggle turns the inspector back on");

    assert_eq!(rt.state.theme_override, None);
    rt.click("toolbar-theme");
    assert_eq!(rt.state.theme_override, Some(false), "dark system: first click switches to light");
    rt.click("toolbar-theme");
    assert_eq!(rt.state.theme_override, Some(true));

    rt.click("toolbar-search");
    assert!(rt.state.search.focused, "the search button focuses the sidebar search");

    rt.click("toolbar-add-workspace");
    assert_eq!(rt.state.dialog, Some(DialogKind::AddWorkspace));
}

#[test]
fn toolbar_renders_at_all_breakpoints() {
    let mut rt = runtime(crate::state::test_state());
    for w in [1280.0f32, 1128.0, 1000.0, 868.0, 700.0] {
        rt.set_viewport((w, 800.0), 1.0);
        rt.frame(0.0);
        assert!(rt.find("toolbar").is_some(), "toolbar renders at {w}px");
        let (x, _) = rt.find("toolbar").unwrap();
        assert!(x > 0.0 && x < w, "toolbar stays inside the {w}px window");
        assert!(rt.find("toolbar-sessions").is_some(), "toolbar group renders at {w}px");
        assert!(rt.find("toolbar-theme").is_some(), "toolbar footer renders at {w}px");
        assert!(rt.find("toolbar-inspector").is_none(), "the right-pane toggle is not in the toolbar");
    }

    rt.set_viewport((1128.0, 800.0), 1.0);
    rt.frame(0.0);
    assert!(rt.find("sidebar").is_some(), "1128px keeps the full sidebar");
    assert!(rt.find("sidebar-rail").is_none());
    assert!(rt.find("inspector").is_some(), "1128px keeps the inspector");

    rt.set_viewport((1127.0, 800.0), 1.0);
    rt.frame(0.0);
    assert!(rt.find("sidebar").is_none());
    assert!(rt.find("sidebar-rail").is_some(), "1127px drops to the sidebar rail");

    rt.set_viewport((868.0, 800.0), 1.0);
    rt.frame(0.0);
    assert!(rt.find("inspector").is_some(), "868px keeps the inspector");

    rt.set_viewport((867.0, 800.0), 1.0);
    rt.frame(0.0);
    assert!(rt.find("inspector").is_none(), "867px hides the inspector");
}

#[test]
fn titlebar_empty_area_double_click_requests_zoom() {
    let mut rt = runtime(crate::state::test_state());

    for key in ["toolbar-titlebar-drag", "sidebar-titlebar-drag", "topbar", "inspector-header"] {
        assert!(rt.find(key).is_some(), "drag region {key} renders");
    }
    let (x, y) = rt.find("sidebar-titlebar-drag").expect("sidebar titlebar drag region renders");

    // A single press followed by movement past the threshold starts a window drag (on
    // thresholded hosts the press itself reports nothing and the move emits the drag).
    rt.pointer_move(x, y);
    rt.pointer_down(x, y);
    let mut action = rt.take_titlebar_action();
    if action.is_none() {
        rt.pointer_move(x + 16.0, y);
        action = rt.take_titlebar_action();
    }
    rt.pointer_up(x + 16.0, y);
    assert_eq!(
        action,
        Some(rune::TitlebarAction::Drag),
        "pressing and moving the empty titlebar area drags the window"
    );
    rt.frame(1.0);

    // Two stationary presses inside the double-click interval request a zoom.
    rt.pointer_move(x, y);
    rt.pointer_down(x, y);
    let _ = rt.take_titlebar_action();
    rt.pointer_up(x, y);
    rt.frame(0.1);
    rt.pointer_down(x, y);
    assert_eq!(
        rt.take_titlebar_action(),
        Some(rune::TitlebarAction::DoubleClick),
        "double-clicking the empty titlebar area requests zoom"
    );
    rt.pointer_up(x, y);
    rt.frame(0.0);
}

#[test]
fn topbar_window_drag_keeps_buttons_clickable() {
    let mut rt = runtime(crate::state::test_state());
    assert!(rt.find("topbar").is_some());
    assert!(rt.find("inspector-toggle").is_some());
    assert!(rt.find("sidebar-toggle").is_some());
    assert!(rt.state.inspector_open);

    rt.click("sidebar-toggle");
    assert!(!rt.state.sidebar_open, "the topbar left-pane toggle hides the sidebar");
    assert_eq!(
        rt.take_titlebar_action(),
        None,
        "clicking the sidebar toggle never starts a window drag or zoom"
    );
    rt.click("sidebar-toggle");
    assert!(rt.state.sidebar_open, "the topbar left-pane toggle restores the sidebar");

    rt.click("inspector-toggle");
    assert!(!rt.state.inspector_open, "a topbar button still toggles the inspector");
    assert_eq!(
        rt.take_titlebar_action(),
        None,
        "clicking a topbar button never starts a window drag or zoom"
    );

    rt.click("inspector-toggle");
    assert!(rt.state.inspector_open);
    rt.frame(0.0);
    assert!(rt.find("inspector-menu").is_some());
    assert!(rt.find("inspector-close").is_none(), "the × close button was replaced by ...");
    rt.click("inspector-toggle");
    assert!(!rt.state.inspector_open, "the topbar toggle still closes the inspector");
    assert_eq!(
        rt.take_titlebar_action(),
        None,
        "closing the inspector never starts a window drag or zoom"
    );
}

#[test]
fn narrow_window_inspector_toolbar_action_shows_toast() {
    let mut rt = runtime(crate::state::test_state());
    rt.set_viewport((700.0, 800.0), 1.0);
    rt.frame(0.0);
    assert!(rt.state.inspector_open);
    assert!(rt.find("inspector").is_none(), "the inspector is hidden below the medium breakpoint");

    rt.click("toolbar-changes");
    assert!(rt.state.inspector_open, "a narrow click does not flip inspector state");
    assert_eq!(rt.state.inspector_tab, InspectorTab::Files, "a narrow click does not change the tab");
    assert!(rt.find("inspector").is_none());
    assert_eq!(rt.state.toast.as_deref(), Some("窗口太窄，请拉宽后打开检查器"));
    assert!(rt.find("app-toast").is_some(), "the narrow-window toast is shown");
}

#[test]
fn chrome_uses_native_traffic_light_placement() {
    let c = crate::chrome();
    assert!(c.full_size_content, "the app draws under the transparent titlebar");
    assert!(c.drag_regions, "window drag follows .window_drag() regions");
    assert_eq!(
        c.traffic_lights, None,
        "traffic lights keep AppKit's standard placement instead of a hard-coded offset"
    );
}

#[test]
fn topbar_left_toggle_hides_and_restores_the_left_pane() {
    let mut rt = runtime(crate::state::test_state());
    assert!(rt.state.sidebar_open, "the sidebar starts open");
    assert!(rt.find("sidebar").is_some());
    assert!(rt.find("sidebar-toggle").is_some());

    rt.click("sidebar-toggle");
    assert!(!rt.state.sidebar_open, "the topbar toggle closes the left pane");
    assert!(rt.find("sidebar").is_none(), "the sidebar column is removed");
    assert!(rt.find("sidebar-rail").is_none(), "no rail is shown while closed");
    assert!(rt.find("toolbar").is_some(), "the toolbar stays");
    assert!(rt.find("main").is_some(), "the main column stays");
    assert_eq!(rt.take_titlebar_action(), None, "toggling the sidebar never drags the window");

    rt.click("sidebar-toggle");
    assert!(rt.state.sidebar_open);
    assert!(rt.find("sidebar").is_some(), "the sidebar comes back");
}

#[test]
fn left_pane_toggle_respects_the_narrow_rail() {
    let mut rt = runtime(crate::state::test_state());
    rt.set_viewport((1000.0, 800.0), 1.0);
    rt.frame(0.0);
    assert!(rt.find("sidebar-rail").is_some());
    assert!(rt.find("sidebar").is_none());

    rt.click("sidebar-toggle");
    assert!(!rt.state.sidebar_open);
    assert!(rt.find("sidebar-rail").is_none(), "closing hides the narrow rail too");

    rt.click("sidebar-toggle");
    assert!(rt.state.sidebar_open);
    assert!(rt.find("sidebar-rail").is_some(), "reopening restores the rail at narrow widths");
}

#[test]
fn toolbar_only_keeps_theme_and_opens_the_sidebar_for_search() {
    let mut rt = runtime(crate::state::test_state());
    assert!(rt.find("toolbar-theme").is_some());
    assert!(rt.find("toolbar-inspector").is_none(), "the right-pane toggle is not in the toolbar");

    rt.click("sidebar-toggle");
    assert!(!rt.state.sidebar_open);
    rt.click("toolbar-search");
    assert!(rt.state.sidebar_open, "search reopens the sidebar so its input mounts");
    assert!(rt.state.search.focused, "the search button focuses the search box");
}

#[test]
fn command_k_reopens_a_collapsed_sidebar() {
    let mut state = crate::state::test_state();
    state.sidebar_open = false;
    let mut tx = Tx::at(0.0);
    assert!(crate::on_key(&mut state, &chord('k'), &mut tx));
    assert!(state.sidebar_open, "⌘K reopens the sidebar so the search input exists");
    assert!(state.search.focused);
    let focus = tx.requested().focus().expect("⌘K asks the runtime to focus the search box");
    assert_eq!(focus.key, "sidebar-search");
    assert!(focus.ring);
}

fn element_rect(rt: &mut Runtime<State>, key: &str) -> Option<[f32; 4]> {
    rt.settle_all();
    rt.frame(0.0);
    rt.elements().into_iter().find(|e| e.key.as_deref() == Some(key)).map(|e| e.rect)
}

#[test]
fn toolbar_divider_starts_below_the_titlebar() {
    let mut rt = runtime(crate::state::test_state());
    rt.set_viewport((1280.0, 800.0), 1.0);
    rt.frame(0.0);
    let divider = element_rect(&mut rt, "toolbar-divider").expect("toolbar divider renders");
    let first_icon = element_rect(&mut rt, "toolbar-sessions").expect("first toolbar icon renders");
    assert!(
        (divider[1] - first_icon[1]).abs() < 0.5,
        "the divider top ({}) lines up with the first toolbar icon ({})",
        divider[1],
        first_icon[1]
    );
    assert!(divider[1] >= 39.5, "the divider starts below the 40px titlebar safety area");

    rt.click("sidebar-toggle");
    assert!(!rt.state.sidebar_open);
    let divider = element_rect(&mut rt, "toolbar-divider").expect("divider stays when the sidebar is closed");
    let first_icon = element_rect(&mut rt, "toolbar-sessions").expect("first toolbar icon stays");
    assert!((divider[1] - first_icon[1]).abs() < 0.5);
}

#[test]
fn left_footer_dividers_share_the_same_height() {
    let mut rt = runtime(crate::state::test_state());
    rt.set_viewport((1280.0, 800.0), 1.0);
    rt.frame(0.0);
    let toolbar_line =
        element_rect(&mut rt, "toolbar-footer-line").expect("toolbar footer divider renders");
    let sidebar_line =
        element_rect(&mut rt, "sidebar-footer-line").expect("sidebar footer divider renders");
    assert!(
        (toolbar_line[1] - sidebar_line[1]).abs() < 0.5,
        "toolbar footer line ({}) and sidebar footer line ({}) share one height",
        toolbar_line[1],
        sidebar_line[1]
    );
}

#[test]
fn theme_switch_lives_only_in_the_toolbar() {
    let mut rt = runtime(crate::state::test_state());
    assert!(rt.find("toolbar-theme").is_some(), "the toolbar keeps the theme toggle");
    assert!(rt.find("theme-btn").is_none(), "the topbar theme button is gone");
    assert!(rt.find("theme-toggle").is_none(), "the sidebar footer text toggle is gone");

    assert_eq!(rt.state.theme_override, None);
    rt.click("toolbar-theme");
    assert_eq!(rt.state.theme_override, Some(false), "dark system: first click switches to light");
    rt.frame(0.0);
    assert!(rt.find("theme-btn").is_none(), "no topbar theme button after switching");
    assert!(rt.find("theme-toggle").is_none(), "no sidebar text theme button after switching");
    rt.click("toolbar-theme");
    assert_eq!(rt.state.theme_override, Some(true));
}

#[test]
fn topbar_more_moves_into_the_inspector_header() {
    let mut rt = runtime(crate::state::test_state());
    assert!(rt.find("menu-btn").is_none(), "the topbar no longer has the ... button");
    assert!(rt.find("inspector-close").is_none(), "the inspector header has no × button");
    let menu = rt.find("inspector-menu").expect("the ... button lives in the inspector header");
    let header = rt.find("inspector-header").expect("inspector header renders");
    assert!(menu.1 >= header.1 - 30.0 && menu.1 <= header.1 + 30.0, "the ... button is in the header");

    rt.click("inspector-menu");
    assert_eq!(
        rt.take_titlebar_action(),
        None,
        "clicking ... in the draggable header never drags or zooms the window"
    );
    assert_eq!(rt.state.menu, Some(MenuKind::Inspector));
    assert!(rt.find("inspector-refresh-files").is_some());
    assert!(rt.find("inspector-refresh-git").is_some());
    assert!(rt.state.toast.is_none(), "the inspector menu is real, not a placeholder toast");

    rt.click("inspector-menu-close");
    rt.frame(0.0);
    assert!(!rt.state.inspector_open);
    assert!(rt.find("inspector").is_none());
    assert!(rt.find("inspector-menu").is_none());
}

#[test]
fn drawer_toggles_show_their_state() {
    let mut rt = runtime(crate::state::test_state());
    let selected_fill = crate::theme::tokens(true).layer_2;
    assert!(rt.state.sidebar_open);
    assert_eq!(
        element_fill(&mut rt, "sidebar-toggle"),
        Some(selected_fill),
        "an open sidebar shows the selected wash"
    );
    assert_eq!(
        element_fill(&mut rt, "inspector-toggle"),
        Some(selected_fill),
        "an open inspector shows the selected wash"
    );

    rt.click("sidebar-toggle");
    rt.frame(0.0);
    assert!(!rt.state.sidebar_open);
    assert_ne!(
        element_fill(&mut rt, "sidebar-toggle"),
        Some(selected_fill),
        "a collapsed sidebar drops the selected wash"
    );
    rt.click("sidebar-toggle");
    rt.frame(0.0);
    assert_eq!(element_fill(&mut rt, "sidebar-toggle"), Some(selected_fill));

    rt.click("inspector-toggle");
    rt.frame(0.0);
    assert!(!rt.state.inspector_open);
    assert_ne!(element_fill(&mut rt, "inspector-toggle"), Some(selected_fill));
    rt.click("inspector-toggle");
    rt.frame(0.0);
    assert!(rt.state.inspector_open);
    assert_eq!(element_fill(&mut rt, "inspector-toggle"), Some(selected_fill));

    // Below the medium breakpoint the inspector is hidden even though inspector_open is true.
    rt.set_viewport((700.0, 800.0), 1.0);
    rt.frame(0.0);
    assert!(rt.state.inspector_open);
    assert!(rt.find("inspector").is_none());
    assert_ne!(
        element_fill(&mut rt, "inspector-toggle"),
        Some(selected_fill),
        "a hidden inspector does not look toggled on"
    );
}

#[test]
fn app_icon_asset_is_a_valid_icns() {
    let path = concat!(env!("CARGO_MANIFEST_DIR"), "/assets/AppIcon.icns");
    let bytes = std::fs::read(path).expect("crates/cdx-ui/assets/AppIcon.icns exists");
    assert!(bytes.len() > 100_000, "the icns carries the full icon set");
    assert_eq!(&bytes[..4], b"icns", "the asset is an Apple icon archive");
}

#[test]
fn toolbar_divider_cap_matches_the_sidebar_in_light_mode() {
    let mut rt = runtime(crate::state::test_state());
    rt.state.theme_override = Some(false);
    rt.invalidate();
    rt.frame(0.0);
    let light = crate::theme::tokens(false);
    assert_eq!(
        element_fill(&mut rt, "toolbar-divider-cap"),
        Some(light.bg_sidebar),
        "the 40px cap blends into the sidebar instead of showing a white seam"
    );
    assert_ne!(light.bg_sidebar, light.bg_base, "the two backgrounds really differ in light mode");
}

#[test]
fn sidebar_resizer_drags_and_clamps() {
    let mut rt = runtime(crate::state::test_state());
    assert_eq!(rt.state.sidebar_width, 264.0);

    let (x, y) = rt.find("sidebar-resizer").expect("sidebar resizer renders at 1280px");
    rt.pointer_down(x, y);
    rt.pointer_move(x + 60.0, y);
    rt.pointer_up(x + 60.0, y);
    rt.frame(0.0);
    assert!(
        (rt.state.sidebar_width - 324.0).abs() < 1.0,
        "dragging right by 60 widens the sidebar to 324, got {}",
        rt.state.sidebar_width
    );
    let rendered = element_rect(&mut rt, "sidebar").expect("sidebar renders")[2];
    assert!((rendered - rt.state.sidebar_width).abs() < 0.5, "sidebar column uses the stored width");
    assert_eq!(rt.take_titlebar_action(), None, "dragging the resizer never drags the window");

    let (x, y) = rt.find("sidebar-resizer").unwrap();
    rt.pointer_down(x, y);
    rt.pointer_move(x - 200.0, y);
    rt.pointer_up(x - 200.0, y);
    rt.frame(0.0);
    assert_eq!(rt.state.sidebar_width, 200.0, "sidebar clamps at its 200px minimum");

    let (x, y) = rt.find("sidebar-resizer").unwrap();
    rt.pointer_down(x, y);
    rt.pointer_move(x + 300.0, y);
    rt.pointer_up(x + 300.0, y);
    rt.frame(0.0);
    assert_eq!(rt.state.sidebar_width, 360.0, "sidebar clamps at its 360px maximum");
}

#[test]
fn inspector_resizer_drags_and_clamps() {
    let mut rt = runtime(crate::state::test_state());
    assert_eq!(rt.state.inspector_width, 304.0);

    let (x, y) = rt.find("inspector-resizer").expect("inspector resizer renders at 1280px");
    rt.pointer_down(x, y);
    rt.pointer_move(x - 60.0, y);
    rt.pointer_up(x - 60.0, y);
    rt.frame(0.0);
    assert!(
        (rt.state.inspector_width - 364.0).abs() < 1.0,
        "dragging left by 60 widens the inspector to 364, got {}",
        rt.state.inspector_width
    );
    let rendered = element_rect(&mut rt, "inspector").expect("inspector renders")[2];
    assert!(
        (rendered - rt.state.inspector_width).abs() < 0.5,
        "inspector column uses the stored width"
    );
    assert_eq!(rt.take_titlebar_action(), None, "dragging the resizer never drags the window");

    let (x, y) = rt.find("inspector-resizer").unwrap();
    rt.pointer_down(x, y);
    rt.pointer_move(x + 300.0, y);
    rt.pointer_up(x + 300.0, y);
    rt.frame(0.0);
    assert_eq!(rt.state.inspector_width, 240.0, "inspector clamps at its 240px minimum");

    let (x, y) = rt.find("inspector-resizer").unwrap();
    rt.pointer_down(x, y);
    rt.pointer_move(x - 300.0, y);
    rt.pointer_up(x - 300.0, y);
    rt.frame(0.0);
    assert_eq!(rt.state.inspector_width, 420.0, "inspector clamps at its 420px maximum");
}

#[test]
fn resizers_follow_pane_visibility() {
    let mut rt = runtime(crate::state::test_state());
    assert!(rt.find("sidebar-resizer").is_some());
    assert!(rt.find("inspector-resizer").is_some());

    rt.click("sidebar-toggle");
    rt.frame(0.0);
    assert!(rt.find("sidebar-resizer").is_none(), "a collapsed sidebar has no resizer");
    assert!(rt.find("inspector-resizer").is_some(), "the inspector resizer stays");
    rt.click("sidebar-toggle");
    rt.frame(0.0);

    rt.set_viewport((1000.0, 800.0), 1.0);
    rt.frame(0.0);
    assert!(rt.find("sidebar-rail").is_some());
    assert!(rt.find("sidebar-resizer").is_none(), "the narrow rail is fixed-width");
    assert!(rt.find("inspector-resizer").is_some());

    rt.set_viewport((700.0, 800.0), 1.0);
    rt.frame(0.0);
    assert!(rt.find("inspector").is_none());
    assert!(rt.find("inspector-resizer").is_none(), "a hidden inspector has no resizer");

    rt.set_viewport((1280.0, 800.0), 1.0);
    rt.frame(0.0);
    rt.click("inspector-toggle");
    rt.frame(0.0);
    assert!(rt.find("inspector-resizer").is_none(), "a closed inspector has no resizer");
}

#[test]
fn resizer_double_click_resets_default_width() {
    let mut rt = runtime(crate::state::test_state());
    rt.state.sidebar_width = 330.0;
    rt.state.inspector_width = 400.0;
    rt.invalidate();
    // Rune eases a changed declarative width to its target over a few frames; let the panes land
    // at their stored widths before double-clicking the resizer.
    rt.settle_all();
    rt.frame(0.0);

    for (key, default_w, field) in [
        ("sidebar-resizer", 264.0f32, 0u8),
        ("inspector-resizer", 304.0f32, 1u8),
    ] {
        let (x, y) = rt.find(key).unwrap();
        rt.pointer_move(x, y);
        rt.pointer_down(x, y);
        rt.pointer_up(x, y);
        rt.frame(0.0);
        rt.frame(0.1);
        rt.pointer_down(x, y);
        rt.pointer_up(x, y);
        rt.frame(0.0);
        let got = if field == 0 { rt.state.sidebar_width } else { rt.state.inspector_width };
        assert!((got - default_w).abs() < 0.5, "double-clicking {key} resets to {default_w}, got {got}");
    }
}

#[test]
fn first_theme_click_switches_from_the_system_theme() {
    let mut dark_rt = Runtime::new(
        crate::state::test_state(),
        view,
        (1280.0, 800.0),
        Env::new(true, 1.0),
    );
    dark_rt.frame(0.0);
    assert_eq!(dark_rt.state.theme_override, None);
    dark_rt.click("toolbar-theme");
    assert_eq!(
        dark_rt.state.theme_override,
        Some(false),
        "on a dark system the first click switches to light"
    );
    dark_rt.click("toolbar-theme");
    assert_eq!(dark_rt.state.theme_override, Some(true));

    let mut light_rt = Runtime::new(
        crate::state::test_state(),
        view,
        (1280.0, 800.0),
        Env::new(false, 1.0),
    );
    light_rt.frame(0.0);
    assert_eq!(light_rt.state.theme_override, None);
    light_rt.click("toolbar-theme");
    assert_eq!(
        light_rt.state.theme_override,
        Some(true),
        "on a light system the first click switches to dark"
    );
    light_rt.click("toolbar-theme");
    assert_eq!(light_rt.state.theme_override, Some(false));
}


#[test]
fn workspace_rows_toggle_and_inline_actions_do_not_fold_the_row() {
    let mut rt = runtime(crate::state::test_state());
    assert!(rt.find("thread-th-rune-ui").is_some());
    assert!(rt.state.is_workspace_expanded("~/workspace/yujinping.top/cdx"));
    let active_thread = rt.state.active_thread.clone();
    rt.click("ws-node-ws-notes");
    assert_eq!(
        rt.state.active_ws.as_ref().map(|id| id.0.as_str()),
        Some("ws-cdx"),
        "toggling another workspace row must not select it"
    );
    assert_eq!(rt.state.active_thread, active_thread);
    assert!(rt.state.is_workspace_expanded("~/notes"));
    rt.click("ws-node-ws-notes");

    rt.click("ws-node-ws-cdx");
    assert_eq!(rt.state.active_ws.as_ref().map(|id| id.0.as_str()), Some("ws-cdx"));
    assert!(!rt.state.is_workspace_expanded("~/workspace/yujinping.top/cdx"));
    assert!(rt.find("thread-th-rune-ui").is_none(), "collapsed rows hide their sessions");

    rt.click("ws-node-ws-cdx");
    assert!(rt.find("thread-th-rune-ui").is_some());
    let expanded = rt.state.is_workspace_expanded("~/workspace/yujinping.top/cdx");
    rt.click("thread-menu-th-rune-ui");
    assert_eq!(
        rt.state.is_workspace_expanded("~/workspace/yujinping.top/cdx"),
        expanded,
        "an inline thread action never folds the parent workspace"
    );
    assert_eq!(rt.state.menu, Some(MenuKind::Thread("th-rune-ui".into())));
}

#[test]
fn workspace_new_thread_action_keeps_the_old_view_until_thread_created_arrives() {
    let mut rt = runtime(crate::state::test_state());
    assert!(!rt.state.is_workspace_expanded("~/notes"));
    rt.click("ws-node-new-ws-notes");
    assert_eq!(rt.state.active_ws.as_ref().map(|id| id.0.as_str()), Some("ws-cdx"));
    assert!(rt.state.is_workspace_expanded("~/notes"), "the workspace row expands immediately");

    rt.state.pump();
    rt.invalidate();
    rt.frame(0.0);
    assert_eq!(rt.state.active_ws.as_ref().map(|id| id.0.as_str()), Some("ws-notes"));
    assert!(rt.state.active_thread.is_some());
}

#[test]
fn view_menu_switches_modes_and_opens_the_limit_panel() {
    use crate::workspace_tree::{WorkspaceSort, WorkspaceViewMode};

    let mut rt = runtime(crate::state::test_state());
    rt.click("ws-view-menu");
    assert_eq!(rt.state.menu, Some(MenuKind::WorkspaceView));
    assert!(rt.find("view-mode-workspace").is_some());
    assert!(rt.find("view-mode-tree").is_some());
    assert!(rt.find("view-mode-attention").is_some());
    assert!(rt.find("view-refresh").is_some());

    rt.click("view-mode-attention");
    assert_eq!(rt.state.workspace_view, WorkspaceViewMode::Attention);
    assert!(rt.find("attention-view").is_some());

    rt.click("ws-view-menu");
    rt.click("view-sort-name");
    assert_eq!(rt.state.workspace_sort, WorkspaceSort::Name);

    rt.click("ws-view-menu");
    rt.click("view-limit");
    rt.frame(0.0);
    assert!(rt.find("limit-5").is_some());
    rt.click("limit-5");
    assert!(rt.state.session_limit.enabled);
    assert_eq!(rt.state.session_limit.count, 5);

    rt.click("ws-view-menu");
    rt.click("view-refresh");
    assert_eq!(rt.state.menu, None);
}

#[test]
fn workspace_and_thread_menus_use_confirmation_dialogs() {
    let mut rt = runtime(crate::state::test_state());
    rt.click("ws-node-menu-ws-cdx");
    assert_eq!(rt.state.menu, Some(MenuKind::Workspace("ws-cdx".into())));
    rt.click("ws-menu-remove");
    assert_eq!(rt.state.dialog, Some(DialogKind::Confirm));
    rt.click("dialog-cancel");
    assert!(rt.state.confirm_dialog.is_none());

    rt.click("thread-menu-th-rune-ui");
    assert_eq!(rt.state.menu, Some(MenuKind::Thread("th-rune-ui".into())));
    rt.click("thread-menu-delete");
    assert_eq!(rt.state.dialog, Some(DialogKind::Confirm));
    rt.click("dialog-cancel");
    assert!(rt.state.dialog.is_none());

    rt.click("thread-menu-th-rune-ui");
    rt.click("thread-menu-rename");
    assert_eq!(rt.state.dialog, Some(DialogKind::RenameThread));
    assert!(!rt.state.rename_input.text.is_empty());
    rt.click("dialog-cancel");
    assert!(rt.state.dialog.is_none());
}

#[test]
fn inspector_renders_file_text_binary_and_live_diff_previews() {
    use cdx_contract::{FileDiff, WorkspaceId};
    use crate::state::{FilePreview, GitDiffPreview};

    let mut rt = runtime(crate::state::test_state());
    rt.state.select_file("/tmp/demo.rs".into());
    rt.state.file_preview = Some(FilePreview {
        path: "/tmp/demo.rs".into(),
        content: Some("fn main() {}\n".into()),
        binary: false,
        size: 13,
        truncated: false,
    });
    rt.invalidate();
    rt.frame(0.0);
    assert!(rt.find("file-preview").is_some());
    assert!(rt.find("file-preview-text").is_some());

    rt.state.file_preview = Some(FilePreview {
        path: "/tmp/demo.rs".into(),
        content: None,
        binary: true,
        size: 64,
        truncated: false,
    });
    rt.invalidate();
    rt.frame(0.0);
    assert!(rt.find("file-preview-binary").is_some());

    let changed = "desktop-rune/crates/cdx-ui/src/theme.rs";
    rt.state.inspector_tab = InspectorTab::Changes;
    rt.state.select_changed_file(changed.into());
    rt.state.git_diff_preview = Some(GitDiffPreview {
        workspace_id: WorkspaceId::new("ws-cdx"),
        path: changed.into(),
        diff: FileDiff { path: changed.into(), added: 2, removed: 1, binary: false, hunks: Vec::new() },
    });
    rt.invalidate();
    rt.frame(0.0);
    assert!(rt.find("changes-diff-live").is_some());
}


#[test]
fn inspector_renders_inline_file_and_diff_errors_and_truncation() {
    use crate::state::{FilePreview, FILE_PREVIEW_LIMIT};

    let mut rt = runtime(crate::state::test_state());
    rt.state.inspector_tab = InspectorTab::Files;
    rt.state.selected_file = Some("/tmp/demo.rs".into());
    rt.state.file_preview_error = Some("permission denied".into());
    rt.invalidate();
    rt.frame(0.0);
    assert!(rt.find("file-preview-error").is_some());
    assert!(rt.elements().iter().any(|element| {
        element
            .text
            .as_deref()
            .is_some_and(|text| text.contains("permission denied"))
    }));

    rt.state.file_preview_error = None;
    rt.state.file_preview = Some(FilePreview {
        path: "/tmp/demo.rs".into(),
        content: Some("a".repeat(FILE_PREVIEW_LIMIT)),
        binary: false,
        size: (FILE_PREVIEW_LIMIT + 1024) as u64,
        truncated: true,
    });
    rt.invalidate();
    rt.frame(0.0);
    assert!(rt.find("file-preview-truncated").is_some());
    assert!(rt.elements().iter().any(|element| {
        element
            .text
            .as_deref()
            .is_some_and(|text| text.contains("仅显示前 256 KiB，文件共"))
    }));

    let changed = "desktop-rune/crates/cdx-ui/src/theme.rs";
    rt.state.inspector_tab = InspectorTab::Changes;
    rt.state.selected_file = Some(changed.into());
    rt.state.git_diff_preview = None;
    rt.state.git_diff_preview_error = Some("git diff failed".into());
    rt.invalidate();
    rt.frame(0.0);
    assert!(rt.find("changes-diff-error").is_some());
}

#[test]
fn attention_rows_keep_time_and_status_and_fall_back_for_empty_titles() {
    use cdx_contract::ThreadStatus;
    use crate::workspace_tree::WorkspaceViewMode;

    let mut rt = runtime(crate::state::test_state());
    rt.state.set_workspace_view(WorkspaceViewMode::Attention);
    let target = rt.state.snapshot.threads[0].id.clone();
    let summary = rt.state.snapshot.threads.iter_mut().find(|thread| thread.id == target).unwrap();
    summary.title.clear();
    summary.status = ThreadStatus::Running;
    summary.updated_at = "3 分钟前".into();
    rt.invalidate();
    rt.frame(0.0);

    assert!(rt.find(&format!("thread-status-{target}")).is_some(), "running marker stays visible");
    assert!(rt.elements().iter().any(|element| element.text.as_deref() == Some("3 分钟前")));
    assert!(rt
        .elements()
        .iter()
        .any(|element| element.text.as_deref() == Some("未命名会话")));
}

#[test]
fn header_new_thread_and_add_workspace_actions_render_side_by_side() {
    let rt = runtime(crate::state::test_state());
    assert!(rt.find("ws-new-thread").is_some());
    assert!(rt.find("ws-add").is_some());
}

// ---------------------------------------------------------------------------
// Workspace tree / sidebar parity with Go/Web (spec 2026-12-20, section 6.3)
// ---------------------------------------------------------------------------

fn alt_key(key: Key) -> KeyEvent {
    KeyEvent { key, mods: Mods { alt: true, ..Mods::default() } }
}

#[test]
fn alt_arrows_switch_threads_in_visible_order() {
    let mut state = crate::state::test_state();
    assert_eq!(state.active_thread.as_ref().map(|id| id.0.as_str()), Some("th-rune-ui"));
    let order: Vec<String> = state.visible_thread_order().into_iter().map(|id| id.0).collect();
    assert_eq!(order, ["th-rune-ui", "th-workspace-loss", "th-dsh-visual"]);

    let mut tx = Tx::at(0.0);
    assert!(crate::on_key(&mut state, &alt_key(Key::Down), &mut tx));
    assert_eq!(state.active_thread.as_ref().map(|id| id.0.as_str()), Some("th-workspace-loss"));
    assert!(crate::on_key(&mut state, &alt_key(Key::Down), &mut tx));
    assert_eq!(state.active_thread.as_ref().map(|id| id.0.as_str()), Some("th-dsh-visual"));
    assert!(
        !crate::on_key(&mut state, &alt_key(Key::Down), &mut tx),
        "the last visible thread does not swallow the key"
    );
    assert_eq!(state.active_thread.as_ref().map(|id| id.0.as_str()), Some("th-dsh-visual"));
    assert!(crate::on_key(&mut state, &alt_key(Key::Up), &mut tx));
    assert_eq!(state.active_thread.as_ref().map(|id| id.0.as_str()), Some("th-workspace-loss"));
}

#[test]
fn alt_arrows_respect_gates() {
    let down = alt_key(Key::Down);

    let mut state = crate::state::test_state();
    state.dialog = Some(DialogKind::AddWorkspace);
    let mut tx = Tx::at(0.0);
    assert!(!crate::on_key(&mut state, &down, &mut tx));

    let mut state = crate::state::test_state();
    state.menu = Some(MenuKind::WorkspaceView);
    let mut tx = Tx::at(0.0);
    assert!(!crate::on_key(&mut state, &down, &mut tx));

    let mut state = crate::state::test_state();
    let cmd_alt = KeyEvent { key: Key::Down, mods: Mods { alt: true, cmd: true, ..Mods::default() } };
    let mut tx = Tx::at(0.0);
    assert!(!crate::on_key(&mut state, &cmd_alt, &mut tx));

    let mut state = crate::state::test_state();
    state.sidebar_open = false;
    let mut tx = Tx::at(0.0);
    assert!(!crate::on_key(&mut state, &down, &mut tx));

    // A focused text field keeps the keys for editing.
    let mut rt = runtime(crate::state::test_state());
    rt.click("sidebar-search");
    let mut handled = false;
    rt.update(|s, tx| {
        handled = crate::on_key(s, &down, tx);
    });
    assert!(!handled, "editable focus swallows Alt+arrows");
    assert_eq!(rt.state.active_thread.as_ref().map(|id| id.0.as_str()), Some("th-rune-ui"));
}

#[test]
fn escape_closes_search_and_returns_focus() {
    let mut state = crate::state::test_state();
    state.search = TextEdit::new("rune");
    state.search.focused = true;
    let esc = KeyEvent { key: Key::Escape, mods: Mods::default() };
    let mut tx = Tx::at(0.0);
    assert!(crate::on_key(&mut state, &esc, &mut tx));
    assert!(state.search.text.is_empty(), "closing search clears the query");
    assert!(!state.search.focused);
    let focus = tx.requested().focus().expect("focus returns to the toolbar search trigger");
    assert_eq!(focus.key, "toolbar-search");
}

#[test]
fn view_menu_matches_go_sections_and_archived_filter() {
    let mut rt = runtime(crate::state::test_state());
    rt.click("ws-view-menu");
    assert_eq!(rt.state.menu, Some(MenuKind::WorkspaceView));
    for key in [
        "view-mode-workspace",
        "view-mode-tree",
        "view-mode-attention",
        "view-limit",
        "view-sort-updated",
        "view-sort-name",
        "view-filter-hide",
        "view-filter-archived",
        "view-refresh",
    ] {
        assert!(rt.find(key).is_some(), "view menu renders {key}");
    }

    // First click enables the cap with the retained count and swaps to the second-level panel.
    rt.click("view-limit");
    rt.frame(0.0);
    assert_eq!(rt.state.menu, Some(MenuKind::WorkspaceView));
    assert!(rt.state.session_limit.enabled);
    assert_eq!(rt.state.session_limit.count, 10);
    assert!(rt.state.limit_submenu_open);
    for key in ["limit-5", "limit-10", "limit-15", "limit-20", "limit-off"] {
        assert!(rt.find(key).is_some(), "limit panel renders {key}");
    }
    assert!(rt.find("view-mode-tree").is_none(), "the panel replaces the top-level rows");

    rt.click("limit-20");
    assert!(rt.state.session_limit.enabled);
    assert_eq!(rt.state.session_limit.count, 20);
    assert_eq!(rt.state.menu, None);

    rt.click("ws-view-menu");
    rt.click("view-limit");
    rt.frame(0.0);
    rt.click("limit-off");
    assert!(!rt.state.session_limit.enabled);
    assert_eq!(rt.state.session_limit.count, 20, "turning the cap off keeps the count");
    assert_eq!(rt.state.menu, None);

    // Archived-only filter is a working radio row and lights the view button.
    let selected = crate::theme::tokens(true).layer_2;
    rt.click("ws-view-menu");
    rt.click("view-filter-archived");
    rt.frame(0.0);
    assert!(rt.state.archived_view);
    assert_eq!(rt.state.menu, None);
    assert_eq!(element_fill(&mut rt, "ws-view-menu"), Some(selected));
    rt.click("ws-view-menu");
    rt.click("view-filter-hide");
    rt.frame(0.0);
    assert!(!rt.state.archived_view);
    assert_ne!(element_fill(&mut rt, "ws-view-menu"), Some(selected));
}

#[test]
fn thread_menu_lists_all_go_actions_and_runs_export_and_resume_copy() {
    let mut rt = runtime(crate::state::test_state());
    rt.click("thread-menu-th-rune-ui");
    for key in [
        "thread-menu-rename",
        "thread-menu-fork",
        "thread-menu-compact",
        "thread-menu-export-md",
        "thread-menu-export-json",
        "thread-menu-copy-resume",
        "thread-menu-archive",
        "thread-menu-delete",
    ] {
        assert!(rt.find(key).is_some(), "thread menu renders {key}");
    }

    rt.click("thread-menu-export-md");
    assert_eq!(rt.state.menu, None);
    rt.state.pump();
    assert!(matches!(
        rt.state.pending_platform.back(),
        Some(crate::state::PlatformRequest::SaveFile { filename, content })
            if filename.ends_with(".md") && content.contains("Rune 原生桌面端")
    ));

    rt.click("thread-menu-th-rune-ui");
    rt.click("thread-menu-export-json");
    rt.state.pump();
    assert!(matches!(
        rt.state.pending_platform.back(),
        Some(crate::state::PlatformRequest::SaveFile { filename, .. }) if filename.ends_with(".json")
    ));

    rt.click("thread-menu-th-rune-ui");
    rt.click("thread-menu-copy-resume");
    assert_eq!(rt.state.menu, None);
    assert!(matches!(
        rt.state.pending_platform.back(),
        Some(crate::state::PlatformRequest::Copy(text)) if text == "codex resume th-rune-ui"
    ));
    assert_eq!(rt.state.toast.as_deref(), Some("已复制：codex resume th-rune-ui"));
}

#[test]
fn workspace_menu_offers_terminal_copy_reveal_and_pin() {
    let path = "~/workspace/yujinping.top/cdx";
    let mut rt = runtime(crate::state::test_state());
    rt.click("ws-node-menu-ws-cdx");
    assert_eq!(rt.state.menu, Some(MenuKind::Workspace("ws-cdx".into())));
    for key in ["ws-menu-pin", "ws-menu-terminal", "ws-menu-copy", "ws-menu-reveal", "ws-menu-remove"] {
        assert!(rt.find(key).is_some(), "workspace menu renders {key}");
    }

    rt.click("ws-menu-terminal");
    assert_eq!(rt.state.menu, None);
    assert!(matches!(
        rt.state.pending_platform.back(),
        Some(crate::state::PlatformRequest::OpenTerminal(got)) if got == path
    ));

    rt.click("ws-node-menu-ws-cdx");
    rt.click("ws-menu-copy");
    assert!(matches!(
        rt.state.pending_platform.back(),
        Some(crate::state::PlatformRequest::Copy(got)) if got == path
    ));
    assert_eq!(rt.state.toast.as_deref(), Some("已复制绝对路径"));

    rt.click("ws-node-menu-ws-cdx");
    rt.click("ws-menu-reveal");
    assert!(matches!(
        rt.state.pending_platform.back(),
        Some(crate::state::PlatformRequest::Reveal(got)) if got == path
    ));
}

#[test]
fn synthetic_directory_menu_has_no_remove_or_pin() {
    let mut state = state_with_synthetic_root();
    state.menu = Some(MenuKind::WorkspacePath("/work/org".into()));
    state.menu_point = Some((140.0, 96.0));
    let rt = runtime(state);
    assert!(rt.find("ws-menu-terminal").is_some());
    assert!(rt.find("ws-menu-copy").is_some());
    assert!(rt.find("ws-menu-reveal").is_some());
    assert!(rt.find("ws-menu-remove").is_none());
    assert!(rt.find("ws-menu-pin").is_none());
}

#[test]
fn inspector_settings_selects_update_pinned_max_and_read_limit() {
    use cdx_contract::ThreadId;

    let mut state = crate::state::test_state();
    state.inspector_tab = InspectorTab::Overview;
    state.attention_read_queue = vec![ThreadId::new("th-dsh-visual")];
    let mut rt = runtime(state);
    assert!(rt.find("pinned-max-trigger").is_some());
    assert!(rt.find("attention-read-limit-trigger").is_some());

    rt.click("pinned-max-trigger");
    rt.frame(0.0);
    assert!(rt.find("pinned-max-option-5").is_some());
    rt.click("pinned-max-option-5");
    assert_eq!(rt.state.pinned_max, 5);
    rt.state.pump();
    assert_eq!(rt.state.snapshot.pinned_max, 5, "the ack confirms the new pinned cap");

    rt.click("attention-read-limit-trigger");
    rt.frame(0.0);
    assert!(rt.find("attention-read-limit-option-0").is_some());
    rt.click("attention-read-limit-option-0");
    assert_eq!(rt.state.attention_read_limit, 0);
    assert!(rt.state.attention_read_queue.is_empty(), "lowering the cap trims the read queue now");
}

#[test]
fn workspace_drag_reorders_same_parent_rows_and_draws_the_insertion_line() {
    use crate::state::WorkspaceDropState;

    let mut state = crate::state::test_state();
    for ws in &mut state.snapshot.workspaces {
        ws.pinned = false;
        ws.pinned_at = 0;
    }
    assert!(state.drag_payload_for("~").is_none(), "synthetic nodes are not draggable");
    assert!(state.drag_payload_for("~/unregistered").is_none(), "unsaved directories are not draggable");
    state.drag = state.drag_payload_for("~/notes");
    assert!(state.drag.is_some());
    state.hover_workspace_drop("~/workspace/yujinping.top/cdx", false);
    assert_eq!(
        state.workspace_drop,
        Some(WorkspaceDropState {
            target: "~/workspace/yujinping.top/cdx".into(),
            after: false,
            allowed: true,
        })
    );

    let mut rt = runtime(state);
    assert!(rt.find("ws-drop-line-ws-cdx-before").is_some());
    assert!(rt.elements().iter().any(|e| {
        e.key.as_deref() == Some("ws-node-ws-notes") && (e.layer_opacity - 0.45).abs() < 0.01
    }));

    let moved = rt.state.drop_workspace("~/workspace/yujinping.top/cdx", false);
    assert!(moved);
    assert_eq!(
        rt.state.snapshot.workspaces.first().map(|w| w.path.as_str()),
        Some("~/notes"),
        "the drop is applied optimistically before the ack"
    );
    assert!(rt.state.drag.is_none());
    assert!(rt.state.workspace_drop.is_none());

    // Cross-block drops (pinned vs unpinned) are refused and leave no marker.
    let mut state = crate::state::test_state();
    state.drag = state.drag_payload_for("~/notes");
    state.hover_workspace_drop("~/workspace/yujinping.top/cdx", false);
    assert_eq!(state.workspace_drop.as_ref().map(|d| d.allowed), Some(false));
    assert!(!state.drop_workspace("~/workspace/yujinping.top/cdx", false));
    assert!(state.workspace_drop.is_none());
}

#[test]
fn workspace_rows_keep_no_selected_fill_and_indent_by_depth() {
    let mut state = state_with_synthetic_root();
    state.workspace_expanded.insert("/work/org".into(), true);
    let mut rt = runtime(state);
    let tokens = crate::theme::tokens(true);
    assert_eq!(
        element_fill(&mut rt, "ws-node-ws-cdx"),
        Some(tokens.bg_sidebar),
        "the active workspace row carries no persistent selected fill"
    );
    assert_eq!(
        element_fill(&mut rt, "thread-th-rune-ui"),
        Some(tokens.layer_2),
        "the active conversation row carries the selection fill"
    );

    let elements = rt.elements();
    let root = elements
        .iter()
        .find(|e| e.key.as_deref() == Some("ws-node-/work/org"))
        .expect("synthetic root row");
    let child = elements
        .iter()
        .find(|e| e.key.as_deref() == Some("ws-node-ws-org-a"))
        .expect("nested workspace row");
    assert_eq!(child.inset[0] - root.inset[0], 14.0, "each level indents 14px");
    assert!(elements.iter().any(|e| e.key.as_deref() == Some("ws-node-folder-/work/org")));
    assert!(elements.iter().any(|e| e.key.as_deref() == Some("ws-node-pin-ws-cdx")));
    assert!(!elements.iter().any(|e| e.key.as_deref() == Some("ws-node-folder-ws-org-a")));
    assert!(!elements.iter().any(|e| e.key.as_deref() == Some("ws-node-folder-ws-cdx")));
}

#[test]
fn missing_and_empty_workspaces_show_their_states() {
    let mut state = crate::state::test_state();
    state.snapshot.workspaces.iter_mut().find(|w| w.id.0 == "ws-notes").unwrap().exists = false;
    state.snapshot.threads.retain(|t| t.id.0 != "th-rune-notes");
    let mut rt = runtime(state);
    rt.click("ws-node-ws-notes");
    rt.frame(0.0);
    let elements = rt.elements();
    assert!(elements.iter().any(|e| e.text.as_deref() == Some("目录不存在")));
    let name = elements
        .iter()
        .find(|e| e.text.as_deref() == Some("notes"))
        .expect("missing workspace name");
    assert_eq!(name.text_color, Some(crate::theme::tokens(true).text_4));
}


fn focused_key(rt: &Runtime<State>) -> Option<String> {
    rt.elements().into_iter().find(|e| e.focused).and_then(|e| e.key)
}

fn focus_visible(rt: &Runtime<State>) -> bool {
    rt.elements().into_iter().any(|e| e.focused && e.focus_visible)
}

fn press_key(rt: &mut Runtime<State>, key: Key) {
    rt.key(KeyEvent { key, mods: Mods::default() });
    rt.frame(0.0);
}

#[test]
fn view_menu_focuses_the_checked_item_and_navigates_with_the_keyboard() {
    let mut rt = runtime(crate::state::test_state());
    rt.click("ws-view-menu");
    assert_eq!(
        focused_key(&rt).as_deref(),
        Some("view-mode-tree"),
        "the checked display mode takes initial focus"
    );
    assert!(!focus_visible(&rt), "a pointer-opened menu keeps the ring hidden");

    // Rune's menus follow NSMenu: the first arrow press reveals the highlight on the already
    // focused item before further presses move it (a Go/Web menu moves on the first press).
    press_key(&mut rt, Key::Down);
    assert_eq!(focused_key(&rt).as_deref(), Some("view-mode-tree"));
    assert!(focus_visible(&rt), "the first arrow press reveals the key focus ring");

    press_key(&mut rt, Key::Down);
    assert_eq!(focused_key(&rt).as_deref(), Some("view-mode-attention"));
    press_key(&mut rt, Key::Up);
    assert_eq!(focused_key(&rt).as_deref(), Some("view-mode-tree"));
    press_key(&mut rt, Key::End);
    assert_eq!(focused_key(&rt).as_deref(), Some("view-refresh"));
    press_key(&mut rt, Key::Home);
    assert_eq!(focused_key(&rt).as_deref(), Some("view-mode-workspace"));
}

#[test]
fn view_menu_selects_with_enter_and_space_and_restores_trigger_focus() {
    use crate::workspace_tree::WorkspaceViewMode;

    let mut rt = runtime(crate::state::test_state());
    rt.click("ws-view-menu");
    press_key(&mut rt, Key::Down);
    press_key(&mut rt, Key::Down);
    assert_eq!(focused_key(&rt).as_deref(), Some("view-mode-attention"));
    press_key(&mut rt, Key::Enter);
    assert_eq!(rt.state.workspace_view, WorkspaceViewMode::Attention);
    assert_eq!(rt.state.menu, None);
    assert_eq!(
        focused_key(&rt).as_deref(),
        Some("ws-view-menu"),
        "Enter selection returns focus to the trigger"
    );

    let mut rt = runtime(crate::state::test_state());
    rt.click("ws-view-menu");
    press_key(&mut rt, Key::Down);
    press_key(&mut rt, Key::Down);
    press_key(&mut rt, Key::Text(" ".into()));
    assert_eq!(rt.state.workspace_view, WorkspaceViewMode::Attention);
    assert_eq!(rt.state.menu, None);
    assert_eq!(focused_key(&rt).as_deref(), Some("ws-view-menu"));

    let mut rt = runtime(crate::state::test_state());
    rt.click("ws-view-menu");
    press_key(&mut rt, Key::Escape);
    assert_eq!(rt.state.menu, None);
    assert_eq!(
        focused_key(&rt).as_deref(),
        Some("ws-view-menu"),
        "Escape closes the menu and restores focus"
    );
}

#[test]
fn menus_close_on_tab_outside_press_and_window_blur() {
    let mut rt = runtime(crate::state::test_state());
    rt.hooks.on_key_capture = Some(crate::on_key_capture);
    rt.click("ws-view-menu");
    assert_eq!(rt.state.menu, Some(MenuKind::WorkspaceView));
    rt.key(KeyEvent { key: Key::Tab, mods: Mods::default() });
    rt.frame(0.0);
    assert_eq!(rt.state.menu, None, "Tab closes the menu like Go/Web");
    assert_eq!(focused_key(&rt).as_deref(), Some("ws-view-menu"));

    // A tab while no menu is open is not captured, so focus traversal keeps working.
    let mut tx = Tx::at(0.0);
    assert!(!crate::on_key_capture(
        &mut rt.state,
        &KeyEvent { key: Key::Tab, mods: Mods::default() },
        &mut tx
    ));

    let mut rt = runtime(crate::state::test_state());
    rt.click("ws-view-menu");
    let (x, y) = rt.find("composer-input").expect("a background control to click");
    rt.pointer_down(x, y);
    rt.pointer_up(x, y);
    rt.frame(0.0);
    assert_eq!(rt.state.menu, None, "an outside press dismisses the menu");
    assert_eq!(focused_key(&rt).as_deref(), Some("ws-view-menu"));

    let mut rt = runtime(crate::state::test_state());
    rt.hooks.on_focus = Some(crate::on_focus);
    rt.click("ws-view-menu");
    rt.window_focus(false);
    rt.frame(0.0);
    assert_eq!(rt.state.menu, None, "window blur closes the menu");
    assert_eq!(focused_key(&rt).as_deref(), Some("ws-view-menu"));
}

#[test]
fn workspace_and_thread_menus_take_initial_focus_and_restore_it_on_escape() {
    let mut rt = runtime(crate::state::test_state());
    rt.click("ws-node-menu-ws-cdx");
    assert_eq!(focused_key(&rt).as_deref(), Some("ws-menu-pin"));
    press_key(&mut rt, Key::Down);
    press_key(&mut rt, Key::Down);
    assert_eq!(focused_key(&rt).as_deref(), Some("ws-menu-terminal"));
    press_key(&mut rt, Key::Escape);
    assert_eq!(rt.state.menu, None);
    assert_eq!(focused_key(&rt).as_deref(), Some("ws-node-menu-ws-cdx"));

    let mut rt = runtime(crate::state::test_state());
    rt.click("thread-menu-th-rune-ui");
    assert_eq!(focused_key(&rt).as_deref(), Some("thread-menu-rename"));
    press_key(&mut rt, Key::Down);
    press_key(&mut rt, Key::Down);
    assert_eq!(focused_key(&rt).as_deref(), Some("thread-menu-fork"));
    press_key(&mut rt, Key::Escape);
    assert_eq!(rt.state.menu, None);
    assert_eq!(focused_key(&rt).as_deref(), Some("thread-menu-th-rune-ui"));
}

#[test]
fn context_menu_focus_returns_to_the_row_it_opened_from() {
    let mut rt = runtime(crate::state::test_state());
    rt.state.menu = Some(MenuKind::Workspace("ws-cdx".into()));
    rt.state.menu_point = Some((300.0, 260.0));
    rt.invalidate();
    rt.frame(0.0);
    assert!(rt.find("ws-menu-terminal").is_some());
    press_key(&mut rt, Key::Escape);
    assert_eq!(rt.state.menu, None);
    assert_eq!(rt.state.menu_point, None);
    assert_eq!(focused_key(&rt).as_deref(), Some("ws-node-ws-cdx"));
}


#[test]
fn pointer_drag_reorders_sibling_workspaces_and_clears_drop_markers() {
    use crate::state::WorkspaceDropState;
    use rune::Cursor;

    let mut state = state_with_synthetic_root();
    state.workspace_expanded.insert("/work/org".into(), true);
    let mut rt = runtime(state);

    let (bx, by) = rt.find("ws-node-ws-org-b").expect("row b");
    let (ax, ay) = rt.find("ws-node-ws-org-a").expect("row a");
    rt.pointer_down(bx, by);
    rt.pointer_move(bx, by - 20.0);
    rt.frame(1.0 / 60.0);
    assert!(rt.is_app_dragging(), "moving past the threshold starts the row drag");
    assert!(rt.state.drag.is_some());

    // Hover the upper half of the previous sibling: an allowed "before" insertion.
    let before_a = ay - 10.0;
    rt.pointer_move(ax, before_a);
    rt.frame(2.0 / 60.0);
    assert_eq!(
        rt.state.workspace_drop,
        Some(WorkspaceDropState {
            target: "/work/org/a".into(),
            after: false,
            allowed: true,
        })
    );
    assert!(rt.find("ws-drop-line-ws-org-a-before").is_some());
    assert!(rt.find("ws-drop-line-ws-org-a-after").is_none());

    // A different parent refuses the drop and shows the forbidden cursor.
    rt.pointer_move(ax, 388.0); // row `ws-other` (no shared parent with `/work/org/b`)
    rt.frame(3.0 / 60.0);
    assert_eq!(rt.state.workspace_drop.as_ref().map(|d| d.allowed), Some(false));
    assert_eq!(rt.cursor(), Cursor::NotAllowed);
    assert!(rt.find("ws-drop-line-ws-other-before").is_none());

    // Back on the legal target and drop: the optimistic reorder lands before the ack.
    rt.pointer_move(ax, before_a);
    rt.frame(4.0 / 60.0);
    rt.pointer_up(ax, before_a);
    rt.frame(5.0 / 60.0);
    assert!(!rt.is_app_dragging());
    assert!(rt.state.drag.is_none());
    assert!(rt.state.workspace_drop.is_none());
    assert!(
        rt.elements()
            .iter()
            .all(|e| e.exiting || e.key.as_deref().is_none_or(|k| !k.starts_with("ws-drop-line-"))),
        "no insertion line remains after the drop (the faded-out element is only an exit transition)"
    );
    assert!(rt.find("ws-drop-line-ws-org-a-before").is_none());
    let order: Vec<_> = rt
        .state
        .snapshot
        .workspaces
        .iter()
        .filter(|w| w.path.starts_with("/work/org/"))
        .map(|w| w.path.clone())
        .collect();
    assert_eq!(order, vec!["/work/org/b", "/work/org/a"]);
    assert!(rt.state.reorder_snapshot.is_some(), "the drop issued a reorder command");
    rt.state.pump();
    rt.invalidate();
    rt.frame(6.0 / 60.0);
    let order: Vec<_> = rt
        .state
        .snapshot
        .workspaces
        .iter()
        .filter(|w| w.path.starts_with("/work/org/"))
        .map(|w| w.path.clone())
        .collect();
    assert_eq!(order, vec!["/work/org/b", "/work/org/a"], "the ack keeps the new order");
}

#[test]
fn dragging_from_row_buttons_or_compact_layout_never_starts_a_workspace_drag() {
    let mut state = state_with_synthetic_root();
    state.workspace_expanded.insert("/work/org".into(), true);
    let mut rt = runtime(state);

    for key in ["ws-node-caret-ws-org-b", "ws-node-menu-ws-org-b", "ws-node-new-ws-org-b"] {
        let (x, y) = rt.find(key).unwrap_or_else(|| panic!("{key} renders"));
        rt.pointer_down(x, y);
        rt.pointer_move(x, y - 24.0);
        rt.frame(1.0 / 60.0);
        assert!(!rt.is_app_dragging(), "dragging from {key} must not drag the workspace row");
        assert!(rt.state.drag.is_none());
        rt.pointer_up(x, y - 24.0);
        rt.frame(2.0 / 60.0);
        rt.state.dismiss_menu();
        rt.invalidate();
        rt.frame(3.0 / 60.0);
    }

    // The compact sidebar row keeps its inline actions visible and disables dragging.
    let mut state = state_with_synthetic_root();
    state.workspace_expanded.insert("/work/org".into(), true);
    state.sidebar_width = 220.0;
    let mut rt = runtime(state);
    let (bx, by) = rt.find("ws-node-ws-org-b").expect("compact row renders");
    rt.pointer_down(bx, by);
    rt.pointer_move(bx, by - 20.0);
    rt.frame(1.0 / 60.0);
    assert!(!rt.is_app_dragging(), "compact rows do not drag");
    assert!(rt.state.drag.is_none());
    rt.pointer_up(bx, by - 20.0);
    rt.frame(2.0 / 60.0);
}

#[test]
fn menus_clamp_to_the_window_margin_and_flip_near_edges() {
    // A context menu opened at the very bottom-right corner flips above and to the left of the
    // pointer and still keeps an 8 pt inset from the window edges.
    let mut rt = runtime(crate::state::test_state());
    rt.set_viewport((1280.0, 800.0), 1.0);
    rt.state.menu = Some(MenuKind::Workspace("ws-cdx".into()));
    rt.state.menu_point = Some((1272.0, 792.0));
    rt.invalidate();
    rt.frame(0.0);
    rt.settle_all();
    rt.frame(0.0);
    let menu = element_rect(&mut rt, "workspace-menu-ws-cdx-menu").expect("context menu renders");
    assert!(menu[0] >= 8.0 - 0.5, "left inset: {menu:?}");
    assert!(menu[0] + menu[2] <= 1272.0 + 0.5, "flips left of the pointer: {menu:?}");
    assert!(menu[1] + menu[3] <= 792.0 + 0.5, "flips above the pointer: {menu:?}");
    assert!(menu[1] >= 8.0 - 0.5, "top inset: {menu:?}");
    assert!(menu[0] + menu[2] <= 1280.0 - 8.0 + 0.5, "right inset: {menu:?}");
    assert!(menu[1] + menu[3] <= 800.0 - 8.0 + 0.5, "bottom inset: {menu:?}");

    // A thread menu anchored at a trigger near the bottom edge flips above the trigger, stays
    // right-aligned with it, and never leaves the 8 pt window inset.
    let state = crate::state::test_state();
    let id = state.snapshot.threads[0].id.clone();
    let mut rt = runtime(state);
    rt.set_viewport((1280.0, 800.0), 1.0);
    rt.frame(0.0);
    let trigger = element_rect(&mut rt, &format!("thread-menu-{id}")).expect("trigger renders");
    let height = trigger[1] + trigger[3] + 8.0;
    rt.set_viewport((1280.0, height), 1.0);
    rt.state.menu = Some(MenuKind::Thread(id.clone()));
    rt.invalidate();
    rt.frame(0.0);
    rt.settle_all();
    rt.frame(0.0);
    let menu = element_rect(&mut rt, &format!("thread-actions-{}-menu", id.0))
        .expect("thread menu renders");
    assert!(menu[1] + menu[3] <= trigger[1] - 4.0 + 0.5, "flips above the trigger: {menu:?}");
    assert!(
        (menu[0] + menu[2] - (trigger[0] + trigger[2])).abs() < 0.5,
        "right-aligned with the trigger: {menu:?} vs {trigger:?}"
    );
    assert!(menu[0] >= 8.0 - 0.5 && menu[1] >= 8.0 - 0.5, "respects the window margin: {menu:?}");
    assert!(menu[1] + menu[3] <= height - 8.0 + 0.5, "bottom inset: {menu:?}");
}

#[test]
fn attention_view_hides_the_read_group_at_zero_and_shows_the_empty_state() {
    use crate::workspace_tree::WorkspaceViewMode;

    let mut state = crate::state::test_state();
    // Pick an idle thread so it lands in the read group rather than a higher-priority one.
    let read_id = state
        .snapshot
        .threads
        .iter()
        .find(|thread| !thread.unread && !thread.status.is_active())
        .expect("fixture has an idle thread")
        .id
        .clone();
    state.attention_read_queue = vec![read_id.clone()];
    state.attention_read_limit = 3;
    state.set_workspace_view(WorkspaceViewMode::Attention);
    let mut rt = runtime(state);
    assert!(rt.find("attention-group-Read").is_some(), "the read group shows at the default cap");

    rt.state.attention_read_limit = 0;
    rt.state.attention_read_queue.clear();
    rt.invalidate();
    rt.frame(0.0);
    assert!(
        rt.find("attention-group-Read").is_none(),
        "a zero read cap hides the entire read group"
    );

    let mut rt = runtime(State::new_mock(MockCore::empty(), Scene::Main));
    rt.state.set_workspace_view(WorkspaceViewMode::Attention);
    rt.invalidate();
    rt.frame(0.0);
    assert!(rt
        .elements()
        .iter()
        .any(|element| element.text.as_deref() == Some("现在没有需要关注的会话")));
}

#[test]
fn compact_workspace_rows_keep_actions_visible_and_hide_the_count() {
    fn count_opacity(rt: &mut Runtime<State>, row: [f32; 4], label: &str) -> Option<f32> {
        rt.settle_all();
        rt.frame(0.0);
        rt.elements()
            .into_iter()
            .find(|e| {
                e.text.as_deref() == Some(label)
                    && e.rect[0] >= row[0] - 0.5
                    && e.rect[0] + e.rect[2] <= row[0] + row[2] + 0.5
                    && e.rect[1] >= row[1] - 0.5
                    && e.rect[1] + e.rect[3] <= row[1] + row[3] + 0.5
            })
            .map(|e| e.opacity)
    }

    // Wide sidebar: the count is visible at rest, the inline actions wait for hover.
    let mut rt = runtime(crate::state::test_state());
    rt.set_viewport((1280.0, 800.0), 1.0);
    let row = element_rect(&mut rt, "ws-node-ws-cdx").expect("workspace row");
    assert_eq!(count_opacity(&mut rt, row, "3"), Some(1.0), "the count is visible at rest");
    let menu = rt
        .elements()
        .into_iter()
        .find(|e| e.key.as_deref() == Some("ws-node-menu-ws-cdx"))
        .expect("row menu button");
    assert!(menu.opacity < 0.01, "the actions are hidden until hover: {}", menu.opacity);

    // Hovering swaps the count out for the actions.
    let (cx, cy) = (row[0] + 40.0, row[1] + row[3] * 0.5);
    rt.pointer_move(cx, cy);
    rt.settle_all();
    rt.frame(0.0);
    let menu = rt
        .elements()
        .into_iter()
        .find(|e| e.key.as_deref() == Some("ws-node-menu-ws-cdx"))
        .expect("row menu button");
    assert!(menu.opacity > 0.99, "hover reveals the actions: {}", menu.opacity);
    assert_eq!(count_opacity(&mut rt, row, "3"), Some(0.0), "hover hides the count");
    rt.pointer_move(1000.0, 600.0);
    rt.settle_all();
    rt.frame(0.0);

    // Compact sidebar: no count at all and the actions stay visible.
    let mut state = crate::state::test_state();
    state.sidebar_width = 220.0;
    let mut rt = runtime(state);
    let row = element_rect(&mut rt, "ws-node-ws-cdx").expect("compact workspace row");
    assert!(count_opacity(&mut rt, row, "3").is_none(), "compact rows hide the count");
    let menu = rt
        .elements()
        .into_iter()
        .find(|e| e.key.as_deref() == Some("ws-node-menu-ws-cdx"))
        .expect("compact row menu button");
    assert!(menu.opacity > 0.99, "compact rows keep the actions visible: {}", menu.opacity);
    assert!(rt.find("ws-node-new-ws-cdx").is_some());
}

#[test]
fn dark_and_light_sidebar_surfaces_use_theme_tokens_for_states() {
    let mut menu_fills = Vec::new();
    for dark in [true, false] {
        let tokens = crate::theme::tokens(dark);

        let mut state = crate::state::test_state();
        state.theme_override = Some(dark);
        let mut rt = runtime(state);
        assert_eq!(
            element_fill(&mut rt, "ws-node-ws-cdx"),
            Some(tokens.bg_sidebar),
            "idle workspace row (dark={dark})"
        );
        assert_eq!(
            element_fill(&mut rt, "thread-th-rune-ui"),
            Some(tokens.layer_2),
            "active thread row (dark={dark})"
        );
        let active = rt
            .elements()
            .into_iter()
            .find(|e| e.key.as_deref() == Some("thread-th-rune-ui"))
            .expect("active thread row");
        assert_eq!(
            active.border_color,
            Some(tokens.border_2),
            "active thread row border (dark={dark})"
        );

        // Missing workspace: the name is muted and the empty label uses the weak text token.
        let mut state = crate::state::test_state();
        state.theme_override = Some(dark);
        state.snapshot.workspaces.iter_mut().find(|w| w.id.0 == "ws-notes").unwrap().exists = false;
        state.snapshot.threads.retain(|t| t.id.0 != "th-rune-notes");
        let mut rt = runtime(state);
        rt.click("ws-node-ws-notes");
        rt.settle_all();
        rt.frame(0.0);
        let elements = rt.elements();
        assert!(elements.iter().any(|e| e.text.as_deref() == Some("目录不存在")));
        let name = elements
            .iter()
            .find(|e| e.text.as_deref() == Some("notes"))
            .expect("missing workspace name");
        assert_eq!(name.text_color, Some(tokens.text_4), "missing name colour (dark={dark})");

        // Open menu surfaces pick up the themed raised surface instead of a fixed colour.
        let mut state = crate::state::test_state();
        state.theme_override = Some(dark);
        let mut rt = runtime(state);
        rt.click("ws-view-menu");
        rt.settle_all();
        rt.frame(0.0);
        let menu = rt
            .elements()
            .into_iter()
            .find(|e| e.key.as_deref() == Some("view-menu-menu"))
            .expect("view menu surface");
        let fill = menu.effective_fill.expect("menu has a resolved surface fill");
        menu_fills.push(fill);
    }
    assert_ne!(menu_fills[0], menu_fills[1], "dark and light menus use different surface tokens");
}

#[test]
fn unread_threads_show_the_accent_dot_and_running_threads_a_status_marker() {
    let mut rt = runtime(crate::state::test_state());
    let tokens = crate::theme::tokens(true);
    let row = element_rect(&mut rt, "thread-th-dsh-visual").expect("unread thread row");
    let dot = rt.elements().into_iter().find(|e| {
        e.fill == tokens.accent
            && e.rect[2] >= 4.0
            && e.rect[2] <= 8.0
            && e.rect[1] >= row[1] - 0.5
            && e.rect[1] + e.rect[3] <= row[1] + row[3] + 0.5
    });
    assert!(dot.is_some(), "an unread non-current row shows the 6 px accent dot");
    assert!(
        rt.find("thread-status-th-rune-ui").is_some(),
        "the running row shows the spinner marker"
    );
    // The idle, read row carries no accent dot.
    let idle_row = element_rect(&mut rt, "thread-th-workspace-loss").expect("idle thread row");
    let idle_dot = rt.elements().into_iter().any(|e| {
        e.fill == tokens.accent
            && e.rect[2] >= 4.0
            && e.rect[2] <= 8.0
            && e.rect[1] >= idle_row[1] - 0.5
            && e.rect[1] + e.rect[3] <= idle_row[1] + idle_row[3] + 0.5
    });
    assert!(!idle_dot, "a read row shows no status dot");
}

#[test]
fn truncated_workspace_counts_show_the_ratio_and_the_explaining_tooltip() {
    use cdx_contract::{ThreadId, ThreadStatus, ThreadSummary};

    let mut state = crate::state::test_state();
    for index in 0..4 {
        state.snapshot.threads.push(ThreadSummary {
            id: ThreadId::new(format!("th-extra-{index}")),
            workspace_id: cdx_contract::WorkspaceId::new("ws-cdx"),
            title: format!("额外会话 {index}"),
            status: ThreadStatus::Idle,
            updated_at: "刚刚".into(),
            unread: false,
            branch: None,
            activity_at_ms: 100 + index,
        });
    }
    state.session_limit = crate::workspace_tree::SessionLimit::new(true, 5);
    let mut rt = runtime(state);
    let row = element_rect(&mut rt, "ws-node-ws-cdx").expect("workspace row");
    let ratio = rt
        .elements()
        .into_iter()
        .find(|e| {
            e.text.as_deref() == Some("5/7")
                && e.rect[1] >= row[1] - 0.5
                && e.rect[1] + e.rect[3] <= row[1] + row[3] + 0.5
        })
        .expect("truncated count shows shown/candidate");
    assert_eq!(
        ratio.help.as_deref(),
        Some("当前显示 5 条，共 7 条；关闭每个工作区会话上限可查看其余会话")
    );
}
