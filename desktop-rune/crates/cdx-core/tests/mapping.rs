//! Unit tests for `app-server` JSON → `cdx-contract` mapping.
//!
//! `lib.rs` does not declare `mapping` yet (another task owns that file), so the module is
//! included directly from `src/mapping.rs`. The same file compiles unchanged once
//! `pub mod mapping;` lands in `lib.rs`.

#[path = "../src/mapping.rs"]
mod mapping;

use cdx_contract::{
    ApprovalDecision, ApprovalKind, DiffLine, DiffLineKind, ImageRef, Item, ItemId, Thread,
    ThreadStatus, Turn, TurnStatus, UserInputAnswer, WorkspaceId,
};
use mapping::*;
use serde_json::{json, Value};

fn ws() -> WorkspaceId {
    WorkspaceId::new("/work/project")
}

fn turn_json_desc_sample() -> Value {
    json!({
        "id": "turn-2",
        "status": "completed",
        "items": [
            {"type": "userMessage", "id": "u-2", "content": [{"type": "text", "text": "第二轮"}]},
            {"type": "agentMessage", "id": "a-2", "text": "好的"}
        ]
    })
}

fn turn_json_older_sample() -> Value {
    json!({
        "id": "turn-1",
        "status": "completed",
        "items": [
            {"type": "userMessage", "id": "u-1", "content": [{"type": "text", "text": "第一轮"}]},
            {"type": "agentMessage", "id": "a-1", "text": "收到"}
        ]
    })
}

// ---------------------------------------------------------------------------
// relative time / statuses
// ---------------------------------------------------------------------------

#[test]
fn relative_time_is_chinese_relative_label() {
    let now = 1_800_000_000i64;
    assert_eq!(relative_time(now, now), "刚刚");
    assert_eq!(relative_time(now - 59, now), "刚刚");
    assert_eq!(relative_time(now + 30, now), "刚刚");
    assert_eq!(relative_time(now - 60, now), "1 分钟前");
    assert_eq!(relative_time(now - 125, now), "2 分钟前");
    assert_eq!(relative_time(now - 3599, now), "59 分钟前");
    assert_eq!(relative_time(now - 3600, now), "1 小时前");
    assert_eq!(relative_time(now - 7199, now), "1 小时前");
    assert_eq!(relative_time(now - 7200, now), "2 小时前");
    assert_eq!(relative_time(now - 86_399, now), "23 小时前");
    assert_eq!(relative_time(now - 86_400, now), "1 天前");
    assert_eq!(relative_time(now - 3 * 86_400, now), "3 天前");
}

#[test]
fn relative_time_accepts_millisecond_timestamps() {
    let now_ms = 1_800_000_000_000i64;
    assert_eq!(relative_time(now_ms - 120_000, now_ms), "2 分钟前");
    // mixed units: ms timestamp against seconds "now"
    assert_eq!(relative_time(now_ms - 7_200_000, now_ms / 1000), "2 小时前");
}

#[test]
fn thread_status_maps_active_flags() {
    assert_eq!(
        map_thread_status(&json!({"type": "active", "activeFlags": ["waitingOnApproval"]})),
        ThreadStatus::WaitingApproval
    );
    assert_eq!(
        map_thread_status(&json!({"type": "active", "activeFlags": ["waitingOnUserInput"]})),
        ThreadStatus::WaitingInput
    );
    assert_eq!(
        map_thread_status(&json!({"type": "active", "activeFlags": []})),
        ThreadStatus::Running
    );
    // approval wins if both flags are present
    assert_eq!(
        map_thread_status(&json!({
            "type": "active",
            "activeFlags": ["waitingOnUserInput", "waitingOnApproval"]
        })),
        ThreadStatus::WaitingApproval
    );
    // snake_case flag spelling is tolerated
    assert_eq!(
        map_thread_status(&json!({"type": "active", "active_flags": ["waiting_on_approval"]})),
        ThreadStatus::WaitingApproval
    );
    assert_eq!(map_thread_status(&json!({"type": "idle"})), ThreadStatus::Idle);
    assert_eq!(map_thread_status(&json!({"type": "notLoaded"})), ThreadStatus::Idle);
    assert_eq!(map_thread_status(&json!({"type": "systemError"})), ThreadStatus::Error);
    // bare strings and wrappers are handled defensively
    assert_eq!(map_thread_status(&json!("active")), ThreadStatus::Running);
    assert_eq!(map_thread_status(&json!("systemError")), ThreadStatus::Error);
    assert_eq!(
        map_thread_status(&json!({"status": {"type": "active", "activeFlags": ["waitingOnApproval"]}})),
        ThreadStatus::WaitingApproval
    );
    assert_eq!(map_thread_status(&Value::Null), ThreadStatus::Idle);
    assert_eq!(map_thread_status(&json!({"type": "mystery"})), ThreadStatus::Idle);
}

#[test]
fn turn_status_maps_protocol_values() {
    assert_eq!(map_turn_status("inProgress"), TurnStatus::Running);
    assert_eq!(map_turn_status("completed"), TurnStatus::Completed);
    assert_eq!(map_turn_status("interrupted"), TurnStatus::Cancelled);
    assert_eq!(map_turn_status("failed"), TurnStatus::Failed);
    // unknown states are terminal, never stuck "running"
    assert_eq!(map_turn_status("somethingNew"), TurnStatus::Completed);
}

// ---------------------------------------------------------------------------
// items
// ---------------------------------------------------------------------------

#[test]
fn unknown_and_unsupported_items_are_ignored() {
    for value in [
        json!({"type": "plan", "id": "p1", "text": "- step"}),
        json!({"type": "contextCompaction", "id": "cc1"}),
        json!({"type": "webSearch", "id": "w1", "query": "rust"}),
        json!({"type": "mcpToolCall", "id": "m1", "server": "s", "tool": "t", "status": "completed", "arguments": {}}),
        json!({"type": "dynamicToolCall", "id": "d1", "tool": "t", "status": "completed", "arguments": {}}),
        json!({"type": "sleep", "id": "s1", "durationMs": 10}),
        json!({"type": "hookPrompt", "id": "h1", "fragments": []}),
        json!({"type": "imageView", "id": "iv1", "path": "/tmp/a.png"}),
        json!({"type": "collabAgentToolCall", "id": "ca1", "status": "completed", "senderThreadId": "t", "receiverThreadIds": [], "tool": "spawnAgent", "agentsStates": {}}),
        json!({"type": "brandNewItem", "id": "z1", "text": "?"}),
        json!({"type": "agentMessage", "text": "missing id"}),
        json!({"id": "missing-type"}),
        json!("not an object"),
        Value::Null,
    ] {
        assert_eq!(map_thread_item(&value), MappedItem::Ignored, "value = {value}");
        assert_eq!(map_item(&value), None, "value = {value}");
    }
}

