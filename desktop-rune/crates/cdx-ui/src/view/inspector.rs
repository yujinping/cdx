//! Right-hand inspector: file tree, changed files with diff preview, and a thread overview.

use cdx_contract::FileNode;
use rune::{El, ScrollSpec, col, el, row, text};
use rune_kit::{Kit, SegmentedControl, Select, SelectOption, glyphs};

use super::sidebar_menu;
use super::timeline::diff_block;
use super::widgets::status_label;
use crate::theme::{Radii, Tokens};
use crate::{InspectorTab, Scene, State};

const ROW_H: f32 = 26.0;

pub fn build(s: &State, k: &Kit, t: &Tokens, width: f32, layer: &mut Vec<El>) -> El {
    let panel = col()
        .key("inspector")
        .w(width)
        .h_full()
        .min_h(0.0)
        .fill(t.bg_base)
        .child(header(s, k, t, layer))
        .child(tabs(s, k, t));

    let body = match s.inspector_tab {
        InspectorTab::Files => files_tab(s, k, t),
        InspectorTab::Changes => changes_tab(s, k, t),
        InspectorTab::Overview => overview_tab(s, k, t, layer),
    };
    panel.child(body)
}

fn header(s: &State, k: &Kit, t: &Tokens, layer: &mut Vec<El>) -> El {
    row()
        .key("inspector-header")
        .w_full()
        .h(46.0)
        .px(14.0)
        .gap(6.0)
        .center_y()
        .window_drag()
        .child(text("检查器").font(k.ty.small_medium).color(t.text_3).grow(1.0))
        .child(sidebar_menu::inspector_menu(s, k, t, layer))
}

fn tabs(s: &State, k: &Kit, t: &Tokens) -> El {
    let idx = match s.inspector_tab {
        InspectorTab::Files => 0,
        InspectorTab::Changes => 1,
        InspectorTab::Overview => 2,
    };
    let control = SegmentedControl::new(&["文件", "更改", "概览"], Some(idx))
        .key("inspector-tabs")
        .width(None)
        .on_pick(|s: &mut State, i, _| {
            s.set_inspector_tab(match i {
                0 => InspectorTab::Files,
                1 => InspectorTab::Changes,
                _ => InspectorTab::Overview,
            });
        })
        .build(k);
    col()
        .w_full()
        .px(10.0)
        .pb(8.0)
        .child(control)
        .child(el().h(1.0).w_full().fill(t.border_1))
}

// ---------------------------------------------------------------------------
// Files
// ---------------------------------------------------------------------------

fn files_tab(s: &State, k: &Kit, t: &Tokens) -> El {
    let mut rows: Vec<El> = Vec::new();
    for node in s.files() {
        tree_rows(node, 0, s, k, t, &mut rows);
    }
    if rows.is_empty() {
        return col()
            .w_full()
            .padding(16.0)
            .child(text("没有文件").font(k.ty.text_small).color(t.text_4));
    }
    let mut list = col().key("files-tree").w_full().gap(1.0);
    for r in rows {
        list = list.child(r);
    }
    let mut body = col()
        .key("files-body")
        .w_full()
        .grow(1.0)
        .min_h(0.0)
        .gap(6.0)
        .px(6.0)
        .py(6.0)
        .child(
            col()
                .w_full()
                .grow(1.0)
                .min_h(0.0)
                .scroll(ScrollSpec::default())
                .child(list),
        );
    if let Some(path) = s.selected_file.as_deref() {
        body = body.child(file_preview(s, path, k, t));
    }
    body
}

