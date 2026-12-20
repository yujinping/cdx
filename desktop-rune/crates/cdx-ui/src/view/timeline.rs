//! Conversation timeline: user bubble, markdown, reasoning, tool cards, approval cards,
//! file-change cards with inline diff. Plus the loading / empty / error states.

use cdx_contract::{
    ApprovalDecision, ApprovalKind, Command, DiffLine, DiffLineKind, FileDiff, Item, Thread, ThreadStatus, Turn,
};
use rune::{El, ScrollSpec, col, el, row, text};
use rune_kit::{Button, ButtonVariant, ControlSize, Kit, Markdown, glyphs};

use super::widgets::{dot, hline, pill, state_dot};
use crate::theme::{Radii, Tokens};
use crate::{Scene, State};

pub fn build(s: &State, k: &Kit, t: &Tokens) -> El {
    let viewport = col()
        .key("transcript")
        .w_full()
        .grow(1.0)
        .min_h(0.0)
        .scroll(ScrollSpec::stick_bottom());

    let content = match s.scene {
        Scene::Empty => empty_state(k, t),
        Scene::Loading => loading_state(k, t),
        Scene::Error => error_state(k, t),
        _ => match &s.thread {
            Some(thread) => thread_view(thread, s, k, t),
            None => no_thread_state(s, k, t),
        },
    };

    viewport.child(col().w_full().items_center().px(24.0).py(20.0).child(content))
}

fn thread_view(thread: &Thread, s: &State, k: &Kit, t: &Tokens) -> El {
    let mut col0 = col().key("turns").w_full().max_w(760.0).gap(22.0);
    for turn in &thread.turns {
        col0 = col0.child(turn_view(turn, s, k, t));
    }
    col0
}

fn turn_view(turn: &Turn, s: &State, k: &Kit, t: &Tokens) -> El {
    let mut c = col().key(format!("turn-{}", turn.id)).w_full().gap(12.0);
    if let Some(user) = &turn.user {
        c = c.child(user_bubble(user, k, t));
    }
    for (i, item) in turn.items.iter().enumerate() {
        c = c.child(item_view(item, s, i, k, t));
    }
    c
}

fn user_bubble(content: &str, k: &Kit, t: &Tokens) -> El {
    row().key("user-row").w_full().justify_end().child(
        el()
            .max_w(560.0)
            .px(14.0)
            .py(10.0)
            .radius(Radii::LG)
            .fill(t.layer_2)
            .border(0.5, t.border_2)
            .child(text(content.to_owned()).font(k.ty.body).color(t.text_1).wrap()),
    )
}

fn item_view(item: &Item, s: &State, index: usize, k: &Kit, t: &Tokens) -> El {
    let key = format!("item-{index}");
    match item {
        Item::UserMessage { text: body, .. } => user_bubble(body, k, t).key(key),
        Item::AgentMessage { text: body } => col()
            .key(key)
            .w_full()
            .child(Markdown::new(body.as_str()).build(k)),
        Item::Reasoning { text: body } => reasoning_card(body, k, t).key(key),
        Item::CommandExecution { command, output, exit, running } => {
            command_card(command, output, *exit, *running, k, t).key(key)
        }
        Item::FileChange { files } => file_change_card(files, k, t).key(key),
        Item::ApprovalRequest { id, kind, command, detail } => {
            approval_card(id, *kind, command, detail, s.approval_is_pending(id), k, t).key(key)
        }
        Item::UserInputRequest { id, prompt } => user_input_card(id, prompt, k, t).key(key),
        Item::Error { message } => error_card(message, k, t).key(key),
        _ => el().key(key),
    }
}

fn reasoning_card(body: &str, k: &Kit, t: &Tokens) -> El {
    row()
        .w_full()
        .px(12.0)
        .py(8.0)
        .gap(8.0)
        .center_y()
        .radius(Radii::MD)
        .fill(t.layer_1)
        .border(0.5, t.border_1)
        .child(rune::icon(&glyphs::CHEVRON_RIGHT, 12.0).color(t.text_4))
        .child(text("思考过程").font(k.ty.small_medium).color(t.text_3))
        .child(
            text(body.replacen('\n', " ", 1))
                .font(k.ty.text_small)
                .color(t.text_4)
                .truncate()
                .grow(1.0)
                .shrink()
                .min_w(0.0),
        )
}

