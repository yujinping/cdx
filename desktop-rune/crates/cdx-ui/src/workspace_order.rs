//! Pure workspace ordering helpers shared by the sidebar UI and node tests.
//!
//! Mirrors `public/wspins.js` and `public/workspaces.js`. The persisted array keeps one
//! invariant: pinned workspaces form the leading block (newest pin first), unpinned
//! workspaces follow in manual order.

use std::collections::HashSet;

use cdx_contract::{Workspace, WorkspaceId};

pub const DEFAULT_PINNED_MAX: usize = 3;

fn json_number(value: &serde_json::Value) -> Option<f64> {
    match value {
        serde_json::Value::Number(number) => number.as_f64(),
        serde_json::Value::String(text) => {
            let trimmed = text.trim();
            if trimmed.is_empty() {
                Some(0.0)
            } else {
                trimmed.parse::<f64>().ok().filter(|parsed| parsed.is_finite())
            }
        }
        serde_json::Value::Bool(flag) => Some(if *flag { 1.0 } else { 0.0 }),
        _ => None,
    }
}

fn clamp_pinned_number(number: f64) -> usize {
    let truncated = number.trunc();
    if truncated < 1.0 {
        1
    } else if truncated > 9.0 {
        9
    } else {
        truncated as usize
    }
}

/// Clamp an integer limit to the 1..=9 range used by settings.
pub fn clamp_pinned_max(value: i64) -> usize {
    value.clamp(1, 9) as usize
}

/// `pinnedMaxOf(settings)`: missing/null/non-numeric returns the default 3, numeric values are
/// truncated and clamped to 1..=9.
pub fn pinned_max_of(settings: Option<&serde_json::Value>) -> usize {
    let Some(settings) = settings else { return DEFAULT_PINNED_MAX; };
    let raw = settings.get("pinnedMax").or_else(|| settings.get("pinned_max"));
    let Some(raw) = raw.filter(|value| !value.is_null()) else { return DEFAULT_PINNED_MAX; };
    let Some(number) = json_number(raw) else { return DEFAULT_PINNED_MAX; };
    clamp_pinned_number(number)
}

#[derive(Clone, Debug, PartialEq)]
pub struct PinOutcome {
    pub list: Vec<Workspace>,
    pub evicted: usize,
}

fn workspace_name(path: &str) -> String {
    let parts: Vec<&str> =
        path.split(|ch| ch == '/' || ch == '\\').filter(|part| !part.is_empty()).collect();
    match parts.last() {
        Some(last) => (*last).to_owned(),
        None => path.to_owned(),
    }
}

/// Pin a workspace (`pinWorkspace`): put it at the front of the pinned block, stamping
/// `pinned_at`; when the block is full, evict the oldest pin to the first unpinned slot.
pub fn pin_workspace(list: &[Workspace], path: &str, max: i64, now: i64) -> PinOutcome {
    let limit = clamp_pinned_max(max);
    let index = list.iter().position(|workspace| workspace.path == path);
    if let Some(index) = index {
        if list[index].pinned {
            return PinOutcome { list: list.to_vec(), evicted: 0 };
        }
    }

    let mut victim: Option<usize> = None;
    let mut oldest: i64 = 0;
    for (index, workspace) in list.iter().enumerate() {
        if !workspace.pinned {
            continue;
        }
        let at = workspace.pinned_at;
        if victim.is_none() || at <= oldest {
            victim = Some(index);
            oldest = at;
        }
    }
    let pinned_count = list.iter().filter(|workspace| workspace.pinned).count();
    let evicted = usize::from(victim.is_some() && pinned_count >= limit);

    let mut entry = match index {
        Some(index) => list[index].clone(),
        None => {
            let mut workspace =
                Workspace::new(WorkspaceId::new(""), workspace_name(path), path);
            workspace.added_at = now;
            workspace
        }
    };
    entry.pinned = true;
    entry.pinned_at = now;

    let mut pinned_rest = Vec::new();
    let mut unpinned_rest = Vec::new();
    let mut victim_entry: Option<Workspace> = None;
    for (position, workspace) in list.iter().enumerate() {
        if Some(position) == index {
            continue;
        }
        if evicted == 1 && Some(position) == victim {
            let mut evicted_workspace = workspace.clone();
            evicted_workspace.pinned = false;
            evicted_workspace.pinned_at = 0;
            victim_entry = Some(evicted_workspace);
            continue;
        }
        if workspace.pinned {
            pinned_rest.push(workspace.clone());
        } else {
            unpinned_rest.push(workspace.clone());
        }
    }

    let mut next = Vec::with_capacity(list.len() + usize::from(index.is_none()));
    next.push(entry);
    next.extend(pinned_rest);
    if let Some(victim_entry) = victim_entry {
        next.push(victim_entry);
    }
    next.extend(unpinned_rest);
    PinOutcome { list: next, evicted }
}

