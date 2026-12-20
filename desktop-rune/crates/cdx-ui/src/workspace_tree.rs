//! Pure workspace-tree, session-window, sorting and attention-view derivations.
//! Mirrors the behavior of the Web UI without depending on Rune elements.

use std::collections::HashMap;

use cdx_contract::{ThreadId, ThreadStatus, ThreadSummary, Workspace, WorkspaceId};

#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum WorkspaceViewMode {
    Workspace,
    #[default]
    Tree,
    Attention,
}

#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum WorkspaceSort {
    #[default]
    Updated,
    Name,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct SessionLimit {
    pub enabled: bool,
    pub count: usize,
}

impl Default for SessionLimit {
    fn default() -> Self {
        Self::new(false, 10)
    }
}

impl SessionLimit {
    pub const COUNTS: [usize; 4] = [5, 10, 15, 20];

    pub fn new(enabled: bool, count: usize) -> Self {
        Self { enabled, count: Self::normalize_count(count) }
    }

    pub fn normalize_count(count: usize) -> usize {
        if Self::COUNTS.contains(&count) { count } else { 10 }
    }

    pub fn label(&self) -> String {
        if self.enabled {
            format!("已启用 · {} 条", self.count)
        } else {
            "启用上限".to_owned()
        }
    }
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct WorkspaceNode {
    pub path: String,
    pub name: String,
    pub workspace_id: Option<WorkspaceId>,
    pub pinned: bool,
    pub threads: Vec<ThreadId>,
    pub children: Vec<WorkspaceNode>,
    pub shown_total: usize,
    pub candidate_total: usize,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum AttentionKind {
    Awaiting,
    Running,
    Unread,
    Read,
}

impl AttentionKind {
    pub fn label(self) -> &'static str {
        match self {
            Self::Awaiting => "等你处理",
            Self::Running => "运行中",
            Self::Unread => "刚完成未看",
            Self::Read => "已读",
        }
    }
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct AttentionGroup {
    pub kind: AttentionKind,
    pub thread_ids: Vec<ThreadId>,
}

pub fn normalize_path(path: &str) -> String {
    let trimmed = path.trim();
    if trimmed.is_empty() {
        return String::new();
    }
    let replaced = trimmed.replace('\\', "/");
    let absolute = replaced.starts_with('/');
    let mut parts: Vec<&str> = Vec::new();
    for segment in replaced.split('/') {
        match segment {
            "" | "." => {}
            ".." => {
                if matches!(parts.last(), Some(last) if *last != "..") {
                    parts.pop();
                } else if !absolute {
                    parts.push("..");
                }
            }
            value => parts.push(value),
        }
    }
    if absolute {
        if parts.is_empty() { "/".to_owned() } else { format!("/{}", parts.join("/")) }
    } else if parts.is_empty() {
        ".".to_owned()
    } else {
        parts.join("/")
    }
}

pub fn parent_path(path: &str) -> Option<String> {
    let normalized = normalize_path(path);
    if normalized.is_empty() || normalized == "/" || normalized == "." {
        return None;
    }
    let Some(index) = normalized.rfind('/') else {
        return None;
    };
    if index == 0 {
        return Some("/".to_owned());
    }
    Some(normalized[..index].to_owned())
}

pub fn is_ancestor(ancestor: &str, path: &str) -> bool {
    let ancestor = normalize_path(ancestor);
    let path = normalize_path(path);
    if ancestor.is_empty() || path.is_empty() || ancestor == path {
        return false;
    }
    if ancestor == "/" {
        return path.starts_with('/') && path.len() > 1;
    }
    path.strip_prefix(&ancestor)
        .is_some_and(|rest| rest.starts_with('/') && rest.len() > 1)
}

pub fn active_workspace_path<'a>(
    workspaces: &'a [Workspace],
    id: Option<&WorkspaceId>,
) -> Option<&'a str> {
    let id = id?;
    workspaces.iter().find(|workspace| &workspace.id == id).map(|workspace| workspace.path.as_str())
}

pub fn is_expanded(
    path: &str,
    active_workspace: Option<&str>,
    overrides: &HashMap<String, bool>,
) -> bool {
    let path = normalize_path(path);
    if let Some(expanded) = overrides.get(&path) {
        return *expanded;
    }
    active_workspace.is_some_and(|active| {
        let active = normalize_path(active);
        path == active || is_ancestor(&path, &active)
    })
}