fn file_preview(s: &State, selected: &str, k: &Kit, t: &Tokens) -> El {
    let preview = s.file_preview.as_ref().filter(|preview| preview.path == selected);
    let error = s.file_preview_error.as_deref();
    let loading = preview.is_none() && error.is_none() && s.file_request.is_some();
    let size = preview
        .map(|preview| format_bytes(preview.size))
        .unwrap_or_else(|| {
            if error.is_some() {
                "读取失败".into()
            } else if loading {
                "读取中".into()
            } else {
                "—".into()
            }
        });
    let content = if let Some(preview) = preview {
        if preview.binary {
            col()
                .key("file-preview-binary")
                .w_full()
                .grow(1.0)
                .min_h(0.0)
                .padding(10.0)
                .child(text("二进制文件，无法预览").font(k.ty.small).color(t.text_4))
        } else if let Some(text0) = &preview.content {
            let mut block = col()
                .key("file-preview-text")
                .w_full()
                .grow(1.0)
                .min_h(0.0)
                .scroll(ScrollSpec::default())
                .padding(10.0)
                .gap(8.0);
            if preview.truncated {
                block = block.child(
                    text(format!(
                        "仅显示前 256 KiB，文件共 {}",
                        format_bytes(preview.size)
                    ))
                    .key("file-preview-truncated")
                    .font(k.ty.small)
                    .color(t.warn),
                );
            }
            block.child(text(text0.clone()).font(k.ty.mono).color(t.text_2).wrap())
        } else {
            col()
                .key("file-preview-empty")
                .w_full()
                .grow(1.0)
                .min_h(0.0)
                .padding(10.0)
                .child(text("文件没有可显示的文本").font(k.ty.small).color(t.text_4))
        }
    } else if let Some(error) = error {
        col()
            .key("file-preview-error")
            .w_full()
            .grow(1.0)
            .min_h(0.0)
            .padding(10.0)
            .child(text(error.to_owned()).font(k.ty.small).color(t.error).wrap())
    } else if loading {
        col()
            .key("file-preview-loading")
            .w_full()
            .grow(1.0)
            .min_h(0.0)
            .padding(10.0)
            .child(text("正在读取文件…").font(k.ty.small).color(t.text_4))
    } else {
        col()
            .key("file-preview-empty")
            .w_full()
            .grow(1.0)
            .min_h(0.0)
            .padding(10.0)
            .child(text("选择文件查看内容").font(k.ty.small).color(t.text_4))
    };
    col()
        .key("file-preview")
        .w_full()
        .h(210.0)
        .shrink()
        .radius(Radii::MD)
        .fill(t.code_bg)
        .border(0.5, t.border_2)
        .child(
            row()
                .w_full()
                .h(32.0)
                .px(10.0)
                .gap(8.0)
                .center_y()
                .child(
                    text(short_path(selected))
                        .font(k.ty.mono)
                        .color(t.text_2)
                        .truncate()
                        .grow(1.0)
                        .shrink()
                        .min_w(0.0),
                )
                .child(text(size).font(k.ty.small).color(t.text_4)),
        )
        .child(el().w_full().h(1.0).fill(t.border_2))
        .child(content)
}

fn format_bytes(size: u64) -> String {
    if size < 1024 {
        format!("{size} B")
    } else if size < 1024 * 1024 {
        format!("{:.1} KB", size as f64 / 1024.0)
    } else {
        format!("{:.1} MB", size as f64 / (1024.0 * 1024.0))
    }
}

