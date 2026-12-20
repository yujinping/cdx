//! Left vertical toolbar: session / inspector navigation, search, add-workspace, theme and
//! inspector toggles, plus the drag region for the window titlebar area.

use rune::{El, col, el};
use rune_kit::{Kit, glyphs};

use super::shell::MEDIUM;
use super::widgets::{DIFF, GRID, LAYERS, MOON, SUN, hline, toolbar_button};
use crate::theme::Tokens;
use crate::{InspectorTab, State};

pub const WIDTH: f32 = 48.0;
pub const TITLEBAR_H: f32 = 40.0;
const NARROW_TOAST: &str = "窗口太窄，请拉宽后打开检查器";

pub fn build(s: &State, k: &Kit, t: &Tokens, w: f32) -> El {
    let _ = k;
    let narrow = w < MEDIUM;
    let inspector_visible = s.inspector_open && !narrow;
    let sessions_selected = !inspector_visible;
    let tab_selected = |tab: InspectorTab| inspector_visible && s.inspector_tab == tab;

    let group = col()
        .w_full()
        .items_center()
        .gap(4.0)
        .child(toolbar_button("toolbar-sessions", &LAYERS, "会话", sessions_selected, t, |s: &mut State| {
            s.set_inspector_open(false);
        }))
        .child(toolbar_button("toolbar-search", &glyphs::SEARCH, "搜索会话", false, t, |s: &mut State| {
            s.set_sidebar_open(true);
            s.search.focused = true;
        }))
        .child(toolbar_button(
            "toolbar-changes",
            &DIFF,
            "更改",
            tab_selected(InspectorTab::Changes),
            t,
            select_tab(narrow, InspectorTab::Changes),
        ))
        .child(toolbar_button(
            "toolbar-files",
            &glyphs::FILE_CODE,
            "文件",
            tab_selected(InspectorTab::Files),
            t,
            select_tab(narrow, InspectorTab::Files),
        ))
        .child(toolbar_button(
            "toolbar-overview",
            &GRID,
            "概览",
            tab_selected(InspectorTab::Overview),
            t,
            select_tab(narrow, InspectorTab::Overview),
        ))
        .child(toolbar_button(
            "toolbar-add-workspace",
            &glyphs::PLUS,
            "添加工作区",
            false,
            t,
            |s: &mut State| s.dialog = Some(crate::DialogKind::AddWorkspace),
        ));

    let bottom = col()
        .w_full()
        .items_center()
        .gap(4.0)
        .child(toolbar_button(
            "toolbar-theme",
            if t.dark { &SUN } else { &MOON },
            "切换深浅主题",
            false,
            t,
            {
                // Flip the theme actually on screen (`t` already resolved system vs override),
                // so the first click works even when the system appearance is dark.
                let dark = t.dark;
                move |s: &mut State| s.theme_override = Some(!dark)
            },
        ));

    col()
        .key("toolbar")
        .w(WIDTH)
        .h_full()
        .fill(t.bg_sidebar)
        .items_center()
        .child(el().key("toolbar-titlebar-drag").w_full().h(TITLEBAR_H).window_drag())
        .child(group)
        .child(el().grow(1.0))
        .child(hline(t).key("toolbar-footer-line"))
        .child(el().h(4.0))
        .child(bottom)
        .child(el().h(4.0))
}

/// Toolbar tabs open the matching inspector tab; below [`MEDIUM`] the inspector is hidden, so
/// the press reports why nothing happened instead of silently doing nothing.
fn select_tab(narrow: bool, tab: InspectorTab) -> impl Fn(&mut State) + 'static {
    move |s: &mut State| {
        if narrow {
            s.toast = Some(NARROW_TOAST.to_owned());
        } else {
            s.set_inspector_tab(tab);
            s.set_inspector_open(true);
        }
    }
}
