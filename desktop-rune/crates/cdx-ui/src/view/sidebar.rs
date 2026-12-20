//! Left sidebar: brand row, search, workspace groups with their threads, footer.

use cdx_contract::{ThreadSummary, Workspace};
use rune::{El, ScrollSpec, col, el, row, text};
use rune_kit::{Kit, TextInput, glyphs};

use super::widgets::{dot, hline, icon_button, state_dot, status_color, status_label};
use crate::theme::{Radii, Tokens};
use crate::State;

const SIDEBAR_W: f32 = 264.0;
const RAIL_W: f32 = 56.0;
const TITLEBAR_H: f32 = 40.0;
const ROW_H: f32 = 30.0;

/// Narrow-window rail (window < 900 pt): icons only, so the transcript keeps its width.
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
                .on_press(move |s: &mut State| s.active_ws = Some(id.clone()))
                .child(text(initial).font(k.ty.small_medium).color(t.text_1)),
        );
    }
    col()
        .key("sidebar-rail")
        .w(RAIL_W)
        .h_full()
        .fill(t.bg_sidebar)
        .items_center()
        .child(el().h(TITLEBAR_H))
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

pub fn build(s: &State, k: &Kit, t: &Tokens) -> El {
    let q = s.search.text.trim().to_lowercase();
    let matches = |t0: &ThreadSummary| q.is_empty() || t0.title.to_lowercase().contains(&q);

    let mut list = col().key("ws-list").w_full().gap(2.0);
    for ws in &s.snapshot.workspaces {
        list = list.child(workspace_group(s, ws, k, t, &matches));
    }

    let body: El = if s.snapshot.workspaces.is_empty() {
        empty_hint(k, t)
    } else if s.scene == crate::Scene::Loading {
        skeleton(k, t)
    } else {
        let threads: Vec<&ThreadSummary> = s.snapshot.threads.iter().filter(|x| matches(x)).collect();
        if threads.is_empty() && !q.is_empty() {
            col().w_full().padding(12.0).child(text("没有匹配的会话").font(k.ty.text_small).color(t.text_4))
        } else if threads.is_empty() {
            // Workspaces exist but every group is empty; show the groups anyway (below).
            list
        } else {
            list
        }
    };

    col()
        .key("sidebar")
        .w(SIDEBAR_W)
        .h_full()
        .fill(t.bg_sidebar)
        .child(el().h(TITLEBAR_H))
        .child(header(s, k, t))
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
        .child(hline(t))
        .child(footer(s, k, t))
}

fn header(s: &State, k: &Kit, t: &Tokens) -> El {
    let count = format!("{} 个工作区", s.snapshot.workspaces.len());
    row()
        .key("sidebar-header")
        .w_full()
        .px(14.0)
        .h(30.0)
        .center_y()
        .gap(4.0)
        .child(text("工作区").font(k.ty.small_medium).color(t.text_4).grow(1.0).help(count))
        .child(icon_button("ws-add", &glyphs::PLUS, "添加工作区", t, |s: &mut State| {
            s.dialog = Some(crate::DialogKind::AddWorkspace);
        }))
        .child(icon_button("ws-refresh", &glyphs::CHEVRON_DOWN, "刷新", t, |s: &mut State| {
            s.dispatch(cdx_contract::Command::Bootstrap);
        }))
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

fn workspace_group<'a>(
    s: &State,
    ws: &Workspace,
    k: &Kit,
    t: &Tokens,
    matches: &impl Fn(&ThreadSummary) -> bool,
) -> El {
    let selected_ws = s.active_ws.as_ref() == Some(&ws.id);
    let mut group = col().key(format!("group-{}", ws.id)).w_full().gap(2.0);

    let ws_id = ws.id.clone();
    let ws_name = ws.name.clone();
    let ws_row = row()
        .key(format!("ws-{}", ws.id))
        .w_full()
        .h(28.0)
        .px(8.0)
        .gap(6.0)
        .center_y()
        .radius(Radii::SM)
        .hover(t.hover)
        .focusable(true)
        .role("button")
        .label(format!("工作区 {}", ws.name))
        .on_press(move |s: &mut State| s.active_ws = Some(ws_id.clone()))
        .child(rune::icon(&glyphs::CHEVRON_DOWN, 12.0).color(t.text_4))
        .child(
            text(ws.name.clone())
                .font(k.ty.small_medium)
                .color(if selected_ws { t.text_1 } else { t.text_3 })
                .truncate()
                .grow(1.0)
                .shrink()
                .min_w(0.0),
        )
        .child(text(ws.thread_count.to_string()).font(k.ty.small).color(t.text_4));
    group = group.child(ws_row);

    let threads: Vec<&ThreadSummary> = s
        .snapshot
        .threads
        .iter()
        .filter(|x| x.workspace_id == ws.id && matches(x))
        .collect();
    for th in threads {
        group = group.child(thread_row(s, th, k, t));
    }
    let _ = ws_name;
    group
}

fn thread_row(s: &State, th: &ThreadSummary, k: &Kit, t: &Tokens) -> El {
    let selected = s.active_thread.as_ref() == Some(&th.id);
    let id = th.id.clone();
    let mut r = row()
        .key(format!("thread-{}", th.id))
        .w_full()
        .h(ROW_H)
        .px(10.0)
        .gap(8.0)
        .center_y()
        .radius(Radii::SM)
        .fill(if selected { t.layer_2 } else { t.bg_sidebar })
        .hover(if selected { t.hover } else { t.hover })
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
    if th.unread {
        r = r.child(dot(t.accent, 6.0));
    }
    if th.status.is_active() {
        r = r.child(dot(status_color(th.status, t), 5.0).help(status_label(th.status)));
    } else {
        r = r.child(text(th.updated_at.clone()).font(k.ty.small).color(t.text_4));
    }
    r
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
        .child(
            el()
                .key("theme-toggle")
                .role("button")
                .label("切换深浅主题")
                .focusable(true)
                .h(24.0)
                .px(8.0)
                .radius(Radii::PILL)
                .center()
                .fill(t.layer_1)
                .hover(t.hover)
                .on_press(|s: &mut State| {
                    let cur = s.theme_override.unwrap_or(false);
                    s.theme_override = Some(!cur);
                })
                .child(text(if t.dark { "深色" } else { "浅色" }).font(k.ty.small).color(t.text_2)),
        )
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