fn tree_rows(node: &FileNode, depth: usize, s: &State, k: &Kit, t: &Tokens, out: &mut Vec<El>) {
    let is_open = s.expanded.contains(&node.path);
    let selected = s.selected_file.as_deref() == Some(node.path.as_str());
    let path = node.path.clone();
    let is_dir = node.is_dir;

    let (added, removed) = if is_dir { subtree_totals(node) } else { (node.added, node.removed) };

    let mut r = row()
        .key(format!("tree-{}", node.path))
        .w_full()
        .h(ROW_H)
        .pl(6.0 + depth as f32 * 12.0)
        .pr(8.0)
        .gap(5.0)
        .center_y()
        .radius(Radii::SM)
        .fill(if selected { t.layer_2 } else { t.bg_base })
        .hover(t.hover)
        .press(t.active)
        .focusable(true)
        .role("button")
        .label(node.name.clone())
        .on_press(move |s: &mut State| {
            if is_dir {
                s.toggle_directory_path(&path);
            } else {
                s.select_file(path.clone());
            }
        });

    if is_dir {
        r = r.child(
            rune::icon(if is_open { &glyphs::CHEVRON_DOWN } else { &glyphs::CHEVRON_RIGHT }, 12.0)
                .color(t.text_4),
        );
        r = r.child(
            rune::icon(if is_open { &glyphs::FOLDER_OPEN } else { &glyphs::FOLDER }, 14.0).color(t.text_4),
        );
    } else {
        r = r.child(el().size(12.0, 12.0));
        r = r.child(rune::icon(file_icon(&node.name), 13.0).color(t.text_4));
    }

    r = r.child(
        text(node.name.clone())
            .font(if is_dir { k.ty.text_small_medium } else { k.ty.text_small })
            .color(if selected { t.text_1 } else { t.text_2 })
            .truncate()
            .grow(1.0)
            .shrink()
            .min_w(0.0),
    );
    if added > 0 {
        r = r.child(text(format!("+{added}")).font(k.ty.small).color(t.success));
    }
    if removed > 0 {
        r = r.child(text(format!("−{removed}")).font(k.ty.small).color(t.error));
    }
    out.push(r);

    if is_dir && is_open {
        for child in &node.children {
            tree_rows(child, depth + 1, s, k, t, out);
        }
    }
}

fn subtree_totals(node: &FileNode) -> (u32, u32) {
    if !node.is_dir {
        return (node.added, node.removed);
    }
    node.children.iter().fold((0, 0), |(a, r), c| {
        let (ca, cr) = subtree_totals(c);
        (a + ca, r + cr)
    })
}

fn file_icon(name: &str) -> &'static rune::Icon {
    let ext = name.rsplit('.').next().unwrap_or("");
    match ext {
        "rs" | "go" | "ts" | "js" | "tojson" | "toml" | "json" | "yaml" | "yml" => &glyphs::FILE_CODE,
        "md" | "txt" => &glyphs::FILE_TEXT,
        "png" | "jpg" | "jpeg" | "svg" => &glyphs::FILE_IMAGE,
        _ => &glyphs::FILE,
    }
}

// ---------------------------------------------------------------------------
// Changes
// ---------------------------------------------------------------------------

