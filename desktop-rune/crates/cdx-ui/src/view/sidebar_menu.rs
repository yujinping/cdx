//! Sidebar view/workspace/thread menus, inspector menu, and the unified action dialogs.

use cdx_contract::{ThreadId, WorkspaceId};
use rune::{El, Key, KeyEvent, Tx, row};
use rune_kit::{
    Button, ButtonVariant, ControlSize, Dialog, Kit, Menu, MenuEntry, MenuItem, TextInput,
};

use super::widgets::{DOTS, icon_button};
use crate::state::{ConfirmAction, DialogKind, MenuKind, State};
use crate::theme::Tokens;
use crate::workspace_tree::{SessionLimit, WorkspaceSort, WorkspaceViewMode};

fn compact_menu_button(
    key: String,
    label: &str,
    t: &Tokens,
    on_press: impl Fn(&mut State) + 'static,
) -> El {
    rune::el()
        .key(key)
        .role("button")
        .label(label.to_owned())
        .focusable(true)
        .size(22.0, 22.0)
        .radius(6.0)
        .center()
        .hover(t.hover)
        .press(t.active)
        .on_press(on_press)
        .child(rune::icon(&DOTS, 14.0).color(t.text_3))
}

pub fn view_menu(s: &State, k: &Kit, t: &Tokens, layer: &mut Vec<El>) -> El {
    let trigger = icon_button(
        "ws-view-menu",
        &DOTS,
        "视图选项",
        t,
        |s: &mut State| {
            if s.menu == Some(MenuKind::WorkspaceView) {
                s.menu = None;
            } else {
                s.menu = Some(MenuKind::WorkspaceView);
            }
            s.limit_submenu_open = false;
        },
    );
    if s.menu != Some(MenuKind::WorkspaceView) {
        return trigger;
    }

    let limit_entries = SessionLimit::COUNTS
        .into_iter()
        .map(|count| {
            MenuEntry::item(
                MenuItem::new(format!("{count} 条"))
                    .key(format!("limit-{count}"))
                    .radio(s.session_limit.enabled && s.session_limit.count == count)
                    .on_select(move |s: &mut State| {
                        s.set_session_limit(SessionLimit::new(true, count));
                    }),
            )
        })
        .chain(std::iter::once(MenuEntry::Separator))
        .chain(std::iter::once(MenuEntry::item(
            MenuItem::new("关闭上限")
                .key("limit-off")
                .on_select(|s: &mut State| {
                    s.set_session_limit(SessionLimit::new(false, s.session_limit.count));
                }),
        )))
        .collect();

    let limit = MenuItem::new("每个工作区会话上限")
        .key("view-limit")
        .badge(s.session_limit.label())
        .submenu(limit_entries, s.limit_submenu_open)
        .on_submenu(|s: &mut State, open| s.limit_submenu_open = open);

    let mode_item = |label: &str, key: &str, mode: WorkspaceViewMode| {
        MenuItem::new(label)
            .key(key)
            .radio(s.workspace_view == mode)
            .on_select(move |s: &mut State| s.set_workspace_view(mode))
    };
    let sort_item = |label: &str, key: &str, sort: WorkspaceSort| {
        MenuItem::new(label)
            .key(key)
            .radio(s.workspace_sort == sort)
            .on_select(move |s: &mut State| s.set_workspace_sort(sort))
    };

    Menu::new("view-menu")
        .trigger(trigger)
        .modal(false)
        .open(s.menu == Some(MenuKind::WorkspaceView))
        .min_width(236.0)
        .group_label("显示方式")
        .item(mode_item("按工作区", "view-mode-workspace", WorkspaceViewMode::Workspace))
        .item(mode_item("按工作区树", "view-mode-tree", WorkspaceViewMode::Tree))
        .item(mode_item("关注", "view-mode-attention", WorkspaceViewMode::Attention))
        .separator()
        .item(limit)
        .separator()
        .group_label("排序方式")
        .item(sort_item("最近更新", "view-sort-updated", WorkspaceSort::Updated))
        .item(sort_item("按名称", "view-sort-name", WorkspaceSort::Name))
        .separator()
        .item(
            MenuItem::new("刷新会话")
                .key("view-refresh")
                .on_select(|s: &mut State| s.refresh_threads()),
        )
        .on_close(|s: &mut State| {
            if s.menu == Some(MenuKind::WorkspaceView) {
                s.menu = None;
            }
            s.limit_submenu_open = false;
        })
        .build(k, layer)
}

