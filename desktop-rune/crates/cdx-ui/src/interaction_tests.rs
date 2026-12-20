//! Headless `Runtime` interaction tests: pointer clicks, keys, responsive breakpoints and the
//! mock-core round trip. These run on the CPU runtime (no GPU needed).

use cdx_contract::{Item, TurnStatus};
use cdx_core::mock::MockCore;
use rune::{Env, Key, KeyEvent, Mods, Runtime, TextEdit, Tx};

use crate::state::{DialogKind, InspectorTab, MenuKind, Scene, State};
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
fn workspace_new_thread_action_selects_and_expands_its_workspace() {
    let mut rt = runtime(crate::state::test_state());
    assert!(!rt.state.is_workspace_expanded("~/notes"));
    rt.click("ws-node-new-ws-notes");
    assert_eq!(rt.state.active_ws.as_ref().map(|id| id.0.as_str()), Some("ws-notes"));
    assert!(rt.state.is_workspace_expanded("~/notes"));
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