#[test]
fn plain_user_message_is_user_text_not_item() {
    let value = json!({
        "type": "userMessage",
        "id": "u-1",
        "content": [
            {"type": "text", "text": "请修 bug"},
            {"type": "text", "text": "顺便补测试"}
        ]
    });
    assert_eq!(map_item(&value), None);
    assert_eq!(
        map_thread_item(&value),
        MappedItem::UserText { id: ItemId::new("u-1"), text: "请修 bug\n顺便补测试".into() }
    );
    let parts = user_message_parts(&value).unwrap();
    assert_eq!(parts.text, "请修 bug\n顺便补测试");
    assert!(parts.images.is_empty());

    // a plain string content is treated the same way
    let as_string = json!({"type": "userMessage", "id": "u-str", "content": "纯字符串"});
    assert_eq!(
        map_thread_item(&as_string),
        MappedItem::UserText { id: ItemId::new("u-str"), text: "纯字符串".into() }
    );
}

#[test]
fn user_message_with_images_becomes_item() {
    let value = json!({
        "type": "userMessage",
        "id": "u-2",
        "content": [
            {"type": "text", "text": "看这两张图"},
            {"type": "localImage", "path": "/tmp/shots/screen.png"},
            {"type": "image", "url": "data:image/png;base64,AAAA"}
        ]
    });
    let mapped = map_item(&value).expect("image message must map to an item");
    assert_eq!(mapped.0, ItemId::new("u-2"));
    assert_eq!(
        mapped.1,
        Item::UserMessage {
            text: "看这两张图".into(),
            images: vec![
                ImageRef { name: "screen.png".into(), src: "/tmp/shots/screen.png".into() },
                ImageRef { name: "图片".into(), src: "data:image/png;base64,AAAA".into() },
            ],
        }
    );
    // still not a user-text contribution
    assert!(matches!(map_thread_item(&value), MappedItem::Item(_, Item::UserMessage { .. })));
}

#[test]
fn agent_message_and_reasoning_map() {
    let agent = json!({"type": "agentMessage", "id": "a-1", "text": "完成"});
    assert_eq!(map_item(&agent), Some((ItemId::new("a-1"), Item::AgentMessage { text: "完成".into() })));

    // summary has priority over content
    let reasoning = json!({
        "type": "reasoning",
        "id": "r-1",
        "summary": ["先看 schema", "再写映射"],
        "content": ["raw thought"]
    });
    assert_eq!(
        map_item(&reasoning),
        Some((ItemId::new("r-1"), Item::Reasoning { text: "先看 schema\n再写映射".into() }))
    );

    // content is used when summary is absent
    let content_only = json!({"type": "reasoning", "id": "r-2", "summary": [], "content": ["想法一", "想法二"]});
    assert_eq!(
        map_item(&content_only),
        Some((ItemId::new("r-2"), Item::Reasoning { text: "想法一\n想法二".into() }))
    );

    // legacy object-shaped summary fragments and bare `text` fallback
    let legacy = json!({"type": "reasoning", "id": "r-3", "summary": [{"type": "summary_text", "text": "摘要"}]});
    assert_eq!(map_item(&legacy), Some((ItemId::new("r-3"), Item::Reasoning { text: "摘要".into() })));

    let empty = json!({"type": "reasoning", "id": "r-4"});
    assert_eq!(map_item(&empty), Some((ItemId::new("r-4"), Item::Reasoning { text: String::new() })));

    let text_field = json!({"type": "reasoning", "id": "r-5", "text": "plain"});
    assert_eq!(map_item(&text_field), Some((ItemId::new("r-5"), Item::Reasoning { text: "plain".into() })));
}

#[test]
fn command_execution_maps_camel_and_snake_shapes() {
    let done = json!({
        "type": "commandExecution",
        "id": "c-1",
        "command": "ls -la",
        "aggregatedOutput": "total 0\n",
        "exitCode": 0,
        "status": "completed",
        "cwd": "/work",
        "commandActions": [],
        "durationMs": 12
    });
    assert_eq!(
        map_item(&done),
        Some((
            ItemId::new("c-1"),
            Item::CommandExecution {
                command: "ls -la".into(),
                output: "total 0\n".into(),
                exit: Some(0),
                running: false,
            }
        ))
    );

    let running = json!({
        "type": "commandExecution",
        "id": "c-2",
        "command": "sleep 1",
        "aggregatedOutput": null,
        "exitCode": null,
        "status": "inProgress"
    });
    assert_eq!(
        map_item(&running),
        Some((
            ItemId::new("c-2"),
            Item::CommandExecution {
                command: "sleep 1".into(),
                output: String::new(),
                exit: None,
                running: true,
            }
        ))
    );

    // snake_case item type + fields, array command form
    let snake = json!({
        "type": "command_execution",
        "id": "c-3",
        "command": ["bash", "-lc", "echo hi"],
        "aggregated_output": "hi\n",
        "exit_code": 1,
        "status": "failed"
    });
    assert_eq!(
        map_item(&snake),
        Some((
            ItemId::new("c-3"),
            Item::CommandExecution {
                command: "bash -lc echo hi".into(),
                output: "hi\n".into(),
                exit: Some(1),
                running: false,
            }
        ))
    );

    // camelCase type with snake_case payload fields (and vice versa)
    let mixed = json!({
        "type": "commandExecution",
        "id": "c-4",
        "command": "x",
        "aggregated_output": "o",
        "exit_code": 2,
        "status": "inProgress"
    });
    assert_eq!(
        map_item(&mixed),
        Some((
            ItemId::new("c-4"),
            Item::CommandExecution { command: "x".into(), output: "o".into(), exit: Some(2), running: true }
        ))
    );
}