pub fn expand_with_ancestors(path: &str, overrides: &mut HashMap<String, bool>) {
    let mut current = Some(normalize_path(path));
    while let Some(path) = current {
        if path.is_empty() || path == "." {
            break;
        }
        overrides.insert(path.clone(), true);
        if path == "/" {
            break;
        }
        current = parent_path(&path);
    }
}

#[allow(clippy::too_many_arguments)]
pub fn build_workspace_nodes(
    workspaces: &[Workspace],
    threads: &[ThreadSummary],
    mode: WorkspaceViewMode,
    sort: WorkspaceSort,
    limit: SessionLimit,
    query: &str,
    current_thread: Option<&ThreadId>,
) -> Vec<WorkspaceNode> {
    if mode == WorkspaceViewMode::Attention {
        return Vec::new();
    }
    let limit = SessionLimit::new(limit.enabled, limit.count);
    let query = query.trim().to_lowercase();
    let mut seen_paths = std::collections::HashSet::new();
    let mut entries: Vec<RealEntry> = Vec::new();

    for workspace in workspaces {
        let path = normalize_path(&workspace.path);
        if path.is_empty() || !seen_paths.insert(path.clone()) {
            continue;
        }
        let candidates: Vec<&ThreadSummary> = threads
            .iter()
            .filter(|thread| {
                thread.workspace_id == workspace.id
                    && (query.is_empty() || thread.title.to_lowercase().contains(&query))
            })
            .collect();
        let candidate_total = candidates.len();
        let shown = window_threads(&candidates, sort, limit, current_thread);
        entries.push(RealEntry {
            path,
            name: if workspace.name.trim().is_empty() {
                basename(&workspace.path)
            } else {
                workspace.name.clone()
            },
            workspace_id: workspace.id.clone(),
            pinned: workspace.pinned,
            threads: shown,
            candidate_total,
        });
    }

    if mode == WorkspaceViewMode::Workspace {
        return entries
            .into_iter()
            .filter(|entry| query.is_empty() || entry.candidate_total > 0)
            .map(|entry| WorkspaceNode {
                path: entry.path,
                name: entry.name,
                workspace_id: Some(entry.workspace_id),
                pinned: entry.pinned,
                shown_total: entry.threads.len(),
                candidate_total: entry.candidate_total,
                threads: entry.threads,
                children: Vec::new(),
            })
            .collect();
    }

    let mut temp: HashMap<String, TempNode> = HashMap::new();
    let mut roots: Vec<String> = Vec::new();
    for (index, entry) in entries.iter().enumerate() {
        for path in path_chain(&entry.path) {
            if temp.contains_key(&path) {
                continue;
            }
            let parent = parent_path(&path).filter(|parent| parent != "/");
            temp.insert(
                path.clone(),
                TempNode {
                    path: path.clone(),
                    name: basename(&path),
                    workspace: None,
                    children: Vec::new(),
                },
            );
            if let Some(parent) = parent.filter(|parent| temp.contains_key(parent)) {
                temp.get_mut(&parent).expect("parent inserted above").children.push(path);
            } else {
                roots.push(path);
            }
        }
        if let Some(node) = temp.get_mut(&entry.path) {
            node.name = entry.name.clone();
            node.workspace = Some(index);
        }
    }

    let mut forest = Vec::new();
    for root in roots {
        if let Some(node) = convert_node(&root, &mut temp, &entries, !query.is_empty()) {
            forest.push(node);
        }
    }
    forest
}

struct RealEntry {
    path: String,
    name: String,
    workspace_id: WorkspaceId,
    pinned: bool,
    threads: Vec<ThreadId>,
    candidate_total: usize,
}

struct TempNode {
    #[allow(dead_code)]
    path: String,
    name: String,
    workspace: Option<usize>,
    children: Vec<String>,
}

fn convert_node(
    path: &str,
    temp: &mut HashMap<String, TempNode>,
    entries: &[RealEntry],
    prune_empty: bool,
) -> Option<WorkspaceNode> {
    let node = temp.remove(path)?;
    let mut children: Vec<WorkspaceNode> = node
        .children
        .iter()
        .filter_map(|child| convert_node(child, temp, entries, prune_empty))
        .collect();
    let (workspace_id, pinned, name, threads, own_candidate) = match node.workspace {
        Some(index) => {
            let entry = &entries[index];
            (
                Some(entry.workspace_id.clone()),
                entry.pinned,
                entry.name.clone(),
                entry.threads.clone(),
                entry.candidate_total,
            )
        }
        None => (None, false, node.name.clone(), Vec::new(), 0),
    };
    let candidate_total = own_candidate + children.iter().map(|child| child.candidate_total).sum::<usize>();
    if prune_empty && candidate_total == 0 {
        return None;
    }
    let shown_total = threads.len() + children.iter().map(|child| child.shown_total).sum::<usize>();

    // A synthetic directory exists only to branch. With one child it is noise.
    if workspace_id.is_none() {
        if children.len() == 1 {
            return children.pop();
        }
        if children.is_empty() {
            return None;
        }
    }

    Some(WorkspaceNode {
        path: node.path,
        name,
        workspace_id,
        pinned,
        threads,
        children,
        shown_total,
        candidate_total,
    })
}

