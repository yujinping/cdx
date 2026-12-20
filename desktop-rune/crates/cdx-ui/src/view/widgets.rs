//! Small shared building blocks: hairlines, status dots, icon buttons, pills.

// Shared glyph and drawing helpers kept for the full spec surface.
#![allow(dead_code)]

use cdx_contract::ThreadStatus;
use rune::{Color, El, Icon, el, row, text};
use rune_kit::Kit;

use crate::State;
use crate::theme::{Radii, Tokens};

pub fn hline(t: &Tokens) -> El {
    el().w_full().h(1.0).fill(t.border_1)
}

pub fn vline(t: &Tokens) -> El {
    el().w(1.0).h_full().fill(t.border_1)
}

pub fn dot(color: Color, size: f32) -> El {
    el().size(size, size).radius(size / 2.0).fill(color)
}

/// Status colour per the dsh state tokens (idle / accent / warn / done / error).
pub fn status_color(status: ThreadStatus, t: &Tokens) -> Color {
    match status {
        ThreadStatus::Idle => t.idle,
        ThreadStatus::Running => t.accent,
        ThreadStatus::WaitingApproval => t.warn,
        ThreadStatus::WaitingInput => t.done,
        ThreadStatus::Error => t.error,
    }
}

pub fn status_label(status: ThreadStatus) -> &'static str {
    match status {
        ThreadStatus::Idle => "空闲",
        ThreadStatus::Running => "运行中",
        ThreadStatus::WaitingApproval => "等待审批",
        ThreadStatus::WaitingInput => "等待输入",
        ThreadStatus::Error => "出错",
    }
}

/// 28×28 ghost icon button, radius 8, hover/press wash (dsh icon button geometry).
pub fn icon_button(
    key: impl Into<String>,
    icon: &'static Icon,
    label: &str,
    t: &Tokens,
    on_press: impl Fn(&mut State) + 'static,
) -> El {
    let key: String = key.into();
    el()
        .key(key)
        .role("button")
        .label(label.to_owned())
        .focusable(true)
        .size(28.0, 28.0)
        .radius(Radii::SM)
        .center()
        .hover(t.hover)
        .press(t.active)
        .on_press(on_press)
        .child(rune::icon(icon, 16.0).color(t.text_2))
}

/// 28×28 topbar toggle button: same geometry as [`icon_button`], with a selected wash that
/// mirrors [`toolbar_button`] so drawer toggles read as on/off.
pub fn toggle_icon_button(
    key: impl Into<String>,
    icon: &'static Icon,
    label: &str,
    selected: bool,
    t: &Tokens,
    on_press: impl Fn(&mut State) + 'static,
) -> El {
    let key: String = key.into();
    let mut btn = el()
        .key(key)
        .role("button")
        .label(label.to_owned())
        .focusable(true)
        .size(28.0, 28.0)
        .radius(Radii::SM)
        .center()
        .hover(t.hover)
        .press(t.active)
        .on_press(on_press);
    if selected {
        btn = btn.fill(t.layer_2);
    }
    btn.child(rune::icon(icon, 16.0).color(if selected { t.text_1 } else { t.text_2 }))
}

/// 32×32 toolbar icon button with an optional selected wash. The selected state paints the
/// dsh layer-2 fill and text-1 icon without changing the button's geometry.
pub fn toolbar_button(
    key: impl Into<String>,
    icon: &'static Icon,
    label: &str,
    selected: bool,
    t: &Tokens,
    on_press: impl Fn(&mut State) + 'static,
) -> El {
    let key: String = key.into();
    let mut btn = el()
        .key(key)
        .role("button")
        .label(label.to_owned())
        .help(label.to_owned())
        .focusable(true)
        .size(32.0, 32.0)
        .radius(Radii::SM)
        .center()
        .hover(t.hover)
        .press(t.active)
        .on_press(on_press);
    if selected {
        btn = btn.fill(t.layer_2);
    }
    btn.child(rune::icon(icon, 16.0).color(if selected { t.text_1 } else { t.text_3 }))
}

