//! Read-only filesystem helpers for the desktop file tree and file viewer.
//!
//! Every entry point is rooted at a workspace directory. Listing is lazy (one
//! directory level at a time); reads resolve symlinks and cap content at 2 MiB.

use cdx_contract::{DiffLine, FileDiff, FileNode, Hunk};
use std::collections::HashSet;
use std::fs::{self, File};
use std::io::{Read, Write};
use std::path::{Component, Path, PathBuf};
use std::process::{Command, Stdio};
use std::thread;
use std::time::{Duration, Instant};

pub use cdx_contract::DiffLineKind;

const MAX_LIST_ENTRIES: usize = 2000;
const MAX_READ_BYTES: u64 = 2 * 1024 * 1024;
const GIT_CHECK_IGNORE_TIMEOUT: Duration = Duration::from_secs(2);

/// Result of reading one file from a workspace.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct FileReadData {
    pub path: String,
    pub content: Option<String>,
    pub binary: bool,
    pub size: u64,
}

/// List one directory level under `root` (lazy: returned directories have no
/// children). `dir` must be a workspace-relative directory; an empty string
/// means the workspace root.
///
/// Directories sort before files, hidden entries after visible ones, both
/// case-insensitively. `.git` / `.DS_Store` are skipped, git-ignored entries
/// are filtered best-effort, and the result is capped at 2000 entries.
pub fn list_dir(root: &str, dir: &str) -> Result<FileNode, String> {
    let root_canon = canonical_workspace_dir(root)?;
    let relative = relative_subdir(dir)?;
    let requested_path = match &relative {
        Some(rel) => root_canon.join(rel),
        None => root_canon.clone(),
    };
    let target_canon = fs::canonicalize(&requested_path).map_err(|err| {
        if err.kind() == std::io::ErrorKind::NotFound {
            "目录不存在".to_string()
        } else {
            format!("无法访问目录：{err}")
        }
    })?;
    if !target_canon.starts_with(&root_canon) {
        return Err("目录超出工作区范围".to_string());
    }
    let metadata = fs::metadata(&target_canon).map_err(|err| format!("无法访问目录：{err}"))?;
    if !metadata.is_dir() {
        return Err("不是一个目录".to_string());
    }

    let node_name = node_name_for(&root_canon, &requested_path, relative.as_deref());
    let mut listed = Vec::new();
    let entries = fs::read_dir(&target_canon).map_err(|err| format!("读取目录失败：{err}"))?;
    for entry in entries {
        let entry = match entry {
            Ok(entry) => entry,
            Err(_) => continue,
        };
        let name = match entry.file_name().into_string() {
            Ok(name) => name,
            Err(_) => continue,
        };
        if name == ".git" || name == ".DS_Store" {
            continue;
        }
        let child_path = requested_path.join(&name);
        let file_type = match entry.file_type() {
            Ok(file_type) => file_type,
            Err(_) => continue,
        };
        let is_dir = if file_type.is_symlink() {
            // Skip broken links and links escaping the workspace.
            let resolved = match fs::canonicalize(&child_path) {
                Ok(resolved) => resolved,
                Err(_) => continue,
            };
            if !resolved.starts_with(&root_canon) {
                continue;
            }
            match fs::metadata(&resolved) {
                Ok(meta) if meta.is_dir() => true,
                Ok(meta) if meta.is_file() => false,
                _ => continue,
            }
        } else if file_type.is_dir() {
            true
        } else if file_type.is_file() {
            false
        } else {
            continue;
        };
        let hidden = name.starts_with('.');
        listed.push(ListedEntry {
            lower: name.to_lowercase(),
            name,
            path: child_path,
            is_dir,
            hidden,
        });
    }

    // Best-effort gitignore filtering. Never let git (or its absence) break
    // the tree listing.
    if !listed.is_empty() {
        let paths: Vec<String> = listed
            .iter()
            .map(|entry| entry.path.to_string_lossy().into_owned())
            .collect();
        let ignored = git_ignored_paths(&target_canon, &paths);
        if !ignored.is_empty() {
            listed.retain(|entry| !ignored.contains(entry.path.to_string_lossy().as_ref()));
        }
    }

    listed.sort_by(|a, b| {
        b.is_dir
            .cmp(&a.is_dir)
            .then_with(|| a.hidden.cmp(&b.hidden))
            .then_with(|| a.lower.cmp(&b.lower))
            .then_with(|| a.name.cmp(&b.name))
    });
    listed.truncate(MAX_LIST_ENTRIES);

    let children = listed
        .into_iter()
        .map(|entry| {
            let path = entry.path.to_string_lossy().into_owned();
            if entry.is_dir {
                FileNode::dir(entry.name, path, Vec::new())
            } else {
                FileNode::file(entry.name, path)
            }
        })
        .collect();
    Ok(FileNode::dir(
        node_name,
        requested_path.to_string_lossy().into_owned(),
        children,
    ))
}

