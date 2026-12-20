//! Sidebar view/workspace/thread menus, inspector menu, and the unified action dialogs.

use cdx_contract::{ThreadId, WorkspaceId};
use rune::{El, Key, KeyEvent, Tx, row};
use rune_kit::{
    Button, ButtonVariant, ControlSize, Dialog, Kit, Menu, MenuItem, Placement, TextInput, glyphs,
};

use super::widgets::{
    ARCHIVE, ATTENTION, DOTS, REFRESH, SORT, TREE, WORKSPACE, icon_button, toggle_icon_button,
};
use crate::state::{ConfirmAction, DialogKind, ExportFormat, MenuKind, State};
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
    let trigger = toggle_icon_button(
        "ws-view-menu",
        &DOTS,
        "视图选项",
        s.archived_view,
        t,
        |s: &mut State| {
            if s.menu == Some(MenuKind::WorkspaceView) {
                s.menu = None;
            } else {
                s.menu = Some(MenuKind::WorkspaceView);
            }
            s.limit_submenu_open = false;
            s.menu_point = None;
        },
    );
    if s.menu != Some(MenuKind::WorkspaceView) {
        return trigger;
    }

    let mut menu = Menu::new("view-menu")
        .trigger(trigger)
        .modal(true)
        .open(true)
        .min_width(236.0)
        .placement(Placement::BottomEnd)
        .gutter(4.0)
        .focus_return("ws-view-menu");

    if s.limit_submenu_open {
        // Second level of the session-limit row: same floating layer, click to pick a count.
        menu = menu.group_label("每个工作区显示数量");
        for count in SessionLimit::COUNTS {
            menu = menu.item(
                MenuItem::new(format!("{count} 条"))
                    .key(format!("limit-{count}"))
                    .radio(s.session_limit.enabled && s.session_limit.count == count)
                    .on_select(move |s: &mut State| {
                        s.set_session_limit(SessionLimit::new(true, count));
                    }),
            );
        }
        menu = menu.separator().item(
            MenuItem::new("关闭上限")
                .key("limit-off")
                .icon(&WORKSPACE)
                .on_select(|s: &mut State| {
                    s.set_session_limit(SessionLimit::new(false, s.session_limit.count));
                }),
        );
    } else {
        let mode_item = |label: &str, key: &str, icon: &'static rune::Icon, mode: WorkspaceViewMode| {
            MenuItem::new(label)
                .key(key)
                .icon(icon)
                .radio(s.workspace_view == mode)
                .on_select(move |s: &mut State| s.set_workspace_view(mode))
        };
        let sort_item = |label: &str, key: &str, icon: &'static rune::Icon, sort: WorkspaceSort| {
            MenuItem::new(label)
                .key(key)
                .icon(icon)
                .radio(s.workspace_sort == sort)
                .on_select(move |s: &mut State| s.set_workspace_sort(sort))
        };
        let archived_item = |label: &str, key: &str, archived: bool| {
            MenuItem::new(label)
                .key(key)
                .icon(&ARCHIVE)
                .radio(s.archived_view == archived)
                .on_select(move |s: &mut State| s.set_archived_view(archived))
        };
        menu = menu
            .group_label("显示方式")
            .item(mode_item("按工作区", "view-mode-workspace", &WORKSPACE, WorkspaceViewMode::Workspace))
            .item(mode_item("按工作区树", "view-mode-tree", &TREE, WorkspaceViewMode::Tree))
            .item(mode_item("关注", "view-mode-attention", &ATTENTION, WorkspaceViewMode::Attention))
            .separator()
            .group_label("每个工作区会话上限")
            .item(
                MenuItem::new(s.session_limit.label())
                    .key("view-limit")
                    .icon(&WORKSPACE)
                    .on_select(|s: &mut State| s.open_session_limit_panel()),
            )
            .separator()
            .group_label("排序方式")
            .item(sort_item("最近更新", "view-sort-updated", &glyphs::CLOCK, WorkspaceSort::Updated))
            .item(sort_item("按名称", "view-sort-name", &SORT, WorkspaceSort::Name))
            .separator()
            .group_label("筛选会话")
            .item(archived_item("隐藏已归档", "view-filter-hide", false))
            .item(archived_item("仅显示已归档", "view-filter-archived", true))
            .separator()
            .item(
                MenuItem::new("刷新会话")
                    .key("view-refresh")
                    .icon(&REFRESH)
                    .on_select(|s: &mut State| s.refresh_threads()),
            );
    }

    menu.on_close(|s: &mut State| {
        if s.menu == Some(MenuKind::WorkspaceView) {
            s.menu = None;
        }
        s.limit_submenu_open = false;
        s.menu_point = None;
    })
    .build(k, layer)
}

