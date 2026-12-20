//! Pure workspace-tree, session-window, sorting and attention-view derivations.
//! Mirrors the behavior of the Go/Web UI (`public/wstree.js`, `public/threadwindow.js`,
//! `public/threadorder.js`, `public/attentionview.js`) without depending on Rune elements.

use std::collections::{HashMap, HashSet};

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

/// One node of the derived workspace tree (real workspace or synthetic directory).
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct WorkspaceNode {
    /// For real workspaces this keeps the original input spelling; synthetic directories use the
    /// normalized volume path.
    pub path: String,
    pub name: String,
    /// `None` for synthetic directories, and for an active directory that is not a saved workspace.
    pub workspace_id: Option<WorkspaceId>,
    pub pinned: bool,
    /// Synthetic directories are never real workspaces and carry no inline actions.
    pub synthetic: bool,
    /// Synthetic directories always exist; real workspaces reflect the filesystem check.
    pub exists: bool,
    pub threads: Vec<ThreadId>,
    pub children: Vec<WorkspaceNode>,
    /// Recursive shown total (own windowed threads + descendants).
    pub shown_total: usize,
    /// Recursive candidate total (own matching threads + descendants).
    pub candidate_total: usize,
}

/// A group input to [`build_workspace_tree`], mirroring the JS `threadGroups()` output.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct WorkspaceGroup {
    pub path: String,
    pub name: String,
    pub workspace_id: Option<WorkspaceId>,
    pub pinned: bool,
    pub exists: bool,
    pub threads: Vec<ThreadId>,
    pub candidate_total: usize,
}

impl WorkspaceGroup {
    pub fn new(path: impl Into<String>) -> Self {
        let path = path.into();
        let name = base_name(&path);
        Self {
            path,
            name,
            workspace_id: None,
            pinned: false,
            exists: true,
            threads: Vec::new(),
            candidate_total: 0,
        }
    }

    pub fn pinned(mut self, pinned: bool) -> Self {
        self.pinned = pinned;
        self
    }

    pub fn exists(mut self, exists: bool) -> Self {
        self.exists = exists;
        self
    }

    pub fn with_threads(mut self, threads: Vec<ThreadId>) -> Self {
        self.candidate_total = self.candidate_total.max(threads.len());
        self.threads = threads;
        self
    }
}

/// Volume descriptor matching `parsePath` in `public/wstree.js`.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct WorkspaceVolume {
    pub key: String,
    pub root: String,
    pub ci: bool,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct ParsedPath {
    pub volume: WorkspaceVolume,
    pub segments: Vec<String>,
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

// ---------------------------------------------------------------------------
// Paths and volumes
// ---------------------------------------------------------------------------

/// Normalize a tree path exactly like `normPath` in `public/wstree.js`.
///
/// Note: this intentionally does **not** trim whitespace or collapse `.`/`..`; the filesystem
/// layer (`persist::normalize_path`) is a separate concern.
pub fn normalize_path(path: &str) -> String {
    let mut bytes: Vec<u8> =
        path.as_bytes().iter().map(|&b| if b == b'\\' { b'/' } else { b }).collect();
    if bytes.is_empty() {
        return String::new();
    }
    // Lowercase ASCII drive letters at the start become uppercase (`c:` -> `C:`).
    if bytes.len() >= 2 && bytes[0].is_ascii_lowercase() && bytes[1] == b':' {
        bytes[0] = bytes[0].to_ascii_uppercase();
    }
    // UNC paths keep their leading `//` and collapse runs of slashes after it; every other path
    // collapses all runs of slashes.
    let keep = if bytes.starts_with(b"//") { 2 } else { 0 };
    let mut out: Vec<u8> = Vec::with_capacity(bytes.len());
    out.extend_from_slice(&bytes[..keep]);
    let mut prev_slash = false;
    for &b in &bytes[keep..] {
        if b == b'/' {
            if prev_slash {
                continue;
            }
            prev_slash = true;
        } else {
            prev_slash = false;
        }
        out.push(b);
    }
    let is_root = out == b"/"
        || (out.len() == 3 && out[0].is_ascii_uppercase() && out[1] == b':' && out[2] == b'/');
    if !is_root && out.len() > 1 {
        while out.last() == Some(&b'/') {
            out.pop();
        }
    }
    String::from_utf8(out).unwrap_or_default()
}

/// Split a normalized path into its volume descriptor and segments (`parsePath`).
pub fn parse_path(path: &str) -> Option<ParsedPath> {
    let s = normalize_path(path);
    if s.is_empty() {
        return None;
    }
    let bytes = s.as_bytes();
    if bytes.len() >= 2 && bytes[0].is_ascii_uppercase() && bytes[1] == b':' {
        let drive = s[..2].to_owned();
        let rest = s[2..].trim_start_matches('/');
        let segments: Vec<String> =
            rest.split('/').filter(|seg| !seg.is_empty()).map(str::to_owned).collect();
        return Some(ParsedPath {
            volume: WorkspaceVolume { key: drive.clone(), root: format!("{drive}/"), ci: true },
            segments,
        });
    }
    if let Some(rest) = s.strip_prefix("//") {
        let parts: Vec<&str> = rest.split('/').filter(|seg| !seg.is_empty()).collect();
        let root = format!("//{}", parts.iter().take(2).copied().collect::<Vec<_>>().join("/"));
        return Some(ParsedPath {
            volume: WorkspaceVolume { key: root.to_lowercase(), root: root.clone(), ci: true },
            segments: parts.iter().skip(2).map(|seg| (*seg).to_owned()).collect(),
        });
    }
    if let Some(rest) = s.strip_prefix('/') {
        let segments: Vec<String> =
            rest.split('/').filter(|seg| !seg.is_empty()).map(str::to_owned).collect();
        return Some(ParsedPath {
            volume: WorkspaceVolume { key: "/".to_owned(), root: "/".to_owned(), ci: false },
            segments,
        });
    }
    let segments: Vec<String> =
        s.split('/').filter(|seg| !seg.is_empty()).map(str::to_owned).collect();
    Some(ParsedPath {
        volume: WorkspaceVolume { key: "rel".to_owned(), root: String::new(), ci: false },
        segments,
    })
}

fn seg_eq(left: &str, right: &str, volume: &WorkspaceVolume) -> bool {
    if volume.ci { left.to_lowercase() == right.to_lowercase() } else { left == right }
}

fn segs_key(segments: &[String], volume: &WorkspaceVolume) -> String {
    segments
        .iter()
        .map(|seg| if volume.ci { seg.to_lowercase() } else { seg.clone() })
        .collect::<Vec<_>>()
        .join("/")
}

fn join_volume(root: &str, segments: &[String]) -> String {
    if segments.is_empty() {
        return root.to_owned();
    }
    let joined = segments.join("/");
    if root.is_empty() {
        joined
    } else if root.ends_with('/') {
        format!("{root}{joined}")
    } else {
        format!("{root}/{joined}")
    }
}

/// Longest common directory prefix of `paths` (`commonDir`).
pub fn common_dir<S: AsRef<str>>(paths: &[S]) -> String {
    let list: Vec<String> =
        paths.iter().map(|path| normalize_path(path.as_ref())).filter(|path| !path.is_empty()).collect();
    if list.is_empty() {
        return String::new();
    }
    if list.len() == 1 {
        return list[0].clone();
    }
    let parsed: Vec<ParsedPath> = list.iter().filter_map(|path| parse_path(path)).collect();
    let Some(first) = parsed.first() else { return String::new(); };
    let volume = &first.volume;
    if parsed.iter().skip(1).any(|path| path.volume.key != volume.key) {
        return String::new();
    }
    let mut common = first.segments.clone();
    for path in parsed.iter().skip(1) {
        let mut len = 0;
        while len < common.len()
            && len < path.segments.len()
            && seg_eq(&common[len], &path.segments[len], volume)
        {
            len += 1;
        }
        common.truncate(len);
    }
    if common.is_empty() {
        volume.root.clone()
    } else {
        join_volume(&volume.root, &common)
    }
}

/// Strict directory ancestor check by segment boundary, volume-aware (`isAncestor`).
pub fn is_ancestor(ancestor: &str, path: &str) -> bool {
    let (Some(a), Some(b)) = (parse_path(ancestor), parse_path(path)) else { return false; };
    if a.volume.key != b.volume.key || a.segments.len() >= b.segments.len() {
        return false;
    }
    a.segments.iter().zip(b.segments.iter()).all(|(left, right)| seg_eq(left, right, &a.volume))
}

/// Filesystem parent directory of `path`.
///
/// This is distinct from [`tree_parent_path`], which walks the derived workspace forest.
pub fn parent_path(path: &str) -> Option<String> {
    let parsed = parse_path(path)?;
    if parsed.segments.is_empty() {
        return None;
    }
    if parsed.segments.len() == 1 {
        return if parsed.volume.root.is_empty() { None } else { Some(parsed.volume.root) };
    }
    Some(join_volume(&parsed.volume.root, &parsed.segments[..parsed.segments.len() - 1]))
}

/// Basename for labels, matching `baseName` in `public/app.js`.
pub fn base_name(path: &str) -> String {
    if path.is_empty() {
        return "未命名".to_owned();
    }
    let normalized = path.replace('\\', "/");
    if normalized == "/" {
        return "/".to_owned();
    }
    let trimmed = normalized.trim_end_matches('/');
    match trimmed.rsplit('/').next().filter(|seg| !seg.is_empty()) {
        Some(seg) => seg.to_owned(),
        None => path.to_owned(),
    }
}

/// Workspace tag in the attention view, matching `workspaceNameOf` in `public/attentionview.js`.
pub fn workspace_name_of(path: &str) -> String {
    if path.is_empty() {
        return String::new();
    }
    let normalized = path.replace('\\', "/");
    if normalized.chars().all(|ch| ch == '/') {
        return "/".to_owned();
    }
    normalized.trim_end_matches('/').rsplit('/').next().unwrap_or("").to_owned()
}

// ---------------------------------------------------------------------------
// Expansion state
// ---------------------------------------------------------------------------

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
        if path.is_empty() {
            break;
        }
        overrides.insert(path.clone(), true);
        current = parent_path(&path);
    }
}