fn command_card(command: &str, output: &str, exit: Option<i32>, running: bool, k: &Kit, t: &Tokens) -> El {
    let (dot_color, status_text) = if running {
        (t.accent, "运行中".to_owned())
    } else {
        match exit {
            Some(0) => (t.success, "完成".to_owned()),
            Some(code) => (t.error, format!("退出 {code}")),
            None => (t.text_4, "已停止".to_owned()),
        }
    };
    let mut card = col()
        .w_full()
        .radius(Radii::MD)
        .fill(t.code_bg)
        .border(0.5, t.border_2)
        .child(
            row()
                // header strip
                .w_full()
                .h(32.0)
                .px(12.0)
                .gap(8.0)
                .center_y()
                .fill(t.code_banner)
                .child(dot(dot_color, 6.0))
                .child(text("终端").font(k.ty.small_medium).color(t.text_3))
                .child(
                    text(command.to_owned())
                        .font(k.ty.mono)
                        .color(t.text_2)
                        .truncate()
                        .grow(1.0)
                        .shrink()
                        .min_w(0.0),
                )
                .child(text(status_text).font(k.ty.small).color(dot_color)),
        )
        .child(hline(t));
    if !output.is_empty() {
        card = card.child(
            col()
                .w_full()
                .px(12.0)
                .py(8.0)
                .child(text(output.to_owned()).font(k.ty.mono).color(t.text_3).wrap()),
        );
    }
    card
}

fn file_change_card(files: &[FileDiff], k: &Kit, t: &Tokens) -> El {
    let added: u32 = files.iter().map(|f| f.added).sum();
    let removed: u32 = files.iter().map(|f| f.removed).sum();
    let mut card = col()
        .w_full()
        .radius(Radii::MD)
        .fill(t.layer_1)
        .border(0.5, t.border_2)
        .child(
            row()
                .w_full()
                .h(34.0)
                .px(12.0)
                .gap(8.0)
                .center_y()
                .child(rune::icon(&glyphs::FILE_CODE, 14.0).color(t.text_3))
                .child(text(format!("已更改 {} 个文件", files.len())).font(k.ty.small_medium).color(t.text_2))
                .child(el().grow(1.0))
                .child(text(format!("+{added}")).font(k.ty.small_medium).color(t.success))
                .child(text(format!("−{removed}")).font(k.ty.small_medium).color(t.error)),
        )
        .child(hline(t));

    for (fi, file) in files.iter().enumerate() {
        if fi > 0 {
            card = card.child(hline(t));
        }
        card = card.child(
            row()
                .key(format!("fc-file-{fi}"))
                .w_full()
                .h(30.0)
                .px(12.0)
                .gap(8.0)
                .center_y()
                .child(rune::icon(&glyphs::FILE_TEXT, 13.0).color(t.text_4))
                .child(
                    text(file.path.clone())
                        .font(k.ty.mono)
                        .color(t.text_2)
                        .truncate()
                        .grow(1.0)
                        .shrink()
                        .min_w(0.0),
                )
                .child(text(format!("+{}", file.added)).font(k.ty.small).color(t.success))
                .child(text(format!("−{}", file.removed)).font(k.ty.small).color(t.error)),
        );
        if fi == 0 && !file.hunks.is_empty() {
            card = card.child(diff_block(file, k, t));
        }
    }
    card
}

pub fn diff_block(file: &FileDiff, k: &Kit, t: &Tokens) -> El {
    let mut d = col().w_full().fill(t.code_bg);
    for hunk in &file.hunks {
        d = d.child(
            el()
                .px(12.0)
                .py(4.0)
                .fill(t.code_banner)
                .child(text(hunk.header.clone()).font(k.ty.mono).color(t.text_4)),
        );
        for line in &hunk.lines {
            d = d.child(diff_line(line, k, t));
        }
    }
    d
}

