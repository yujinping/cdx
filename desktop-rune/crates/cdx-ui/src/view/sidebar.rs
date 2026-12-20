//! Left sidebar: brand row, search, workspace tree with sessions, attention view and footer.

use std::collections::HashMap;

use cdx_contract::{ThreadId, ThreadSummary};
use rune::{Cursor, DragPayload, El, ScrollSpec, col, el, row, text};
use rune_kit::{Kit, Loader, TextInput, glyphs};

use super::sidebar_menu;
use super::widgets::{
    dot, hline, icon_button, status_color, status_label, COMPOSE, FOLDER_PLUS, PIN,
};
use crate::state::{DragWorkspace, MenuKind, State};
use crate::theme::{Radii, Tokens};
use crate::workspace_tree::{
    build_attention_groups_with_limit, build_workspace_nodes_visible, session_count, WorkspaceNode,
    WorkspaceViewMode, WorkspaceVisibility,
};

pub const RAIL_W: f32 = 56.0;
const TITLEBAR_H: f32 = 40.0;
const ROW_H: f32 = 30.0;
/// The sidebar switches to its compact row layout below this width (inline actions stay visible
/// and the count hides, matching the Go/Web narrow/coarse-pointer rule).
const COMPACT_W: f32 = 240.0;

/// Narrow-window rail (window < `shell::WIDE`): icons only, so the transcript keeps its width.
pub fn rail(s: &State, k: &Kit, t: &Tokens) -> El {
    let mut workspaces = col().w_full().gap(6.0).items_center().pt(8.0);
    for ws in &s.snapshot.workspaces {
        let id = ws.id.clone();
        let selected = s.active_ws.as_ref() == Some(&ws.id);
        let initial = ws.name.chars().next().unwrap_or('?').to_uppercase().to_string();
        let hue = hue_of(ws.id.as_str());
        workspaces = workspaces.child(
            el()
                .key(format!("rail-ws-{}", ws.id))
                .role("button")
                .label(ws.name.clone())
                .focusable(true)
                .size(32.0, 32.0)
                .radius(Radii::SM)
                .center()
                .fill(if selected { t.layer_2 } else { hue })
                .hover(t.hover)
                .on_press(move |s: &mut State| s.select_workspace(id.clone()))
                .child(text(initial).font(k.ty.small_medium).color(t.text_1)),
        );
    }
    col()
        .key("sidebar-rail")
        .w(RAIL_W)
        .h_full()
        .fill(t.bg_sidebar)
        .items_center()
        .child(el().key("rail-titlebar-drag").w_full().h(TITLEBAR_H).window_drag())
        .child(icon_button("rail-add", &glyphs::PLUS, "添加工作区", t, |s: &mut State| s.dialog = Some(crate::DialogKind::AddWorkspace)))
        .child(icon_button("rail-search", &glyphs::SEARCH, "搜索会话", t, |s: &mut State| s.search.focused = true))
        .child(el().h(8.0))
        .child(workspaces)
}

fn hue_of(id: &str) -> rune::Color {
    // Deterministic workspace avatar tint (avatar chip, not a semantic token).
    let sum: u32 = id.bytes().map(u32::from).sum();
    let hues = [150.0f32, 250.0, 30.0, 320.0, 200.0];
    rune::oklch(0.55, 0.10, hues[(sum as usize) % hues.len()])
}