fn path_chain(path: &str) -> Vec<String> {
    let mut chain = Vec::new();
    let mut current = Some(normalize_path(path));
    while let Some(path) = current {
        if path.is_empty() || path == "/" || path == "." {
            break;
        }
        chain.push(path.clone());
        current = parent_path(&path).filter(|parent| parent != "/");
    }
    chain.reverse();
    chain
}

fn basename(path: &str) -> String {
    let normalized = normalize_path(path);
    if normalized == "/" {
        return "/".to_owned();
    }
    normalized.rsplit('/').next().unwrap_or(&normalized).to_owned()
}

fn window_threads(
    candidates: &[&ThreadSummary],
    sort: WorkspaceSort,
    limit: SessionLimit,
    current_thread: Option<&ThreadId>,
) -> Vec<ThreadId> {
    let mut selected = vec![!limit.enabled; candidates.len()];
    if limit.enabled {
        let count = limit.count.min(candidates.len());
        selected.fill(false);
        for slot in selected.iter_mut().take(count) {
            *slot = true;
        }
        if let Some(current_index) = current_thread
            .and_then(|current| candidates.iter().position(|thread| &thread.id == current))
        {
            if !selected[current_index] {
                if let Some(slot) = selected
                    .iter()
                    .enumerate()
                    .rev()
                    .find_map(|(index, on)| (*on && index != current_index).then_some(index))
                {
                    selected[slot] = false;
                }
                selected[current_index] = true;
            }
        }
    } else {
        selected.fill(true);
    }

    let mut rows: Vec<(usize, &ThreadSummary)> = candidates
        .iter()
        .enumerate()
        .filter(|(index, _)| selected[*index])
        .map(|(index, thread)| (index, *thread))
        .collect();
    if sort == WorkspaceSort::Name {
        rows.sort_by(|(_, a), (_, b)| natural_cmp(&thread_label(a), &thread_label(b)));
    }
    rows.into_iter().map(|(_, thread)| thread.id.clone()).collect()
}

fn thread_label(thread: &ThreadSummary) -> String {
    let title = thread.title.trim();
    if title.is_empty() { "未命名会话".to_owned() } else { title.to_owned() }
}

fn natural_cmp(left: &str, right: &str) -> std::cmp::Ordering {
    use std::cmp::Ordering;

    let a: Vec<char> = left.to_lowercase().chars().collect();
    let b: Vec<char> = right.to_lowercase().chars().collect();
    let (mut i, mut j) = (0usize, 0usize);
    while i < a.len() && j < b.len() {
        if a[i].is_ascii_digit() && b[j].is_ascii_digit() {
            let (a_start, b_start) = (i, j);
            while i < a.len() && a[i].is_ascii_digit() {
                i += 1;
            }
            while j < b.len() && b[j].is_ascii_digit() {
                j += 1;
            }
            let a_digits: String = a[a_start..i].iter().collect();
            let b_digits: String = b[b_start..j].iter().collect();
            let a_trimmed = a_digits.trim_start_matches('0');
            let b_trimmed = b_digits.trim_start_matches('0');
            let a_trimmed = if a_trimmed.is_empty() { "0" } else { a_trimmed };
            let b_trimmed = if b_trimmed.is_empty() { "0" } else { b_trimmed };
            let order = a_trimmed.len().cmp(&b_trimmed.len()).then_with(|| a_trimmed.cmp(b_trimmed));
            if order != Ordering::Equal {
                return order;
            }
            continue;
        }
        match a[i].cmp(&b[j]) {
            Ordering::Equal => {
                i += 1;
                j += 1;
            }
            order => return order,
        }
    }
    a.len().cmp(&b.len())
}

