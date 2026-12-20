//! Git working-tree status and per-file diff helpers.
//!
//! All git invocations use the CLI without a shell, pass paths after `--`, and
//! enforce an 8 second timeout. External diff drivers are disabled so a user's
//! git configuration cannot execute arbitrary commands on our behalf.

use crate::files::parse_unified_diff;
use cdx_contract::{DiffLine, DiffLineKind, FileDiff, GitStatus, Hunk};
use std::fs;
use std::io::Read;
use std::path::{Component, Path, PathBuf};
use std::process::{Command, ExitStatus, Stdio};
use std::thread;
use std::time::{Duration, Instant};

const GIT_TIMEOUT: Duration = Duration::from_secs(8);
const GIT_POLL_INTERVAL: Duration = Duration::from_millis(10);
const EMPTY_TREE_FALLBACK: &str = "4b825dc642cb6eb9a060e54bf8d69288fbee4904";

/// Query branch/dirty/ahead/behind for the repository containing `root`.
/// A directory outside any git repository is `Ok(None)`, not an error.
pub fn git_status(root: &str) -> Result<Option<GitStatus>, String> {
    let root_path = canonical_workspace_dir(root)?;

    let toplevel = run_git(&root_path, &["rev-parse", "--show-toplevel"], &[])?;
    if !toplevel.success() {
        if is_not_a_repo(&toplevel) {
            return Ok(None);
        }
        return Err(git_failure("git rev-parse --show-toplevel", &toplevel));
    }
    if trim_stdout(&toplevel).is_empty() {
        return Ok(None);
    }

    let branch = current_branch(&root_path)?;

    let status = run_git(&root_path, &["status", "--porcelain"], &[])?;
    if !status.success() {
        return Err(git_failure("git status", &status));
    }
    let dirty = !status.stdout.iter().all(|byte| byte.is_ascii_whitespace());

    let (ahead, behind) = ahead_behind(&root_path)?;
    Ok(Some(GitStatus {
        branch,
        dirty,
        ahead,
        behind,
    }))
}

/// Return the unified diff for one workspace-relative file (absolute paths
/// inside `root` are accepted and stripped). Untracked files produce a
/// synthetic added-file diff; binary files return `binary=true` and no hunks.
pub fn git_diff(root: &str, path: &str) -> Result<FileDiff, String> {
    let root_path = canonical_workspace_dir(root)?;
    let relative = workspace_relative_path(&root_path, path)?;

    let toplevel = run_git(&root_path, &["rev-parse", "--show-toplevel"], &[])?;
    if !toplevel.success() {
        if is_not_a_repo(&toplevel) {
            return Err("当前工作区不是 Git 仓库".to_string());
        }
        return Err(git_failure("git rev-parse --show-toplevel", &toplevel));
    }

    let candidate = root_path.join(&relative);
    if fs::metadata(&candidate).is_ok_and(|meta| meta.is_dir()) {
        return Err("不是普通文件".to_string());
    }

    if is_untracked(&root_path, &relative)? {
        return untracked_diff(&root_path, &relative);
    }

    let base = diff_base(&root_path)?;
    let output = run_git(
        &root_path,
        &[
            "--literal-pathspecs",
            "diff",
            "--no-color",
            "--no-ext-diff",
            "--no-textconv",
            "--unified=3",
            &base,
            "--",
            &relative,
        ],
        &[("GIT_EXTERNAL_DIFF", "")],
    )?;
    if !output.success() && output.status.code() != Some(1) {
        return Err(git_failure("git diff", &output));
    }

    let text = String::from_utf8_lossy(&output.stdout);
    Ok(parse_unified_diff(&relative, &text))
}

#[derive(Debug)]
struct GitOutput {
    status: ExitStatus,
    stdout: Vec<u8>,
    stderr: Vec<u8>,
}

impl GitOutput {
    fn success(&self) -> bool {
        self.status.success()
    }
}

fn run_git(dir: &Path, args: &[&str], env: &[(&str, &str)]) -> Result<GitOutput, String> {
    let mut command = Command::new("git");
    command
        .arg("--no-pager")
        .arg("-C")
        .arg(dir)
        .args(args)
        .env("GIT_OPTIONAL_LOCKS", "0")
        .env("GIT_TERMINAL_PROMPT", "0")
        .env("LC_ALL", "C")
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped());
    for (key, value) in env {
        command.env(key, value);
    }

    let mut child = command
        .spawn()
        .map_err(|err| format!("无法执行 git：{err}"))?;
    let stdout = child.stdout.take();
    let stderr = child.stderr.take();
    let stdout_reader = thread::spawn(move || {
        let mut reader = match stdout {
            Some(stdout) => stdout,
            None => return Vec::new(),
        };
        let mut buffer = Vec::new();
        let _ = reader.read_to_end(&mut buffer);
        buffer
    });
    let stderr_reader = thread::spawn(move || {
        let mut reader = match stderr {
            Some(stderr) => stderr,
            None => return Vec::new(),
        };
        let mut buffer = Vec::new();
        let _ = reader.read_to_end(&mut buffer);
        buffer
    });

    let deadline = Instant::now() + GIT_TIMEOUT;
    let status = loop {
        match child.try_wait() {
            Ok(Some(status)) => break status,
            Ok(None) => {
                if Instant::now() >= deadline {
                    let _ = child.kill();
                    let _ = child.wait();
                    let _ = stdout_reader.join();
                    let _ = stderr_reader.join();
                    return Err("git 命令超时（8 秒）".to_string());
                }
                thread::sleep(GIT_POLL_INTERVAL);
            }
            Err(err) => {
                let _ = child.kill();
                let _ = child.wait();
                let _ = stdout_reader.join();
                let _ = stderr_reader.join();
                return Err(format!("等待 git 进程失败：{err}"));
            }
        }
    };

    let stdout = stdout_reader.join().unwrap_or_default();
    let stderr = stderr_reader.join().unwrap_or_default();
    Ok(GitOutput {
        status,
        stdout,
        stderr,
    })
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

