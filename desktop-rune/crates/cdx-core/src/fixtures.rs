//! Demo fixtures for the UI-first milestone. Kept in `cdx-core` (not the UI) so the UI only
//! ever reads `cdx-contract` types, exactly as it will with the real core.

use cdx_contract::*;

pub fn workspaces() -> Vec<Workspace> {
    vec![
        Workspace { id: "ws-cdx".into(), name: "cdx".into(), path: "~/workspace/yujinping.top/cdx".into(), pinned: true, thread_count: 3, exists: true, added_at: 1_700_000_000_000, pinned_at: 1_700_000_100_000 },
        Workspace { id: "ws-notes".into(), name: "notes".into(), path: "~/notes".into(), pinned: false, thread_count: 1, exists: true, added_at: 1_700_000_000_000, pinned_at: 0 },
    ]
}

pub fn thread_summaries() -> Vec<ThreadSummary> {
    vec![
        ThreadSummary {
            id: "th-rune-ui".into(),
            workspace_id: "ws-cdx".into(),
            title: "Rune 原生桌面端 · 外壳与时间线".into(),
            status: ThreadStatus::Running,
            updated_at: "刚刚".into(),
            unread: false,
            branch: Some("feat/cdx-rune-ui".into()),
            activity_at_ms: 4,
        },
        ThreadSummary {
            id: "th-workspace-loss".into(),
            workspace_id: "ws-cdx".into(),
            title: "修复工作区重启后丢失".into(),
            status: ThreadStatus::Idle,
            updated_at: "12 分钟前".into(),
            unread: false,
            branch: Some("master".into()),
            activity_at_ms: 3,
        },
        ThreadSummary {
            id: "th-dsh-visual".into(),
            workspace_id: "ws-cdx".into(),
            title: "会话时间线视觉对齐 dsh".into(),
            status: ThreadStatus::WaitingApproval,
            updated_at: "1 小时前".into(),
            unread: true,
            branch: Some("feat/dsh-visual".into()),
            activity_at_ms: 2,
        },
        ThreadSummary {
            id: "th-rune-notes".into(),
            workspace_id: "ws-notes".into(),
            title: "整理 Rune API 笔记".into(),
            status: ThreadStatus::Idle,
            updated_at: "昨天".into(),
            unread: false,
            branch: None,
            activity_at_ms: 1,
        },
    ]
}

pub fn snapshot() -> StateSnapshot {
    StateSnapshot { workspaces: workspaces(), threads: thread_summaries(), connection: ConnectionState::Connected, hidden: Vec::new(), pinned_max: 3, attention_read_limit: 3, next_cursor: None }
}