/// Hash everything the sidebar body reads. Any change here must rebuild the cached subtree;
/// anything else (composer text, inspector state, toast) reuses it whole.
fn body_version(s: &State, t: &Tokens, compact: bool) -> u64 {
    use std::collections::hash_map::DefaultHasher;
    use std::hash::{Hash, Hasher};

    let mut h = DefaultHasher::new();
    compact.hash(&mut h);
    t.dark.hash(&mut h);
    (s.workspace_view as u8).hash(&mut h);
    (s.workspace_sort as u8).hash(&mut h);
    s.session_limit.enabled.hash(&mut h);
    s.session_limit.count.hash(&mut h);
    s.archived_view.hash(&mut h);
    s.applied_search_query().hash(&mut h);
    s.active_ws.as_ref().map(|id| id.0.as_str()).hash(&mut h);
    s.active_thread.as_ref().map(|id| id.0.as_str()).hash(&mut h);
    s.switching_thread.as_ref().map(|id| id.0.as_str()).hash(&mut h);
    s.limit_submenu_open.hash(&mut h);
    s.menu_point.map(|(x, y)| (x.to_bits(), y.to_bits())).hash(&mut h);
    match &s.menu {
        Some(MenuKind::Permission) => 1u8.hash(&mut h),
        Some(MenuKind::Model) => 2u8.hash(&mut h),
        Some(MenuKind::WorkspaceView) => 3u8.hash(&mut h),
        Some(MenuKind::Workspace(id)) => {
            4u8.hash(&mut h);
            id.0.hash(&mut h);
        }
        Some(MenuKind::WorkspacePath(path)) => {
            5u8.hash(&mut h);
            path.hash(&mut h);
        }
        Some(MenuKind::Thread(id)) => {
            6u8.hash(&mut h);
            id.0.hash(&mut h);
        }
        Some(MenuKind::Inspector) => 7u8.hash(&mut h),
        None => 0u8.hash(&mut h),
    }
    s.drag.as_ref().map(|d| (&d.path, &d.parent, d.pinned)).hash(&mut h);
    s.workspace_drop.as_ref().map(|d| (&d.target, d.after, d.allowed)).hash(&mut h);
    s.workspace_expanded.iter().collect::<std::collections::BTreeMap<_, _>>().hash(&mut h);
    s.attention_read_limit.hash(&mut h);
    s.attention_read_queue.iter().map(|id| id.0.as_str()).collect::<Vec<_>>().hash(&mut h);
    s.snapshot.hidden.hash(&mut h);
    for ws in &s.snapshot.workspaces {
        ws.id.0.hash(&mut h);
        ws.name.hash(&mut h);
        ws.path.hash(&mut h);
        ws.pinned.hash(&mut h);
        ws.exists.hash(&mut h);
    }
    for th in &s.snapshot.threads {
        th.id.0.hash(&mut h);
        th.workspace_id.0.hash(&mut h);
        th.title.hash(&mut h);
        (th.status as u8).hash(&mut h);
        th.updated_at.hash(&mut h);
        th.unread.hash(&mut h);
        th.activity_at_ms.hash(&mut h);
    }
    h.finish()
}

pub fn build(s: &State, k: &Kit, t: &Tokens, width: f32, layer: &mut Vec<El>) -> El {
    let compact = width < COMPACT_W;
    let searching = !s.applied_search_query().is_empty() || s.archived_view;
    // Go paints the attention view before the "no workspaces yet" hint: with no saved
    // workspaces the attention view still shows its own empty state.
    let attention = s.workspace_view == WorkspaceViewMode::Attention;
    let body: El = if s.snapshot.workspaces.is_empty() && !searching && !attention {
        empty_hint(k, t)
    } else if s.scene == crate::Scene::Loading {
        skeleton(k, t)
    } else {
        // The row tree only depends on sidebar inputs, so an unrelated state change (composer
        // typing, a toast, the inspector) reuses the whole cached subtree instead of rebuilding
        // every row. `body_version` hashes every value the rows and their menus read.
        let version = body_version(s, t, compact);
        rune::memo("sidebar-body", version, || el().child(workspace_body(s, k, t, compact)))
    };
    // Floating menus live in the layer, outside the memoized body: the layer is rebuilt every
    // frame, so an open menu must be re-pushed each frame rather than only when the body rebuilds.
    sidebar_menus(s, k, t, layer);

    col()
        .key("sidebar")
        .w(width)
        .h_full()
        .fill(t.bg_sidebar)
        .child(el().key("sidebar-titlebar-drag").w_full().h(TITLEBAR_H).window_drag())
        .child(header(s, k, t, layer))
        .child(search_box(s, k, t))
        .child(
            col()
                .key("ws-scroll")
                .w_full()
                .grow(1.0)
                .min_h(0.0)
                .scroll(ScrollSpec::default())
                .on_scroll_tail_gap_if(120.0, |s: &mut State, far: bool| {
                    s.scroll_near_bottom = !far;
                    if far { false } else { s.load_more_threads() }
                })
                .px(8.0)
                .pt(4.0)
                .pb(8.0)
                .child(body),
        )
        .child(hline(t).key("sidebar-footer-line"))
        .child(footer(s, k, t))
}