fn diff_line(line: &DiffLine, k: &Kit, t: &Tokens) -> El {
    let (bg, gutter_bg, sign, mark) = match line.kind {
        DiffLineKind::Add => (t.diff_add_bg, t.diff_add_gutter, "+", t.diff_add_mark),
        DiffLineKind::Del => (t.diff_del_bg, t.diff_del_gutter, "-", t.diff_del_mark),
        DiffLineKind::Ctx => (t.code_bg, t.code_bg, " ", t.text_4),
    };
    row()
        .w_full()
        .h(19.0)
        .fill(bg)
        .child(
            el()
                .w(38.0)
                .h_full()
                .fill(gutter_bg)
                .justify_end()
                .center_y()
                .pr(6.0)
                .child(text(line.old_line.map(|n| n.to_string()).unwrap_or_default()).font(k.ty.mono).color(t.text_4)),
        )
        .child(
            el()
                .w(38.0)
                .h_full()
                .fill(gutter_bg)
                .justify_end()
                .center_y()
                .pr(6.0)
                .child(text(line.new_line.map(|n| n.to_string()).unwrap_or_default()).font(k.ty.mono).color(t.text_4)),
        )
        .child(
            el()
                .w(18.0)
                .h_full()
                .center()
                .child(text(sign).font(k.ty.mono).color(mark)),
        )
        .child(
            text(line.text.clone())
                .font(k.ty.mono)
                .color(t.text_2)
                .truncate()
                .grow(1.0)
                .shrink()
                .min_w(0.0),
        )
}

fn approval_card(
    id: &str,
    kind: ApprovalKind,
    command: &str,
    detail: &str,
    disabled: bool,
    k: &Kit,
    t: &Tokens,
) -> El {
    let title = match kind {
        ApprovalKind::Command => "需要你批准运行命令",
        ApprovalKind::FileChange => "需要你批准修改文件",
        ApprovalKind::Network => "需要你批准访问网络",
        _ => "需要你的批准",
    };
    let req = id.to_owned();
    let req2 = id.to_owned();
    let req3 = id.to_owned();
    col()
        .w_full()
        .radius(Radii::LG)
        .fill(t.layer_1)
        .border(1.0, t.warn.alpha(0.45))
        .child(
            row()
                .w_full()
                .px(14.0)
                .pt(12.0)
                .gap(8.0)
                .center_y()
                .child(rune::icon(&glyphs::WARNING, 15.0).color(t.warn))
                .child(text(title).font(k.ty.ui_medium).color(t.text_1).grow(1.0))
                .child(pill("等待审批", t.warn, t.warn.alpha(0.14), k)),
        )
        .child(
            col()
                .w_full()
                .px(14.0)
                .pt(10.0)
                .child(
                    el()
                        .w_full()
                        .px(10.0)
                        .py(8.0)
                        .radius(Radii::SM)
                        .fill(t.code_bg)
                        .border(0.5, t.border_2)
                        .child(text(command.to_owned()).font(k.ty.mono).color(t.text_1).wrap()),
                ),
        )
        .child(
            col()
                .w_full()
                .px(14.0)
                .pt(8.0)
                .child(text(detail.to_owned()).font(k.ty.text_small).color(t.text_2).wrap()),
        )
        .child(
            row()
                .w_full()
                .px(14.0)
                .py(12.0)
                .gap(8.0)
                .justify_end()
                .child(
                    Button::new("拒绝")
                        .variant(ButtonVariant::Ghost)
                        .control_size(ControlSize::Regular)
                        .on_press(move |s: &mut State| s.respond_approval(&req, ApprovalDecision::Reject))
                        .disabled(disabled)
                        .build(k)
                        .key("approval-reject"),
                )
                .child(
                    Button::new("始终允许")
                        .variant(ButtonVariant::Outline)
                        .control_size(ControlSize::Regular)
                        .on_press(move |s: &mut State| s.respond_approval(&req2, ApprovalDecision::AllowAlways))
                        .disabled(disabled)
                        .build(k)
                        .key("approval-always"),
                )
                .child(
                    Button::new("允许")
                        .variant(ButtonVariant::Contrast)
                        .control_size(ControlSize::Regular)
                        .on_press(move |s: &mut State| s.respond_approval(&req3, ApprovalDecision::Allow))
                        .disabled(disabled)
                        .build(k)
                        .key("approval-allow"),
                ),
        )
}