fn is_not_a_repo(output: &GitOutput) -> bool {
    String::from_utf8_lossy(&output.stderr)
        .to_ascii_lowercase()
        .contains("not a git repository")
}

fn trim_stdout(output: &GitOutput) -> String {
    String::from_utf8_lossy(&output.stdout).trim().to_string()
}

fn git_failure(operation: &str, output: &GitOutput) -> String {
    let stderr = String::from_utf8_lossy(&output.stderr);
    let stderr = stderr.trim();
    if stderr.is_empty() {
        format!("{operation} 失败（退出码 {:?}）", output.status.code())
    } else {
        let mut text: String = stderr.chars().take(2000).collect();
        if stderr.chars().count() > 2000 {
            text.push('…');
        }
        format!("{operation} 失败：{text}")
    }
}

fn current_branch(dir: &Path) -> Result<String, String> {
    let abbreviated = run_git(dir, &["rev-parse", "--abbrev-ref", "HEAD"], &[])?;
    if abbreviated.success() {
        let branch = trim_stdout(&abbreviated);
        if !branch.is_empty() && branch != "HEAD" {
            return Ok(branch);
        }
    }
    // Detached HEAD has no symbolic ref; an unborn branch does. Let
    // symbolic-ref resolve the latter, and fall back to "HEAD" for detached.
    let symbolic = run_git(dir, &["symbolic-ref", "--short", "-q", "HEAD"], &[])?;
    if symbolic.success() {
        let branch = trim_stdout(&symbolic);
        if !branch.is_empty() {
            return Ok(branch);
        }
    }
    Ok("HEAD".to_string())
}

fn ahead_behind(dir: &Path) -> Result<(u32, u32), String> {
    let output = run_git(
        dir,
        &["rev-list", "--left-right", "--count", "@{upstream}...HEAD"],
        &[],
    )?;
    if !output.success() {
        // No upstream configured (or no commits yet): both counts are zero.
        return Ok((0, 0));
    }
    let text = String::from_utf8_lossy(&output.stdout);
    let mut fields = text.split_whitespace();
    let behind = fields
        .next()
        .and_then(|value| value.parse().ok())
        .unwrap_or(0);
    let ahead = fields
        .next()
        .and_then(|value| value.parse().ok())
        .unwrap_or(0);
    Ok((ahead, behind))
}

fn workspace_relative_path(root_canon: &Path, raw: &str) -> Result<String, String> {
    if raw.is_empty() || raw.contains('\0') {
        return Err("缺少文件路径".to_string());
    }
    let raw_path = Path::new(raw);
    let relative = if raw_path.is_absolute() {
        let mut remainder = raw_path
            .strip_prefix(root_canon)
            .ok()
            .map(Path::to_path_buf);
        if remainder.is_none() {
            let cleaned = lexical_clean(raw_path);
            remainder = cleaned.strip_prefix(root_canon).ok().map(Path::to_path_buf);
        }
        if remainder.is_none() {
            if let Ok(real) = fs::canonicalize(raw_path) {
                remainder = real.strip_prefix(root_canon).ok().map(Path::to_path_buf);
            }
        }
        if remainder.is_none() {
            // Deleted files cannot be canonicalized directly; canonicalize
            // their parent instead (handles /var -> /private/var prefixes).
            if let (Some(parent), Some(name)) = (raw_path.parent(), raw_path.file_name()) {
                if let Ok(parent_real) = fs::canonicalize(parent) {
                    let candidate = parent_real.join(name);
                    remainder = candidate
                        .strip_prefix(root_canon)
                        .ok()
                        .map(Path::to_path_buf);
                }
            }
        }
        remainder.ok_or_else(|| "路径超出工作区范围".to_string())?
    } else {
        raw_path.to_path_buf()
    };
    safe_relative(&relative)
}

fn safe_relative(path: &Path) -> Result<String, String> {
    let mut parts = Vec::new();
    for component in path.components() {
        match component {
            Component::CurDir => {}
            Component::Normal(part) => parts.push(part.to_string_lossy().into_owned()),
            Component::ParentDir | Component::RootDir | Component::Prefix(_) => {
                return Err("路径超出工作区范围".to_string());
            }
        }
    }
    if parts.is_empty() {
        return Err("缺少文件路径".to_string());
    }
    Ok(parts.join("/"))
}