#[test]
fn file_change_maps_changes_and_parses_diff() {
    let diff = "@@ -1,3 +1,4 @@ fn main()\n fn main() {\n-    old();\n+    new();\n+    extra();\n }\n";
    let value = json!({
        "type": "fileChange",
        "id": "f-1",
        "status": "completed",
        "changes": [
            {"path": "src/a.rs", "kind": {"type": "update"}, "diff": diff},
            {"path": "new.txt", "kind": {"type": "add"}, "diff": ""}
        ]
    });
    let (id, item) = map_item(&value).expect("fileChange maps");
    assert_eq!(id, ItemId::new("f-1"));
    let Item::FileChange { files } = item else { panic!("expected FileChange, got {item:?}") };
    assert_eq!(files.len(), 2);

    let first = &files[0];
    assert_eq!(first.path, "src/a.rs");
    assert_eq!(first.added, 2);
    assert_eq!(first.removed, 1);
    assert!(!first.binary);
    assert_eq!(first.hunks.len(), 1);
    assert_eq!(first.hunks[0].header, "@@ -1,3 +1,4 @@ fn main()");
    assert_eq!(
        first.hunks[0].lines,
        vec![
            DiffLine { kind: DiffLineKind::Ctx, old_line: Some(1), new_line: Some(1), text: "fn main() {".into() },
            DiffLine { kind: DiffLineKind::Del, old_line: Some(2), new_line: None, text: "    old();".into() },
            DiffLine { kind: DiffLineKind::Add, old_line: None, new_line: Some(2), text: "    new();".into() },
            DiffLine { kind: DiffLineKind::Add, old_line: None, new_line: Some(3), text: "    extra();".into() },
            DiffLine { kind: DiffLineKind::Ctx, old_line: Some(3), new_line: Some(4), text: "}".into() },
        ]
    );

    let second = &files[1];
    assert_eq!(second.path, "new.txt");
    assert_eq!(second.added, 0);
    assert_eq!(second.removed, 0);
    assert!(!second.binary);
    assert!(second.hunks.is_empty());
}

#[test]
fn file_change_tolerates_snake_case_and_legacy_change_maps() {
    // snake_case item type
    let value = json!({
        "type": "file_change",
        "id": "f-2",
        "changes": [{"path": "a.rb", "diff": "@@ -1 +1 @@\n-a\n+b\n"}]
    });
    let (_, item) = map_item(&value).unwrap();
    let Item::FileChange { files } = item else { panic!() };
    assert_eq!(files[0].path, "a.rb");
    assert_eq!(files[0].added, 1);
    assert_eq!(files[0].removed, 1);

    // legacy object map: { path: { type: "add", content: "..." } }
    let legacy = json!({
        "type": "fileChange",
        "id": "f-3",
        "changes": {
            "docs/new.md": {"type": "add", "content": "line1\nline2\n"},
            "src/old.rs": {"type": "update", "unified_diff": "@@ -1 +1 @@\n-x\n+y\n"}
        }
    });
    let (_, item) = map_item(&legacy).unwrap();
    let Item::FileChange { files } = item else { panic!() };
    assert_eq!(files.len(), 2);
    let added = files.iter().find(|f| f.path == "docs/new.md").unwrap();
    assert_eq!(added.added, 2);
    assert_eq!(added.removed, 0);
    assert_eq!(added.hunks.len(), 1);
    let updated = files.iter().find(|f| f.path == "src/old.rs").unwrap();
    assert_eq!(updated.added, 1);
    assert_eq!(updated.removed, 1);

    // changes missing → empty file list, still an item
    let empty = json!({"type": "fileChange", "id": "f-4", "status": "inProgress"});
    let (_, item) = map_item(&empty).unwrap();
    assert_eq!(item, Item::FileChange { files: vec![] });
}

// ---------------------------------------------------------------------------
// unified diff parsing
// ---------------------------------------------------------------------------

#[test]
fn parse_file_diff_handles_multiple_hunks_and_line_numbers() {
    let diff = "\
@@ -10,2 +11,3 @@ fn second()
 a
-b
+c
+d
@@ -30 +32 @@
-e
+f
";
    let parsed = parse_file_diff("src/x.rs", diff);
    assert_eq!(parsed.path, "src/x.rs");
    assert!(!parsed.binary);
    assert_eq!(parsed.added, 3);
    assert_eq!(parsed.removed, 2);
    assert_eq!(parsed.hunks.len(), 2);
    assert_eq!(parsed.hunks[0].header, "@@ -10,2 +11,3 @@ fn second()");
    assert_eq!(
        parsed.hunks[0].lines,
        vec![
            DiffLine { kind: DiffLineKind::Ctx, old_line: Some(10), new_line: Some(11), text: "a".into() },
            DiffLine { kind: DiffLineKind::Del, old_line: Some(11), new_line: None, text: "b".into() },
            DiffLine { kind: DiffLineKind::Add, old_line: None, new_line: Some(12), text: "c".into() },
            DiffLine { kind: DiffLineKind::Add, old_line: None, new_line: Some(13), text: "d".into() },
        ]
    );
    assert_eq!(
        parsed.hunks[1].lines,
        vec![
            DiffLine { kind: DiffLineKind::Del, old_line: Some(30), new_line: None, text: "e".into() },
            DiffLine { kind: DiffLineKind::Add, old_line: None, new_line: Some(32), text: "f".into() },
        ]
    );
}

#[test]
fn parse_file_diff_handles_deletions_without_new_lines() {
    let diff = "@@ -1,2 +0,0 @@\n-a\n-b\n\\ No newline at end of file\n";
    let parsed = parse_file_diff("gone.txt", diff);
    assert_eq!(parsed.added, 0);
    assert_eq!(parsed.removed, 2);
    assert_eq!(parsed.hunks.len(), 1);
    assert_eq!(parsed.hunks[0].lines.len(), 2);
    assert_eq!(parsed.hunks[0].lines[0].old_line, Some(1));
    assert_eq!(parsed.hunks[0].lines[1].old_line, Some(2));
    assert_eq!(parsed.hunks[0].lines[0].new_line, None);
}