/// Read a file inside `root` (absolute or root-relative). Symlinks are
/// resolved before the containment check. Files over 2 MiB fail; NUL bytes or
/// non-UTF-8 content are reported as binary with no text content.
pub fn read_file(root: &str, path: &str) -> Result<FileReadData, String> {
    let root_canon = canonical_workspace_dir(root)?;
    if path.is_empty() || path.contains('\0') {
        return Err("文件路径无效".to_string());
    }
    let raw = Path::new(path);
    let candidate = if raw.is_absolute() {
        raw.to_path_buf()
    } else {
        root_canon.join(raw)
    };
    let resolved = fs::canonicalize(&candidate).map_err(|err| {
        if err.kind() == std::io::ErrorKind::NotFound {
            "文件不存在".to_string()
        } else {
            format!("无法访问文件：{err}")
        }
    })?;
    if !resolved.starts_with(&root_canon) {
        return Err("只能查看工作区内的文件".to_string());
    }
    let metadata = fs::metadata(&resolved).map_err(|err| format!("无法访问文件：{err}"))?;
    if !metadata.is_file() {
        return Err("目标不是普通文件".to_string());
    }
    if metadata.len() > MAX_READ_BYTES {
        return Err("文件超过 2 MiB，请用编辑器打开".to_string());
    }

    let file = File::open(&resolved).map_err(|err| format!("读取文件失败：{err}"))?;
    let mut data = Vec::new();
    file.take(MAX_READ_BYTES + 1)
        .read_to_end(&mut data)
        .map_err(|err| format!("读取文件失败：{err}"))?;
    if data.len() as u64 > MAX_READ_BYTES {
        return Err("文件超过 2 MiB，请用编辑器打开".to_string());
    }
    let size = data.len() as u64;
    let has_nul = data.contains(&0);
    let (content, binary) = if has_nul {
        (None, true)
    } else {
        match String::from_utf8(data) {
            Ok(text) => (Some(text), false),
            Err(_) => (None, true),
        }
    };

    Ok(FileReadData {
        path: resolved.to_string_lossy().into_owned(),
        content,
        binary,
        size,
    })
}