fn position_menu(mut menu: Menu, s: &State) -> Menu {
    if let Some((x, y)) = s.menu_point {
        menu = menu.at(x, y);
    } else {
        menu = menu.placement(Placement::BottomStart).gutter(4.0);
    }
    menu
}

/// Inline `⋯` trigger for a workspace row's menu. The overlay is built separately (see
/// [`workspace_menu_overlay`]) so it is re-pushed every frame even when the memoized row tree
/// is reused.
pub fn workspace_menu_trigger(s: &State, k: &Kit, t: &Tokens, id: WorkspaceId) -> El {
    let trigger_id = id.clone();
    let trigger = compact_menu_button(
        format!("ws-node-menu-{}", id.0),
        "工作区操作",
        t,
        move |s: &mut State| {
            let next = MenuKind::Workspace(trigger_id.clone());
            s.menu = if s.menu == Some(next.clone()) { None } else { Some(next) };
            s.menu_point = None;
            s.limit_submenu_open = false;
        },
    );
    let open = s.menu == Some(MenuKind::Workspace(id.clone()));
    Menu::new(format!("workspace-menu-{}", id.0))
        .open(open)
        .trigger(trigger)
        .build_trigger(k)
}

/// Floating surface for the open workspace menu; call every frame.
pub fn workspace_menu_overlay(s: &State, k: &Kit, t: &Tokens, id: &WorkspaceId, layer: &mut Vec<El>) {
    let _ = t;
    if s.menu != Some(MenuKind::Workspace(id.clone())) {
        return;
    }
    let pinned = s
        .snapshot
        .workspaces
        .iter()
        .find(|ws| &ws.id == id)
        .is_some_and(|ws| ws.pinned);
    let pin_id = id.clone();
    let terminal_id = id.clone();
    let copy_id = id.clone();
    let reveal_id = id.clone();
    let remove_id = id.clone();
    let close_id = id.clone();
    let focus_return = if s.menu_point.is_some() {
        format!("ws-node-{}", id.0)
    } else {
        format!("ws-node-menu-{}", id.0)
    };
    let menu = Menu::new(format!("workspace-menu-{}", id.0))
        .modal(true)
        .open(true)
        .min_width(220.0)
        .focus_return(focus_return)
        .item(
            MenuItem::new(if pinned { "取消置顶" } else { "置顶" })
                .key("ws-menu-pin")
                .on_select(move |s: &mut State| s.toggle_workspace_pin(pin_id.clone())),
        )
        .item(
            MenuItem::new("使用终端打开")
                .key("ws-menu-terminal")
                .on_select(move |s: &mut State| s.open_workspace_terminal(&terminal_id)),
        )
        .item(
            MenuItem::new("复制绝对路径")
                .key("ws-menu-copy")
                .on_select(move |s: &mut State| s.copy_workspace_path(&copy_id)),
        )
        .item(
            MenuItem::new("在 Finder 中显示")
                .key("ws-menu-reveal")
                .on_select(move |s: &mut State| s.reveal_workspace(&reveal_id)),
        )
        .separator()
        .item(
            MenuItem::new("从列表移除")
                .key("ws-menu-remove")
                .description("不会删除磁盘文件，会话仍保留在历史中")
                .danger(true)
                .on_select(move |s: &mut State| s.request_remove_workspace(remove_id.clone())),
        )
        .on_close(move |s: &mut State| {
            if s.menu == Some(MenuKind::Workspace(close_id.clone())) {
                s.menu = None;
            }
            s.menu_point = None;
        });
    position_menu(menu, s).build_overlay(k, layer);
}