/// Unpin a workspace (`unpinWorkspace`): place it first in the unpinned block. Idempotent for
/// missing or already-unpinned entries.
pub fn unpin_workspace(list: &[Workspace], path: &str) -> Vec<Workspace> {
    let Some(index) = list.iter().position(|workspace| workspace.path == path) else {
        return list.to_vec();
    };
    if !list[index].pinned {
        return list.to_vec();
    }
    let mut entry = list[index].clone();
    entry.pinned = false;
    entry.pinned_at = 0;
    let rest: Vec<Workspace> = list
        .iter()
        .enumerate()
        .filter(|(position, _)| *position != index)
        .map(|(_, workspace)| workspace.clone())
        .collect();
    let pinned_count = rest.iter().filter(|workspace| workspace.pinned).count();
    let mut out = Vec::with_capacity(list.len());
    out.extend(rest[..pinned_count].iter().cloned());
    out.push(entry);
    out.extend(rest[pinned_count..].iter().cloned());
    out
}

/// Move a workspace within the same pinned/unpinned block (`moveWorkspace`).
///
/// Cross-block and out-of-range moves are rejected without touching the input list.
pub fn move_workspace(
    list: &[Workspace],
    from: i64,
    to: i64,
    after: bool,
) -> Result<Vec<Workspace>, &'static str> {
    if from < 0 || to < 0 || from >= list.len() as i64 || to >= list.len() as i64 {
        return Err("无效的拖动位置");
    }
    let from = from as usize;
    let to = to as usize;
    if from == to {
        return Ok(list.to_vec());
    }
    if list[from].pinned != list[to].pinned {
        return Err("不能跨置顶块拖动");
    }
    let mut arr: Vec<Workspace> = list.to_vec();
    let item = arr.remove(from);
    let target_index = if to > from { to - 1 } else { to };
    arr.insert(target_index + usize::from(after), item);
    Ok(arr)
}

/// Re-apply the invariant: pinned entries first (relative order kept), unpinned after.
pub fn partition_pinned(list: &[Workspace]) -> Vec<Workspace> {
    let mut out = Vec::with_capacity(list.len());
    out.extend(list.iter().filter(|workspace| workspace.pinned).cloned());
    out.extend(list.iter().filter(|workspace| !workspace.pinned).cloned());
    out
}

/// Keep the newest `max` pinned entries by `pinned_at` and unpin the rest (`TrimPinnedToMax`).
/// Returns the reordered list and how many pins were removed.
pub fn trim_pinned_to_max(list: &[Workspace], max: usize) -> (Vec<Workspace>, usize) {
    let mut pinned: Vec<usize> =
        list.iter().enumerate().filter(|(_, workspace)| workspace.pinned).map(|(i, _)| i).collect();
    if pinned.len() <= max {
        return (list.to_vec(), 0);
    }
    // Stable descending sort by pinned_at, matching Go's sort.SliceStable.
    pinned.sort_by(|&left, &right| list[right].pinned_at.cmp(&list[left].pinned_at));
    let keep: HashSet<usize> = pinned.into_iter().take(max).collect();
    let mut out = Vec::with_capacity(list.len());
    for (index, workspace) in list.iter().enumerate() {
        if workspace.pinned && keep.contains(&index) {
            out.push(workspace.clone());
        }
    }
    for (index, workspace) in list.iter().enumerate() {
        if workspace.pinned && keep.contains(&index) {
            continue;
        }
        let mut kept = workspace.clone();
        if kept.pinned {
            kept.pinned = false;
            kept.pinned_at = 0;
        }
        out.push(kept);
    }
    let removed = list.iter().filter(|workspace| workspace.pinned).count() - max;
    (out, removed)
}