/// Parse one file's unified diff into the contract [`FileDiff`] shape.
///
/// Hunk headers drive old/new line numbering; only lines inside a hunk are
/// counted. Binary markers (`Binary files ... differ` and `GIT binary patch`)
/// produce an empty binary diff.
pub fn parse_unified_diff(path: &str, text: &str) -> FileDiff {
    if text.contains('\0') {
        return FileDiff {
            path: path.to_string(),
            added: 0,
            removed: 0,
            binary: true,
            hunks: Vec::new(),
        };
    }
    let mut result = FileDiff {
        path: path.to_string(),
        added: 0,
        removed: 0,
        binary: false,
        hunks: Vec::new(),
    };

    let lines: Vec<&str> = text
        .split('\n')
        .map(|line| line.strip_suffix('\r').unwrap_or(line))
        .collect();
    let mut index = 0;
    let mut active: Option<HunkCursor> = None;
    let mut saw_hunk = false;

    while index < lines.len() {
        let line = lines[index];

        if let Some(mut cursor) = active.take() {
            if line.starts_with('\\') {
                index += 1;
                active = Some(cursor);
                continue;
            }
            let parsed = if let Some(rest) = line.strip_prefix('+') {
                if cursor.new_rem == 0 {
                    false
                } else {
                    result.hunks[cursor.hunk_index].lines.push(DiffLine {
                        kind: DiffLineKind::Add,
                        old_line: None,
                        new_line: Some(cursor.new_line),
                        text: rest.to_string(),
                    });
                    cursor.new_line = cursor.new_line.saturating_add(1);
                    cursor.new_rem -= 1;
                    result.added += 1;
                    true
                }
            } else if let Some(rest) = line.strip_prefix('-') {
                if cursor.old_rem == 0 {
                    false
                } else {
                    result.hunks[cursor.hunk_index].lines.push(DiffLine {
                        kind: DiffLineKind::Del,
                        old_line: Some(cursor.old_line),
                        new_line: None,
                        text: rest.to_string(),
                    });
                    cursor.old_line = cursor.old_line.saturating_add(1);
                    cursor.old_rem -= 1;
                    result.removed += 1;
                    true
                }
            } else if let Some(rest) = line.strip_prefix(' ') {
                if cursor.old_rem == 0 || cursor.new_rem == 0 {
                    false
                } else {
                    result.hunks[cursor.hunk_index].lines.push(DiffLine {
                        kind: DiffLineKind::Ctx,
                        old_line: Some(cursor.old_line),
                        new_line: Some(cursor.new_line),
                        text: rest.to_string(),
                    });
                    cursor.old_line = cursor.old_line.saturating_add(1);
                    cursor.new_line = cursor.new_line.saturating_add(1);
                    cursor.old_rem -= 1;
                    cursor.new_rem -= 1;
                    true
                }
            } else if line.is_empty() && cursor.old_rem > 0 && cursor.new_rem > 0 {
                // Some callers hand us context lines with the leading space
                // stripped; tolerate that while the hunk still expects lines.
                result.hunks[cursor.hunk_index].lines.push(DiffLine {
                    kind: DiffLineKind::Ctx,
                    old_line: Some(cursor.old_line),
                    new_line: Some(cursor.new_line),
                    text: String::new(),
                });
                cursor.old_line = cursor.old_line.saturating_add(1);
                cursor.new_line = cursor.new_line.saturating_add(1);
                cursor.old_rem -= 1;
                cursor.new_rem -= 1;
                true
            } else {
                false
            };

            if parsed {
                index += 1;
                if cursor.old_rem > 0 || cursor.new_rem > 0 {
                    active = Some(cursor);
                }
            }
            // If it did not parse, leave `index` in place and reprocess the
            // line outside the hunk (it may be a new header or a marker).
            continue;
        }

        if saw_hunk
            && (line.starts_with("diff --git ")
                || line.starts_with("diff --cc ")
                || line.starts_with("diff --combined "))
        {
            // `parse_unified_diff` describes a single file; don't fold a
            // following file's hunks into this one.
            break;
        }
        if is_binary_marker(line) {
            result.binary = true;
            index += 1;
            continue;
        }
        if let Some((old_start, old_count, new_start, new_count)) = parse_hunk_header(line) {
            let hunk_index = result.hunks.len();
            result.hunks.push(Hunk {
                header: line.to_string(),
                lines: Vec::new(),
            });
            active = Some(HunkCursor {
                hunk_index,
                old_line: old_start,
                new_line: new_start,
                old_rem: old_count,
                new_rem: new_count,
            });
            saw_hunk = true;
        }
        index += 1;
    }

    if result.binary {
        result.added = 0;
        result.removed = 0;
        result.hunks.clear();
    }
    result
}

#[derive(Clone, Debug)]
struct ListedEntry {
    name: String,
    path: PathBuf,
    is_dir: bool,
    hidden: bool,
    lower: String,
}

#[derive(Clone, Copy, Debug)]
struct HunkCursor {
    hunk_index: usize,
    old_line: u32,
    new_line: u32,
    old_rem: u32,
    new_rem: u32,
}

fn canonical_workspace_dir(root: &str) -> Result<PathBuf, String> {
    let canonical = fs::canonicalize(root).map_err(|err| {
        if err.kind() == std::io::ErrorKind::NotFound {
            "工作区目录不存在".to_string()
        } else {
            format!("无法访问工作区目录：{err}")
        }
    })?;
    let metadata = fs::metadata(&canonical).map_err(|err| format!("无法访问工作区目录：{err}"))?;
    if !metadata.is_dir() {
        return Err("工作区目录不是目录".to_string());
    }
    Ok(canonical)
}