/// Re-pushes the sidebar's open floating menus into `layer` every frame. The triggers are cached
/// inside `workspace_body`, but the overlays must not be: a memo hit skips the body build, and a
/// skipped build must not drop an open menu.
fn sidebar_menus(s: &State, k: &Kit, t: &Tokens, layer: &mut Vec<El>) {
    match &s.menu {
        Some(MenuKind::Workspace(id)) => {
            sidebar_menu::workspace_menu_overlay(s, k, t, id, layer);
        }
        Some(MenuKind::WorkspacePath(path)) => {
            sidebar_menu::synthetic_workspace_menu_overlay(s, k, t, path, layer);
        }
        Some(MenuKind::Thread(id)) => {
            sidebar_menu::thread_menu_overlay(s, k, t, id, layer);
        }
        _ => {}
    }
}

fn header(s: &State, k: &Kit, t: &Tokens, layer: &mut Vec<El>) -> El {
    let count = format!("{} 个工作区", s.snapshot.workspaces.len());
    row()
        .key("sidebar-header")
        .w_full()
        .px(10.0)
        .h(30.0)
        .center_y()
        .gap(2.0)
        .child(text("工作区").font(k.ty.small_medium).color(t.text_4).grow(1.0).help(count))
        .child(icon_button("ws-new-thread", &COMPOSE, "新对话", t, |s: &mut State| {
            s.create_thread();
        }))
        .child(icon_button("ws-add", &FOLDER_PLUS, "添加工作区", t, |s: &mut State| {
            s.dialog = Some(crate::DialogKind::AddWorkspace);
        }))
        .child(sidebar_menu::view_menu(s, k, t, layer))
}

fn search_box(s: &State, k: &Kit, t: &Tokens) -> El {
    let _ = t;
    col()
        .w_full()
        .px(10.0)
        .pb(6.0)
        .child(
            TextInput::new(&s.search)
                .placeholder("搜索会话  ⌘K")
                .leading_icon(&glyphs::SEARCH)
                .clear_button()
                .height(30.0)
                .on_edit(|s: &mut State| &mut s.search)
                .build(k)
                .key("sidebar-search"),
        )
}

fn workspace_body(s: &State, k: &Kit, t: &Tokens, compact: bool) -> El {
    if s.workspace_view == WorkspaceViewMode::Attention {
        return attention_view(s, k, t, compact);
    }

    let searching = !s.applied_search_query().is_empty() || s.archived_view;
    let active = s.active_workspace_path();
    let visibility = WorkspaceVisibility {
        hidden: &s.snapshot.hidden,
        current_workspace: active,
        // Search and archived-only lists show hidden workspaces again.
        ignore_hidden: !s.applied_search_query().is_empty() || s.archived_view,
    };
    // The server already applied the query; the local tree just arranges what it returned.
    let nodes = build_workspace_nodes_visible(
        &s.snapshot.workspaces,
        &s.snapshot.threads,
        s.workspace_view,
        s.workspace_sort,
        s.session_limit,
        "",
        s.active_thread.as_ref(),
        &visibility,
    );
    if nodes.is_empty() && searching {
        return no_matches(k, t);
    }

    let threads: HashMap<&ThreadId, &ThreadSummary> =
        s.snapshot.threads.iter().map(|thread| (&thread.id, thread)).collect();
    let mut list = col().key("ws-list").w_full().gap(2.0);
    for node in &nodes {
        list = list.child(workspace_node(s, node, &threads, 0, k, t, compact));
    }
    list
}