/// Reorder saved workspaces by a submitted path list, appending unmentioned entries in their
/// original relative order, then re-applying [`partition_pinned`].
pub fn reorder_workspaces(list: &[Workspace], paths: &[String]) -> Vec<Workspace> {
    let mut used = vec![false; list.len()];
    let mut ordered = Vec::with_capacity(list.len());
    for path in paths {
        if path.is_empty() {
            continue;
        }
        for (index, workspace) in list.iter().enumerate() {
            if used[index] || workspace.path != *path {
                continue;
            }
            used[index] = true;
            ordered.push(workspace.clone());
            break;
        }
    }
    for (index, workspace) in list.iter().enumerate() {
        if !used[index] {
            ordered.push(workspace.clone());
        }
    }
    partition_pinned(&ordered)
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct WorkspaceChoice {
    pub value: String,
    pub label: String,
    pub desc: String,
}

/// Options for the branch-row workspace picker (`workspaceChoices`).
///
/// Saved workspaces keep their order; hidden or missing directories are skipped unless they are
/// the current directory, which is always included (appended when not saved).
pub fn workspace_choices(
    workspaces: &[Workspace],
    current: &str,
    hidden: &[String],
) -> Vec<WorkspaceChoice> {
    let mut seen: HashSet<String> = HashSet::new();
    let mut out = Vec::new();
    let mut add = |path: &str, exists: bool| {
        if path.is_empty() || seen.contains(path) {
            return;
        }
        let is_current = path == current;
        if !exists && !is_current {
            return;
        }
        if hidden.iter().any(|entry| entry == path) && !is_current {
            return;
        }
        seen.insert(path.to_owned());
        out.push(WorkspaceChoice {
            value: path.to_owned(),
            label: workspace_name(path),
            desc: path.to_owned(),
        });
    };
    for workspace in workspaces {
        if workspace.path.is_empty() {
            continue;
        }
        add(&workspace.path, workspace.exists);
    }
    if !current.is_empty() {
        add(current, true);
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ws(path: &str, pinned: bool, pinned_at: i64) -> Workspace {
        let mut workspace = Workspace::new(WorkspaceId::new(path), workspace_name(path), path);
        workspace.added_at = 1;
        workspace.exists = true;
        workspace.pinned = pinned;
        workspace.pinned_at = pinned_at;
        workspace
    }

    fn plain(path: &str) -> Workspace {
        ws(path, false, 0)
    }

    fn paths(list: &[Workspace]) -> Vec<&str> {
        list.iter().map(|workspace| workspace.path.as_str()).collect()
    }

    fn pinned_paths(list: &[Workspace]) -> Vec<&str> {
        list.iter()
            .filter(|workspace| workspace.pinned)
            .map(|workspace| workspace.path.as_str())
            .collect()
    }

    #[test]
    fn pinned_max_defaults_and_clamps_to_one_through_nine() {
        use serde_json::json;
        assert_eq!(pinned_max_of(None), 3);
        assert_eq!(pinned_max_of(Some(&json!({}))), 3);
        assert_eq!(pinned_max_of(Some(&json!({ "pinnedMax": 5 }))), 5);
        assert_eq!(pinned_max_of(Some(&json!({ "pinnedMax": 0 }))), 1);
        assert_eq!(pinned_max_of(Some(&json!({ "pinnedMax": -2 }))), 1);
        assert_eq!(pinned_max_of(Some(&json!({ "pinnedMax": 99 }))), 9);
        assert_eq!(pinned_max_of(Some(&json!({ "pinnedMax": 3.7 }))), 3);
        assert_eq!(pinned_max_of(Some(&json!({ "pinnedMax": "x" }))), 3);
        assert_eq!(pinned_max_of(Some(&json!({ "pinnedMax": null }))), 3);
        assert_eq!(pinned_max_of(Some(&json!({ "pinnedMax": "5" }))), 5);
        assert_eq!(pinned_max_of(Some(&json!({ "pinned_max": 7 }))), 7);
        assert_eq!(clamp_pinned_max(0), 1);
        assert_eq!(clamp_pinned_max(10), 9);
    }

    #[test]
    fn pin_moves_workspace_to_the_first_row_and_stamps_pinned_at() {
        let list = vec![plain("/a"), plain("/b"), plain("/c")];
        let result = pin_workspace(&list, "/c", 3, 1000);
        assert_eq!(paths(&result.list), vec!["/c", "/a", "/b"]);
        assert_eq!(pinned_paths(&result.list), vec!["/c"]);
        assert_eq!(result.list[0].pinned_at, 1000);
        assert_eq!(result.evicted, 0);
        // Does not mutate the input.
        assert_eq!(paths(&list), vec!["/a", "/b", "/c"]);
    }

    #[test]
    fn pinning_an_already_pinned_workspace_is_idempotent() {
        let list = vec![ws("/b", true, 2000), ws("/a", true, 1000), plain("/c")];
        let result = pin_workspace(&list, "/b", 3, 9999);
        assert_eq!(result.evicted, 0);
        assert_eq!(paths(&result.list), vec!["/b", "/a", "/c"]);
        assert_eq!(result.list[0].pinned_at, 2000);
        assert_eq!(pinned_paths(&result.list).len(), 2);
    }

    #[test]
    fn pin_when_full_evicts_the_oldest_pin_to_the_unpinned_block() {
        let list = vec![
            ws("/b", true, 3000),
            ws("/a", true, 2000),
            ws("/c", true, 1000),
            plain("/d"),
        ];
        let result = pin_workspace(&list, "/d", 3, 4000);
        assert_eq!(result.evicted, 1);
        assert_eq!(paths(&result.list), vec!["/d", "/b", "/a", "/c"]);
        assert_eq!(pinned_paths(&result.list), vec!["/d", "/b", "/a"]);
        assert!(!result.list[3].pinned);
        assert_eq!(result.list[3].pinned_at, 0);
        assert_eq!(paths(&list), vec!["/b", "/a", "/c", "/d"]);
    }

    #[test]
    fn pin_with_limit_one_evicts_the_only_existing_pin() {
        let list = vec![ws("/a", true, 1000), plain("/b")];
        let result = pin_workspace(&list, "/b", 1, 2000);
        assert_eq!(paths(&result.list), vec!["/b", "/a"]);
        assert_eq!(pinned_paths(&result.list), vec!["/b"]);
        assert_eq!(result.evicted, 1);
    }

    #[test]
    fn unpin_moves_workspace_to_the_first_unpinned_slot() {
        let list = vec![
            ws("/a", true, 3000),
            ws("/b", true, 2000),
            ws("/c", true, 1000),
            plain("/d"),
        ];
        let result = unpin_workspace(&list, "/b");
        assert_eq!(paths(&result), vec!["/a", "/c", "/b", "/d"]);
        assert_eq!(pinned_paths(&result), vec!["/a", "/c"]);
        assert!(!result[2].pinned);
        assert_eq!(result[2].pinned_at, 0);
    }

    #[test]
    fn unpin_missing_or_unpinned_is_idempotent() {
        let list = vec![ws("/a", true, 1000), plain("/b")];
        assert_eq!(paths(&unpin_workspace(&list, "/b")), vec!["/a", "/b"]);
        assert_eq!(paths(&unpin_workspace(&list, "/missing")), vec!["/a", "/b"]);
    }

    #[test]
    fn move_workspace_reorders_within_the_same_block() {
        let list = vec![
            ws("/p1", true, 2000),
            ws("/p2", true, 1000),
            plain("/a"),
            plain("/b"),
            plain("/c"),
        ];
        let result = move_workspace(&list, 2, 4, true).unwrap();
        assert_eq!(paths(&result), vec!["/p1", "/p2", "/b", "/c", "/a"]);
        let result = move_workspace(&result, 0, 1, false).unwrap();
        assert_eq!(paths(&result), vec!["/p1", "/p2", "/b", "/c", "/a"]);
        let result = move_workspace(&list, 0, 1, true).unwrap();
        assert_eq!(paths(&result), vec!["/p2", "/p1", "/a", "/b", "/c"]);
        // Moving onto itself is a no-op.
        assert_eq!(paths(&move_workspace(&list, 2, 2, true).unwrap()), paths(&list));
    }

    #[test]
    fn move_workspace_rejects_cross_block_and_out_of_range_without_mutation() {
        let list = vec![ws("/p", true, 1000), plain("/a"), plain("/b")];
        assert!(move_workspace(&list, 0, 1, false).is_err());
        assert!(move_workspace(&list, 1, 0, false).is_err());
        assert!(move_workspace(&list, 1, 9, true).is_err());
        assert!(move_workspace(&list, -1, 1, true).is_err());
        assert_eq!(paths(&list), vec!["/p", "/a", "/b"]);
    }

    #[test]
    fn partition_trim_and_reorder_helpers_follow_store_rules() {
        let list = vec![plain("/a"), ws("/p1", true, 1000), plain("/b"), ws("/p2", true, 3000)];
        assert_eq!(paths(&partition_pinned(&list)), vec!["/p1", "/p2", "/a", "/b"]);

        let (trimmed, removed) = trim_pinned_to_max(&list, 1);
        assert_eq!(removed, 1);
        assert_eq!(paths(&trimmed), vec!["/p2", "/a", "/p1", "/b"]);
        assert!(!trimmed[2].pinned);
        assert_eq!(trimmed[2].pinned_at, 0);

        let (same, none) = trim_pinned_to_max(&list, 3);
        assert_eq!(none, 0);
        assert_eq!(paths(&same), paths(&list));

        let reordered = reorder_workspaces(
            &list,
            &["/b".to_owned(), "/missing".to_owned(), "/p2".to_owned()],
        );
        // Submitted entries first (keeping their pinned status), unmentioned appended, then the
        // pinned block is re-applied at the front.
        assert_eq!(paths(&reordered), vec!["/p2", "/p1", "/b", "/a"]);
    }

    #[test]
    fn workspace_choices_keep_order_and_skip_hidden_or_missing_except_current() {
        let workspaces = vec![
            ws("/Users/edy/ws/cdx", false, 0),
            ws("/Users/edy/ws/blog", false, 0),
        ];
        let out = workspace_choices(&workspaces, "/Users/edy/ws/cdx", &[]);
        let values: Vec<&str> = out.iter().map(|row| row.value.as_str()).collect();
        assert_eq!(values, vec!["/Users/edy/ws/cdx", "/Users/edy/ws/blog"]);
        assert_eq!(out[0].label, "cdx");
        assert_eq!(out[0].desc, "/Users/edy/ws/cdx");

        let mut gone = ws("/a/gone", false, 0);
        gone.exists = false;
        let workspaces = vec![
            ws("/a/keep", false, 0),
            ws("/a/hidden", false, 0),
            gone,
            ws("/a/current-hidden", false, 0),
        ];
        let out = workspace_choices(
            &workspaces,
            "/a/current-hidden",
            &["/a/hidden".to_owned(), "/a/current-hidden".to_owned()],
        );
        let values: Vec<&str> = out.iter().map(|row| row.value.as_str()).collect();
        assert_eq!(values, vec!["/a/keep", "/a/current-hidden"]);

        let out = workspace_choices(&[ws("/a/one", false, 0)], "/b/two", &[]);
        let values: Vec<&str> = out.iter().map(|row| row.value.as_str()).collect();
        assert_eq!(values, vec!["/a/one", "/b/two"]);
        assert_eq!(out[1].label, "two");

        let out = workspace_choices(
            &[ws("/a/one", false, 0), ws("/a/one", false, 0)],
            "/a/one",
            &[],
        );
        assert_eq!(out.len(), 1);

        assert!(workspace_choices(&[], "", &[]).is_empty());

        let out = workspace_choices(&[ws("/a/one/", false, 0), ws("/", false, 0)], "/a/one/", &[]);
        let values: Vec<&str> = out.iter().map(|row| row.value.as_str()).collect();
        assert_eq!(values, vec!["/a/one/", "/"]);
        assert_eq!(out[0].label, "one");
        assert_eq!(out[1].label, "/");
    }
}