/// A capped pill label (11/16, radius 999).
pub fn pill(label: impl Into<String>, fg: Color, bg: Color, k: &Kit) -> El {
    el()
        .h(20.0)
        .px(8.0)
        .radius(Radii::PILL)
        .center()
        .fill(bg)
        .child(text(label.into()).font(k.ty.small_medium).color(fg))
}

pub fn chip(key: impl Into<String>, icon: &'static Icon, label: impl Into<String>, t: &Tokens, k: &Kit) -> El {
    let key: String = key.into();
    row()
        .key(key)
        .h(24.0)
        .px(8.0)
        .gap(4.0)
        .center_y()
        .radius(Radii::PILL)
        .fill(t.layer_1)
        .border(0.5, t.border_2)
        .child(rune::icon(icon, 12.0).color(t.text_3))
        .child(text(label.into()).font(k.ty.small).color(t.text_2))
}

/// A 6px status dot with a soft 10px slot (dsh StateDot).
pub fn state_dot(kind: ThreadStatus, t: &Tokens) -> El {
    el()
        .size(10.0, 10.0)
        .center()
        .child(dot(status_color(kind, t), 6.0))
}

/// Progress bar used in the overview tab.
pub fn bar(frac: f32, fill: Color, track: Color) -> El {
    let f = frac.clamp(0.0, 1.0);
    el()
        .w_full()
        .h(6.0)
        .radius(Radii::PILL)
        .fill(track)
        .child(el().w_frac(f).h(6.0).radius(Radii::PILL).fill(fill))
}

// ---------------------------------------------------------------------------
// App glyphs not in rune-kit's built-in set (same 16-pt grid, 1.1 stroke).
// ---------------------------------------------------------------------------

/// Overflow "⋯" (three dots).
pub static DOTS: Icon = Icon {
    name: "cdx-dots",
    view: 16.0,
    body: r#"<circle cx="3.4" cy="8" r="1.05" fill="currentColor"/><circle cx="8" cy="8" r="1.05" fill="currentColor"/><circle cx="12.6" cy="8" r="1.05" fill="currentColor"/>"#,
};

/// Left-hand sidebar pane toggle (mirror of [`PANEL_RIGHT`]).
pub static PANEL_LEFT: Icon = Icon {
    name: "cdx-panel-left",
    view: 16.0,
    body: r#"<rect x="2" y="3" width="12" height="10" rx="2" stroke="currentColor" stroke-width="1.1" fill="none"/><path d="M6 3V13" stroke="currentColor" stroke-width="1.1"/>"#,
};

/// Right-hand inspector pane toggle.
pub static PANEL_RIGHT: Icon = Icon {
    name: "cdx-panel-right",
    view: 16.0,
    body: r#"<rect x="2" y="3" width="12" height="10" rx="2" stroke="currentColor" stroke-width="1.1" fill="none"/><path d="M10 3V13" stroke="currentColor" stroke-width="1.1"/>"#,
};

/// Sun (light theme).
pub static SUN: Icon = Icon {
    name: "cdx-sun",
    view: 16.0,
    body: r#"<circle cx="8" cy="8" r="3" stroke="currentColor" stroke-width="1.1" fill="none"/><path d="M8 1.5V3M8 13V14.5M1.5 8H3M13 8H14.5M3.4 3.4L4.5 4.5M11.5 11.5L12.6 12.6M12.6 3.4L11.5 4.5M4.5 11.5L3.4 12.6" stroke="currentColor" stroke-width="1.1" stroke-linecap="round"/>"#,
};

/// Crescent (dark theme).
pub static MOON: Icon = Icon {
    name: "cdx-moon",
    view: 16.0,
    body: r#"<path d="M12.8 10.2A5.5 5.5 0 0 1 5.8 3.2A5.6 5.6 0 1 0 12.8 10.2Z" stroke="currentColor" stroke-width="1.1" stroke-linejoin="round" fill="none"/>"#,
};

/// Send arrow (composer submit).
pub static SEND: Icon = Icon {
    name: "cdx-send",
    view: 16.0,
    body: r#"<path d="M8 12.5V4M4.2 7.6L8 3.8L11.8 7.6" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" fill="none"/>"#,
};