pub fn main_thread() -> Thread {
    Thread {
        id: "th-rune-ui".into(),
        workspace_id: "ws-cdx".into(),
        title: "Rune 原生桌面端 · 外壳与时间线".into(),
        status: ThreadStatus::Running,
        git: Some(GitStatus { branch: "feat/cdx-rune-ui".into(), dirty: true, ahead: 2, behind: 0 }),
        turns: vec![
            Turn {
                id: "turn-1".into(),
                user: Some("把 CDX 的会话页迁到 Rune 上，视觉按 dsh 0.3.0-rc.4 的 token 来。先搭壳，再接时间线。".into()),
                status: TurnStatus::Completed,
                items: vec![
                    Item::Reasoning {
                        text: "先确认 Rune 的 shell 组件能力（SplitView / Sidebar / Toolbar），再决定外壳是直接用组件还是手写 row/col。视觉 token 从 dsh 规格表落到 theme.rs 的 Kit。".into(),
                    },
                    Item::AgentMessage {
                        text: "\
外壳按三栏落地，主题 token 统一收口到 `theme.rs`：

## 这一步做了什么

- **左侧栏**：工作区分组 + 会话行（状态点、未读、分支）
- **中栏**：顶栏 + 时间线 + 底部输入框
- **右栏**：文件树 / 变更 / 概览三个标签

| 区域 | 组件 | 状态 |
| --- | --- | --- |
| 侧栏 | `Sidebar` | 完成 |
| 时间线 | `Markdown` + 工具卡 | 进行中 |
| 右栏 | `Tree` + diff | 待接 |

```rust
let k = theme::kit(dark);
col().w_full().h_full().fill(k.c.bg_base).child(main_pane(&k))
```

> 下一步：把审批卡和 diff 接进时间线，再跑一次 `cargo test`。".into(),
                    },
                    Item::CommandExecution {
                        command: "cargo check --workspace".into(),
                        output: "    Checking cdx-contract v0.1.0\n    Checking cdx-core v0.1.0\n    Checking cdx-ui v0.1.0\n    Finished `dev` profile in 0.42s".into(),
                        exit: Some(0),
                        running: false,
                    },
                    Item::FileChange { files: vec![theme_diff()] },
                ],
            },
            Turn {
                id: "turn-2".into(),
                user: Some("继续：把审批卡和文件树也接上".into()),
                status: TurnStatus::Running,
                items: vec![
                    Item::Reasoning { text: "时间线里加 ApprovalRequest 卡片，右栏文件树换成 Tree 组件 + 变更徽标。".into() },
                    Item::AgentMessage {
                        text: "先看右栏的文件树，再把审批卡挂进时间线。审批请求会停在时间线里，直到你选择允许、始终允许或拒绝。".into(),
                    },
                    Item::CommandExecution {
                        command: "cargo test -p cdx-ui -- --nocapture".into(),
                        output: "   Compiling cdx-ui v0.1.0\n    Running unittests src/main.rs".into(),
                        exit: None,
                        running: true,
                    },
                    Item::ApprovalRequest {
                        id: "req-1".into(),
                        kind: ApprovalKind::Command,
                        command: "cargo test -p cdx-ui -- --nocapture".into(),
                        detail: "在 desktop-rune 目录运行，会读写 target/ 并启动本地测试进程。".into(),
                    },
                    Item::FileChange { files: vec![shell_diff(), inspector_diff()] },
                ],
            },
        ],
    }
}

pub fn thread(id: &ThreadId) -> Option<Thread> {
    if id.as_str() == "th-rune-ui" {
        return Some(main_thread());
    }
    let summary = thread_summaries().into_iter().find(|t| &t.id == id)?;
    Some(Thread {
        id: summary.id,
        workspace_id: summary.workspace_id,
        title: summary.title,
        status: summary.status,
        git: summary.branch.map(|b| GitStatus { branch: b, dirty: false, ahead: 0, behind: 0 }),
        turns: vec![Turn {
            id: "turn-1".into(),
            user: Some("这个会话还没有接入真实数据，先展示占位内容。".into()),
            status: TurnStatus::Completed,
            items: vec![Item::AgentMessage { text: "这是一个示例会话。切换回「外壳与时间线」可以看到完整的工具卡、审批卡与 diff。".into() }],
        }],
    })
}

fn theme_diff() -> FileDiff {
    FileDiff {
        path: "desktop-rune/crates/cdx-ui/src/theme.rs".into(),
        added: 14,
        removed: 2,
        binary: false,
        hunks: vec![Hunk {
            header: "@@ -1,6 +1,18 @@".into(),
            lines: vec![
                line(DiffLineKind::Ctx, Some(1), Some(1), "use rune_kit::Kit;"),
                line(DiffLineKind::Ctx, Some(2), Some(2), ""),
                line(DiffLineKind::Del, Some(3), None, "pub fn kit(dark: bool) -> Kit {"),
                line(DiffLineKind::Del, Some(4), None, "    Kit::neutral(dark)"),
                line(DiffLineKind::Add, None, Some(3), "pub fn kit(dark: bool) -> Kit {"),
                line(DiffLineKind::Add, None, Some(4), "    let base = Kit::neutral(dark);"),
                line(DiffLineKind::Add, None, Some(5), "    let bg = if dark { hex(\"#151517\") } else { hex(\"#ffffff\") };"),
                line(DiffLineKind::Add, None, Some(6), "    Kit { c: Palette { bg_base: bg, ..base.c }, ..base }"),
                line(DiffLineKind::Add, None, Some(7), "}"),
            ],
        }],
    }
}

