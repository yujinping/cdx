//! Bottom composer: auto-growing text area, permission / model chips, send button.

use cdx_contract::PermissionMode;
use rune::{El, col, el, row, text};
use rune_kit::{Kit, Menu, MenuItem, TextArea, glyphs};

use super::widgets::{BRANCH, SEND};
use crate::theme::{Radii, Tokens};
use crate::{MenuKind, State};

const MAX_W: f32 = 760.0;

const MODELS: [&str; 3] = ["gpt-5-codex", "gpt-5", "o4-mini"];

pub fn build(s: &State, k: &Kit, t: &Tokens, layer: &mut Vec<El>) -> El {
    let permission_trigger = chip_button("permission-chip", &glyphs::LOCK, s.permission.short_label(), t, k)
        .help("切换本会话的权限模式")
        .on_press(|s: &mut State| {
            s.menu = if s.menu == Some(MenuKind::Permission) { None } else { Some(MenuKind::Permission) };
        });

    let permission_menu = Menu::new("permission-menu")
        .trigger(permission_trigger)
        .modal(false)
        .open(s.menu == Some(MenuKind::Permission))
        .min_width(200.0)
        .item(
            MenuItem::new("仅可查看")
                .key("perm-readonly")
                .description("只读，任何写入都要批准")
                .checked(s.permission == PermissionMode::ReadOnly)
                .on_select(|s: &mut State| s.set_permission(PermissionMode::ReadOnly)),
        )
        .item(
            MenuItem::new("工作区内修改")
                .key("perm-workspace")
                .description("当前目录内自动允许，越界需批准")
                .checked(s.permission == PermissionMode::WorkspaceWrite)
                .on_select(|s: &mut State| s.set_permission(PermissionMode::WorkspaceWrite)),
        )
        .item(
            MenuItem::new("完全权限")
                .key("perm-full")
                .description("命令与网络都不再询问")
                .checked(s.permission == PermissionMode::FullAccess)
                .on_select(|s: &mut State| s.set_permission(PermissionMode::FullAccess)),
        )
        .on_close(|s: &mut State| {
            if s.menu == Some(MenuKind::Permission) {
                s.menu = None;
            }
        })
        .build(k, layer);

    let model_trigger = chip_button("model-chip", &BRANCH, s.model.clone(), t, k)
        .help("切换模型")
        .on_press(|s: &mut State| {
            s.menu = if s.menu == Some(MenuKind::Model) { None } else { Some(MenuKind::Model) };
        });

    let mut model_menu = Menu::new("model-menu")
        .trigger(model_trigger)
        .modal(false)
        .open(s.menu == Some(MenuKind::Model))
        .min_width(180.0);
    for m in MODELS {
        model_menu = model_menu.item(
            MenuItem::new(m)
                .key(format!("model-{m}"))
                .checked(s.model == m)
                .on_select(move |s: &mut State| s.set_model(m)),
        );
    }
    let model_menu = model_menu
        .on_close(|s: &mut State| {
            if s.menu == Some(MenuKind::Model) {
                s.menu = None;
            }
        })
        .build(k, layer);

    let can_send = !s.composer.text.trim().is_empty() && s.active_thread.is_some();

    let mut send = el()
        .key("composer-send")
        .role("button")
        .label("发送")
        .focusable(can_send)
        .size(30.0, 30.0)
        .radius(Radii::PILL)
        .center()
        .fill(if can_send { t.primary_fill } else { t.layer_3 })
        .hover(if can_send { t.primary_fill.alpha(0.9) } else { t.layer_3 })
        .child(rune::icon(&SEND, 15.0).color(if can_send { t.primary_fg } else { t.text_4 }));
    if can_send {
        send = send.on_press(|s: &mut State| {
            if s.send_composer() {
                s.scene = crate::Scene::Main;
            }
        });
    }

    let card = col()
        .key("composer")
        .w_full()
        .radius(Radii::PANEL)
        .fill(t.layer_1)
        .border(1.0, t.border_2)
        .px(14.0)
        .pt(8.0)
        .pb(10.0)
        .gap(4.0)
        .child(
            TextArea::new(&s.composer)
                .placeholder("给 CDX 发消息…")
                .plain()
                .auto_grow(1, 8)
                .width(None)
                .on_edit(|s: &mut State| &mut s.composer)
                .on_submit(|s: &mut State, _| {
                    if s.send_composer() {
                        s.scene = crate::Scene::Main;
                    }
                })
                .build(k)
                .key("composer-input"),
        )
        .child(
            row()
                .key("composer-tools")
                .w_full()
                .gap(6.0)
                .center_y()
                .child(permission_menu)
                .child(model_menu)
                .child(el().grow(1.0))
                .child(
                    text("⌘↵ 发送")
                        .font(k.ty.small)
                        .color(t.text_4)
                        .help("回车发送，Shift+回车换行"),
                )
                .child(send),
        );

    col()
        .w_full()
        .px(24.0)
        .pt(6.0)
        .pb(16.0)
        .items_center()
        .child(col().w_full().max_w(MAX_W).child(card))
}

fn chip_button(key: &str, icon: &'static rune::Icon, label: impl Into<String>, t: &Tokens, k: &Kit) -> El {
    let label: String = label.into();
    row()
        .key(key)
        .h(26.0)
        .px(9.0)
        .gap(5.0)
        .center_y()
        .radius(Radii::PILL)
        .fill(t.layer_2)
        .hover(t.hover)
        .press(t.active)
        .focusable(true)
        .role("button")
        .label(label.clone())
        .child(rune::icon(icon, 12.0).color(t.text_3))
        .child(text(label).font(k.ty.small_medium).color(t.text_2))
}