#[test]
fn parse_file_diff_detects_binary_and_empty_diffs() {
    let binary = "\
diff --git a/img.png b/img.png
index 0000000..1111111 100644
Binary files a/img.png and b/img.png differ
";
    let parsed = parse_file_diff("img.png", binary);
    assert!(parsed.binary);
    assert_eq!(parsed.added, 0);
    assert_eq!(parsed.removed, 0);
    assert!(parsed.hunks.is_empty());

    let git_binary = "diff --git a/x.bin b/x.bin\nGIT binary patch\nliteral 3\nKcmZQzU|\n";
    assert!(parse_file_diff("x.bin", git_binary).binary);

    let empty = parse_file_diff("x.txt", "");
    assert_eq!(empty, cdx_contract::FileDiff {
        path: "x.txt".into(),
        added: 0,
        removed: 0,
        binary: false,
        hunks: vec![],
    });

    // header-only diff (no hunks) still yields zero counts
    let header_only = "diff --git a/a b/a\nindex 1..2 100644\n--- a/a\n+++ b/a\n";
    let parsed = parse_file_diff("a", header_only);
    assert!(!parsed.binary);
    assert!(parsed.hunks.is_empty());
    assert_eq!((parsed.added, parsed.removed), (0, 0));
}

#[test]
fn parse_file_diff_keeps_empty_context_lines_and_added_plus_text() {
    let diff = "@@ -1,3 +1,3 @@\n a\n\n+++not-a-header\n";
    // line 2 is an empty context line; line 3 is an added line whose text starts with "++"
    let parsed = parse_file_diff("a.txt", diff);
    assert_eq!(parsed.hunks.len(), 1);
    let lines = &parsed.hunks[0].lines;
    assert_eq!(lines.len(), 3);
    assert_eq!(lines[1].kind, DiffLineKind::Ctx);
    assert_eq!(lines[1].old_line, Some(2));
    assert_eq!(lines[1].new_line, Some(2));
    assert_eq!(lines[1].text, "");
    assert_eq!(lines[2].kind, DiffLineKind::Add);
    assert_eq!(lines[2].text, "++not-a-header");
    assert_eq!(parsed.added, 1);
    assert_eq!(parsed.removed, 0);
}

// ---------------------------------------------------------------------------
// turns
// ---------------------------------------------------------------------------

#[test]
fn map_turn_extracts_user_and_item_ids() {
    let value = json!({
        "id": "turn-1",
        "status": "completed",
        "items": [
            {"type": "userMessage", "id": "u-1", "content": [{"type": "text", "text": "修 bug"}]},
            {"type": "plan", "id": "p-1", "text": "- step"},
            {"type": "reasoning", "id": "r-1", "summary": ["想一下"]},
            {"type": "commandExecution", "id": "c-1", "command": "cargo test", "status": "inProgress"},
            {"type": "agentMessage", "id": "a-1", "text": "好了"}
        ]
    });
    let mapped = map_turn(&value, ws()).unwrap();
    assert_eq!(mapped.turn.id.as_str(), "turn-1");
    assert_eq!(mapped.turn.user.as_deref(), Some("修 bug"));
    assert_eq!(mapped.turn.status, TurnStatus::Completed);
    assert_eq!(mapped.turn.items.len(), 3);
    assert_eq!(
        mapped.turn.items[0],
        Item::Reasoning { text: "想一下".into() }
    );
    assert!(matches!(mapped.turn.items[1], Item::CommandExecution { running: true, .. }));
    assert_eq!(mapped.turn.items[2], Item::AgentMessage { text: "好了".into() });
    assert_eq!(
        mapped.item_ids,
        vec![(ItemId::new("r-1"), 0), (ItemId::new("c-1"), 1), (ItemId::new("a-1"), 2)]
    );
    assert_eq!(mapped.item_index("c-1"), Some(1));
    assert_eq!(mapped.item_index("missing"), None);

    let running = json!({"id": "turn-2", "status": "inProgress", "items": []});
    let mapped = map_turn(&running, ws()).unwrap();
    assert_eq!(mapped.turn.status, TurnStatus::Running);
    assert_eq!(mapped.turn.user, None);
    assert!(mapped.turn.items.is_empty());

    assert_eq!(map_turn(&json!({"status": "completed"}), ws()), None);
}

#[test]
fn map_turn_with_image_user_message_has_no_turn_user() {
    let value = json!({
        "id": "turn-img",
        "status": "completed",
        "items": [
            {
                "type": "userMessage",
                "id": "u-img",
                "content": [
                    {"type": "text", "text": "这张截图里有什么"},
                    {"type": "localImage", "path": "/tmp/a.png"}
                ]
            },
            {"type": "agentMessage", "id": "a-1", "text": "一只猫"}
        ]
    });
    let mapped = map_turn(&value, ws()).unwrap();
    assert_eq!(mapped.turn.user, None);
    assert_eq!(mapped.turn.items.len(), 2);
    assert_eq!(
        mapped.turn.items[0],
        Item::UserMessage {
            text: "这张截图里有什么".into(),
            images: vec![ImageRef { name: "a.png".into(), src: "/tmp/a.png".into() }],
        }
    );
    assert_eq!(mapped.turn.items[1], Item::AgentMessage { text: "一只猫".into() });
    assert_eq!(mapped.item_ids, vec![(ItemId::new("u-img"), 0), (ItemId::new("a-1"), 1)]);
}

