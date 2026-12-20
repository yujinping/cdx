//! The application shell: toolbar | sidebar (or rail) | main column | inspector, plus dialog and
//! toast overlays and the responsive breakpoints.

use rune::{Cursor, Cx, Drag, El, Phase, col, el, row};
use rune_kit::{Button, ButtonVariant, ControlSize, Dialog, TextInput, Toast, ToastRegion, glyphs, root};

use super::widgets::{hline, vline};
use super::{composer, inspector, sidebar, sidebar_menu, timeline, toolbar, topbar};
use crate::state::{DialogKind, State};
use crate::theme;

/// Window narrower than this drops the full sidebar for the icon rail (48px toolbar included).
pub const WIDE: f32 = 1128.0;
/// Window narrower than this drops the inspector column (48px toolbar included).
pub const MEDIUM: f32 = 868.0;

/// Default and allowed widths for the two resizable drawers.
pub const SIDEBAR_DEFAULT: f32 = 264.0;
pub const SIDEBAR_MIN: f32 = 200.0;
pub const SIDEBAR_MAX: f32 = 360.0;
pub const INSPECTOR_DEFAULT: f32 = 304.0;
pub const INSPECTOR_MIN: f32 = 240.0;
pub const INSPECTOR_MAX: f32 = 420.0;
/// The main column never shrinks below this while both drawers are open.
const MAIN_MIN: f32 = 320.0;
/// Hit area of a drawer resizer (the visible hairline is the 1px child).
const RESIZER_W: f32 = 6.0;

pub fn build(s: &State, cx: &mut Cx<State>) -> El {
    let dark = s.theme_override.unwrap_or_else(|| cx.system_dark());
    let k = theme::kit(dark);
    let t = theme::tokens(dark);
    let w = cx.window_width();

    let mut layer: Vec<El> = Vec::new();

    let full_sidebar = s.sidebar_open && w >= WIDE;
    let inspector_visible = s.inspector_open && w >= MEDIUM;

    // Clamp the rendered drawer widths so the main column keeps at least MAIN_MIN: shrink the
    // inspector first, then the sidebar (stored widths are untouched).
    let mut sidebar_w = s.sidebar_width.clamp(SIDEBAR_MIN, SIDEBAR_MAX);
    let mut inspector_w = s.inspector_width.clamp(INSPECTOR_MIN, INSPECTOR_MAX);
    if full_sidebar && inspector_visible {
        let fixed = toolbar::WIDTH + 1.0 + RESIZER_W + RESIZER_W;
        let budget = w - fixed - MAIN_MIN;
        let mut over = sidebar_w + inspector_w - budget;
        if over > 0.0 {
            let cut = over.min((inspector_w - INSPECTOR_MIN).max(0.0));
            inspector_w -= cut;
            over -= cut;
            if over > 0.0 {
                sidebar_w = (sidebar_w - over).max(SIDEBAR_MIN);
            }
        }
    }

    let main = rune::col()
        .key("main")
        .grow(1.0)
        .min_w(0.0)
        .h_full()
        .fill(t.bg_base)
        .child(topbar::build(s, k, t, w))
        .child(hline(t))
        .child(timeline::build(s, k, t))
        .child(composer::build(s, k, t, &mut layer));

    let mut body = row()
        .key("app")
        .w_full()
        .h_full()
        .fill(t.bg_base)
        .child(toolbar::build(s, k, t, w))
        .child(toolbar_divider(&t));

    if s.sidebar_open {
        if full_sidebar {
            body = body.child(sidebar::build(s, k, t, sidebar_w, &mut layer)).child(sidebar_resizer(t));
        } else {
            body = body.child(sidebar::rail(s, k, t)).child(vline(&t));
        }
    }
    body = body.child(main);

    if inspector_visible {
        body = body.child(inspector_resizer(t)).child(inspector::build(s, k, t, inspector_w, &mut layer));
    }

    add_workspace_dialog(s, k, &mut layer);
    sidebar_menu::rename_dialog(s, k, &mut layer);
    sidebar_menu::confirm_dialog(s, k, &mut layer);

    if let Some(msg) = &s.toast {
        let toast = Toast::new("app-toast", msg.clone()).build(k);
        layer.push(
            ToastRegion::new()
                .toast(toast)
                .pin(None, None, Some(20.0), Some(96.0))
                .build(k),
        );
    }

    root(body, layer)
}