fn user_input_card(_id: &str, prompt: &str, k: &Kit, t: &Tokens) -> El {
    col()
        .w_full()
        .radius(Radii::LG)
        .fill(t.layer_1)
        .border(1.0, t.accent.alpha(0.4))
        .px(14.0)
        .py(12.0)
        .gap(6.0)
        .child(text("等待你的回答").font(k.ty.small_medium).color(t.accent))
        .child(text(prompt.to_owned()).font(k.ty.ui).color(t.text_1).wrap())
}

fn error_card(message: &str, k: &Kit, t: &Tokens) -> El {
    row()
        .w_full()
        .px(12.0)
        .py(10.0)
        .gap(8.0)
        .center_y()
        .radius(Radii::MD)
        .fill(t.error.alpha(0.10))
        .border(0.5, t.error.alpha(0.35))
        .child(rune::icon(&glyphs::CIRCLE_X, 14.0).color(t.error))
        .child(text(message.to_owned()).font(k.ty.text_small).color(t.text_1).wrap().grow(1.0))
}

// ---------------------------------------------------------------------------
// Whole-transcript states
// ---------------------------------------------------------------------------

fn loading_state(k: &Kit, t: &Tokens) -> El {
    let mut out = col().key("loading-state").w_full().max_w(760.0).gap(14.0);
    for i in 0..4 {
        let w = [620.0f32, 480.0, 560.0, 360.0][i];
        out = out.child(
            row().w_full().gap(10.0).child(dot(t.layer_2, 10.0)).child(
                el().w(w.min(700.0)).h(12.0).radius(Radii::SM).fill(t.layer_2),
            ),
        );
    }
    let _ = k;
    out
}

fn empty_state(k: &Kit, t: &Tokens) -> El {
    col()
        .key("empty-state")
        .w_full()
        .max_w(420.0)
        .gap(10.0)
        .items_center()
        .pt(60.0)
        .child(
            el()
                .size(44.0, 44.0)
                .radius(Radii::MD)
                .center()
                .fill(t.layer_1)
                .border(0.5, t.border_2)
                .child(rune::icon(&glyphs::FOLDER, 20.0).color(t.text_3)),
        )
        .child(text("开始使用 CDX 桌面").font(crate::theme::title_style()).color(t.text_1))
        .child(
            text("还没有工作区。添加一个本地目录，就能在这里开新会话。")
                .font(k.ty.body)
                .color(t.text_3)
                .wrap(),
        )
        .child(
            Button::new("添加工作区")
                .variant(ButtonVariant::Contrast)
                .control_size(ControlSize::Regular)
                .on_press(|s: &mut State| s.dialog = Some(crate::DialogKind::AddWorkspace))
                .build(k)
                .key("empty-add-workspace"),
        )
}

fn error_state(k: &Kit, t: &Tokens) -> El {
    col()
        .key("error-state")
        .w_full()
        .max_w(460.0)
        .gap(10.0)
        .items_center()
        .pt(60.0)
        .child(rune::icon(&glyphs::WARNING, 22.0).color(t.error))
        .child(text("无法连接到 codex app-server").font(crate::theme::title_style()).color(t.text_1))
        .child(
            text("请确认本机已安装 `codex` 并且 `codex app-server` 可以启动。")
                .font(k.ty.body)
                .color(t.text_3)
                .wrap(),
        )
        .child(
            Button::new("重试")
                .variant(ButtonVariant::Contrast)
                .control_size(ControlSize::Regular)
                .on_press(|s: &mut State| {
                    s.scene = Scene::Main;
                    s.dispatch(Command::Bootstrap);
                })
                .build(k)
                .key("error-retry"),
        )
}

fn no_thread_state(s: &State, k: &Kit, t: &Tokens) -> El {
    let _ = s;
    col()
        .w_full()
        .max_w(420.0)
        .gap(8.0)
        .items_center()
        .pt(60.0)
        .child(rune::icon(&glyphs::FILE_TEXT, 22.0).color(t.text_4))
        .child(text("选择一个会话，或新建一个").font(k.ty.ui).color(t.text_3))
        .child(state_dot(ThreadStatus::Idle, t))
}