fn changes_tab(s: &State, k: &Kit, t: &Tokens) -> El {
    let Some(thread) = &s.thread else {
        return col()
            .w_full()
            .padding(16.0)
            .child(text("还没有选中的会话").font(k.ty.text_small).color(t.text_4));
    };
    let files = thread.changed_file_list();
    if files.is_empty() {
        return col()
            .w_full()
            .padding(16.0)
            .gap(4.0)
            .child(text("本次会话还没有文件更改").font(k.ty.text_small).color(t.text_3))
            .child(text("运行命令或编辑文件后会出现在这里").font(k.ty.small).color(t.text_4).wrap());
    }

    let selected = s
        .selected_file
        .as_deref()
        .and_then(|p| files.iter().find(|f| f.path == p))
        .copied()
        .or_else(|| files.first().copied());

    let mut list = col().key("changes-list").w_full().gap(1.0);
    for f in &files {
        let path = f.path.clone();
        let is_sel = selected.map(|x| x.path == f.path).unwrap_or(false);
        list = list.child(
            row()
                .key(format!("change-{}", f.path))
                .w_full()
                .h(30.0)
                .px(8.0)
                .gap(6.0)
                .center_y()
                .radius(Radii::SM)
                .fill(if is_sel { t.layer_2 } else { t.bg_base })
                .hover(t.hover)
                .focusable(true)
                .role("button")
                .label(f.path.clone())
                .on_press(move |s: &mut State| s.select_changed_file(path.clone()))
                .child(rune::icon(file_icon(&f.path), 13.0).color(t.text_4))
                .child(
                    text(short_path(&f.path))
                        .font(k.ty.mono)
                        .color(if is_sel { t.text_1 } else { t.text_2 })
                        .truncate()
                        .grow(1.0)
                        .shrink()
                        .min_w(0.0),
                )
                .child(text(format!("+{}", f.added)).font(k.ty.small).color(t.success))
                .child(text(format!("−{}", f.removed)).font(k.ty.small).color(t.error)),
        );
    }

    let mut body = col().key("changes").w_full().grow(1.0).min_h(0.0).gap(8.0).px(8.0).pb(8.0);
    body = body.child(
        col()
            .w_full()
            .max_h(170.0)
            .scroll(ScrollSpec::default())
            .child(list),
    );
    if let Some(f) = selected {
        let live = s
            .git_diff_preview
            .as_ref()
            .filter(|preview| {
                s.active_ws.as_ref() == Some(&preview.workspace_id) && preview.path == f.path
            })
            .map(|preview| &preview.diff);
        let is_requested_selection = s.selected_file.as_deref() == Some(f.path.as_str());
        let error = is_requested_selection
            .then_some(s.git_diff_preview_error.as_deref())
            .flatten();
        let loading = is_requested_selection
            && live.is_none()
            && error.is_none()
            && s.git_diff_request.is_some();
        let shown = live.unwrap_or(f);
        body = body.child(
            row()
                .w_full()
                .gap(6.0)
                .center_y()
                .px(2.0)
                .child(text(f.path.clone()).font(k.ty.text_small_medium).color(t.text_2).truncate().grow(1.0).shrink().min_w(0.0))
                .child(text(format!("+{}", shown.added)).font(k.ty.small).color(t.success))
                .child(text(format!("−{}", shown.removed)).font(k.ty.small).color(t.error)),
        );
        let key = if error.is_some() {
            "changes-diff-error"
        } else if loading {
            "changes-diff-loading"
        } else if live.is_some() {
            "changes-diff-live"
        } else {
            "changes-diff-fallback"
        };
        let panel = if let Some(error) = error {
            col().padding(12.0).child(text(error.to_owned()).font(k.ty.small).color(t.error).wrap())
        } else if loading {
            col().padding(12.0).child(text("正在读取文件改动…").font(k.ty.small).color(t.text_4))
        } else if shown.hunks.is_empty() {
            col().padding(12.0).child(text("二进制文件或没有文本差异").font(k.ty.small).color(t.text_4))
        } else {
            diff_block(shown, k, t)
        };
        body = body.child(
            col()
                .key(key)
                .w_full()
                .grow(1.0)
                .min_h(0.0)
                .radius(Radii::MD)
                .fill(t.code_bg)
                .border(0.5, t.border_2)
                .scroll(ScrollSpec::default())
                .child(panel),
        );
    }
    body
}

fn short_path(path: &str) -> String {
    path.strip_prefix("desktop-rune/crates/").unwrap_or(path).to_owned()
}

// ---------------------------------------------------------------------------
// Overview
// ---------------------------------------------------------------------------