fn drop_line(t: &Tokens, key_id: &str, after: bool) -> El {
    row()
        .key(format!("ws-drop-line-{key_id}-{}", if after { "after" } else { "before" }))
        .w_full()
        .px(6.0)
        .child(el().w_full().h(2.0).radius(1.0).fill(t.accent))
}

#[allow(clippy::too_many_arguments)]
fn workspace_node(
    s: &State,
    node: &WorkspaceNode,
    threads: &HashMap<&ThreadId, &ThreadSummary>,
    depth: usize,
    k: &Kit,
    t: &Tokens,
    compact: bool,
) -> El {
    let expanded = s.is_workspace_expanded(&node.path);
    let key_id = node
        .workspace_id
        .as_ref()
        .map(|id| id.0.clone())
        .unwrap_or_else(|| node.path.clone());
    let toggle_path = node.path.clone();
    let dragging = s.drag.as_ref().is_some_and(|drag| drag.path == node.path);
    let drop = s.workspace_drop.as_ref().filter(|drop| drop.target == node.path);
    let blocked = drop.is_some_and(|drop| !drop.allowed);
    let hovered_drop = drop.filter(|drop| drop.allowed).map(|drop| drop.after);

    let mut row0 = row()
        .key(format!("ws-node-{key_id}"))
        .w_full()
        .h(ROW_H)
        .pl(6.0 + depth as f32 * 14.0)
        .pr(4.0)
        .gap(5.0)
        .center_y()
        .radius(Radii::SM)
        .fill(t.bg_sidebar)
        .hover(t.hover)
        .press(t.active)
        .hover_group()
        .focusable(true)
        .role("button")
        .label(format!("工作区 {}", node.name))
        .help(node.path.clone())
        .on_press(move |s: &mut State| s.toggle_workspace_node(&toggle_path));
    if dragging {
        row0 = row0.layer_opacity(0.45);
    }
    if blocked {
        row0 = row0.cursor(Cursor::NotAllowed);
    }

    if !compact && node.workspace_id.is_some() {
        let payload_path = node.path.clone();
        row0 = row0
            .on_drag_payload(move |s: &State| {
                s.drag_payload_for(&payload_path).map(DragPayload::new)
            })
            .on_payload_drag_start(|s: &mut State, payload, _tx| {
                if let Some(drag) = payload.downcast_ref::<DragWorkspace>() {
                    s.drag = Some(drag.clone());
                    s.workspace_drop = None;
                }
            })
            .on_payload_drag_end(|s: &mut State, _outcome, _tx| {
                s.end_workspace_drag();
            });
    }

    let hover_path = node.path.clone();
    let drop_path = node.path.clone();
    row0 = row0
        .accepts_payload(|_: &State, payload| payload.is::<DragWorkspace>())
        .on_payload_hover(move |s: &mut State, hover, _tx| {
            let after = hover.point().is_some_and(|point| point.y > ROW_H * 0.5);
            if hover.phase() == rune::PayloadHoverPhase::Leave {
                s.leave_workspace_drop(&hover_path);
            } else {
                s.hover_workspace_drop(&hover_path, after);
            }
        })
        .on_payload_drop(move |s: &mut State, _payload, point, _tx| {
            let after = point.y > ROW_H * 0.5;
            s.drop_workspace(&drop_path, after);
        });

    let secondary_id = node.workspace_id.clone();
    let secondary_path = node.path.clone();
    row0 = row0.on_secondary_press(move |s: &mut State, point, _tx| {
        s.menu_point = Some((point.x, point.y));
        s.menu = Some(match &secondary_id {
            Some(id) => MenuKind::Workspace(id.clone()),
            None => MenuKind::WorkspacePath(secondary_path.clone()),
        });
        s.limit_submenu_open = false;
    });

    {
        let caret_path = node.path.clone();
        let caret = el()
            .key(format!("ws-node-caret-{key_id}"))
            .role("button")
            .label(if expanded { "收起工作区" } else { "展开工作区" })
            .focusable(true)
            .size(16.0, 16.0)
            .radius(4.0)
            .center()
            .hover(t.hover)
            .on_press(move |s: &mut State| s.toggle_workspace_node(&caret_path))
            .child(
                rune::icon(&glyphs::CHEVRON_RIGHT, 12.0)
                    .color(t.text_4)
                    .rotate(if expanded { std::f32::consts::FRAC_PI_2 } else { 0.0 })
                    .rotate_motion(crate::theme::tween(0.12)),
            );
        row0 = row0.child(caret);
    }

    if node.synthetic {
        row0 = row0.child(
            rune::icon(if expanded { &glyphs::FOLDER_OPEN } else { &glyphs::FOLDER }, 12.0)
                .key(format!("ws-node-folder-{key_id}"))
                .color(t.text_3),
        );
    }
    if !node.synthetic && node.pinned {
        row0 = row0.child(
            rune::icon(&PIN, 12.0)
                .key(format!("ws-node-pin-{key_id}"))
                .color(t.text_4)
                .help("已置顶"),
        );
    }

    let name_len = node.name.len();
    let mut name = text(node.name.clone())
        .font(if node.synthetic { k.ty.small } else { k.ty.small_medium })
        .color(if node.synthetic || !node.exists { t.text_4 } else { t.text_3 })
        .truncate()
        .grow(1.0)
        .shrink()
        .min_w(0.0);
    if !node.exists {
        name = name.strike(0, name_len, Some(t.error));
    }
    row0 = row0.child(name);

    if !compact {
        let count = session_count(node.shown_total, node.candidate_total);
        let mut meta = text(count.label).font(k.ty.small).color(t.text_4);
        if count.truncated {
            meta = meta.help(count.title);
        }
        row0 = row0.child(meta.group_opacity(1.0, 0.0));
    }

    if let Some(id) = node.workspace_id.clone() {
        let mut actions = row().gap(1.0).center_y();
        actions = actions.child(sidebar_menu::workspace_menu_trigger(s, k, t, id.clone()));
        let plus_id = id.clone();
        actions = actions.child(compact_add_button(
            format!("ws-node-new-{}", id.0),
            "在此工作区新建会话",
            t,
            move |s: &mut State| s.create_thread_in(plus_id.clone()),
        ));
        if !compact {
            actions = actions.group_opacity(0.0, 1.0);
        }
        row0 = row0.child(actions);
    }

    let mut group = col().key(format!("ws-group-{key_id}")).w_full().gap(2.0);
    if hovered_drop == Some(false) {
        group = group.child(drop_line(t, &key_id, false));
    }
    group = group.child(row0);
    if hovered_drop == Some(true) {
        group = group.child(drop_line(t, &key_id, true));
    }

    if expanded {
        for child in &node.children {
            group = group.child(workspace_node(s, child, threads, depth + 1, k, t, compact));
        }
        if !node.threads.is_empty() {
            let mut rows = col().w_full().grow(1.0).min_w(0.0).gap(2.0);
            for thread_id in &node.threads {
                if let Some(thread) = threads.get(thread_id) {
                    rows = rows.child(thread_row(s, thread, None, k, t, compact, false));
                }
            }
            group = group.child(
                row()
                    .key(format!("ws-threads-{key_id}"))
                    .w_full()
                    .items_stretch()
                    .pl(16.0 + depth as f32 * 14.0)
                    .pb(6.0)
                    .child(el().w(1.0).fill(t.border_1))
                    .child(col().w_full().grow(1.0).min_w(0.0).pl(7.0).child(rows)),
            );
        }
        if node.children.is_empty() && node.threads.is_empty() {
            let label = if node.exists { "还没有会话" } else { "目录不存在" };
            group = group.child(
                col()
                    .w_full()
                    .pl(16.0 + depth as f32 * 14.0)
                    .pb(6.0)
                    .child(text(label).font(k.ty.small).color(t.text_4)),
            );
        }
    }
    group
}