/// Stop square (interrupt a running turn).
pub static STOP: Icon = Icon {
    name: "cdx-stop",
    view: 16.0,
    body: r#"<rect x="4" y="4" width="8" height="8" rx="1.6" fill="currentColor"/>"#,
};

/// New conversation ("compose") glyph.
pub static COMPOSE: Icon = Icon {
    name: "cdx-compose",
    view: 16.0,
    body: r#"<path d="M9.2 2.8H4.2C3.3 2.8 2.6 3.5 2.6 4.4V11.8C2.6 12.7 3.3 13.4 4.2 13.4H11.6C12.5 13.4 13.2 12.7 13.2 11.8V6.8" stroke="currentColor" stroke-width="1.1" stroke-linecap="round" fill="none"/><path d="M11.4 2.2L13.8 4.6L8.2 10.2L5.6 10.6L6 8L11.4 2.2Z" stroke="currentColor" stroke-width="1.1" stroke-linejoin="round" fill="none"/>"#,
};

/// Git branch glyph.
pub static BRANCH: Icon = Icon {
    name: "cdx-branch",
    view: 16.0,
    body: r#"<circle cx="4.4" cy="3.6" r="1.6" stroke="currentColor" stroke-width="1.1" fill="none"/><circle cx="4.4" cy="12.4" r="1.6" stroke="currentColor" stroke-width="1.1" fill="none"/><circle cx="11.6" cy="5.4" r="1.6" stroke="currentColor" stroke-width="1.1" fill="none"/><path d="M4.4 5.2V10.8M11.6 7V8.2C11.6 9.6 10.6 10.6 9.2 10.6H4.4" stroke="currentColor" stroke-width="1.1" fill="none"/>"#,
};

/// Stacked layers (sessions / threads view).
pub static LAYERS: Icon = Icon {
    name: "cdx-layers",
    view: 16.0,
    body: r#"<path d="M8 2.2L13.8 5.1L8 8L2.2 5.1L8 2.2Z" stroke="currentColor" stroke-width="1.1" stroke-linejoin="round" fill="none"/><path d="M2.4 8.2L8 10.9L13.6 8.2" stroke="currentColor" stroke-width="1.1" stroke-linecap="round" stroke-linejoin="round" fill="none"/><path d="M2.4 11.1L8 13.8L13.6 11.1" stroke="currentColor" stroke-width="1.1" stroke-linecap="round" stroke-linejoin="round" fill="none"/>"#,
};

/// Document with add / remove marks (changed files).
pub static DIFF: Icon = Icon {
    name: "cdx-diff",
    view: 16.0,
    body: r#"<path d="M9.2 2.2H4.8C4 2.2 3.4 2.8 3.4 3.6V12.4C3.4 13.2 4 13.8 4.8 13.8H11.2C12 13.8 12.6 13.2 12.6 12.4V5.6L9.2 2.2Z" stroke="currentColor" stroke-width="1.1" stroke-linejoin="round" fill="none"/><path d="M9.2 2.2V5.6H12.6" stroke="currentColor" stroke-width="1.1" stroke-linejoin="round" fill="none"/><path d="M8 7.2V9.4M6.9 8.3H9.1" stroke="currentColor" stroke-width="1.1" stroke-linecap="round"/><path d="M6.9 11.6H9.1" stroke="currentColor" stroke-width="1.1" stroke-linecap="round"/>"#,
};

/// Four-tile grid (thread overview).
pub static GRID: Icon = Icon {
    name: "cdx-grid",
    view: 16.0,
    body: r#"<rect x="2.4" y="2.4" width="4.6" height="4.6" rx="1.1" stroke="currentColor" stroke-width="1.1" fill="none"/><rect x="9" y="2.4" width="4.6" height="4.6" rx="1.1" stroke="currentColor" stroke-width="1.1" fill="none"/><rect x="2.4" y="9" width="4.6" height="4.6" rx="1.1" stroke="currentColor" stroke-width="1.1" fill="none"/><rect x="9" y="9" width="4.6" height="4.6" rx="1.1" stroke="currentColor" stroke-width="1.1" fill="none"/>"#,
};