pub fn build_attention_groups(
    threads: &[ThreadSummary],
    query: &str,
    current_thread: Option<&ThreadId>,
    read_queue: &[ThreadId],
) -> Vec<AttentionGroup> {
    let query = query.trim().to_lowercase();
    let visible: Vec<&ThreadSummary> = threads
        .iter()
        .filter(|thread| query.is_empty() || thread.title.to_lowercase().contains(&query))
        .collect();
    let mut awaiting = Vec::new();
    let mut running = Vec::new();
    let mut unread = Vec::new();
    let mut higher = std::collections::HashSet::new();

    for thread in &visible {
        match thread.status {
            ThreadStatus::WaitingApproval | ThreadStatus::WaitingInput => {
                higher.insert(thread.id.clone());
                awaiting.push(thread.id.clone());
            }
            ThreadStatus::Running => {
                higher.insert(thread.id.clone());
                running.push(thread.id.clone());
            }
            _ if thread.unread && current_thread != Some(&thread.id) => {
                higher.insert(thread.id.clone());
                unread.push(thread.id.clone());
            }
            _ => {}
        }
    }

    let mut read: Vec<ThreadId> = Vec::new();
    let mut seen = std::collections::HashSet::new();
    for id in read_queue.iter().rev() {
        if higher.contains(id) || seen.contains(id) {
            continue;
        }
        if !visible.iter().any(|thread| &thread.id == id) {
            continue;
        }
        seen.insert(id.clone());
        read.push(id.clone());
        if read.len() == 3 {
            break;
        }
    }
    read.reverse();

    let mut groups = Vec::new();
    for (kind, ids) in [
        (AttentionKind::Awaiting, awaiting),
        (AttentionKind::Running, running),
        (AttentionKind::Unread, unread),
        (AttentionKind::Read, read),
    ] {
        if !ids.is_empty() {
            groups.push(AttentionGroup { kind, thread_ids: ids });
        }
    }
    groups
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ws(id: &str, path: &str) -> Workspace {
        Workspace::new(id, path.rsplit('/').next().unwrap_or(path), path)
    }

    fn thread(id: &str, workspace: &str, title: &str) -> ThreadSummary {
        ThreadSummary {
            id: ThreadId::new(id),
            workspace_id: WorkspaceId::new(workspace),
            title: title.to_owned(),
            status: ThreadStatus::Idle,
            updated_at: "刚刚".into(),
            unread: false,
            branch: None,
        }
    }

    fn ids(node: &WorkspaceNode) -> Vec<&str> {
        node.threads.iter().map(|id| id.as_str()).collect()
    }

    #[test]
    fn path_helpers_respect_directory_boundaries() {
        assert_eq!(normalize_path("/a//b/"), "/a/b");
        assert_eq!(parent_path("/a/b"), Some("/a".into()));
        assert_eq!(parent_path("/a"), Some("/".into()));
        assert_eq!(parent_path("/"), None);
        assert!(is_ancestor("/a", "/a/b"));
        assert!(is_ancestor("/a", "/a/bc"));
        assert!(!is_ancestor("/a", "/ab"));
        assert!(!is_ancestor("/a", "/a"));
    }

    #[test]
    fn tree_compresses_unary_synthetic_dirs_and_keeps_children_before_own_threads() {
        let workspaces = vec![ws("root", "/repo"), ws("child", "/repo/pkg"), ws("deep", "/alone/deep/app")];
        let threads = vec![
            thread("own", "root", "Root thread"),
            thread("kid", "child", "Child thread"),
            thread("deep", "deep", "Deep thread"),
        ];
        let forest = build_workspace_nodes(
            &workspaces,
            &threads,
            WorkspaceViewMode::Tree,
            WorkspaceSort::Updated,
            SessionLimit::default(),
            "",
            None,
        );
        assert_eq!(forest.len(), 2);
        let root = forest.iter().find(|n| n.path == "/repo").unwrap();
        assert_eq!(root.workspace_id.as_ref().map(|x| x.as_str()), Some("root"));
        assert_eq!(root.children[0].path, "/repo/pkg");
        assert_eq!(ids(root), vec!["own"]);
        let deep = forest.iter().find(|n| n.path == "/alone/deep/app").unwrap();
        assert_eq!(deep.workspace_id.as_ref().map(|x| x.as_str()), Some("deep"));
        assert!(deep.children.is_empty());
    }

    #[test]
    fn tree_keeps_branching_synthetic_nodes_but_never_the_volume_root() {
        let workspaces = vec![ws("a", "/work/alpha"), ws("b", "/work/beta")];
        let forest = build_workspace_nodes(
            &workspaces,
            &[],
            WorkspaceViewMode::Tree,
            WorkspaceSort::Updated,
            SessionLimit::default(),
            "",
            None,
        );
        assert_eq!(forest.len(), 1);
        assert_eq!(forest[0].path, "/work");
        assert!(forest[0].workspace_id.is_none(), "/work is a synthetic branch");
        assert_eq!(forest[0].children.len(), 2);
        assert!(forest.iter().all(|n| n.path != "/"));
    }

    #[test]
    fn search_filters_before_the_session_window() {
        let workspaces = vec![ws("ws", "/ws")];
        let mut threads: Vec<_> = (0..7)
            .map(|i| thread(&format!("t{i}"), "ws", &format!("Topic {i}")))
            .collect();
        threads[6].title = "Needle".into();
        let forest = build_workspace_nodes(
            &workspaces,
            &threads,
            WorkspaceViewMode::Workspace,
            WorkspaceSort::Updated,
            SessionLimit::new(true, 5),
            "needle",
            None,
        );
        assert_eq!(forest[0].candidate_total, 1);
        assert_eq!(forest[0].shown_total, 1);
        assert_eq!(ids(&forest[0]), vec!["t6"]);
    }

    #[test]
    fn session_window_keeps_the_current_thread_without_exceeding_the_limit() {
        let workspaces = vec![ws("ws", "/ws")];
        let threads: Vec<_> = (0..6)
            .map(|i| thread(&format!("t{i}"), "ws", &format!("Thread {i}")))
            .collect();
        let current = ThreadId::new("t5");
        let forest = build_workspace_nodes(
            &workspaces,
            &threads,
            WorkspaceViewMode::Workspace,
            WorkspaceSort::Updated,
            SessionLimit::new(true, 5),
            "",
            Some(&current),
        );
        assert_eq!(forest[0].candidate_total, 6);
        assert_eq!(forest[0].shown_total, 5);
        assert_eq!(ids(&forest[0]), vec!["t0", "t1", "t2", "t3", "t5"]);
    }

    #[test]
    fn name_sort_is_case_insensitive_and_numeric() {
        let workspaces = vec![ws("ws", "/ws")];
        let threads = vec![
            thread("ten", "ws", "10 things"),
            thread("two", "ws", "2 things"),
            thread("alpha", "ws", "alpha"),
            thread("beta", "ws", "Beta"),
        ];
        let forest = build_workspace_nodes(
            &workspaces,
            &threads,
            WorkspaceViewMode::Workspace,
            WorkspaceSort::Name,
            SessionLimit::default(),
            "",
            None,
        );
        assert_eq!(ids(&forest[0]), vec!["two", "ten", "alpha", "beta"]);
    }

    #[test]
    fn attention_groups_follow_priority_and_read_queue() {
        let mut waiting = thread("wait", "ws", "waiting");
        waiting.status = ThreadStatus::WaitingApproval;
        let mut running = thread("run", "ws", "running");
        running.status = ThreadStatus::Running;
        let mut unread = thread("unread", "ws", "unread");
        unread.unread = true;
        let read = thread("read", "ws", "read");
        let current = ThreadId::new("run");
        let groups = build_attention_groups(
            &[waiting, running, unread, read],
            "",
            Some(&current),
            &[ThreadId::new("read")],
        );
        assert_eq!(groups.iter().map(|g| g.kind).collect::<Vec<_>>(), vec![
            AttentionKind::Awaiting,
            AttentionKind::Running,
            AttentionKind::Unread,
            AttentionKind::Read
        ]);
        assert_eq!(groups[0].thread_ids, vec![ThreadId::new("wait")]);
        assert_eq!(groups[3].thread_ids, vec![ThreadId::new("read")]);
    }

    #[test]
    fn expansion_defaults_to_the_active_path_and_ancestors() {
        let mut overrides = HashMap::new();
        assert!(is_expanded("/a", Some("/a/b"), &overrides));
        assert!(is_expanded("/a/b", Some("/a/b"), &overrides));
        assert!(!is_expanded("/x", Some("/a/b"), &overrides));
        overrides.insert("/a".into(), false);
        assert!(!is_expanded("/a", Some("/a/b"), &overrides));
        expand_with_ancestors("/a/b", &mut overrides);
        assert_eq!(overrides.get("/a"), Some(&true));
        assert_eq!(overrides.get("/a/b"), Some(&true));
    }

    #[test]
    fn active_workspace_path_uses_the_workspace_table() {
        let workspaces = vec![ws("one", "/real/one")];
        assert_eq!(
            active_workspace_path(&workspaces, Some(&WorkspaceId::new("one"))),
            Some("/real/one")
        );
        assert_eq!(active_workspace_path(&workspaces, Some(&WorkspaceId::new("missing"))), None);
    }
}