fn shell_diff() -> FileDiff {
    FileDiff {
        path: "desktop-rune/crates/cdx-ui/src/view/shell.rs".into(),
        added: 32,
        removed: 0,
        binary: false,
        hunks: vec![Hunk {
            header: "@@ -0,0 +1,8 @@".into(),
            lines: vec![
                line(DiffLineKind::Add, None, Some(1), "pub fn sidebar(s: &State, k: &Kit) -> El {"),
                line(DiffLineKind::Add, None, Some(2), "    col().w(248.0).h_full()"),
                line(DiffLineKind::Add, None, Some(3), "        .fill(k.c.bg_sidebar)"),
                line(DiffLineKind::Add, None, Some(4), "        .child(workspace_list(s, k))"),
                line(DiffLineKind::Add, None, Some(5), "}"),
            ],
        }],
    }
}

fn inspector_diff() -> FileDiff {
    FileDiff {
        path: "desktop-rune/crates/cdx-ui/src/view/inspector.rs".into(),
        added: 9,
        removed: 3,
        binary: false,
        hunks: vec![Hunk {
            header: "@@ -12,7 +12,13 @@".into(),
            lines: vec![
                line(DiffLineKind::Ctx, Some(12), Some(12), "pub fn file_tree(s: &State, k: &Kit) -> El {"),
                line(DiffLineKind::Del, Some(13), None, "    text(\"files\")"),
                line(DiffLineKind::Add, None, Some(13), "    Tree::new(|s: &State| &s.files, |s: &mut State| &mut s.files, |n| &n.name).build(s, k)"),
                line(DiffLineKind::Add, None, Some(14), "        .grow(1.0).min_h(0.0)"),
            ],
        }],
    }
}

fn line(kind: DiffLineKind, old_line: Option<u32>, new_line: Option<u32>, text: &str) -> DiffLine {
    DiffLine { kind, old_line, new_line, text: text.to_owned() }
}

/// The workspace tree shown in the inspector: changed files carry `added`/`removed` counts.
pub fn file_tree() -> FileNode {
    let file = |name: &str, path: &str, added: u32, removed: u32| {
        let mut n = FileNode::file(name, path);
        n.added = added;
        n.removed = removed;
        n
    };
    FileNode::dir(
        "cdx",
        "cdx",
        vec![
            file("Cargo.toml", "desktop-rune/Cargo.toml", 4, 0),
            FileNode::dir(
                "crates",
                "desktop-rune/crates",
                vec![
                    FileNode::dir(
                        "cdx-contract",
                        "desktop-rune/crates/cdx-contract",
                        vec![file("lib.rs", "desktop-rune/crates/cdx-contract/src/lib.rs", 212, 0)],
                    ),
                    FileNode::dir(
                        "cdx-core",
                        "desktop-rune/crates/cdx-core",
                        vec![file("mock.rs", "desktop-rune/crates/cdx-core/src/mock.rs", 96, 0)],
                    ),
                    FileNode::dir(
                        "cdx-ui",
                        "desktop-rune/crates/cdx-ui",
                        vec![
                            file("main.rs", "desktop-rune/crates/cdx-ui/src/main.rs", 48, 0),
                            file("theme.rs", "desktop-rune/crates/cdx-ui/src/theme.rs", 96, 12),
                            FileNode::dir(
                                "view",
                                "desktop-rune/crates/cdx-ui/src/view",
                                vec![
                                    file("shell.rs", "desktop-rune/crates/cdx-ui/src/view/shell.rs", 140, 0),
                                    file("timeline.rs", "desktop-rune/crates/cdx-ui/src/view/timeline.rs", 188, 0),
                                    file("inspector.rs", "desktop-rune/crates/cdx-ui/src/view/inspector.rs", 9, 3),
                                ],
                            ),
                        ],
                    ),
                ],
            ),
            file("README.md", "desktop-rune/README.md", 0, 0),
        ],
    )
}