#[test]
fn map_thread_list_turn_accepts_thread_list_items() {
    // schema `ThreadListItem` is flat, but older servers wrap `{item, turnId}`; accept both
    let value = json!({
        "id": "turn-9",
        "status": "interrupted",
        "items": [
            {"turnId": "turn-9", "item": {"type": "agentMessage", "id": "a-9", "text": "半截"}},
            {"type": "agentMessage", "id": "a-10", "text": "平铺"}
        ]
    });
    let mapped = map_thread_list_turn(&value).unwrap();
    assert_eq!(mapped.turn.id.as_str(), "turn-9");
    assert_eq!(mapped.turn.status, TurnStatus::Cancelled);
    assert_eq!(
        mapped.turn.items,
        vec![
            Item::AgentMessage { text: "半截".into() },
            Item::AgentMessage { text: "平铺".into() }
        ]
    );
    assert_eq!(mapped.item_ids, vec![(ItemId::new("a-9"), 0), (ItemId::new("a-10"), 1)]);
    assert_eq!(map_thread_list_turn(&json!({"id": "turn-x", "status": "failed", "items": []})).unwrap().turn.status, TurnStatus::Failed);
}

#[test]
fn map_thread_page_keeps_image_user_messages_in_item_ids() {
    // `thread/turns/list` response: desc order, mixed user-message forms
    let page = json!({
        "data": [
            {
                "id": "turn-2",
                "status": "completed",
                "items": [
                    {"type": "userMessage", "id": "u-2", "content": [{"type": "text", "text": "带图"}, {"type": "image", "url": "data:image/png;base64,AA"}]},
                    {"type": "agentMessage", "id": "a-2", "text": "嗯"}
                ]
            },
            turn_json_older_sample()
        ],
        "nextCursor": "cursor-2"
    });
    let meta = json!({"id": "th-1", "name": "会话", "status": {"type": "idle"}});
    let mapped = map_thread_page(&meta, &page, ws()).unwrap();
    assert_eq!(mapped.thread.id.as_str(), "th-1");
    assert_eq!(mapped.thread.title, "会话");
    assert_eq!(mapped.cursor.as_deref(), Some("cursor-2"));
    assert_eq!(mapped.thread.turns.len(), 2);
    assert_eq!(mapped.thread.turns[0].id.as_str(), "turn-1");
    assert_eq!(mapped.thread.turns[0].user.as_deref(), Some("第一轮"));
    assert_eq!(mapped.thread.turns[1].id.as_str(), "turn-2");
    assert_eq!(mapped.thread.turns[1].user, None);
    assert!(matches!(mapped.thread.turns[1].items[0], Item::UserMessage { .. }));
    assert_eq!(
        mapped.item_ids,
        vec![
            (ItemId::new("a-1"), 0),
            (ItemId::new("u-2"), 1),
            (ItemId::new("a-2"), 2)
        ]
    );
    assert_eq!(mapped.item_index("a-2"), Some(2));
    assert_eq!(item_at(&mapped.thread, 1), Some(&mapped.thread.turns[1].items[0]));
    assert_eq!(item_at(&mapped.thread, 9), None);
}

// ---------------------------------------------------------------------------
// thread meta / thread
// ---------------------------------------------------------------------------

#[test]
fn map_thread_meta_maps_title_time_branch_and_read_state() {
    let now = 1_800_000_000i64;
    let thread = json!({
        "id": "th-1",
        "cwd": "/work/project",
        "name": null,
        "preview": "  修一下登录 bug\n第二行  ",
        "updatedAt": now - 125,
        "recencyAt": now - 999,
        "status": {"type": "active", "activeFlags": ["waitingOnApproval"]},
        "gitInfo": {"branch": "feat/login", "sha": "abc"},
        "readState": {"revision": "r1", "firstUnread": {"kind": "turn", "id": "t9"}}
    });
    let meta = map_thread_meta_at(&thread, ws(), now).unwrap();
    assert_eq!(meta.id.as_str(), "th-1");
    assert_eq!(meta.workspace_id, ws());
    assert_eq!(meta.title, "修一下登录 bug\n第二行");
    assert_eq!(meta.status, ThreadStatus::WaitingApproval);
    assert_eq!(meta.updated_at, "2 分钟前");
    assert_eq!(meta.branch.as_deref(), Some("feat/login"));
    assert!(meta.unread);

    // name beats preview; preview is truncated to 80 chars
    let long_preview = "长".repeat(120);
    let named = map_thread_meta_at(
        &json!({"id": "th-2", "name": "真名", "preview": long_preview, "updatedAt": now, "gitInfo": null}),
        ws(),
        now,
    )
    .unwrap();
    assert_eq!(named.title, "真名");
    assert_eq!(named.updated_at, "刚刚");
    assert_eq!(named.branch, None);
    assert!(!named.unread);

    let preview_only = map_thread_meta_at(
        &json!({"id": "th-3", "preview": long_preview, "updatedAt": now}),
        ws(),
        now,
    )
    .unwrap();
    assert_eq!(preview_only.title.chars().count(), 80);

    // empty name/preview → placeholder title
    let placeholder = map_thread_meta_at(&json!({"id": "th-4", "preview": "", "updatedAt": now}), ws(), now).unwrap();
    assert_eq!(placeholder.title, "新会话");

    // wrapper { thread: ... } and snake_case git_info
    let wrapped = map_thread_meta_at(
        &json!({"thread": {"id": "th-5", "updatedAt": now, "git_info": {"branch": "main"}}}),
        ws(),
        now,
    )
    .unwrap();
    assert_eq!(wrapped.id.as_str(), "th-5");
    assert_eq!(wrapped.branch.as_deref(), Some("main"));

    assert_eq!(map_thread_meta_at(&json!({"updatedAt": now}), ws(), now), None);
}

#[test]
fn map_thread_meta_falls_back_to_recency_at_and_system_clock() {
    let now = 1_800_000_000i64;
    let thread = json!({"id": "th-1", "updatedAt": null, "recencyAt": now - 7200});
    let meta = map_thread_meta_at(&thread, ws(), now).unwrap();
    assert_eq!(meta.updated_at, "2 小时前");

    // no timestamps at all → empty label, not "500000 天前"
    let missing = map_thread_meta_at(&json!({"id": "th-2"}), ws(), now).unwrap();
    assert_eq!(missing.updated_at, "");

    // map_thread_meta uses the system clock
    let system_now = now_unix_secs();
    assert!(system_now > 1_700_000_000);
    let live = map_thread_meta(&json!({"id": "th-3", "updatedAt": system_now - 300}), ws()).unwrap();
    assert_eq!(live.updated_at, "5 分钟前");
}