/// Context menu for a synthetic (non-workspace) directory node. It has no inline trigger and no
/// pin/remove entries; it anchors at the secondary-press point recorded by the row.
pub fn synthetic_workspace_menu_overlay(s: &State, k: &Kit, t: &Tokens, path: &str, layer: &mut Vec<El>) {
    let _ = t;
    if s.menu != Some(MenuKind::WorkspacePath(path.to_owned())) {
        return;
    }
    let terminal_path = path.to_owned();
    let copy_path = path.to_owned();
    let reveal_path = path.to_owned();
    let close_path = path.to_owned();
    let menu = Menu::new(format!("workspace-menu-path-{path}"))
        .modal(true)
        .open(true)
        .min_width(220.0)
        .focus_return(format!("ws-node-{}", path))
        .item(
            MenuItem::new("使用终端打开")
                .key("ws-menu-terminal")
                .on_select(move |s: &mut State| s.open_terminal_path(terminal_path.clone())),
        )
        .item(
            MenuItem::new("复制绝对路径")
                .key("ws-menu-copy")
                .on_select(move |s: &mut State| s.copy_path_text(copy_path.clone())),
        )
        .item(
            MenuItem::new("在 Finder 中显示")
                .key("ws-menu-reveal")
                .on_select(move |s: &mut State| s.reveal_path(reveal_path.clone())),
        )
        .on_close(move |s: &mut State| {
            if s.menu == Some(MenuKind::WorkspacePath(close_path.clone())) {
                s.menu = None;
            }
            s.menu_point = None;
        });
    position_menu(menu, s).build_overlay(k, layer);
}

/// Inline `⋯` trigger for a thread row's menu; the overlay is built by
/// [`thread_menu_overlay`].
pub fn thread_menu_trigger(s: &State, k: &Kit, t: &Tokens, id: ThreadId) -> El {
    let trigger_id = id.clone();
    let trigger = compact_menu_button(
        format!("thread-menu-{}", id.0),
        "会话操作",
        t,
        move |s: &mut State| {
            let next = MenuKind::Thread(trigger_id.clone());
            s.menu = if s.menu == Some(next.clone()) { None } else { Some(next) };
            s.menu_point = None;
            s.limit_submenu_open = false;
        },
    );
    let open = s.menu == Some(MenuKind::Thread(id.clone()));
    Menu::new(format!("thread-actions-{}", id.0))
        .open(open)
        .trigger(trigger)
        .build_trigger(k)
}

/// Floating surface for the open thread menu; call every frame.
pub fn thread_menu_overlay(s: &State, k: &Kit, t: &Tokens, id: &ThreadId, layer: &mut Vec<El>) {
    let _ = t;
    if s.menu != Some(MenuKind::Thread(id.clone())) {
        return;
    }
    let rename_id = id.clone();
    let fork_id = id.clone();
    let compact_id = id.clone();
    let export_md_id = id.clone();
    let export_json_id = id.clone();
    let resume_id = id.clone();
    let archive_id = id.clone();
    let delete_id = id.clone();
    let close_id = id.clone();
    Menu::new(format!("thread-actions-{}", id.0))
        .modal(true)
        .open(true)
        .min_width(210.0)
        .placement(Placement::BottomEnd)
        .gutter(4.0)
        .focus_return(format!("thread-menu-{}", id.0))
        .item(
            MenuItem::new("重命名")
                .key("thread-menu-rename")
                .on_select(move |s: &mut State| s.start_rename_thread(rename_id.clone())),
        )
        .item(
            MenuItem::new("分叉会话")
                .key("thread-menu-fork")
                .on_select(move |s: &mut State| s.fork_thread(fork_id.clone())),
        )
        .item(
            MenuItem::new("压缩上下文")
                .key("thread-menu-compact")
                .on_select(move |s: &mut State| s.request_compact_thread(compact_id.clone())),
        )
        .item(
            MenuItem::new("导出 Markdown")
                .key("thread-menu-export-md")
                .on_select(move |s: &mut State| s.export_thread(export_md_id.clone(), ExportFormat::Markdown)),
        )
        .item(
            MenuItem::new("导出 JSON")
                .key("thread-menu-export-json")
                .on_select(move |s: &mut State| s.export_thread(export_json_id.clone(), ExportFormat::Json)),
        )
        .item(
            MenuItem::new("复制 resume 命令")
                .key("thread-menu-copy-resume")
                .on_select(move |s: &mut State| s.copy_resume_command(resume_id.clone())),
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
            s.menu_point = None;
        })
        .build_overlay(k, layer);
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
        .modal(true)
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