// ---------------------------------------------------------------------------
// Workspace tree
// ---------------------------------------------------------------------------

struct TempNode {
    path: String,
    name: String,
    group: Option<usize>,
    children: Vec<usize>,
}

struct VolumeBucket {
    volume: WorkspaceVolume,
    root: usize,
    by_key: HashMap<String, usize>,
}

/// Build the volume-isolated workspace forest (`buildWorkspaceTree`).
pub fn build_workspace_tree(groups: &[WorkspaceGroup]) -> Vec<WorkspaceNode> {
    let mut arena: Vec<TempNode> = Vec::new();
    let mut volumes: Vec<VolumeBucket> = Vec::new();
    let mut volume_by_key: HashMap<String, usize> = HashMap::new();

    for (group_index, group) in groups.iter().enumerate() {
        if group.path.is_empty() {
            continue;
        }
        let Some(parsed) = parse_path(&group.path) else { continue; };
        let volume_index = match volume_by_key.get(&parsed.volume.key) {
            Some(&index) => index,
            None => {
                let root_id = arena.len();
                arena.push(TempNode {
                    path: parsed.volume.root.clone(),
                    name: parsed.volume.root.clone(),
                    group: None,
                    children: Vec::new(),
                });
                volumes.push(VolumeBucket {
                    volume: parsed.volume.clone(),
                    root: root_id,
                    by_key: HashMap::new(),
                });
                let index = volumes.len() - 1;
                volume_by_key.insert(parsed.volume.key.clone(), index);
                index
            }
        };

        let bucket = &mut volumes[volume_index];
        if parsed.segments.is_empty() {
            if arena[bucket.root].group.is_none() {
                arena[bucket.root].group = Some(group_index);
            }
            continue;
        }

        let mut current = bucket.root;
        let mut prefix: Vec<String> = Vec::with_capacity(parsed.segments.len());
        for segment in &parsed.segments {
            prefix.push(segment.clone());
            let key = segs_key(&prefix, &bucket.volume);
            let node_id = match bucket.by_key.get(&key) {
                Some(&id) => id,
                None => {
                    let path = join_volume(&bucket.volume.root, &prefix);
                    let name = prefix.last().cloned().unwrap_or_else(|| path.clone());
                    let id = arena.len();
                    arena.push(TempNode { path, name, group: None, children: Vec::new() });
                    bucket.by_key.insert(key, id);
                    arena[current].children.push(id);
                    id
                }
            };
            current = node_id;
        }
        if arena[current].group.is_none() {
            arena[current].group = Some(group_index);
        }
    }

    let mut slots: Vec<Option<TempNode>> = arena.into_iter().map(Some).collect();
    let mut forest = Vec::new();
    for bucket in volumes {
        let Some(root) = convert_temp_node(bucket.root, &mut slots, groups) else { continue; };
        if !root.synthetic {
            forest.push(root);
            continue;
        }
        let mut roots = root.children;
        // A single synthetic root wrapper is only a directory prefix; unwrap one level like Go.
        if roots.len() == 1 && roots[0].synthetic {
            roots = roots.remove(0).children;
        }
        forest.extend(roots);
    }
    forest
}

fn convert_temp_node(
    id: usize,
    slots: &mut [Option<TempNode>],
    groups: &[WorkspaceGroup],
) -> Option<WorkspaceNode> {
    let temp = slots.get_mut(id)?.take()?;
    let mut children: Vec<WorkspaceNode> = temp
        .children
        .iter()
        .filter_map(|child| convert_temp_node(*child, slots, groups))
        .collect();
    let (path, name, workspace_id, pinned, exists, threads, own_candidate, synthetic) =
        match temp.group {
            Some(index) => {
                let group = &groups[index];
                let name = if group.name.trim().is_empty() {
                    base_name(&group.path)
                } else {
                    group.name.clone()
                };
                (
                    group.path.clone(),
                    name,
                    group.workspace_id.clone(),
                    group.pinned,
                    group.exists,
                    group.threads.clone(),
                    group.candidate_total.max(group.threads.len()),
                    false,
                )
            }
            None => (
                temp.path.clone(),
                temp.name.clone(),
                None,
                false,
                true,
                Vec::new(),
                0,
                true,
            ),
        };

    // A synthetic directory exists only to branch: collapse unary wrappers and drop leaves.
    if synthetic {
        if children.len() == 1 {
            return children.pop();
        }
        if children.is_empty() {
            return None;
        }
    }

    let shown_total =
        threads.len() + children.iter().map(|child| child.shown_total).sum::<usize>();
    let candidate_total =
        own_candidate + children.iter().map(|child| child.candidate_total).sum::<usize>();
    Some(WorkspaceNode {
        path,
        name,
        workspace_id,
        pinned,
        synthetic,
        exists,
        threads,
        children,
        shown_total,
        candidate_total,
    })
}

/// Recursive session total of a node (`nodeTotal`).
pub fn node_total(node: &WorkspaceNode) -> usize {
    node.threads.len() + node.children.iter().map(node_total).sum::<usize>()
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum TreeParent {
    Root,
    Child(String),
    Unknown,
}

/// Parent inside the derived tree (`parentPath(roots, path)`).
pub fn tree_parent_path(roots: &[WorkspaceNode], path: &str) -> TreeParent {
    fn walk(nodes: &[WorkspaceNode], path: &str, parent: Option<&str>) -> Option<TreeParent> {
        for node in nodes {
            if node.path == path {
                return Some(match parent {
                    Some(parent) => TreeParent::Child(parent.to_owned()),
                    None => TreeParent::Root,
                });
            }
            if let Some(found) = walk(&node.children, path, Some(&node.path)) {
                return Some(found);
            }
        }
        None
    }
    walk(roots, path, None).unwrap_or(TreeParent::Unknown)
}

/// Whether any *visible and expanded* real workspace exists (`hasExpandedWorkspace`).
///
/// Expanding a synthetic directory while every child workspace stays collapsed does not count.
pub fn has_expanded_workspace<F>(nodes: &[WorkspaceNode], is_expanded: &F) -> bool
where
    F: Fn(&str) -> bool,
{
    nodes.iter().any(|node| {
        if !is_expanded(&node.path) {
            return false;
        }
        if !node.synthetic {
            return true;
        }
        has_expanded_workspace(&node.children, is_expanded)
    })
}

pub fn row_key(node: &WorkspaceNode) -> &str {
    node.path.as_str()
}

#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct RowDiff {
    pub removed: Vec<String>,
    pub added: Vec<String>,
    pub kept: Vec<String>,
    pub moved: Vec<String>,
}

/// Minimal diff of top-level row keys, preserving JS `diffRows` order semantics.
pub fn diff_rows<S: AsRef<str>>(prev_keys: &[S], next_keys: &[S]) -> RowDiff {
    let prev: Vec<&str> = prev_keys.iter().map(|key| key.as_ref()).collect();
    let next: Vec<&str> = next_keys.iter().map(|key| key.as_ref()).collect();
    let prev_set: HashSet<&str> = prev.iter().copied().collect();
    let next_set: HashSet<&str> = next.iter().copied().collect();

    let mut prev_seen: HashSet<&str> = HashSet::new();
    let mut removed = Vec::new();
    for &key in &prev {
        if prev_seen.insert(key) && !next_set.contains(key) {
            removed.push(key.to_owned());
        }
    }
    let mut next_seen: HashSet<&str> = HashSet::new();
    let mut added = Vec::new();
    for &key in &next {
        if next_seen.insert(key) && !prev_set.contains(key) {
            added.push(key.to_owned());
        }
    }
    let kept: Vec<String> =
        next.iter().copied().filter(|key| prev_set.contains(key)).map(str::to_owned).collect();
    let prev_kept: Vec<&str> =
        prev.iter().copied().filter(|key| next_set.contains(key)).collect();
    let moved: Vec<String> = kept
        .iter()
        .enumerate()
        .filter(|(index, key)| prev_kept.get(*index).copied() != Some(key.as_str()))
        .map(|(_, key)| key.clone())
        .collect();
    RowDiff { removed, added, kept, moved }
}

/// Flatten the tree in visual order (child directories first, then own sessions; `treeFlatten`).
pub fn tree_flatten(nodes: &[WorkspaceNode]) -> Vec<ThreadId> {
    fn walk(nodes: &[WorkspaceNode], out: &mut Vec<ThreadId>) {
        for node in nodes {
            walk(&node.children, out);
            out.extend(node.threads.iter().cloned());
        }
    }
    let mut ids = Vec::new();
    walk(nodes, &mut ids);
    ids
}

// ---------------------------------------------------------------------------
// Grouping and building from workspaces / threads
// ---------------------------------------------------------------------------

/// Visibility inputs that mirror `threadGroups()` in `public/app.js`.
#[derive(Clone, Copy, Debug)]
pub struct WorkspaceVisibility<'a> {
    pub hidden: &'a [String],
    pub current_workspace: Option<&'a str>,
    /// Search and archived-only results ignore `hidden`.
    pub ignore_hidden: bool,
}

impl Default for WorkspaceVisibility<'_> {
    fn default() -> Self {
        Self { hidden: &[], current_workspace: None, ignore_hidden: true }
    }
}

pub fn workspace_visible(
    path: &str,
    hidden: &[String],
    current_workspace: Option<&str>,
    ignore_hidden: bool,
) -> bool {
    if ignore_hidden {
        return true;
    }
    if current_workspace.is_some_and(|current| current == path) {
        return true;
    }
    !hidden.iter().any(|entry| entry == path)
}

pub fn visible_workspaces<'a>(
    workspaces: &'a [Workspace],
    hidden: &[String],
    current_workspace: Option<&str>,
    ignore_hidden: bool,
) -> Vec<&'a Workspace> {
    workspaces
        .iter()
        .filter(|workspace| {
            workspace_visible(&workspace.path, hidden, current_workspace, ignore_hidden)
        })
        .collect()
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
    let visibility = WorkspaceVisibility::default();
    build_workspace_nodes_visible(
        workspaces,
        threads,
        mode,
        sort,
        limit,
        query,
        current_thread,
        &visibility,
    )
}