#[test]
fn map_unread_reads_first_unread_pointer() {
    assert!(map_unread(Some(&json!({"revision": "r1", "firstUnread": {"kind": "turn", "id": "t1"}}))));
    assert!(!map_unread(Some(&json!({"revision": "r1", "firstUnread": null}))));
    assert!(!map_unread(Some(&json!({"revision": "r1"}))));
    assert!(!map_unread(Some(&Value::Null)));
    assert!(!map_unread(None));
    assert!(map_unread(Some(&json!(true))));
}

#[test]
fn map_thread_maps_wrapper_or_bare_object() {
    let thread_body = json!({
        "id": "th-1",
        "name": "标题",
        "preview": "预览",
        "status": {"type": "active", "activeFlags": []},
        "turns": [turn_json_older_sample(), turn_json_desc_sample()]
    });

    let bare = map_thread(&thread_body, ws()).unwrap();
    assert_eq!(bare.id.as_str(), "th-1");
    assert_eq!(bare.workspace_id, ws());
    assert_eq!(bare.title, "标题");
    assert_eq!(bare.status, ThreadStatus::Running);
    assert_eq!(bare.git, None);
    assert_eq!(bare.turns.len(), 2);
    assert_eq!(bare.turns[0].id.as_str(), "turn-1");
    assert_eq!(bare.turns[0].user.as_deref(), Some("第一轮"));
    assert_eq!(bare.turns[1].items, vec![Item::AgentMessage { text: "好的".into() }]);

    let wrapped = map_thread(&json!({"thread": thread_body, "readState": null}), ws()).unwrap();
    assert_eq!(wrapped, bare);

    // resume response with excludeTurns → empty turns
    let resume = map_thread(&json!({"thread": {"id": "th-9", "status": {"type": "idle"}, "turns": []}}), ws()).unwrap();
    assert_eq!(resume.turns, vec![]);
    assert_eq!(resume.title, "新会话");
    assert_eq!(resume.status, ThreadStatus::Idle);

    assert_eq!(map_thread(&json!({"status": {"type": "idle"}}), ws()), None);
}

#[test]
fn map_thread_full_attaches_turns_page_cursor_and_flat_item_ids() {
    let meta = json!({
        "id": "th-1",
        "name": "分页会话",
        "status": {"type": "idle"}
    });
    let page = json!({
        "data": [turn_json_desc_sample(), turn_json_older_sample()],
        "nextCursor": "cursor-1"
    });

    let full = map_thread_full(&json!({"thread": meta, "turnsPage": page}), ws()).unwrap();
    assert_eq!(full.thread.id.as_str(), "th-1");
    assert_eq!(full.thread.turns.len(), 2);
    assert_eq!(full.thread.turns[0].id.as_str(), "turn-1");
    assert_eq!(full.thread.turns[1].id.as_str(), "turn-2");
    assert_eq!(full.cursor.as_deref(), Some("cursor-1"));
    assert_eq!(
        full.item_ids,
        vec![(ItemId::new("a-1"), 0), (ItemId::new("a-2"), 1)]
    );

    // thread/read shape: thread carries chronological turns, no cursor
    let read = map_thread_full(
        &json!({"thread": {"id": "th-2", "status": {"type": "idle"}, "turns": [turn_json_older_sample(), turn_json_desc_sample()]}}),
        ws(),
    )
    .unwrap();
    assert_eq!(read.thread.turns[0].id.as_str(), "turn-1");
    assert_eq!(read.thread.turns[1].id.as_str(), "turn-2");
    assert_eq!(read.cursor, None);
    assert_eq!(read.item_ids, vec![(ItemId::new("a-1"), 0), (ItemId::new("a-2"), 1)]);

    // bare thread object, no turns → empty
    let bare = map_thread_full(&json!({"id": "th-3", "status": {"type": "notLoaded"}}), ws()).unwrap();
    assert!(bare.thread.turns.is_empty());
    assert!(bare.item_ids.is_empty());
    assert_eq!(bare.thread.status, ThreadStatus::Idle);

    // wrapper with top-level desc `data` + `nextCursor`
    let top_level = map_thread_full(
        &json!({"thread": meta, "data": [turn_json_desc_sample(), turn_json_older_sample()], "nextCursor": "c-top"}),
        ws(),
    )
    .unwrap();
    assert_eq!(top_level.thread.turns[0].id.as_str(), "turn-1");
    assert_eq!(top_level.thread.turns[1].id.as_str(), "turn-2");
    assert_eq!(top_level.cursor.as_deref(), Some("c-top"));

    // a page without a cursor yields None
    let no_cursor = map_thread_full(
        &json!({"thread": meta, "turnsPage": {"data": [turn_json_older_sample()], "nextCursor": null}}),
        ws(),
    )
    .unwrap();
    assert_eq!(no_cursor.cursor, None);
    assert_eq!(no_cursor.thread.turns.len(), 1);
}

#[test]
fn map_thread_turns_reverses_desc_page_when_no_existing() {
    let page = json!({
        "data": [turn_json_desc_sample(), turn_json_older_sample()],
        "nextCursor": "older-cursor"
    });
    let (turns, item_ids) = map_thread_turns(&page, ws(), None).unwrap();
    assert_eq!(turns.len(), 2);
    assert_eq!(turns[0].id.as_str(), "turn-1");
    assert_eq!(turns[0].user.as_deref(), Some("第一轮"));
    assert_eq!(turns[1].id.as_str(), "turn-2");
    assert_eq!(turns[1].user.as_deref(), Some("第二轮"));
    assert_eq!(
        item_ids,
        vec![(ItemId::new("a-1"), 0), (ItemId::new("a-2"), 1)]
    );

    // bare array is accepted too
    let (turns, _) = map_thread_turns(&json!([turn_json_desc_sample()]), ws(), None).unwrap();
    assert_eq!(turns[0].id.as_str(), "turn-2");
}