fn compact_add_button(
    key: String,
    label: &str,
    t: &Tokens,
    on_press: impl Fn(&mut State) + 'static,
) -> El {
    el()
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
        .child(rune::icon(&glyphs::PLUS, 13.0).color(t.text_3))
}

fn attention_view(s: &State, k: &Kit, t: &Tokens, compact: bool) -> El {
    let groups = build_attention_groups_with_limit(
        &s.snapshot.threads,
        s.applied_search_query(),
        s.active_thread.as_ref(),
        &s.attention_read_queue,
        s.workspace_sort,
        s.attention_read_limit,
    );
    if groups.is_empty() {
        if !s.applied_search_query().trim().is_empty() {
            return no_matches(k, t);
        }
        return col()
            .key("attention-view")
            .w_full()
            .padding(12.0)
            .child(
                text("现在没有需要关注的会话")
                    .font(k.ty.text_small)
                    .color(t.text_4),
            );
    }

    let threads: HashMap<&ThreadId, &ThreadSummary> =
        s.snapshot.threads.iter().map(|thread| (&thread.id, thread)).collect();
    let workspaces: HashMap<_, _> = s
        .snapshot
        .workspaces
        .iter()
        .map(|workspace| (&workspace.id, workspace.name.as_str()))
        .collect();
    let mut out = col().key("attention-view").w_full().gap(8.0);
    for group in groups {
        let mut section = col().w_full().gap(2.0);
        section = section.child(
            row()
                .w_full()
                .h(24.0)
                .px(8.0)
                .center_y()
                .gap(6.0)
                .child(text(group.kind.label()).font(k.ty.small_medium).color(t.text_4))
                .child(text(group.thread_ids.len().to_string()).font(k.ty.small).color(t.text_4)),
        );
        for id in &group.thread_ids {
            if let Some(thread) = threads.get(id) {
                let workspace = workspaces.get(&thread.workspace_id).copied();
                section =
                    section.child(thread_row(s, thread, workspace, k, t, compact, true));
            }
        }
        out = out.child(section.key(format!("attention-group-{:?}", group.kind)));
    }
    out
}