fn overview_tab(s: &State, k: &Kit, t: &Tokens, layer: &mut Vec<El>) -> El {
    let mut rows = col().key("overview").w_full().gap(10.0).px(14.0).py(12.0);
    if let Some(thread) = &s.thread {
        rows = rows.child(section(k, t, "会话"));
        rows = rows.child(kv(k, t, "标题", thread.title.clone()));
        rows = rows.child(kv(k, t, "状态", status_label(thread.status).to_owned()));
        rows = rows.child(kv(k, t, "轮次", thread.turns.len().to_string()));
        rows = rows.child(kv(k, t, "更改文件", thread.changed_files().to_string()));
        if let Some(git) = &thread.git {
            rows = rows.child(section(k, t, "仓库"));
            rows = rows.child(kv(k, t, "分支", git.branch.clone()));
            rows = rows.child(kv(
                k,
                t,
                "同步",
                format!(
                    "{} ahead · {} behind{}",
                    git.ahead,
                    git.behind,
                    if git.dirty { " · 未提交" } else { "" }
                ),
            ));
        }
    } else {
        rows = rows.child(text("没有选中的会话").font(k.ty.text_small).color(t.text_4));
    }
    rows = rows.child(section(k, t, "运行时"));
    rows = rows.child(kv(k, t, "模型", s.model.clone()));
    rows = rows.child(kv(k, t, "权限", s.permission.label().to_owned()));
    rows = rows.child(kv(
        k,
        t,
        "连接",
        match s.connection {
            cdx_contract::ConnectionState::Connected => "已连接".into(),
            cdx_contract::ConnectionState::Connecting => "连接中".into(),
            cdx_contract::ConnectionState::Disconnected => "未连接".into(),
        },
    ));
    if s.scene != Scene::Main {
        rows = rows.child(kv(k, t, "场景", format!("{:?}", s.scene)));
    }

    rows = rows.child(section(k, t, "侧栏设置"));
    // Keyed options give every row a stable `{key}-option-{id}` element key, so the headless
    // tests (and assistive tooling) can address a value directly.
    let pinned_values: Vec<SelectOption> = (1..=9)
        .map(|n| SelectOption::new(n.to_string(), n.to_string()))
        .collect();
    let pinned_current = s.pinned_max.clamp(1, 9).to_string();
    rows = rows.child(
        col()
            .w_full()
            .gap(4.0)
            .child(text("工作区置顶上限").font(k.ty.text_small).color(t.text_2))
            .child(
                Select::options("pinned-max", pinned_values)
                    .label("工作区置顶上限")
                    .current(Some(pinned_current.as_str()))
                    .open_state(&s.pinned_max_select, |s: &mut State| &mut s.pinned_max_select)
                    .on_choose(|s: &mut State, v: &str, _: &mut rune::Tx| {
                        if let Ok(n) = v.parse::<usize>() {
                            s.set_pinned_max(n);
                        }
                    })
                    .build(k, layer),
            )
            .child(
                text("满员时自动取消最早的置顶，调低上限会取消较旧的置顶")
                    .font(k.ty.small)
                    .color(t.text_4)
                    .wrap(),
            ),
    );
    let read_values: Vec<SelectOption> = (0..=9)
        .map(|n| SelectOption::new(n.to_string(), n.to_string()))
        .collect();
    let read_current = s.attention_read_limit.min(9).to_string();
    rows = rows.child(
        col()
            .w_full()
            .gap(4.0)
            .child(text("已读条数").font(k.ty.text_small).color(t.text_2))
            .child(
                Select::options("attention-read-limit", read_values)
                    .label("已读条数")
                    .current(Some(read_current.as_str()))
                    .open_state(&s.attention_read_limit_select, |s: &mut State| {
                        &mut s.attention_read_limit_select
                    })
                    .on_choose(|s: &mut State, v: &str, _: &mut rune::Tx| {
                        if let Ok(n) = v.parse::<usize>() {
                            s.set_attention_read_limit(n);
                        }
                    })
                    .build(k, layer),
            )
            .child(
                text("关注视图里保留最近已读的会话条数；0 不显示已读分组")
                    .font(k.ty.small)
                    .color(t.text_4)
                    .wrap(),
            ),
    );

    col().w_full().grow(1.0).min_h(0.0).scroll(ScrollSpec::default()).child(rows)
}

fn section(k: &Kit, t: &Tokens, label: &str) -> El {
    text(label.to_owned())
        .font(k.ty.small_medium)
        .color(t.text_4)
        .mt(6.0)
}

fn kv(k: &Kit, t: &Tokens, key: &str, value: String) -> El {
    row()
        .w_full()
        .gap(12.0)
        .child(text(key.to_owned()).font(k.ty.text_small).color(t.text_4).w(64.0))
        .child(text(value).font(k.ty.text_small).color(t.text_2).wrap().grow(1.0).shrink().min_w(0.0))
}
