//! The three-pane application shell: sidebar | main column | inspector, plus dialog and toast
//! overlays and the responsive breakpoints.

use rune::{Cx, El, row};
use rune_kit::{Button, ButtonVariant, ControlSize, Dialog, TextInput, Toast, ToastRegion, glyphs, root};

use super::widgets::{hline, vline};
use super::{composer, inspector, sidebar, timeline, topbar};
use crate::state::{DialogKind, State};
use crate::theme;

/// Window narrower than this drops the full sidebar for the icon rail.
pub const WIDE: f32 = 1080.0;
/// Window narrower than this drops the inspector column.
pub const MEDIUM: f32 = 820.0;

pub fn build(s: &State, cx: &mut Cx<State>) -> El {
    let dark = s.theme_override.unwrap_or_else(|| cx.system_dark());
    let k = theme::kit(dark);
    let t = theme::tokens(dark);
    let w = cx.window_width();

    let mut layer: Vec<El> = Vec::new();

    let left = if w >= WIDE {
        sidebar::build(s, k, t)
    } else {
        sidebar::rail(s, k, t)
    };

    let main = rune::col()
        .key("main")
        .grow(1.0)
        .min_w(0.0)
        .h_full()
        .fill(t.bg_base)
        .child(topbar::build(s, k, t))
        .child(hline(t))
        .child(timeline::build(s, k, t))
        .child(composer::build(s, k, t, &mut layer));

    let mut body = row()
        .key("app")
        .w_full()
        .h_full()
        .fill(t.bg_base)
        .child(left)
        .child(vline(&t))
        .child(main);

    if s.inspector_open && w >= MEDIUM {
        body = body.child(vline(t)).child(inspector::build(s, k, t));
    }

    add_workspace_dialog(s, k, &mut layer);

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