fn relative_subdir(raw: &str) -> Result<Option<PathBuf>, String> {
    if raw.contains('\0') {
        return Err("目录路径无效".to_string());
    }
    let path = Path::new(raw);
    if path.is_absolute() {
        return Err("目录必须是工作区内的相对路径".to_string());
    }
    let mut relative = PathBuf::new();
    for component in path.components() {
        match component {
            Component::CurDir => {}
            Component::Normal(part) => relative.push(part),
            Component::ParentDir | Component::RootDir | Component::Prefix(_) => {
                return Err("目录超出工作区范围".to_string());
            }
        }
    }
    if relative.as_os_str().is_empty() {
        Ok(None)
    } else {
        Ok(Some(relative))
    }
}

fn node_name_for(root_canon: &Path, requested: &Path, relative: Option<&Path>) -> String {
    if let Some(rel) = relative {
        if let Some(name) = rel.file_name() {
            return name.to_string_lossy().into_owned();
        }
    }
    root_canon
        .file_name()
        .map(|name| name.to_string_lossy().into_owned())
        .unwrap_or_else(|| requested.to_string_lossy().into_owned())
}

fn is_binary_marker(line: &str) -> bool {
    line.starts_with("Binary files ")
        || line.starts_with("Binary file ")
        || line.starts_with("GIT binary patch")
}

fn parse_hunk_header(line: &str) -> Option<(u32, u32, u32, u32)> {
    if !line.starts_with("@@") {
        return None;
    }
    let mut parts = line.split_whitespace();
    if parts.next()? != "@@" {
        return None;
    }
    let old_range = parts.next()?.strip_prefix('-')?;
    let new_range = parts.next()?.strip_prefix('+')?;
    let (old_start, old_count) = parse_range(old_range)?;
    let (new_start, new_count) = parse_range(new_range)?;
    Some((old_start, old_count, new_start, new_count))
}

fn parse_range(value: &str) -> Option<(u32, u32)> {
    match value.split_once(',') {
        Some((start, count)) => Some((start.parse().ok()?, count.parse().ok()?)),
        None => Some((value.parse().ok()?, 1)),
    }
}

/// Ask git which of `paths` are ignored, best-effort with a short timeout.
/// Returns an empty set on any git failure (including "not a repository").
fn git_ignored_paths(dir: &Path, paths: &[String]) -> HashSet<String> {
    if paths.is_empty() {
        return HashSet::new();
    }
    let mut command = Command::new("git");
    command
        .arg("-C")
        .arg(dir)
        .args(["check-ignore", "-z", "--stdin"])
        .env("GIT_OPTIONAL_LOCKS", "0")
        .env("GIT_TERMINAL_PROMPT", "0")
        .env("LC_ALL", "C")
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::null());
    let mut child = match command.spawn() {
        Ok(child) => child,
        Err(_) => return HashSet::new(),
    };

    let mut input = Vec::new();
    for path in paths {
        input.extend_from_slice(path.as_bytes());
        input.push(0);
    }
    if let Some(mut stdin) = child.stdin.take() {
        // Write on a helper thread so a large directory can never block the
        // timeout loop on a full pipe.
        let _ = thread::spawn(move || {
            let _ = stdin.write_all(&input);
        });
    }
    let stdout = match child.stdout.take() {
        Some(stdout) => stdout,
        None => {
            let _ = child.kill();
            let _ = child.wait();
            return HashSet::new();
        }
    };
    let reader = thread::spawn(move || {
        let mut reader = stdout;
        let mut output = Vec::new();
        let _ = reader.read_to_end(&mut output);
        output
    });

    let deadline = Instant::now() + GIT_CHECK_IGNORE_TIMEOUT;
    let status = loop {
        match child.try_wait() {
            Ok(Some(status)) => break Some(status),
            Ok(None) => {
                if Instant::now() >= deadline {
                    let _ = child.kill();
                    let _ = child.wait();
                    break None;
                }
                thread::sleep(Duration::from_millis(10));
            }
            Err(_) => {
                let _ = child.kill();
                let _ = child.wait();
                break None;
            }
        }
    };
    let output = reader.join().unwrap_or_default();
    if !matches!(status, Some(status) if status.success()) {
        return HashSet::new();
    }

    output
        .split(|byte| *byte == 0)
        .filter(|chunk| !chunk.is_empty())
        .map(|chunk| String::from_utf8_lossy(chunk).into_owned())
        .collect()
}