#[allow(clippy::too_many_arguments)]
pub fn build_workspace_nodes_visible(
    workspaces: &[Workspace],
    threads: &[ThreadSummary],
    mode: WorkspaceViewMode,
    sort: WorkspaceSort,
    limit: SessionLimit,
    query: &str,
    current_thread: Option<&ThreadId>,
    visibility: &WorkspaceVisibility<'_>,
) -> Vec<WorkspaceNode> {
    if mode == WorkspaceViewMode::Attention {
        return Vec::new();
    }
    let limit = SessionLimit::new(limit.enabled, limit.count);
    let query = query.trim().to_lowercase();

    let filtered: Vec<&ThreadSummary> = threads
        .iter()
        .filter(|thread| query.is_empty() || thread.title.to_lowercase().contains(&query))
        .collect();
    let mut by_workspace: HashMap<&WorkspaceId, Vec<&ThreadSummary>> = HashMap::new();
    for thread in filtered {
        by_workspace.entry(&thread.workspace_id).or_default().push(thread);
    }

    let mut groups: Vec<WorkspaceGroup> = Vec::new();
    let mut seen: HashSet<String> = HashSet::new();
    for workspace in visible_workspaces(
        workspaces,
        visibility.hidden,
        visibility.current_workspace,
        visibility.ignore_hidden,
    ) {
        let candidates = by_workspace.get(&workspace.id).map(Vec::as_slice).unwrap_or(&[]);
        let name = if workspace.name.trim().is_empty() {
            base_name(&workspace.path)
        } else {
            workspace.name.clone()
        };
        push_workspace_group(
            &mut groups,
            &mut seen,
            &workspace.path,
            name,
            Some(workspace.id.clone()),
            workspace.pinned,
            workspace.exists,
            candidates,
            sort,
            limit,
            current_thread,
        );
    }

    // The current directory always has a group, appended when it is not a saved workspace.
    if let Some(current) = visibility.current_workspace {
        if !current.is_empty() && !seen.contains(current) {
            push_workspace_group(
                &mut groups,
                &mut seen,
                current,
                base_name(current),
                None,
                false,
                true,
                &[],
                sort,
                limit,
                current_thread,
            );
        }
    }

    match mode {
        WorkspaceViewMode::Workspace => groups
            .into_iter()
            .map(|group| WorkspaceNode {
                path: group.path,
                name: group.name,
                workspace_id: group.workspace_id,
                pinned: group.pinned,
                synthetic: false,
                exists: group.exists,
                shown_total: group.threads.len(),
                candidate_total: group.candidate_total,
                threads: group.threads,
                children: Vec::new(),
            })
            .collect(),
        WorkspaceViewMode::Tree => build_workspace_tree(&groups),
        WorkspaceViewMode::Attention => Vec::new(),
    }
}

#[allow(clippy::too_many_arguments)]
fn push_workspace_group(
    groups: &mut Vec<WorkspaceGroup>,
    seen: &mut HashSet<String>,
    path: &str,
    name: String,
    workspace_id: Option<WorkspaceId>,
    pinned: bool,
    exists: bool,
    candidates: &[&ThreadSummary],
    sort: WorkspaceSort,
    limit: SessionLimit,
    current_thread: Option<&ThreadId>,
) {
    if path.is_empty() || !seen.insert(path.to_owned()) {
        return;
    }
    let candidate_total = candidates.len();
    let view = workspace_thread_view(candidates, limit, sort, current_thread);
    groups.push(WorkspaceGroup {
        path: path.to_owned(),
        name,
        workspace_id,
        pinned,
        exists,
        threads: view.threads,
        candidate_total,
    });
}

// ---------------------------------------------------------------------------
// Session window, ordering and counts
// ---------------------------------------------------------------------------

/// Activity timestamp of a thread in milliseconds (already the max of updated/created/first
/// message time in the contract). Falls back to a numeric `updated_at` for legacy fixtures.
pub fn thread_activity_time(thread: &ThreadSummary) -> i64 {
    if thread.activity_at_ms > 0 {
        return thread.activity_at_ms;
    }
    thread.updated_at.trim().parse::<i64>().ok().filter(|value| *value > 0).unwrap_or(0)
}

fn thread_label(thread: &ThreadSummary) -> String {
    let title = thread.title.trim();
    if title.is_empty() { "未命名会话".to_owned() } else { title.to_owned() }
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct SessionWindow {
    pub threads: Vec<ThreadId>,
    pub omitted: usize,
}

/// Select windowed indices in input order, matching `workspaceSessionWindow`.
fn select_window_indices(
    threads: &[&ThreadSummary],
    limit: SessionLimit,
    current_thread: Option<&ThreadId>,
) -> Vec<usize> {
    if !limit.enabled {
        return (0..threads.len()).collect();
    }
    let mut ranked: Vec<usize> = (0..threads.len()).collect();
    ranked.sort_by(|&left, &right| {
        thread_activity_time(threads[right])
            .cmp(&thread_activity_time(threads[left]))
            .then_with(|| left.cmp(&right))
    });
    let mut selected = vec![false; threads.len()];
    for &index in ranked.iter().take(limit.count.min(threads.len())) {
        selected[index] = true;
    }
    if let Some(current) = current_thread.and_then(|id| threads.iter().position(|t| &t.id == id)) {
        if !selected[current] {
            selected[current] = true;
            while selected.iter().filter(|on| **on).count() > limit.count {
                let victim = (0..threads.len())
                    .filter(|&index| selected[index] && index != current)
                    .min_by(|&left, &right| {
                        thread_activity_time(threads[left])
                            .cmp(&thread_activity_time(threads[right]))
                            .then_with(|| left.cmp(&right))
                    });
                let Some(victim) = victim else { break; };
                selected[victim] = false;
            }
        }
    }
    (0..threads.len()).filter(|&index| selected[index]).collect()
}

/// Windowed threads in input order (before any sort), matching `workspaceSessionWindow`.
pub fn workspace_session_window(
    threads: &[&ThreadSummary],
    limit: SessionLimit,
    current_thread: Option<&ThreadId>,
) -> SessionWindow {
    let limit = SessionLimit::new(limit.enabled, limit.count);
    let indices = select_window_indices(threads, limit, current_thread);
    let picked: Vec<ThreadId> = indices.iter().map(|&index| threads[index].id.clone()).collect();
    SessionWindow { omitted: threads.len() - picked.len(), threads: picked }
}

/// Window first, then apply the selected ordering (`workspaceThreadView`).
pub fn workspace_thread_view(
    threads: &[&ThreadSummary],
    limit: SessionLimit,
    sort: WorkspaceSort,
    current_thread: Option<&ThreadId>,
) -> SessionWindow {
    let limit = SessionLimit::new(limit.enabled, limit.count);
    let indices = select_window_indices(threads, limit, current_thread);
    let rows: Vec<&ThreadSummary> = indices.iter().map(|&index| threads[index]).collect();
    let ordered = order_thread_refs(&rows, sort);
    let picked: Vec<ThreadId> = ordered.iter().map(|thread| thread.id.clone()).collect();
    SessionWindow { omitted: threads.len() - picked.len(), threads: picked }
}

/// Sort thread references like `orderThreads`: stable, activity-descending for updates and
/// natural case-insensitive zh-style numeric ordering for names.
pub fn order_thread_refs<'a>(
    threads: &[&'a ThreadSummary],
    sort: WorkspaceSort,
) -> Vec<&'a ThreadSummary> {
    let mut rows: Vec<&'a ThreadSummary> = threads.to_vec();
    match sort {
        WorkspaceSort::Updated => {
            rows.sort_by(|left, right| {
                thread_activity_time(right).cmp(&thread_activity_time(left))
            });
        }
        WorkspaceSort::Name => {
            let mut keyed: Vec<(NaturalKey, &'a ThreadSummary)> = rows
                .iter()
                .map(|thread| (natural_key(&thread_label(thread)), *thread))
                .collect();
            keyed.sort_by(|(left, _), (right, _)| natural_cmp_keys(left, right));
            for (slot, (_, thread)) in rows.iter_mut().zip(keyed) {
                *slot = thread;
            }
        }
    }
    rows
}

pub fn order_threads<'a>(threads: &'a [ThreadSummary], sort: WorkspaceSort) -> Vec<&'a ThreadSummary> {
    let refs: Vec<&ThreadSummary> = threads.iter().collect();
    order_thread_refs(&refs, sort)
}

#[derive(Debug)]
struct NaturalKey {
    tokens: Vec<NaturalToken>,
    char_len: usize,
}

#[derive(Debug)]
enum NaturalToken {
    Text(char),
    Number {
        first: char,
        /// Significant ASCII digits with leading zeros removed (all-zero becomes "0").
        significant: Vec<u8>,
    },
}

/// Build every allocation used by natural comparison once, before sorting starts.
fn natural_key(input: &str) -> NaturalKey {
    let chars: Vec<char> = input.to_lowercase().chars().collect();
    let char_len = chars.len();
    let mut tokens = Vec::with_capacity(chars.len());
    let mut index = 0;
    while index < chars.len() {
        let ch = chars[index];
        if ch.is_ascii_digit() {
            let start = index;
            while index < chars.len() && chars[index].is_ascii_digit() {
                index += 1;
            }
            let mut significant_start = start;
            while significant_start < index && chars[significant_start] == '0' {
                significant_start += 1;
            }
            let significant = if significant_start == index {
                vec![b'0']
            } else {
                chars[significant_start..index].iter().map(|digit| *digit as u8).collect()
            };
            tokens.push(NaturalToken::Number { first: ch, significant });
        } else {
            tokens.push(NaturalToken::Text(ch));
            index += 1;
        }
    }
    NaturalKey { tokens, char_len }
}