fn lexical_clean(path: &Path) -> PathBuf {
    let absolute = path.is_absolute();
    let mut out = PathBuf::new();
    for component in path.components() {
        match component {
            Component::Prefix(prefix) => out.push(prefix.as_os_str()),
            Component::RootDir => out.push(std::path::MAIN_SEPARATOR_STR),
            Component::CurDir => {}
            Component::ParentDir => {
                if !out.pop() && !absolute {
                    out.push("..");
                }
            }
            Component::Normal(part) => out.push(part),
        }
    }
    if out.as_os_str().is_empty() {
        PathBuf::from(".")
    } else {
        out
    }
}

fn is_untracked(root: &Path, relative: &str) -> Result<bool, String> {
    let tracked = run_git(
        root,
        &[
            "--literal-pathspecs",
            "ls-files",
            "--error-unmatch",
            "--",
            relative,
        ],
        &[],
    )?;
    if tracked.success() {
        return Ok(false);
    }

    let status = run_git(
        root,
        &[
            "--literal-pathspecs",
            "status",
            "--porcelain",
            "--untracked-files=all",
            "--",
            relative,
        ],
        &[],
    )?;
    if !status.success() {
        return Ok(false);
    }
    let stdout = String::from_utf8_lossy(&status.stdout);
    if stdout.lines().any(|line| line.starts_with("?? ")) {
        return Ok(true);
    }
    // An ignored untracked file is not shown by `git status` at all. If git
    // does not track the path but a regular file exists there inside the
    // workspace, treat it as an untracked addition too.
    if stdout.trim().is_empty() {
        let candidate = root.join(relative);
        if let Ok(resolved) = fs::canonicalize(&candidate) {
            if resolved.starts_with(root)
                && fs::metadata(&resolved).is_ok_and(|meta| meta.is_file())
            {
                return Ok(true);
            }
        }
    }
    Ok(false)
}

fn untracked_diff(root: &Path, relative: &str) -> Result<FileDiff, String> {
    let candidate = root.join(relative);
    let resolved = fs::canonicalize(&candidate).map_err(|err| {
        if err.kind() == std::io::ErrorKind::NotFound {
            "文件不存在".to_string()
        } else {
            format!("无法访问文件：{err}")
        }
    })?;
    if !resolved.starts_with(root) {
        return Err("路径超出工作区范围".to_string());
    }
    let metadata = fs::metadata(&resolved).map_err(|err| format!("无法访问文件：{err}"))?;
    if !metadata.is_file() {
        return Err("不是普通文件".to_string());
    }
    let bytes = fs::read(&resolved).map_err(|err| format!("读取文件失败：{err}"))?;
    if is_binary_bytes(&bytes) {
        return Ok(FileDiff {
            path: relative.to_string(),
            added: 0,
            removed: 0,
            binary: true,
            hunks: Vec::new(),
        });
    }
    let text = String::from_utf8(bytes).map_err(|_| "文件不是有效的 UTF-8 文本".to_string())?;
    Ok(synthetic_added_diff(relative, &text))
}

fn is_binary_bytes(bytes: &[u8]) -> bool {
    bytes.iter().take(8000).any(|byte| *byte == 0) || std::str::from_utf8(bytes).is_err()
}

fn synthetic_added_diff(path: &str, text: &str) -> FileDiff {
    let normalized = text.replace("\r\n", "\n");
    let lines: Vec<&str> = if normalized.is_empty() {
        Vec::new()
    } else {
        normalized
            .strip_suffix('\n')
            .unwrap_or(&normalized)
            .split('\n')
            .collect()
    };
    if lines.is_empty() {
        return FileDiff {
            path: path.to_string(),
            added: 0,
            removed: 0,
            binary: false,
            hunks: Vec::new(),
        };
    }

    let count = lines.len() as u32;
    let header = if count == 1 {
        "@@ -0,0 +1 @@".to_string()
    } else {
        format!("@@ -0,0 +1,{count} @@")
    };
    let hunk_lines = lines
        .iter()
        .enumerate()
        .map(|(index, line)| DiffLine {
            kind: DiffLineKind::Add,
            old_line: None,
            new_line: Some(index as u32 + 1),
            text: (*line).to_string(),
        })
        .collect();
    FileDiff {
        path: path.to_string(),
        added: count,
        removed: 0,
        binary: false,
        hunks: vec![Hunk {
            header,
            lines: hunk_lines,
        }],
    }
}

fn diff_base(dir: &Path) -> Result<String, String> {
    let head = run_git(dir, &["rev-parse", "--verify", "--quiet", "HEAD"], &[])?;
    if head.success() {
        let hash = trim_stdout(&head);
        if !hash.is_empty() {
            return Ok("HEAD".to_string());
        }
    }
    let empty_tree = run_git(dir, &["hash-object", "-t", "tree", "/dev/null"], &[])?;
    if empty_tree.success() {
        let hash = trim_stdout(&empty_tree);
        if !hash.is_empty() {
            return Ok(hash);
        }
    }
    Ok(EMPTY_TREE_FALLBACK.to_string())
}
