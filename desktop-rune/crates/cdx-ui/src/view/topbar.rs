//! Main-column top bar: thread title, branch chip, status, step pips and view toggles.

use rune::{El, col, el, row, text};
use rune_kit::Kit;

use super::shell::MEDIUM;
use super::widgets::{BRANCH, PANEL_LEFT, PANEL_RIGHT, chip, dot, state_dot, status_label, toggle_icon_button};
use crate::theme::{Radii, Tokens};
use crate::{Scene, State};

pub fn build(s: &State, k: &Kit, t: &Tokens, w: f32) -> El {
    let title = s
        .thread
        .as_ref()
        .map(|th| th.title.clone())
        .unwrap_or_else(|| match s.scene {
            Scene::Empty => "CDX".to_owned(),
            _ => "未选择会话".to_owned(),
        });

    let status = s.thread.as_ref().map(|th| th.status).unwrap_or(cdx_contract::ThreadStatus::Idle);

    // The bar is a window drag region; buttons and chips inside keep their own presses.
    let mut bar = row().key("topbar").w_full().h(46.0).px(16.0).gap(10.0).center_y().window_drag();
    bar = bar
        .child(toggle_icon_button("sidebar-toggle", &PANEL_LEFT, "显示/隐藏左栏", s.sidebar_open, t, |s: &mut State| {
            s.sidebar_open = !s.sidebar_open;
        }))
        .child(text(title).font(k.ty.body_medium).color(t.text_1).truncate().shrink().min_w(0.0));

    if let Some(thread) = &s.thread {
        if let Some(git) = &thread.git {
            let mut branch = chip(
                "branch-chip",
                &BRANCH,
                git.branch.clone(),
                t,
                k,
            );
            let _ = &mut branch;
            bar = bar.child(branch);
            if git.dirty {
                bar = bar.child(dot(t.warn, 6.0).help("工作区有未提交的更改"));
            }
            if git.ahead > 0 {
                bar = bar.child(text(format!("↑{}", git.ahead)).font(k.ty.small).color(t.text_4));
            }
            if git.behind > 0 {
                bar = bar.child(text(format!("↓{}", git.behind)).font(k.ty.small).color(t.text_4));
            }
        }
    }

    bar = bar.child(el().grow(1.0));

    // Step pips: 思考 → 工具 → 回复.
    bar = bar.child(steps(s, t));

    bar = bar
        .child(
            row()
                .key("status-chip")
                .h(24.0)
                .px(8.0)
                .gap(6.0)
                .center_y()
                .radius(Radii::PILL)
                .fill(t.layer_1)
                .border(0.5, t.border_2)
                .child(state_dot(status, t))
                .child(text(status_label(status)).font(k.ty.small).color(t.text_2)),
        )
        .child(toggle_icon_button(
            "inspector-toggle",
            &PANEL_RIGHT,
            "显示/隐藏右栏  ⌘I",
            s.inspector_open && w >= MEDIUM,
            t,
            |s: &mut State| {
                s.inspector_open = !s.inspector_open;
            },
        ));
    bar
}

fn steps(s: &State, t: &Tokens) -> El {
    let active = match s.thread.as_ref().map(|th| th.status) {
        Some(cdx_contract::ThreadStatus::Running) => 1usize,
        Some(cdx_contract::ThreadStatus::WaitingApproval) => 1,
        Some(cdx_contract::ThreadStatus::WaitingInput) => 2,
        _ => 2,
    };
    let mut row0 = row().key("steps").gap(4.0).center_y();
    for i in 0..3 {
        let color = if i < active {
            t.text_3
        } else if i == active {
            t.accent
        } else {
            t.idle
        };
        row0 = row0.child(el().size(6.0, 6.0).radius(3.0).fill(color));
        if i < 2 {
            row0 = row0.child(el().w(14.0).h(1.0).fill(t.border_2));
        }
    }
    let _ = col();
    row0
}