#[allow(clippy::too_many_arguments)]
fn thread_row(
    s: &State,
    th: &ThreadSummary,
    workspace: Option<&str>,
    k: &Kit,
    t: &Tokens,
    compact: bool,
    always_show_menu: bool,
) -> El {
    let selected = s.active_thread.as_ref() == Some(&th.id);
    let switching = s.switching_thread.as_ref() == Some(&th.id);
    let active_like = selected || switching;
    let id = th.id.clone();
    let title = if th.title.trim().is_empty() {
        "未命名会话".to_owned()
    } else {
        th.title.clone()
    };
    let unread = th.unread && !selected;
    let running = th.status.is_active();

    let mut r = row()
        .key(format!("thread-{}", th.id))
        .w_full()
        .h(ROW_H)
        .pl(8.0)
        .pr(4.0)
        .gap(6.0)
        .center_y()
        .radius(6.0)
        .fill(if active_like { t.layer_2 } else { t.bg_sidebar })
        .border(1.0, if active_like { t.border_2 } else { t.bg_sidebar })
        .hover(t.hover)
        .press(t.active)
        .hover_group()
        .focusable(true)
        .role("button")
        .label(format!("会话 {title}"))
        .help(title.clone())
        .on_press(move |s: &mut State| s.open_thread(id.clone()));
    if switching {
        r = r.cursor(Cursor::Progress);
    }
    if unread {
        r = r.child(dot(t.accent, 6.0));
    }
    r = r.child(
        text(title)
            .font(if unread { k.ty.ui_medium } else { k.ty.ui })
            .color(if active_like { t.text_1 } else { t.text_2 })
            .truncate()
            .grow(1.0)
            .shrink()
            .min_w(0.0),
    );
    if let Some(workspace) = workspace {
        r = r.child(text(workspace.to_owned()).font(k.ty.small).color(t.text_4));
    }
    if running {
        r = r.child(
            Loader::new()
                .size(10.0)
                .color(status_color(th.status, t))
                .build(k)
                .key(format!("thread-status-{}", th.id))
                .help(status_label(th.status)),
        );
    }
    let time = text(th.updated_at.clone()).font(k.ty.small).color(t.text_4);
    let menu = sidebar_menu::thread_menu_trigger(s, k, t, th.id.clone());
    if always_show_menu || compact {
        r.child(time).child(menu)
    } else {
        r.child(time.group_opacity(1.0, 0.0)).child(menu.group_opacity(0.0, 1.0))
    }
}