pub fn workspace_menu(
    s: &State,
    k: &Kit,
    t: &Tokens,
    id: WorkspaceId,
    pinned: bool,
    layer: &mut Vec<El>,
) -> El {
    let trigger_id = id.clone();
    let trigger = compact_menu_button(
        format!("ws-node-menu-{}", id.0),
        "工作区操作",
        t,
        move |s: &mut State| {
            let next = MenuKind::Workspace(trigger_id.clone());
            s.menu = if s.menu == Some(next.clone()) { None } else { Some(next) };
        },
    );
    if s.menu != Some(MenuKind::Workspace(id.clone())) {
        return trigger;
    }
    let pin_id = id.clone();
    let remove_id = id.clone();
    let close_id = id.clone();
    Menu::new(format!("workspace-menu-{}", id.0))
        .trigger(trigger)
        .modal(false)
        .open(s.menu == Some(MenuKind::Workspace(id.clone())))
        .min_width(220.0)
        .item(
            MenuItem::new(if pinned { "取消置顶" } else { "置顶" })
                .key("ws-menu-pin")
                .on_select(move |s: &mut State| s.toggle_workspace_pin(pin_id.clone())),
        )
        .separator()
        .item(
            MenuItem::new("从列表移除…")
                .key("ws-menu-remove")
                .description("不会删除磁盘文件，会话仍保留在历史中")
                .danger(true)
                .on_select(move |s: &mut State| s.request_remove_workspace(remove_id.clone())),
        )
        .on_close(move |s: &mut State| {
            if s.menu == Some(MenuKind::Workspace(close_id.clone())) {
                s.menu = None;
            }
        })
        .build(k, layer)
}

pub fn thread_menu(
    s: &State,
    k: &Kit,
    t: &Tokens,
    id: ThreadId,
    layer: &mut Vec<El>,
) -> El {
    let trigger_id = id.clone();
    let trigger = compact_menu_button(
        format!("thread-menu-{}", id.0),
        "会话操作",
        t,
        move |s: &mut State| {
            let next = MenuKind::Thread(trigger_id.clone());
            s.menu = if s.menu == Some(next.clone()) { None } else { Some(next) };
        },
    );
    if s.menu != Some(MenuKind::Thread(id.clone())) {
        return trigger;
    }
    let rename_id = id.clone();
    let fork_id = id.clone();
    let compact_id = id.clone();
    let archive_id = id.clone();
    let delete_id = id.clone();
    let close_id = id.clone();
    Menu::new(format!("thread-actions-{}", id.0))
        .trigger(trigger)
        .modal(false)
        .open(s.menu == Some(MenuKind::Thread(id.clone())))
        .min_width(210.0)
        .item(
            MenuItem::new("重命名…")
                .key("thread-menu-rename")
                .on_select(move |s: &mut State| s.start_rename_thread(rename_id.clone())),
        )
        .item(
            MenuItem::new("分叉会话")
                .key("thread-menu-fork")
                .on_select(move |s: &mut State| s.fork_thread(fork_id.clone())),
        )
        .item(
            MenuItem::new("压缩上下文…")
                .key("thread-menu-compact")
                .on_select(move |s: &mut State| s.request_compact_thread(compact_id.clone())),
        )
        .item(
            MenuItem::new("归档")
                .key("thread-menu-archive")
                .on_select(move |s: &mut State| s.archive_thread(archive_id.clone())),
        )
        .separator()
        .item(
            MenuItem::new("删除…")
                .key("thread-menu-delete")
                .danger(true)
                .on_select(move |s: &mut State| s.request_delete_thread(delete_id.clone())),
        )
        .on_close(move |s: &mut State| {
            if s.menu == Some(MenuKind::Thread(close_id.clone())) {
                s.menu = None;
            }
        })
        .build(k, layer)
}