#[test]
fn map_thread_turns_merges_older_page_in_front_of_existing() {
    let existing = Thread {
        id: "th-1".into(),
        workspace_id: ws(),
        title: "会话".into(),
        status: ThreadStatus::Idle,
        git: None,
        turns: vec![
            Turn {
                id: "turn-2".into(),
                user: Some("第二轮（已加载版本）".into()),
                status: TurnStatus::Completed,
                items: vec![Item::AgentMessage { text: "好的".into() }],
            },
            Turn {
                id: "turn-3".into(),
                user: Some("第三轮".into()),
                status: TurnStatus::Running,
                items: vec![],
            },
        ],
    };
    // desc page of older turns contains turn-2 (already loaded) and turn-1 (new)
    let page = json!({"data": [turn_json_desc_sample(), turn_json_older_sample()], "nextCursor": null});
    let (turns, item_ids) = map_thread_turns(&page, ws(), Some(&existing)).unwrap();
    assert_eq!(turns.len(), 3);
    assert_eq!(turns[0].id.as_str(), "turn-1");
    assert_eq!(turns[0].user.as_deref(), Some("第一轮"));
    // existing version wins for duplicated turn-2
    assert_eq!(turns[1].user.as_deref(), Some("第二轮（已加载版本）"));
    assert_eq!(turns[2].id.as_str(), "turn-3");
    // item ids cover only newly mapped turns, shifted by the flat offset
    assert_eq!(item_ids, vec![(ItemId::new("a-1"), 0)]);

    // empty page with existing keeps the existing turns
    let (turns, item_ids) = map_thread_turns(&json!({"data": []}), ws(), Some(&existing)).unwrap();
    assert_eq!(turns.len(), 2);
    assert!(item_ids.is_empty());

    // data that is neither an object with `data` nor an array is rejected
    assert_eq!(map_thread_turns(&json!({"nope": true}), ws(), None), None);
}

#[test]
fn map_thread_list_uses_read_states_and_resolves_workspaces() {
    let now = 1_800_000_000i64;
    let response = json!({
        "data": [
            {
                "id": "th-1",
                "cwd": "/work/project",
                "preview": "第一个",
                "updatedAt": now - 60,
                "status": {"type": "active", "activeFlags": []},
                "gitInfo": {"branch": "main"}
            },
            {
                "id": "th-2",
                "cwd": "/work/other",
                "name": "第二个",
                "updatedAt": now - 7200,
                "status": {"type": "idle"},
                "gitInfo": null
            },
            {"id": "th-3", "cwd": "/work/project", "updatedAt": now, "status": {"type": "idle"}}
        ],
        "readStates": {
            "th-1": {"revision": "r1", "firstUnread": {"kind": "turn", "id": "t2"}},
            "th-2": {"revision": "r1", "firstUnread": null}
        },
        "nextCursor": null
    });
    let summaries = map_thread_list(&response, |cwd| WorkspaceId::new(cwd), now);
    assert_eq!(summaries.len(), 3);
    assert_eq!(summaries[0].id.as_str(), "th-1");
    assert_eq!(summaries[0].workspace_id, WorkspaceId::new("/work/project"));
    assert_eq!(summaries[0].title, "第一个");
    assert_eq!(summaries[0].status, ThreadStatus::Running);
    assert_eq!(summaries[0].updated_at, "1 分钟前");
    assert_eq!(summaries[0].branch.as_deref(), Some("main"));
    assert!(summaries[0].unread);

    assert_eq!(summaries[1].workspace_id, WorkspaceId::new("/work/other"));
    assert_eq!(summaries[1].title, "第二个");
    assert_eq!(summaries[1].status, ThreadStatus::Idle);
    assert_eq!(summaries[1].updated_at, "2 小时前");
    assert_eq!(summaries[1].branch, None);
    assert!(!summaries[1].unread);

    // absent readState key → not unread, not eligible
    assert!(!summaries[2].unread);
    assert_eq!(summaries[2].title, "新会话");
}

// ---------------------------------------------------------------------------
// approvals
// ---------------------------------------------------------------------------

#[test]
fn approval_response_new_methods_use_decision_object() {
    let params = json!({"itemId": "i1", "threadId": "th", "turnId": "tu", "command": "rm -rf /"});
    for method in ["item/commandExecution/requestApproval", "item/fileChange/requestApproval"] {
        assert_eq!(
            map_approval_response(method, &params, ApprovalDecision::Allow),
            json!({"decision": "accept"})
        );
        assert_eq!(
            map_approval_response(method, &params, ApprovalDecision::AllowAlways),
            json!({"decision": "acceptForSession"})
        );
        assert_eq!(
            map_approval_response(method, &params, ApprovalDecision::Reject),
            json!({"decision": "decline"})
        );
    }
}

#[test]
fn approval_response_legacy_methods_wrap_review_decision() {
    let params = json!({"callId": "c1", "conversationId": "th", "command": ["ls"], "cwd": "/w", "parsedCmd": []});
    for method in ["execCommandApproval", "applyPatchApproval"] {
        assert_eq!(
            map_approval_response(method, &params, ApprovalDecision::Allow),
            json!({"decision": "approved"})
        );
        assert_eq!(
            map_approval_response(method, &params, ApprovalDecision::AllowAlways),
            json!({"decision": "approved_for_session"})
        );
        assert_eq!(
            map_approval_response(method, &params, ApprovalDecision::Reject),
            json!({"decision": {"denied": {"rejection": ""}}})
        );
    }
}

#[test]
fn approval_response_permissions_preserves_requested_profile() {
    let permissions = json!({
        "fileSystem": {"write": ["/work/project/out"], "read": ["/tmp"]},
        "network": {"enabled": true}
    });
    let params = json!({
        "cwd": "/work/project",
        "itemId": "i1",
        "permissions": permissions,
        "reason": "需要写入构建产物",
        "startedAtMs": 1,
        "threadId": "th",
        "turnId": "tu"
    });

    assert_eq!(
        map_approval_response("item/permissions/requestApproval", &params, ApprovalDecision::Allow),
        json!({"permissions": permissions, "scope": "turn"})
    );
    assert_eq!(
        map_approval_response("item/permissions/requestApproval", &params, ApprovalDecision::AllowAlways),
        json!({"permissions": permissions, "scope": "session"})
    );
    assert_eq!(
        map_approval_response("item/permissions/requestApproval", &params, ApprovalDecision::Reject),
        json!({"permissions": {}, "scope": "turn"})
    );

    // missing permissions falls back to an empty profile instead of null
    let empty = json!({"itemId": "i1"});
    assert_eq!(
        map_approval_response("item/permissions/requestApproval", &empty, ApprovalDecision::Allow),
        json!({"permissions": {}, "scope": "turn"})
    );
}