/// Divider to the right of the icon toolbar: starts at the first toolbar icon (below the 40px
/// titlebar safety area) instead of running up into the traffic lights.
fn toolbar_divider(t: &crate::theme::Tokens) -> El {
    col()
        .w(1.0)
        .h_full()
        .child(
            el()
                .key("toolbar-divider-cap")
                .w(1.0)
                .h(toolbar::TITLEBAR_H)
                .fill(t.bg_sidebar),
        )
        .child(el().key("toolbar-divider").w(1.0).grow(1.0).fill(t.border_1))
}

/// 6px hit area with a centred 1px hairline; the drawer width follows the pointer.
fn resizer(
    key: &'static str,
    label: &'static str,
    t: &crate::theme::Tokens,
    on_drag: impl Fn(&mut State, &mut Drag) + 'static,
    on_double: impl Fn(&mut State) + 'static,
) -> El {
    col()
        .key(key)
        .role("separator")
        .label(label)
        .w(RESIZER_W)
        .h_full()
        .items_center()
        .cursor(Cursor::ResizeEw)
        .hover(t.hover)
        .press(t.active)
        .on_drag(move |s: &mut State, d: &mut Drag, _| on_drag(s, d))
        .on_double_press(move |s: &mut State| on_double(s))
        .child(el().w(1.0).h_full().fill(t.border_1))
}

fn sidebar_resizer(t: &crate::theme::Tokens) -> El {
    resizer(
        "sidebar-resizer",
        "调整左栏宽度",
        t,
        |s, d| match d.phase {
            Phase::Down => d.data = s.sidebar_width,
            Phase::Move | Phase::Up => {
                s.sidebar_width = (d.data + d.dx).clamp(SIDEBAR_MIN, SIDEBAR_MAX);
            }
        },
        |s| s.sidebar_width = SIDEBAR_DEFAULT,
    )
}

fn inspector_resizer(t: &crate::theme::Tokens) -> El {
    resizer(
        "inspector-resizer",
        "调整右栏宽度",
        t,
        |s, d| match d.phase {
            Phase::Down => d.data = s.inspector_width,
            Phase::Move | Phase::Up => {
                s.inspector_width = (d.data - d.dx).clamp(INSPECTOR_MIN, INSPECTOR_MAX);
            }
        },
        |s| s.inspector_width = INSPECTOR_DEFAULT,
    )
}

fn add_workspace_dialog(s: &State, k: &rune_kit::Kit, layer: &mut Vec<El>) {
    let t = theme::tokens(k.dark);
    let open = s.dialog == Some(DialogKind::AddWorkspace);
    let footer = row()
        .w_full()
        .justify_end()
        .gap(8.0)
        .child(
            Button::new("取消")
                .variant(ButtonVariant::Ghost)
                .control_size(ControlSize::Regular)
                .on_press(|s: &mut State| s.dialog = None)
                .build(k)
                .key("dialog-cancel"),
        )
        .child(
            Button::new("添加")
                .variant(ButtonVariant::Contrast)
                .control_size(ControlSize::Regular)
                .on_press(|s: &mut State| s.confirm_add_workspace())
                .build(k)
                .key("dialog-confirm"),
        );
    let field = TextInput::new(&s.dialog_input)
        .placeholder("/Users/you/workspace/project")
        .leading_icon(&glyphs::FOLDER)
        .width(None)
        .height(34.0)
        .on_edit(|s: &mut State| &mut s.dialog_input)
        .on_submit(|s: &mut State, _| s.confirm_add_workspace())
        .build(k)
        .key("dialog-path");
    Dialog::new("add-workspace", "添加工作区")
        .description("输入本机目录的绝对路径，CDX 会在其中创建会话。")
        .open(open)
        .width(460.0)
        .on_close(|s: &mut State| s.dialog = None)
        .child(field)
        .child(
            rune::col()
                .w_full()
                .pt(8.0)
                .child(
                    rune::text("目录必须已存在；不会上传任何内容。")
                        .font(k.ty.small)
                        .color(t.text_4),
                ),
        )
        .footer(footer)
        .build(k, layer);
}
