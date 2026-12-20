//! Left sidebar: brand row, search, workspace tree with sessions, attention view and footer.

use std::collections::HashMap;

use cdx_contract::{ThreadId, ThreadSummary};
use rune::{El, ScrollSpec, col, el, row, text};
use rune_kit::{Kit, TextInput, glyphs};

use super::sidebar_menu;
use super::widgets::{dot, hline, icon_button, state_dot, status_color, status_label};
use crate::state::State;
use crate::theme::{Radii, Tokens};
use crate::workspace_tree::{
    build_attention_groups, build_workspace_nodes, WorkspaceNode, WorkspaceViewMode,
};

pub const RAIL_W: f32 = 56.0;
const TITLEBAR_H: f32 = 40.0;
const ROW_H: f32 = 30.0;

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

pub fn build(s: &State, k: &Kit, t: &Tokens, width: f32, layer: &mut Vec<El>) -> El {
    let body: El = if s.snapshot.workspaces.is_empty() {
        empty_hint(k, t)
    } else if s.scene == crate::Scene::Loading {
        skeleton(k, t)
    } else {
        workspace_body(s, k, t, layer)
    };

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
                .px(8.0)
                .pt(4.0)
                .pb(8.0)
                .child(body),
        )
        .child(hline(t).key("sidebar-footer-line"))
        .child(footer(s, k, t))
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
        .child(icon_button("ws-new-thread", &glyphs::PLUS, "新对话", t, |s: &mut State| {
            s.create_thread();
        }))
        .child(icon_button("ws-add", &glyphs::PLUS, "添加工作区", t, |s: &mut State| {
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

fn workspace_body(s: &State, k: &Kit, t: &Tokens, layer: &mut Vec<El>) -> El {
    if s.workspace_view == WorkspaceViewMode::Attention {
        return attention_view(s, k, t, layer);
    }

    let query = s.search.text.trim();
    let nodes = build_workspace_nodes(
        &s.snapshot.workspaces,
        &s.snapshot.threads,
        s.workspace_view,
        s.workspace_sort,
        s.session_limit,
        query,
        s.active_thread.as_ref(),
    );
    if nodes.is_empty() && !query.is_empty() {
        return no_matches(k, t);
    }

    let threads: HashMap<&ThreadId, &ThreadSummary> =
        s.snapshot.threads.iter().map(|thread| (&thread.id, thread)).collect();
    let mut list = col().key("ws-list").w_full().gap(2.0);
    for node in &nodes {
        list = list.child(workspace_node(s, node, &threads, 0, k, t, layer));
    }
    list
}

fn workspace_node(
    s: &State,
    node: &WorkspaceNode,
    threads: &HashMap<&ThreadId, &ThreadSummary>,
    depth: usize,
    k: &Kit,
    t: &Tokens,
    layer: &mut Vec<El>,
) -> El {
    let expanded = s.is_workspace_expanded(&node.path);
    let selected = node
        .workspace_id
        .as_ref()
        .is_some_and(|id| s.active_ws.as_ref() == Some(id));
    let key_id = node
        .workspace_id
        .as_ref()
        .map(|id| id.0.clone())
        .unwrap_or_else(|| node.path.clone());
    let path = node.path.clone();
    let mut row0 = row()
        .key(format!("ws-node-{key_id}"))
        .w_full()
        .h(ROW_H)
        .pl(6.0 + depth as f32 * 12.0)
        .pr(4.0)
        .gap(5.0)
        .center_y()
        .radius(Radii::SM)
        .fill(if selected { t.layer_2 } else { t.bg_sidebar })
        .hover(t.hover)
        .press(t.active)
        .focusable(true)
        .role("button")
        .label(format!("工作区 {}", node.name))
        .on_press(move |s: &mut State| s.toggle_workspace_node(&path))
        .child(
            rune::icon(
                if expanded { &glyphs::CHEVRON_DOWN } else { &glyphs::CHEVRON_RIGHT },
                12.0,
            )
            .color(t.text_4),
        )
        .child(
            text(node.name.clone())
                .font(k.ty.small_medium)
                .color(if selected { t.text_1 } else { t.text_3 })
                .truncate()
                .grow(1.0)
                .shrink()
                .min_w(0.0),
        )
        .child(
            text(count_label(node.shown_total, node.candidate_total))
                .font(k.ty.small)
                .color(t.text_4),
        );

    if let Some(id) = node.workspace_id.clone() {
        let plus_id = id.clone();
        row0 = row0.child(compact_add_button(
            format!("ws-node-new-{}", id.0),
            "在此工作区新建会话",
            t,
            move |s: &mut State| s.create_thread_in(plus_id.clone()),
        ));
        row0 = row0.child(sidebar_menu::workspace_menu(
            s,
            k,
            t,
            id,
            node.pinned,
            layer,
        ));
    }

    let mut group = col().key(format!("ws-group-{key_id}")).w_full().gap(2.0);
    group = group.child(row0);
    if expanded {
        for child in &node.children {
            group = group.child(workspace_node(s, child, threads, depth + 1, k, t, layer));
        }
        for thread_id in &node.threads {
            if let Some(thread) = threads.get(thread_id) {
                group = group.child(thread_row(s, thread, None, k, t, layer));
            }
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

fn count_label(shown: usize, total: usize) -> String {
    if total > shown { format!("{shown}/{total}") } else { shown.to_string() }
}

fn attention_view(s: &State, k: &Kit, t: &Tokens, layer: &mut Vec<El>) -> El {
    let groups = build_attention_groups(
        &s.snapshot.threads,
        &s.search.text,
        s.active_thread.as_ref(),
        &s.attention_read_queue,
    );
    if groups.is_empty() {
        if !s.search.text.trim().is_empty() {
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
                section = section.child(thread_row(s, thread, workspace, k, t, layer));
            }
        }
        out = out.child(section.key(format!("attention-group-{:?}", group.kind)));
    }
    out
}

fn thread_row(
    s: &State,
    th: &ThreadSummary,
    workspace: Option<&str>,
    k: &Kit,
    t: &Tokens,
    layer: &mut Vec<El>,
) -> El {
    let selected = s.active_thread.as_ref() == Some(&th.id);
    let id = th.id.clone();
    let mut r = row()
        .key(format!("thread-{}", th.id))
        .w_full()
        .h(ROW_H)
        .pl(10.0)
        .pr(4.0)
        .gap(6.0)
        .center_y()
        .radius(Radii::SM)
        .fill(if selected { t.layer_2 } else { t.bg_sidebar })
        .hover(t.hover)
        .press(t.active)
        .focusable(true)
        .role("button")
        .label(format!("会话 {}", th.title))
        .on_press(move |s: &mut State| s.open_thread(id.clone()))
        .child(state_dot(th.status, t))
        .child(
            text(th.title.clone())
                .font(k.ty.ui)
                .color(if selected { t.text_1 } else { t.text_2 })
                .truncate()
                .grow(1.0)
                .shrink()
                .min_w(0.0),
        );
    if let Some(workspace) = workspace {
        r = r.child(text(workspace.to_owned()).font(k.ty.small).color(t.text_4));
    }
    if th.unread {
        r = r.child(dot(t.accent, 6.0));
    }
    if th.status.is_active() {
        r = r.child(dot(status_color(th.status, t), 5.0).help(status_label(th.status)));
    } else {
        r = r.child(text(th.updated_at.clone()).font(k.ty.small).color(t.text_4));
    }
    r.child(sidebar_menu::thread_menu(s, k, t, th.id.clone(), layer))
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