#[test]
fn approval_request_info_maps_kind_command_and_detail() {
    let exec = map_approval_request(
        "item/commandExecution/requestApproval",
        &json!({"command": "rm -rf build", "reason": "清理构建目录", "cwd": "/work"}),
    )
    .unwrap();
    assert_eq!(exec.kind, ApprovalKind::Command);
    assert_eq!(exec.command, "rm -rf build");
    assert_eq!(exec.detail, "清理构建目录");

    let legacy_exec = map_approval_request(
        "execCommandApproval",
        &json!({"command": ["bash", "-lc", "ls -la"], "reason": "列目录"}),
    )
    .unwrap();
    assert_eq!(legacy_exec.kind, ApprovalKind::Command);
    assert_eq!(legacy_exec.command, "bash -lc ls -la");
    assert_eq!(legacy_exec.detail, "列目录");

    let file = map_approval_request(
        "item/fileChange/requestApproval",
        &json!({"itemId": "i2", "reason": "需要写入 worktree"}),
    )
    .unwrap();
    assert_eq!(file.kind, ApprovalKind::FileChange);
    assert_eq!(file.detail, "需要写入 worktree");

    let patch = map_approval_request(
        "applyPatchApproval",
        &json!({
            "fileChanges": {
                "src/a.rs": {"type": "update"},
                "src/b.rs": {"type": "add"}
            }
        }),
    )
    .unwrap();
    assert_eq!(patch.kind, ApprovalKind::FileChange);
    assert!(patch.command.contains("src/a.rs"));
    assert!(patch.command.contains("src/b.rs"));

    let perms = map_approval_request(
        "item/permissions/requestApproval",
        &json!({"permissions": {}, "reason": "额外网络权限"}),
    )
    .unwrap();
    assert_eq!(perms.kind, ApprovalKind::Other);
    assert_eq!(perms.detail, "额外网络权限");

    // non-approval server requests must not be turned into approval cards
    assert_eq!(map_approval_request("mcpServer/elicitation/request", &json!({})), None);
    assert_eq!(map_approval_request("item/tool/call", &json!({})), None);
    assert_eq!(map_approval_request("attestation/generate", &json!({})), None);
}

// ---------------------------------------------------------------------------
// user input
// ---------------------------------------------------------------------------

#[test]
fn user_input_response_builds_answers_map_and_handles_skip() {
    let params = json!({
        "isBlocking": true,
        "itemId": "i1",
        "threadId": "th",
        "turnId": "tu",
        "questions": [
            {"id": "q1", "header": "范围", "question": "想改哪些文件？", "isOther": true, "options": []},
            {"id": "q2", "header": "测试", "question": "要补测试吗？", "isOther": false, "options": [{"label": "要", "description": "补测试"}, {"label": "不要", "description": "跳过"}]}
        ]
    });
    let answers = vec![
        UserInputAnswer { id: "q1".into(), answers: vec!["a".into(), "b".into()] },
        UserInputAnswer { id: "q2".into(), answers: vec!["要".into()] },
    ];

    assert_eq!(
        map_user_input_response(&params, &answers, false),
        json!({
            "answers": {
                "q1": {"answers": ["a", "b"]},
                "q2": {"answers": ["要"]}
            }
        })
    );

    // skipped → empty answers map (all questions left unanswered)
    assert_eq!(
        map_user_input_response(&params, &answers, true),
        json!({"answers": {}})
    );
    assert_eq!(map_user_input_response(&params, &[], false), json!({"answers": {}}));
}

#[test]
fn user_input_question_ids_and_prompt() {
    let params = json!({
        "questions": [
            {"id": "q1", "header": "范围", "question": "想改哪些文件？"},
            {"id": "q2", "header": "测试", "question": "要补测试吗？"}
        ]
    });
    assert_eq!(user_input_question_ids(&params), vec!["q1".to_string(), "q2".to_string()]);
    assert_eq!(user_input_prompt(&params), "想改哪些文件？\n要补测试吗？");

    // header is a fallback when `question` is missing; empty params → empty prompt
    assert_eq!(user_input_prompt(&json!({"questions": [{"id": "q3", "header": "只有标题"}]})), "只有标题");
    assert_eq!(user_input_prompt(&json!({})), "");
    assert!(user_input_question_ids(&json!({})).is_empty());
}

// ---------------------------------------------------------------------------
// item index helpers
// ---------------------------------------------------------------------------

#[test]
fn item_at_helpers_index_flat_items_across_turns() {
    let mut thread = map_thread(
        &json!({"thread": {
            "id": "th-1",
            "status": {"type": "idle"},
            "turns": [
                {"id": "t1", "status": "completed", "items": [{"type": "agentMessage", "id": "a1", "text": "one"}]},
                {"id": "t2", "status": "completed", "items": [
                    {"type": "agentMessage", "id": "a2", "text": "two"},
                    {"type": "agentMessage", "id": "a3", "text": "three"}
                ]}
            ]
        }}),
        ws(),
    )
    .unwrap();
    assert_eq!(item_at(&thread, 0), Some(&Item::AgentMessage { text: "one".into() }));
    assert_eq!(item_at(&thread, 2), Some(&Item::AgentMessage { text: "three".into() }));
    assert_eq!(item_at(&thread, 3), None);

    if let Some(Item::AgentMessage { text }) = item_at_mut(&mut thread, 1) {
        *text = "TWO".into();
    } else {
        panic!("expected mutable agent message at flat index 1");
    }
    assert_eq!(thread.turns[1].items[0], Item::AgentMessage { text: "TWO".into() });
    assert!(item_at_mut(&mut thread, 99).is_none());
}

#[test]
fn now_unix_secs_is_reasonable() {
    let now = now_unix_secs();
    assert!(now > 1_700_000_000);
    assert!(now < 4_000_000_000);
}