pub fn inspector_menu(s: &State, k: &Kit, t: &Tokens, layer: &mut Vec<El>) -> El {
    let trigger = icon_button("inspector-menu", &DOTS, "更多", t, |s: &mut State| {
        s.menu = if s.menu == Some(MenuKind::Inspector) { None } else { Some(MenuKind::Inspector) };
    });
    if s.menu != Some(MenuKind::Inspector) {
        return trigger;
    }
    let can_refresh_files = s.files_workspace.is_some();
    let can_refresh_git = s.active_ws.is_some();
    Menu::new("inspector-menu-overlay")
        .trigger(trigger)
        .modal(false)
        .open(s.menu == Some(MenuKind::Inspector))
        .min_width(190.0)
        .item(
            MenuItem::new("刷新文件")
                .key("inspector-refresh-files")
                .aria_disabled(!can_refresh_files)
                .on_select(|s: &mut State| s.refresh_files()),
        )
        .item(
            MenuItem::new("刷新 Git 状态")
                .key("inspector-refresh-git")
                .aria_disabled(!can_refresh_git)
                .on_select(|s: &mut State| s.refresh_git_status()),
        )
        .separator()
        .item(
            MenuItem::new("关闭检查器")
                .key("inspector-menu-close")
                .on_select(|s: &mut State| {
                    s.menu = None;
                    s.set_inspector_open(false);
                }),
        )
        .on_close(|s: &mut State| {
            if s.menu == Some(MenuKind::Inspector) {
                s.menu = None;
            }
        })
        .build(k, layer)
}

pub fn rename_dialog(s: &State, k: &Kit, layer: &mut Vec<El>) {
    let t = crate::theme::tokens(k.dark);
    let field = TextInput::new(&s.rename_input)
        .placeholder("会话标题")
        .width(None)
        .height(34.0)
        .on_edit(|s: &mut State| &mut s.rename_input)
        .on_submit(|s: &mut State, _| s.confirm_rename_thread())
        .build(k)
        .key("dialog-rename-input");
    let footer = row()
        .w_full()
        .justify_end()
        .gap(8.0)
        .child(
            Button::new("取消")
                .variant(ButtonVariant::Ghost)
                .control_size(ControlSize::Regular)
                .on_press(|s: &mut State| s.cancel_action_dialog())
                .build(k)
                .key("dialog-cancel"),
        )
        .child(
            Button::new("保存")
                .variant(ButtonVariant::Contrast)
                .control_size(ControlSize::Regular)
                .on_press(|s: &mut State| s.confirm_rename_thread())
                .build(k)
                .key("dialog-confirm"),
        );
    Dialog::new("rename-thread", "重命名会话")
        .description("标题会立即同步到当前工作区和会话列表。")
        .open(s.dialog == Some(DialogKind::RenameThread))
        .width(420.0)
        .on_close(|s: &mut State| s.cancel_action_dialog())
        .child(field)
        .child(
            rune::text("留空或保持原标题不会发送修改。")
                .font(k.ty.small)
                .color(t.text_4)
                .mt(8.0),
        )
        .footer(footer)
        .build(k, layer);
}

pub fn confirm_dialog(s: &State, k: &Kit, layer: &mut Vec<El>) {
    let Some(action) = &s.confirm_dialog else {
        return;
    };
    let t = crate::theme::tokens(k.dark);
    let (title, description, confirm_label, danger) = match action {
        ConfirmAction::RemoveWorkspace(_) => (
            "从列表移除工作区？",
            "不会删除磁盘文件，会话仍保留在历史中。",
            "移除",
            true,
        ),
        ConfirmAction::DeleteThread(_) => (
            "删除这个会话？",
            "删除后不可恢复，请确认不再需要这段会话记录。",
            "删除",
            true,
        ),
        ConfirmAction::CompactThread(_) => (
            "压缩上下文？",
            "将生成摘要，可能消耗额外模型用量；原始上下文会被摘要替代。",
            "开始压缩",
            false,
        ),
    };
    let footer = row()
        .w_full()
        .justify_end()
        .gap(8.0)
        .child(
            Button::new("取消")
                .variant(ButtonVariant::Ghost)
                .control_size(ControlSize::Regular)
                .on_press(|s: &mut State| s.cancel_action_dialog())
                .build(k)
                .key("dialog-cancel"),
        )
        .child(
            Button::new(confirm_label)
                .variant(if danger { ButtonVariant::Danger } else { ButtonVariant::Contrast })
                .control_size(ControlSize::Regular)
                .on_press(|s: &mut State| s.confirm_action())
                .build(k)
                .key("dialog-confirm"),
        );
    Dialog::new("confirm-action", title)
        .description(description)
        .open(true)
        .width(430.0)
        .on_key(|s: &mut State, ev: &KeyEvent, _: &mut Tx| {
            if ev.key == Key::Enter {
                s.confirm_action();
                true
            } else {
                false
            }
        })
        .on_close(|s: &mut State| s.cancel_action_dialog())
        .child(
            rune::text("取消不会发送任何命令。")
                .font(k.ty.small)
                .color(t.text_4),
        )
        .footer(footer)
        .build(k, layer);
}