/// Compare two prepared keys without allocating. Numeric segments compare by value; all other
/// characters compare case-insensitively, with total character length as the final tie-breaker.
fn natural_cmp_keys(left: &NaturalKey, right: &NaturalKey) -> std::cmp::Ordering {
    use std::cmp::Ordering;

    let mut i = 0;
    let mut j = 0;
    while i < left.tokens.len() && j < right.tokens.len() {
        let order = match (&left.tokens[i], &right.tokens[j]) {
            (NaturalToken::Text(a), NaturalToken::Text(b)) => a.cmp(b),
            (
                NaturalToken::Number { significant: a, .. },
                NaturalToken::Number { significant: b, .. },
            ) => a.len().cmp(&b.len()).then_with(|| a.cmp(b)),
            (NaturalToken::Text(a), NaturalToken::Number { first, .. }) => a.cmp(first),
            (NaturalToken::Number { first, .. }, NaturalToken::Text(b)) => first.cmp(b),
        };
        if order != Ordering::Equal {
            return order;
        }
        i += 1;
        j += 1;
    }
    left.char_len.cmp(&right.char_len)
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct SessionCount {
    pub shown: usize,
    pub candidate: usize,
    pub truncated: bool,
    pub label: String,
    pub title: String,
}

/// Format a session count label/tooltip (`workspaceSessionCount`).
pub fn session_count(shown: usize, candidate: usize) -> SessionCount {
    let truncated = candidate > shown;
    SessionCount {
        shown,
        candidate,
        truncated,
        label: if truncated { format!("{shown}/{candidate}") } else { shown.to_string() },
        title: if truncated {
            format!("当前显示 {shown} 条，共 {candidate} 条；关闭每个工作区会话上限可查看其余会话")
        } else {
            String::new()
        },
    }
}

pub fn node_session_count(node: &WorkspaceNode) -> SessionCount {
    session_count(node.shown_total, node.candidate_total)
}

// ---------------------------------------------------------------------------
// Attention view
// ---------------------------------------------------------------------------

pub const DEFAULT_ATTENTION_READ_LIMIT: usize = 3;
pub const ATTENTION_READ_LIMIT_OPTIONS: [usize; 10] = [0, 1, 2, 3, 4, 5, 6, 7, 8, 9];

pub fn clamp_attention_read_limit(value: i64) -> usize {
    value.clamp(0, 9) as usize
}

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

/// Read the attention read limit from settings JSON (`attentionReadLimit`), clamped to 0..=9.
pub fn attention_read_limit_of(settings: Option<&serde_json::Value>) -> usize {
    let Some(settings) = settings else { return DEFAULT_ATTENTION_READ_LIMIT; };
    let raw = settings
        .get("attentionReadLimit")
        .or_else(|| settings.get("attention_read_limit"));
    let Some(raw) = raw.filter(|value| !value.is_null()) else {
        return DEFAULT_ATTENTION_READ_LIMIT;
    };
    let Some(number) = json_number(raw) else { return DEFAULT_ATTENTION_READ_LIMIT; };
    let truncated = number.trunc();
    if truncated <= 0.0 {
        0
    } else if truncated >= 9.0 {
        9
    } else {
        truncated as usize
    }
}

fn normalize_read_limit(limit: usize) -> usize {
    limit.min(9)
}

/// Add `id` to the read queue: dedupe, move to the tail, trim to the recent limit.
pub fn enqueue_read(queue: &[ThreadId], id: &ThreadId, limit: usize) -> Vec<ThreadId> {
    let max = normalize_read_limit(limit);
    if id.is_empty() || max == 0 {
        return Vec::new();
    }
    let mut next: Vec<ThreadId> = queue.iter().filter(|seen| *seen != id).cloned().collect();
    next.push(id.clone());
    if next.len() > max {
        let overflow = next.len() - max;
        next.drain(0..overflow);
    }
    next
}

pub fn remove_read(queue: &[ThreadId], id: &ThreadId) -> Vec<ThreadId> {
    queue.iter().filter(|seen| *seen != id).cloned().collect()
}

pub fn trim_read_queue(queue: &[ThreadId], limit: usize) -> Vec<ThreadId> {
    let max = normalize_read_limit(limit);
    if max == 0 {
        return Vec::new();
    }
    if queue.len() <= max {
        return queue.to_vec();
    }
    queue[queue.len() - max..].to_vec()
}

/// Build attention groups with the default read limit of 3.
pub fn build_attention_groups(
    threads: &[ThreadSummary],
    query: &str,
    current_thread: Option<&ThreadId>,
    read_queue: &[ThreadId],
    sort: WorkspaceSort,
) -> Vec<AttentionGroup> {
    build_attention_groups_with_limit(
        threads,
        query,
        current_thread,
        read_queue,
        sort,
        DEFAULT_ATTENTION_READ_LIMIT,
    )
}

/// Build attention groups with an explicit read limit (`attentionGroups`).
pub fn build_attention_groups_with_limit(
    threads: &[ThreadSummary],
    query: &str,
    current_thread: Option<&ThreadId>,
    read_queue: &[ThreadId],
    sort: WorkspaceSort,
    read_limit: usize,
) -> Vec<AttentionGroup> {
    let query = query.trim().to_lowercase();
    let visible: Vec<&ThreadSummary> = threads
        .iter()
        .filter(|thread| !thread.id.is_empty())
        .filter(|thread| query.is_empty() || thread.title.to_lowercase().contains(&query))
        .collect();
    let mut awaiting = Vec::new();
    let mut running = Vec::new();
    let mut unread = Vec::new();
    let mut higher: HashSet<ThreadId> = HashSet::new();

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

    if sort == WorkspaceSort::Name {
        let keys: HashMap<ThreadId, NaturalKey> = visible
            .iter()
            .map(|thread| (thread.id.clone(), natural_key(&thread_label(thread))))
            .collect();
        // Only the three live-work groups follow the selected sort. Read keeps queue order.
        for ids in [&mut awaiting, &mut running, &mut unread] {
            ids.sort_by(|left, right| {
                natural_cmp_keys(
                    keys.get(left).expect("visible thread has a prepared key"),
                    keys.get(right).expect("visible thread has a prepared key"),
                )
            });
        }
    }

    let mut read: Vec<ThreadId> = Vec::new();
    let max = normalize_read_limit(read_limit);
    if max > 0 {
        let visible_ids: HashSet<&ThreadId> = visible.iter().map(|thread| &thread.id).collect();
        let mut candidates: Vec<ThreadId> = Vec::new();
        let mut seen: HashSet<&ThreadId> = HashSet::new();
        for id in read_queue {
            if higher.contains(id) || !visible_ids.contains(id) || !seen.insert(id) {
                continue;
            }
            candidates.push(id.clone());
        }
        let start = candidates.len().saturating_sub(max);
        read = candidates[start..].to_vec();
    }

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
        let mut workspace = Workspace::new(id, path.rsplit('/').next().unwrap_or(path), path);
        workspace.exists = true;
        workspace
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
            activity_at_ms: 0,
        }
    }

    fn thread_at(id: &str, workspace: &str, title: &str, at: i64) -> ThreadSummary {
        let mut summary = thread(id, workspace, title);
        summary.activity_at_ms = at;
        summary
    }

    fn ids(node: &WorkspaceNode) -> Vec<&str> {
        node.threads.iter().map(|id| id.as_str()).collect()
    }

    fn paths(nodes: &[WorkspaceNode]) -> Vec<&str> {
        nodes.iter().map(|node| node.path.as_str()).collect()
    }

    fn group(path: &str) -> WorkspaceGroup {
        WorkspaceGroup::new(path)
    }

    fn group_threads(path: &str, count: usize) -> WorkspaceGroup {
        let threads = (0..count).map(|i| ThreadId::new(format!("{count}-{i}"))).collect();
        WorkspaceGroup::new(path).with_threads(threads)
    }

    fn build(threads: &[ThreadSummary]) -> Vec<WorkspaceNode> {
        let workspaces: Vec<Workspace> =
            (0..threads.len()).map(|i| ws(&format!("ws{i}"), &format!("/ws{i}"))).collect();
        build_workspace_nodes(
            &workspaces,
            threads,
            WorkspaceViewMode::Workspace,
            WorkspaceSort::Updated,
            SessionLimit::default(),
            "",
            None,
        )
    }

    #[test]
    fn normalize_path_matches_go_tree_normalization() {
        assert_eq!(normalize_path(""), "");
        assert_eq!(normalize_path(" "), " ");
        assert_eq!(normalize_path("/"), "/");
        assert_eq!(normalize_path("//"), "");
        assert_eq!(normalize_path("///"), "");
        assert_eq!(normalize_path("////"), "");
        assert_eq!(normalize_path("///a///"), "///a");
        assert_eq!(normalize_path("/a//b/"), "/a/b");
        assert_eq!(normalize_path("//server//share///a"), "//server/share/a");
        assert_eq!(normalize_path("//server/share/"), "//server/share");
        assert_eq!(normalize_path("//SERVER//Share///A//"), "//SERVER/Share/A");
        assert_eq!(normalize_path("c:\\repos\\team-a\\x"), "C:/repos/team-a/x");
        assert_eq!(normalize_path("c:"), "C:");
        assert_eq!(normalize_path("c:/"), "C:/");
        assert_eq!(normalize_path("c://"), "C:/");
        assert_eq!(normalize_path("C:/a/"), "C:/a");
        // Tree normalization never trims or resolves dot segments.
        assert_eq!(normalize_path("/a/./b"), "/a/./b");
        assert_eq!(normalize_path("/a/../b"), "/a/../b");
        assert_eq!(normalize_path(" ./a "), " ./a ");
    }

    #[test]
    fn parse_path_identifies_drives_unc_posix_and_relative_volumes() {
        let posix = parse_path("/a/b").unwrap();
        assert_eq!(posix.volume, WorkspaceVolume { key: "/".into(), root: "/".into(), ci: false });
        assert_eq!(posix.segments, vec!["a", "b"]);
        assert_eq!(parse_path("/").unwrap().segments, Vec::<String>::new());

        let drive = parse_path("c:\\repos\\x").unwrap();
        assert_eq!(drive.volume, WorkspaceVolume { key: "C:".into(), root: "C:/".into(), ci: true });
        assert_eq!(drive.segments, vec!["repos", "x"]);
        assert_eq!(parse_path("C:").unwrap().segments, Vec::<String>::new());

        let unc = parse_path("\\\\SERVER\\Share\\a\\x").unwrap();
        assert_eq!(
            unc.volume,
            WorkspaceVolume { key: "//server/share".into(), root: "//SERVER/Share".into(), ci: true }
        );
        assert_eq!(unc.segments, vec!["a", "x"]);
        assert_eq!(parse_path("//server/share").unwrap().segments, Vec::<String>::new());

        let relative = parse_path("a/b").unwrap();
        assert_eq!(relative.volume, WorkspaceVolume { key: "rel".into(), root: "".into(), ci: false });
        assert_eq!(relative.segments, vec!["a", "b"]);
        assert_eq!(parse_path(""), None);
        assert_eq!(parse_path("//"), None);
    }

    #[test]
    fn is_ancestor_only_counts_strict_directory_ancestors() {
        assert!(is_ancestor("/a", "/a/b"));
        assert!(is_ancestor("/a/", "/a/b"));
        assert!(is_ancestor("/", "/a"));
        assert!(is_ancestor("C:\\a", "C:\\a\\b"));
        assert!(is_ancestor("C:\\a", "c:/A/b"));
        assert!(is_ancestor("C:/", "C:/a"));
        assert!(is_ancestor("\\\\server\\share\\a", "//server/share/a/b"));
        assert!(!is_ancestor("C:\\a", "D:\\a\\b"));
        assert!(!is_ancestor("/a/b", "/a/bc"));
        assert!(!is_ancestor("/a/b", "/a"));
        assert!(!is_ancestor("/a", "/a"));
        assert!(!is_ancestor("/a", "/a/"));
        assert!(!is_ancestor("", "/a"));
        assert!(!is_ancestor("/a", ""));
    }

    #[test]
    fn parent_path_is_the_filesystem_parent_across_volumes() {
        assert_eq!(parent_path("/"), None);
        assert_eq!(parent_path("/a"), Some("/".into()));
        assert_eq!(parent_path("/a/b"), Some("/a".into()));
        assert_eq!(parent_path("C:/a"), Some("C:/".into()));
        assert_eq!(parent_path("C:/"), None);
        assert_eq!(parent_path("C:/a/b"), Some("C:/a".into()));
        assert_eq!(parent_path("//server/share/a"), Some("//server/share".into()));
        assert_eq!(parent_path("//server/share"), None);
        assert_eq!(parent_path("a/b"), Some("a".into()));
        assert_eq!(parent_path("a"), None);
    }

    #[test]
    fn common_dir_matches_go_behavior() {
        assert_eq!(
            common_dir(&[
                "/Users/edy/workspace/yujinping.top/cdx",
                "/Users/edy/workspace/nanguang-projects/a"
            ]),
            "/Users/edy/workspace"
        );
        assert_eq!(common_dir(&["/a/b/c", "/a/b/d"]), "/a/b");
        assert_eq!(common_dir(&["/a/b", "/a/bc"]), "/a");
        assert_eq!(common_dir(&["/a/b/c"]), "/a/b/c");
        assert_eq!(common_dir(&["/a", "/b"]), "/");
        assert_eq!(common_dir(&["C:\\a\\b", "c:/a/c"]), "C:/a");
        assert_eq!(common_dir(&["C:\\a", "C:\\b"]), "C:/");
        assert_eq!(common_dir(&["C:\\a", "D:\\a"]), "");
        assert_eq!(common_dir(&[] as &[&str]), "");
        assert_eq!(common_dir(&["//server/share/a", "//SERVER/Share/b"]), "//server/share");
    }

    #[test]
    fn tree_reuses_existing_parents_and_keeps_input_sibling_order() {
        let roots = build_workspace_tree(&[
            group("/a/b/c"),
            group("/a"),
            group("/a/b"),
            group("/a/bc"),
        ]);
        assert_eq!(paths(&roots), vec!["/a"]);
        assert!(!roots[0].synthetic);
        assert_eq!(paths(&roots[0].children), vec!["/a/b", "/a/bc"]);
        assert_eq!(paths(&roots[0].children[0].children), vec!["/a/b/c"]);
        assert!(roots[0].children[1].children.is_empty());
        assert_eq!(tree_parent_path(&roots, "/a/b/c"), TreeParent::Child("/a/b".into()));

        let roots = build_workspace_tree(&[
            group_threads("/r/a", 1),
            group("/r/a/s1").pinned(true),
            group("/r/z"),
            group("/r/a/s2"),
        ]);
        assert_eq!(paths(&roots), vec!["/r/a", "/r/z"]);
        assert_eq!(paths(&roots[0].children), vec!["/r/a/s1", "/r/a/s2"]);
        assert!(roots[0].children[0].pinned);
    }

    #[test]
    fn tree_collapses_unary_synthetic_dirs_and_unwraps_a_unique_synthetic_root() {
        let roots = build_workspace_tree(&[
            group("/w/a/x"),
            group("/w/a/y"),
            group("/w/b/c/g/p"),
            group("/w/b/c/g/q"),
        ]);
        assert_eq!(paths(&roots), vec!["/w/a", "/w/b/c/g"]);
        assert!(roots[0].synthetic);
        assert!(roots[1].synthetic);
        assert_eq!(paths(&roots[0].children), vec!["/w/a/x", "/w/a/y"]);
        assert_eq!(paths(&roots[1].children), vec!["/w/b/c/g/p", "/w/b/c/g/q"]);

        // A lone path produces no synthetic wrappers at all.
        let roots = build_workspace_tree(&[group("/a/b/c")]);
        assert_eq!(paths(&roots), vec!["/a/b/c"]);
        assert!(!roots[0].synthetic);
        assert!(roots[0].children.is_empty());

        // Two branch points under one prefix stay as synthetic roots, one level unwrapped.
        let roots = build_workspace_tree(&[
            group("/x/a/p"),
            group("/x/a/q"),
            group("/y/b/r"),
        ]);
        assert_eq!(paths(&roots), vec!["/x/a", "/y/b/r"]);
        assert!(roots[0].synthetic);
        assert!(!roots[1].synthetic);
    }

    #[test]
    fn tree_keeps_real_ancestors_and_real_volume_roots_visible() {
        let roots = build_workspace_tree(&[
            group_threads("/a", 1),
            group_threads("/a/b", 2),
        ]);
        assert_eq!(paths(&roots), vec!["/a"]);
        assert!(!roots[0].synthetic);
        assert_eq!(paths(&roots[0].children), vec!["/a/b"]);
        assert_eq!(roots[0].shown_total, 3);

        let roots = build_workspace_tree(&[
            group_threads("/", 1),
            group_threads("/a", 2),
            group_threads("/a/b", 3),
        ]);
        assert_eq!(paths(&roots), vec!["/"]);
        assert_eq!(roots[0].shown_total, 6);

        let roots = build_workspace_tree(&[
            group_threads("C:/", 1),
            group_threads("C:/a", 2),
        ]);
        assert_eq!(paths(&roots), vec!["C:/"]);
        assert!(!roots[0].synthetic);
        assert_eq!(roots[0].children[0].path, "C:/a");

        let roots = build_workspace_tree(&[
            group_threads("//server/share", 1),
            group_threads("//server/share/a", 2),
        ]);
        assert_eq!(paths(&roots), vec!["//server/share"]);
        assert!(!roots[0].synthetic);
    }

    #[test]
    fn tree_separates_volumes_and_keeps_raw_real_path_spelling() {
        let roots = build_workspace_tree(&[group("/a/x"), group("C:\\y")]);
        assert_eq!(paths(&roots), vec!["/a/x", "C:\\y"]);

        let roots = build_workspace_tree(&[
            group_threads("c:\\repos\\team-a\\x", 1),
            group_threads("C:/Repos/Team-A/y", 2),
            group("C:\\repos\\team-b\\z"),
            group("D:\\work\\w"),
        ]);
        assert_eq!(
            paths(&roots),
            vec!["C:/repos/team-a", "C:\\repos\\team-b\\z", "D:\\work\\w"]
        );
        assert!(roots[0].synthetic);
        assert_eq!(paths(&roots[0].children), vec!["c:\\repos\\team-a\\x", "C:/Repos/Team-A/y"]);
        assert_eq!(roots[0].shown_total, 3);
        assert!(!roots[1].synthetic);
        assert!(!roots[2].synthetic);

        let roots = build_workspace_tree(&[
            group("\\\\server\\share\\a\\x"),
            group("\\\\server\\share\\a\\y"),
            group("\\\\server\\share\\b\\z"),
        ]);
        assert_eq!(paths(&roots), vec!["//server/share/a", "\\\\server\\share\\b\\z"]);
        assert!(roots[0].synthetic);
        assert_eq!(
            paths(&roots[0].children),
            vec!["\\\\server\\share\\a\\x", "\\\\server\\share\\a\\y"]
        );

        // Relative paths share the `rel` volume and are never merged with POSIX absolute trees.
        let roots = build_workspace_tree(&[group("a/b"), group("a/c")]);
        assert_eq!(paths(&roots), vec!["a/b", "a/c"]);
    }

    #[test]
    fn tree_duplicate_equivalent_paths_bind_only_the_first_workspace() {
        let mut first = WorkspaceGroup::new("C:/a");
        first.workspace_id = Some(WorkspaceId::new("first"));
        first.threads = vec![ThreadId::new("one")];
        first.candidate_total = 1;
        let mut second = WorkspaceGroup::new("c:/A");
        second.workspace_id = Some(WorkspaceId::new("second"));
        second.threads = vec![ThreadId::new("two")];
        second.candidate_total = 1;
        let roots = build_workspace_tree(&[first, second]);
        assert_eq!(roots.len(), 1);
        assert_eq!(roots[0].path, "C:/a");
        assert_eq!(roots[0].workspace_id.as_ref().map(WorkspaceId::as_str), Some("first"));
        assert_eq!(ids(&roots[0]), vec!["one"]);
        assert_eq!(roots[0].candidate_total, 1);
    }

    #[test]
    fn tree_totals_are_recursive_and_synthetic_nodes_contribute_zero() {
        let roots = build_workspace_tree(&[
            group_threads("/a", 1),
            group_threads("/a/b", 2),
            group_threads("/a/b/c", 1),
        ]);
        assert_eq!(roots[0].shown_total, 4);
        assert_eq!(roots[0].children[0].shown_total, 3);
        assert_eq!(roots[0].children[0].children[0].shown_total, 1);
        assert_eq!(node_total(&roots[0]), 4);
        assert_eq!(roots[0].candidate_total, 4);

        let roots = build_workspace_tree(&[
            group_threads("/Users/edy/workspace/yujinping.top/cdx", 1),
            group_threads("/Users/edy/workspace/yujinping.top/dsh-auth", 2),
            group_threads("/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/epg/single/single-vue", 1),
            group_threads("/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/apk/single/single-kotlin", 1),
            group_threads("/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/apk/jiangsu/jiangsu_dx_yk_player", 1),
            group_threads("/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/biz/vorrel", 1),
        ]);
        assert_eq!(
            paths(&roots),
            vec![
                "/Users/edy/workspace/yujinping.top",
                "/Users/edy/workspace/nanguang-projects/codeup.aliyun.com",
            ]
        );
        assert!(roots.iter().all(|node| node.synthetic));
        assert_eq!(roots[0].shown_total, 3);
        assert_eq!(roots[1].shown_total, 4);
        let apk = &roots[1].children[1];
        assert!(apk.synthetic);
        assert_eq!(
            paths(&apk.children),
            vec![
                "/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/apk/single/single-kotlin",
                "/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/apk/jiangsu/jiangsu_dx_yk_player",
            ]
        );
    }

    #[test]
    fn local_eleven_workspaces_form_three_expected_roots() {
        let groups = vec![
            group_threads("/Users/edy/workspace/yujinping.top/cdx", 1),
            group_threads("/Users/edy/workspace/yujinping.top/dsh-auth", 2),
            group_threads("/Users/edy/workspace/yujinping.top/site", 1),
            group_threads("/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/epg/single/single-vue", 1),
            group_threads("/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/apk/single/single-kotlin", 1),
            group_threads("/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/apk/jiangsu/jiangsu_dx_yk_player", 1),
            group_threads("/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/biz/vorrel", 1),
            group_threads("/Users/edy/workspace/github.com/orca/cdx", 1),
            group_threads("/Users/edy/workspace/github.com/orca/rune", 1),
            group_threads("/Users/edy/workspace/github.com/orca/docs", 1),
            group_threads("/Users/edy/workspace/github.com/orca/orca-ui", 1),
        ];
        let roots = build_workspace_tree(&groups);
        assert_eq!(
            paths(&roots),
            vec![
                "/Users/edy/workspace/yujinping.top",
                "/Users/edy/workspace/nanguang-projects/codeup.aliyun.com",
                "/Users/edy/workspace/github.com/orca",
            ]
        );
        assert!(roots.iter().all(|node| node.synthetic));
        assert!(roots.iter().all(|node| node.shown_total == 4));
        assert!(roots.iter().all(|node| node.path.split('/').count() > 4));
    }

    #[test]
    fn tree_queries_match_go_helpers() {
        let roots = build_workspace_tree(&[group("/a"), group("/a/b")]);
        assert_eq!(tree_parent_path(&roots, "/a"), TreeParent::Root);
        assert_eq!(tree_parent_path(&roots, "/a/b"), TreeParent::Child("/a".into()));
        assert_eq!(tree_parent_path(&roots, "/nope"), TreeParent::Unknown);
        assert_eq!(row_key(&roots[0]), "/a");
        assert_eq!(paths(&build_workspace_tree(&[])), Vec::<&str>::new());

        let leaf = |path: &str| WorkspaceNode {
            path: path.to_owned(),
            name: base_name(path),
            workspace_id: None,
            pinned: false,
            synthetic: false,
            exists: true,
            threads: Vec::new(),
            children: Vec::new(),
            shown_total: 0,
            candidate_total: 0,
        };
        let roots = vec![WorkspaceNode {
            path: "/group".into(),
            name: "group".into(),
            workspace_id: None,
            pinned: false,
            synthetic: true,
            exists: true,
            threads: Vec::new(),
            children: vec![leaf("/group/a"), leaf("/group/b")],
            shown_total: 0,
            candidate_total: 0,
        }];
        assert!(!has_expanded_workspace(&roots, &|path| path == "/group"));
        assert!(has_expanded_workspace(&roots, &|path| path == "/group" || path == "/group/b"));
        assert!(has_expanded_workspace(&roots, &|path| path == "/group" || path == "/group/a"));
        assert!(!has_expanded_workspace(&roots, &|path| path == "/group/a"));
        assert!(!has_expanded_workspace(&roots, &|_| false));
        assert!(has_expanded_workspace(&roots, &|_| true));
        assert!(!has_expanded_workspace(&[], &|_| true));
    }

    #[test]
    fn diff_rows_and_tree_flatten_match_go_helpers() {
        let diff = diff_rows(&["/a", "/b", "/c"], &["/c", "/a", "/d"]);
        assert_eq!(diff.removed, vec!["/b"]);
        assert_eq!(diff.added, vec!["/d"]);
        assert_eq!(diff.kept, vec!["/c", "/a"]);
        assert_eq!(diff.moved, vec!["/c", "/a"]);

        let same = diff_rows(&["/a", "/b"], &["/a", "/b"]);
        assert!(same.moved.is_empty());
        assert!(same.removed.is_empty());
        assert!(same.added.is_empty());
        assert_eq!(diff_rows(&[] as &[&str], &["/a"]).added, vec!["/a"]);

        let tree = vec![
            WorkspaceNode {
                path: "/a".into(),
                name: "a".into(),
                workspace_id: None,
                pinned: false,
                synthetic: false,
                exists: true,
                threads: vec![ThreadId::new("a1"), ThreadId::new("a2")],
                children: vec![WorkspaceNode {
                    path: "/a/b".into(),
                    name: "b".into(),
                    workspace_id: None,
                    pinned: false,
                    synthetic: false,
                    exists: true,
                    threads: vec![ThreadId::new("b1")],
                    children: Vec::new(),
                    shown_total: 1,
                    candidate_total: 1,
                }],
                shown_total: 3,
                candidate_total: 3,
            },
            WorkspaceNode {
                path: "/c".into(),
                name: "c".into(),
                workspace_id: None,
                pinned: false,
                synthetic: false,
                exists: true,
                threads: vec![ThreadId::new("c1")],
                children: Vec::new(),
                shown_total: 1,
                candidate_total: 1,
            },
        ];
        let flat: Vec<String> = tree_flatten(&tree).into_iter().map(|id| id.0).collect();
        assert_eq!(flat, vec!["b1", "a1", "a2", "c1"]);
        assert!(tree_flatten(&[]).is_empty());
    }

    #[test]
    fn tree_compresses_unary_synthetic_dirs_and_keeps_children_before_own_threads() {
        let workspaces = vec![
            ws("root", "/repo"),
            ws("child", "/repo/pkg"),
            ws("deep", "/alone/deep/app"),
        ];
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
        let root = forest.iter().find(|node| node.path == "/repo").unwrap();
        assert_eq!(root.workspace_id.as_ref().map(|x| x.as_str()), Some("root"));
        assert_eq!(root.children[0].path, "/repo/pkg");
        assert_eq!(ids(root), vec!["own"]);
        let deep = forest.iter().find(|node| node.path == "/alone/deep/app").unwrap();
        assert_eq!(deep.workspace_id.as_ref().map(|x| x.as_str()), Some("deep"));
        assert!(deep.children.is_empty());
    }

    #[test]
    fn tree_unwraps_unique_synthetic_roots_and_never_shows_the_volume_root() {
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
        assert_eq!(paths(&forest), vec!["/work/alpha", "/work/beta"]);
        assert!(forest.iter().all(|node| !node.synthetic));
        assert!(forest.iter().all(|node| node.path != "/" && node.path != "/work"));

        // A single synthetic wrapper above a branching directory is still unwrapped once,
        // matching JS `buildWorkspaceTree` (the shared ancestor is promoted to a root there).
        let workspaces = vec![ws("x", "/work/a/x"), ws("y", "/work/a/y")];
        let forest = build_workspace_nodes(
            &workspaces,
            &[],
            WorkspaceViewMode::Tree,
            WorkspaceSort::Updated,
            SessionLimit::default(),
            "",
            None,
        );
        assert_eq!(paths(&forest), vec!["/work/a/x", "/work/a/y"]);
        assert!(forest.iter().all(|node| !node.synthetic));

        // A branching synthetic directory survives as a root when the forest has another root.
        let workspaces = vec![
            ws("x", "/work/a/x"),
            ws("y", "/work/a/y"),
            ws("z", "/other/z"),
        ];
        let forest = build_workspace_nodes(
            &workspaces,
            &[],
            WorkspaceViewMode::Tree,
            WorkspaceSort::Updated,
            SessionLimit::default(),
            "",
            None,
        );
        assert_eq!(paths(&forest), vec!["/work/a", "/other/z"]);
        assert!(forest[0].synthetic);
        assert!(forest[0].workspace_id.is_none());
        assert_eq!(forest[0].children.len(), 2);
    }

    #[test]
    fn a_real_root_workspace_is_visible_while_the_synthetic_root_remains_hidden() {
        let workspaces = vec![ws("root", "/"), ws("alpha", "/work/alpha")];
        let threads = vec![
            thread("root-thread", "root", "Root"),
            thread("alpha-thread", "alpha", "Alpha"),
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
        assert_eq!(forest.len(), 1);
        assert_eq!(forest[0].path, "/");
        assert_eq!(forest[0].workspace_id.as_ref().map(|id| id.as_str()), Some("root"));
        assert_eq!(ids(&forest[0]), vec!["root-thread"]);
        assert_eq!(forest[0].children[0].path, "/work/alpha");
    }

    #[test]
    fn search_filters_before_the_session_window_without_pruning_groups() {
        let workspaces = vec![ws("ws", "/ws"), ws("empty", "/empty")];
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
        assert_eq!(forest.len(), 2);
        assert_eq!(forest[0].candidate_total, 1);
        assert_eq!(forest[0].shown_total, 1);
        assert_eq!(ids(&forest[0]), vec!["t6"]);
        assert_eq!(forest[1].candidate_total, 0);
        assert_eq!(forest[1].shown_total, 0);

        let tree = build_workspace_nodes(
            &workspaces,
            &threads,
            WorkspaceViewMode::Tree,
            WorkspaceSort::Updated,
            SessionLimit::new(true, 5),
            "needle",
            None,
        );
        // Synthetic branches without any hits are still kept when they belong to input groups;
        // the empty workspace becomes a real root node with a 0 count.
        assert!(tree.iter().any(|node| node.path == "/ws" && node.candidate_total == 1));
        assert!(tree.iter().any(|node| node.path == "/empty" && node.candidate_total == 0));
    }

    #[test]
    fn grouping_respects_hidden_except_for_the_current_workspace() {
        let mut hidden_ws = ws("hidden", "/a/hidden");
        hidden_ws.exists = true;
        let mut current_hidden = ws("current", "/a/current-hidden");
        current_hidden.exists = true;
        let mut gone = ws("gone", "/a/gone");
        gone.exists = false;
        let workspaces = vec![ws("keep", "/a/keep"), hidden_ws.clone(), gone, current_hidden.clone()];
        let hidden = vec!["/a/hidden".to_owned(), "/a/current-hidden".to_owned()];

        let visible = visible_workspaces(&workspaces, &hidden, Some("/a/current-hidden"), false);
        let paths: Vec<&str> = visible.iter().map(|workspace| workspace.path.as_str()).collect();
        // Missing directories stay in the tree (shown as missing); only hidden ones are skipped.
        assert_eq!(paths, vec!["/a/keep", "/a/gone", "/a/current-hidden"]);

        let visible = visible_workspaces(&workspaces, &hidden, None, true);
        assert_eq!(visible.len(), 4);

        let threads = vec![thread("t1", "hidden", "Hidden hit")];
        let visibility = WorkspaceVisibility {
            hidden: &hidden,
            current_workspace: Some("/a/current-hidden"),
            ignore_hidden: false,
        };
        let forest = build_workspace_nodes_visible(
            &workspaces,
            &threads,
            WorkspaceViewMode::Workspace,
            WorkspaceSort::Updated,
            SessionLimit::default(),
            "",
            None,
            &visibility,
        );
        let paths: Vec<&str> = forest.iter().map(|node| node.path.as_str()).collect();
        assert_eq!(paths, vec!["/a/keep", "/a/gone", "/a/current-hidden"]);

        let visibility_ignore = WorkspaceVisibility {
            hidden: &hidden,
            current_workspace: None,
            ignore_hidden: true,
        };
        let forest = build_workspace_nodes_visible(
            &workspaces,
            &threads,
            WorkspaceViewMode::Workspace,
            WorkspaceSort::Updated,
            SessionLimit::default(),
            "",
            None,
            &visibility_ignore,
        );
        assert_eq!(forest.len(), 4);
        assert!(forest.iter().any(|node| node.path == "/a/hidden"));
    }

    #[test]
    fn grouping_appends_the_current_directory_when_it_is_not_saved() {
        let workspaces = vec![ws("one", "/a/one")];
        let threads = vec![thread("t1", "one", "Thread")];
        let visibility = WorkspaceVisibility {
            hidden: &[],
            current_workspace: Some("/b/two"),
            ignore_hidden: false,
        };
        let forest = build_workspace_nodes_visible(
            &workspaces,
            &threads,
            WorkspaceViewMode::Workspace,
            WorkspaceSort::Updated,
            SessionLimit::default(),
            "",
            None,
            &visibility,
        );
        let paths: Vec<&str> = forest.iter().map(|node| node.path.as_str()).collect();
        assert_eq!(paths, vec!["/a/one", "/b/two"]);
        assert_eq!(forest[1].name, "two");
        assert!(forest[1].workspace_id.is_none());
        assert!(!forest[1].synthetic);
    }

    #[test]
    fn session_limit_normalizes_counts_and_labels() {
        assert_eq!(SessionLimit::default(), SessionLimit::new(false, 10));
        assert_eq!(SessionLimit::new(true, 99), SessionLimit::new(true, 10));
        for count in [5, 10, 15, 20] {
            assert_eq!(SessionLimit::new(true, count).count, count);
        }
        assert_eq!(SessionLimit::new(false, 10).label(), "启用上限");
        assert_eq!(SessionLimit::new(true, 15).label(), "已启用 · 15 条");
    }

    #[test]
    fn session_window_uses_activity_order_and_reports_omitted() {
        let threads = vec![
            thread_at("old-1", "ws", "old", 1),
            thread_at("new-3", "ws", "new", 7),
            thread_at("new-1", "ws", "new", 9),
            thread_at("old-2", "ws", "old", 0),
            thread_at("new-2", "ws", "new", 8),
            thread_at("new-4", "ws", "new", 6),
            thread_at("new-5", "ws", "new", 5),
        ];
        let refs: Vec<&ThreadSummary> = threads.iter().collect();
        let window = workspace_session_window(&refs, SessionLimit::new(true, 5), None);
        let ids: Vec<&str> = window.threads.iter().map(|id| id.as_str()).collect();
        assert_eq!(ids, vec!["new-3", "new-1", "new-2", "new-4", "new-5"]);
        assert_eq!(window.omitted, 2);

        // Disabled keeps every thread in input order and does not mutate inputs.
        let window = workspace_session_window(&refs, SessionLimit::new(false, 5), None);
        assert_eq!(window.threads.len(), 7);
        assert_eq!(window.omitted, 0);

        // Equal/missing activity is stable by input order.
        let tied: Vec<ThreadSummary> = ["a", "b", "c", "d", "e", "f"]
            .iter()
            .enumerate()
            .map(|(i, id)| thread_at(id, "ws", id, if i == 5 { 0 } else { 10 }))
            .collect();
        let refs: Vec<&ThreadSummary> = tied.iter().collect();
        let window = workspace_session_window(&refs, SessionLimit::new(true, 5), None);
        let ids: Vec<&str> = window.threads.iter().map(|id| id.as_str()).collect();
        assert_eq!(ids, vec!["a", "b", "c", "d", "e"]);
        assert_eq!(window.omitted, 1);
    }

    #[test]
    fn session_window_keeps_the_current_thread_without_exceeding_the_limit() {
        let threads: Vec<ThreadSummary> = (1..=7)
            .map(|time| thread_at(&time.to_string(), "ws", "t", time))
            .collect();
        let refs: Vec<&ThreadSummary> = threads.iter().collect();
        let current = ThreadId::new("1");
        let window = workspace_session_window(&refs, SessionLimit::new(true, 5), Some(&current));
        let ids: Vec<&str> = window.threads.iter().map(|id| id.as_str()).collect();
        assert_eq!(ids, vec!["1", "4", "5", "6", "7"]);
        assert_eq!(window.threads.len(), 5);
        assert_eq!(window.omitted, 2);

        // The full view then sorts the chosen window by activity (stable ties by input order).
        let view = workspace_thread_view(&refs, SessionLimit::new(true, 5), WorkspaceSort::Updated, Some(&current));
        let ids: Vec<&str> = view.threads.iter().map(|id| id.as_str()).collect();
        assert_eq!(ids, vec!["7", "6", "5", "4", "1"]);
    }

    #[test]
    fn workspace_view_windows_before_sorting_and_keeps_full_candidate_count() {
        let threads = vec![
            thread_at("old-a", "ws", "A", 1),
            thread_at("new-z", "ws", "Z", 6),
            thread_at("new-a", "ws", "B", 5),
            thread_at("new-b", "ws", "C", 4),
            thread_at("new-c", "ws", "D", 3),
            thread_at("new-d", "ws", "E", 2),
        ];
        let workspaces = vec![ws("ws", "/ws")];
        let forest = build_workspace_nodes(
            &workspaces,
            &threads,
            WorkspaceViewMode::Workspace,
            WorkspaceSort::Name,
            SessionLimit::new(true, 5),
            "",
            None,
        );
        assert_eq!(ids(&forest[0]), vec!["new-a", "new-b", "new-c", "new-d", "new-z"]);
        assert_eq!(forest[0].candidate_total, 6);
        assert_eq!(forest[0].shown_total, 5);
    }

    #[test]
    fn updated_sort_orders_by_activity_descending_and_name_sort_is_natural() {
        let threads = vec![
            thread_at("low", "ws", "low", 1),
            thread_at("high", "ws", "high", 9),
            thread_at("mid", "ws", "mid", 5),
        ];
        let workspaces = vec![ws("ws", "/ws")];
        let forest = build_workspace_nodes(
            &workspaces,
            &threads,
            WorkspaceViewMode::Workspace,
            WorkspaceSort::Updated,
            SessionLimit::default(),
            "",
            None,
        );
        assert_eq!(ids(&forest[0]), vec!["high", "mid", "low"]);

        let threads = vec![
            thread("ten", "ws", "10 things"),
            thread("two", "ws", "2 things"),
            thread("alpha", "ws", "alpha"),
            thread("beta", "ws", "Beta"),
            thread("unnamed", "ws", "   "),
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
        assert_eq!(ids(&forest[0]), vec!["two", "ten", "alpha", "beta", "unnamed"]);
    }

    #[test]
    fn session_count_labels_only_truncated_nodes_and_aggregates_children() {
        let real = session_count(2, 5);
        assert!(real.truncated);
        assert_eq!(real.label, "2/5");
        assert!(real.title.contains("当前显示 2 条，共 5 条"));

        assert_eq!(session_count(3, 3).label, "3");
        assert!(session_count(3, 3).title.is_empty());

        let mut roots = build_workspace_tree(&[
            group_threads("/a", 2),
            group_threads("/a/b", 3),
        ]);
        roots[0].candidate_total = 12;
        roots[0].shown_total = 5;
        let count = node_session_count(&roots[0]);
        assert_eq!(count.label, "5/12");
        assert!(count.truncated);
    }

    #[test]
    fn session_window_keeps_candidates_isolated_per_workspace() {
        let workspaces = vec![ws("a", "/a"), ws("b", "/b"), ws("c", "/c")];
        let threads = vec![
            thread("a1", "a", "one"),
            thread("b1", "b", "two"),
            thread("a2", "a", "three"),
            thread("c1", "c", "four"),
        ];
        let forest = build_workspace_nodes(
            &workspaces,
            &threads,
            WorkspaceViewMode::Workspace,
            WorkspaceSort::Updated,
            SessionLimit::default(),
            "",
            None,
        );
        let counts: HashMap<_, _> = forest
            .iter()
            .map(|node| (node.workspace_id.as_ref().unwrap().as_str(), node.candidate_total))
            .collect();
        assert_eq!(counts.get("a"), Some(&2));
        assert_eq!(counts.get("b"), Some(&1));
        assert_eq!(counts.get("c"), Some(&1));
        let a = forest.iter().find(|node| node.path == "/a").unwrap();
        assert_eq!(ids(a), vec!["a1", "a2"]);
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
        assert_eq!(overrides.get("/"), Some(&true));

        let mut windows = HashMap::new();
        expand_with_ancestors("C:/a/b", &mut windows);
        assert_eq!(windows.get("C:/a"), Some(&true));
        assert_eq!(windows.get("C:/"), Some(&true));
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

    #[test]
    fn attention_read_limit_defaults_clamps_and_parses_settings() {
        use serde_json::json;
        assert_eq!(attention_read_limit_of(None), 3);
        assert_eq!(attention_read_limit_of(Some(&json!({}))), 3);
        assert_eq!(attention_read_limit_of(Some(&json!({ "attentionReadLimit": 0 }))), 0);
        assert_eq!(attention_read_limit_of(Some(&json!({ "attentionReadLimit": 7 }))), 7);
        assert_eq!(attention_read_limit_of(Some(&json!({ "attentionReadLimit": 99 }))), 9);
        assert_eq!(attention_read_limit_of(Some(&json!({ "attentionReadLimit": -2 }))), 0);
        assert_eq!(attention_read_limit_of(Some(&json!({ "attentionReadLimit": "4" }))), 4);
        assert_eq!(attention_read_limit_of(Some(&json!({ "attentionReadLimit": 3.8 }))), 3);
        assert_eq!(attention_read_limit_of(Some(&json!({ "attentionReadLimit": "x" }))), 3);
        assert_eq!(attention_read_limit_of(Some(&json!({ "attentionReadLimit": null }))), 3);
        assert_eq!(attention_read_limit_of(Some(&json!({ "attention_read_limit": 6 }))), 6);
        assert_eq!(ATTENTION_READ_LIMIT_OPTIONS, [0, 1, 2, 3, 4, 5, 6, 7, 8, 9]);
    }

    #[test]
    fn read_queue_helpers_dedupe_trim_and_clear() {
        let a = ThreadId::new("a");
        let b = ThreadId::new("b");
        let c = ThreadId::new("c");
        assert_eq!(enqueue_read(&[a.clone(), b.clone()], &c, 3), vec![a.clone(), b.clone(), c.clone()]);
        assert_eq!(enqueue_read(&[a.clone(), b.clone(), c.clone()], &b, 3), vec![a.clone(), c.clone(), b.clone()]);
        assert_eq!(enqueue_read(&[a.clone(), b.clone()], &c, 2), vec![b.clone(), c.clone()]);
        assert_eq!(enqueue_read(&[a.clone(), b.clone()], &c, 0), Vec::<ThreadId>::new());
        assert_eq!(remove_read(&[a.clone(), b.clone(), c.clone()], &b), vec![a.clone(), c.clone()]);
        assert_eq!(remove_read(&[a.clone()], &ThreadId::new("x")), vec![a.clone()]);
        assert_eq!(trim_read_queue(&[a.clone(), b.clone(), c.clone()], 2), vec![b.clone(), c.clone()]);
        assert_eq!(trim_read_queue(&[a.clone(), b.clone()], 0), Vec::<ThreadId>::new());
        assert_eq!(trim_read_queue(&[a.clone(), b.clone()], 9), vec![a.clone(), b.clone()]);
    }

    #[test]
    fn workspace_name_of_matches_attention_tag_rules() {
        assert_eq!(workspace_name_of("/Users/edy/work/cdx"), "cdx");
        assert_eq!(workspace_name_of("/Users/edy/work/cdx/"), "cdx");
        assert_eq!(workspace_name_of("C:\\work\\cdx"), "cdx");
        assert_eq!(workspace_name_of("/"), "/");
        assert_eq!(workspace_name_of(""), "");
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
            WorkspaceSort::Updated,
        );
        assert_eq!(
            groups.iter().map(|group| group.kind).collect::<Vec<_>>(),
            vec![
                AttentionKind::Awaiting,
                AttentionKind::Running,
                AttentionKind::Unread,
                AttentionKind::Read
            ]
        );
        assert_eq!(groups[0].thread_ids, vec![ThreadId::new("wait")]);
        assert_eq!(groups[3].thread_ids, vec![ThreadId::new("read")]);
    }

    #[test]
    fn attention_groups_prioritize_groups_exclude_current_unread_and_respect_read_limit() {
        let mut a = thread("a", "ws", "a");
        a.status = ThreadStatus::WaitingInput;
        a.unread = false;
        let mut b = thread("b", "ws", "b");
        b.status = ThreadStatus::Running;
        b.unread = true;
        let mut c = thread("c", "ws", "c");
        c.unread = true;
        let mut d = thread("d", "ws", "d");
        d.unread = true;
        let read = thread("read", "ws", "read");
        let threads = vec![a, b, c, d, read];
        let current = ThreadId::new("d");

        let groups = build_attention_groups_with_limit(
            &threads,
            "",
            Some(&current),
            &[ThreadId::new("read"), ThreadId::new("b"), ThreadId::new("c")],
            WorkspaceSort::Updated,
            3,
        );
        let awaiting = groups.iter().find(|g| g.kind == AttentionKind::Awaiting).unwrap();
        assert_eq!(awaiting.thread_ids, vec![ThreadId::new("a")]);
        let running = groups.iter().find(|g| g.kind == AttentionKind::Running).unwrap();
        assert_eq!(running.thread_ids, vec![ThreadId::new("b")]);
        let unread = groups.iter().find(|g| g.kind == AttentionKind::Unread).unwrap();
        assert_eq!(unread.thread_ids, vec![ThreadId::new("c")], "current unread goes to neither group");
        let read_group = groups.iter().find(|g| g.kind == AttentionKind::Read).unwrap();
        assert_eq!(read_group.thread_ids, vec![ThreadId::new("read")]);

        // The unread current thread is excluded from the live Unread group, but other unread
        // threads remain there; the current thread may still surface in the read queue.
        let groups = build_attention_groups_with_limit(
            &threads,
            "",
            Some(&current),
            &[ThreadId::new("d")],
            WorkspaceSort::Updated,
            3,
        );
        let unread = groups.iter().find(|g| g.kind == AttentionKind::Unread).unwrap();
        assert_eq!(unread.thread_ids, vec![ThreadId::new("c")]);
        let read_group = groups.iter().find(|g| g.kind == AttentionKind::Read).unwrap();
        assert_eq!(read_group.thread_ids, vec![ThreadId::new("d")]);

        // Limit 0 hides the read group entirely.
        let groups = build_attention_groups_with_limit(
            &threads,
            "",
            Some(&current),
            &[ThreadId::new("read")],
            WorkspaceSort::Updated,
            0,
        );
        assert!(!groups.iter().any(|group| group.kind == AttentionKind::Read));

        // Limit 1 keeps the most recent valid read entry and ignores higher-priority ids.
        let groups = build_attention_groups_with_limit(
            &threads,
            "",
            None,
            &[ThreadId::new("gone"), ThreadId::new("read"), ThreadId::new("a")],
            WorkspaceSort::Updated,
            1,
        );
        let read_group = groups.iter().find(|g| g.kind == AttentionKind::Read).unwrap();
        assert_eq!(read_group.thread_ids, vec![ThreadId::new("read")]);
        assert!(build_attention_groups(&[], "", None, &[], WorkspaceSort::Updated).is_empty());
    }

    #[test]
    fn attention_name_sort_reorders_live_groups_but_keeps_read_queue_order() {
        let mut wait_10 = thread("wait-10", "ws", "10 waiting");
        wait_10.status = ThreadStatus::WaitingApproval;
        let mut wait_2 = thread("wait-2", "ws", "2 waiting");
        wait_2.status = ThreadStatus::WaitingInput;
        let mut run_10 = thread("run-10", "ws", "10 running");
        run_10.status = ThreadStatus::Running;
        let mut run_2 = thread("run-2", "ws", "2 running");
        run_2.status = ThreadStatus::Running;
        let mut unread_10 = thread("unread-10", "ws", "10 unread");
        unread_10.unread = true;
        let mut unread_2 = thread("unread-2", "ws", "2 unread");
        unread_2.unread = true;
        let read_z = thread("read-z", "ws", "Z read");
        let read_a = thread("read-a", "ws", "A read");
        let threads = vec![
            wait_10, wait_2, run_10, run_2, unread_10, unread_2, read_z, read_a,
        ];

        let groups = build_attention_groups(
            &threads,
            "",
            None,
            &[ThreadId::new("read-z"), ThreadId::new("read-a")],
            WorkspaceSort::Name,
        );
        assert_eq!(groups[0].thread_ids, vec![ThreadId::new("wait-2"), ThreadId::new("wait-10")]);
        assert_eq!(groups[1].thread_ids, vec![ThreadId::new("run-2"), ThreadId::new("run-10")]);
        assert_eq!(groups[2].thread_ids, vec![ThreadId::new("unread-2"), ThreadId::new("unread-10")]);
        assert_eq!(
            groups[3].thread_ids,
            vec![ThreadId::new("read-z"), ThreadId::new("read-a")],
            "read group keeps the recent-reading queue instead of name sort"
        );
    }
}