fn no_matches(k: &Kit, t: &Tokens) -> El {
    col()
        .w_full()
        .padding(12.0)
        .child(text("没有匹配的会话").font(k.ty.text_small).color(t.text_4))
}

fn footer(s: &State, k: &Kit, t: &Tokens) -> El {
    let (color, label) = match s.connection {
        cdx_contract::ConnectionState::Connected => (t.success, "已连接"),
        cdx_contract::ConnectionState::Connecting => (t.warn, "连接中"),
        cdx_contract::ConnectionState::Disconnected => (t.error, "未连接"),
    };
    row()
        .key("sidebar-footer")
        .w_full()
        .h(40.0)
        .px(14.0)
        .gap(8.0)
        .center_y()
        .child(dot(color, 6.0))
        .child(text(label).font(k.ty.text_small).color(t.text_2).grow(1.0))
}

fn empty_hint(k: &Kit, t: &Tokens) -> El {
    col()
        .w_full()
        .padding(12.0)
        .gap(6.0)
        .child(text("还没有工作区").font(k.ty.ui_medium).color(t.text_2))
        .child(text("点击右上角 + 添加一个本地目录").font(k.ty.text_small).color(t.text_4).wrap())
        .child(
            el()
                .key("sidebar-add-first")
                .role("button")
                .label("添加工作区")
                .focusable(true)
                .mt(4.0)
                .h(28.0)
                .px(10.0)
                .radius(Radii::SM)
                .center()
                .fill(t.layer_2)
                .hover(t.hover)
                .on_press(|s: &mut State| s.dialog = Some(crate::DialogKind::AddWorkspace))
                .child(text("添加工作区").font(k.ty.small_medium).color(t.text_1)),
        )
}

fn skeleton(k: &Kit, t: &Tokens) -> El {
    let mut out = col().w_full().gap(6.0).pt(4.0);
    for i in 0..6 {
        let w = [180.0f32, 140.0, 200.0, 120.0, 160.0, 150.0][i];
        out = out.child(
            row()
                .w_full()
                .h(ROW_H)
                .px(10.0)
                .gap(8.0)
                .center_y()
                .child(dot(t.layer_2, 6.0))
                .child(el().w(w).h(10.0).radius(Radii::SM).fill(t.layer_2)),
        );
    }
    let _ = k;
    out
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::state::InspectorTab;

    #[test]
    fn body_version_changes_only_for_values_the_tree_reads() {
        let state = crate::state::test_state();
        let dark = crate::theme::tokens(true);
        let base = body_version(&state, dark, false);

        let mut unrelated = crate::state::test_state();
        unrelated.search = rune::TextEdit::new("typing before the debounce");
        unrelated.composer = rune::TextEdit::new("draft message");
        unrelated.toast = Some("已复制绝对路径".into());
        unrelated.inspector_tab = InspectorTab::Changes;
        unrelated.selected_file = Some("x.rs".into());
        assert_eq!(
            body_version(&unrelated, dark, false),
            base,
            "typing, toasts and inspector state reuse the cached tree"
        );

        let mut titled = crate::state::test_state();
        titled.snapshot.threads[0].title.push_str(" · 新");
        assert_ne!(
            body_version(&titled, dark, false),
            base,
            "a changed thread title invalidates the tree"
        );

        let mut unread = crate::state::test_state();
        unread.snapshot.threads[0].unread = !unread.snapshot.threads[0].unread;
        assert_ne!(
            body_version(&unread, dark, false),
            base,
            "an unread flip invalidates the tree"
        );

        assert_ne!(
            body_version(&state, crate::theme::tokens(false), false),
            base,
            "a theme flip invalidates the tree"
        );
        assert_ne!(
            body_version(&state, dark, true),
            base,
            "a compact resize invalidates the tree"
        );
    }
}
