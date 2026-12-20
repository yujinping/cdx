//! Locates the `codex` executable and builds the child-process `PATH`.
//!
//! macOS GUI apps launched from Finder inherit a minimal `PATH` from launchd, not the user's
//! shell `PATH`. Resolution therefore follows: explicit override -> inherited `PATH` (in the
//! user's order) -> login-shell `PATH` -> common install directories.

use std::ffi::{OsStr, OsString};
use std::io::Read;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::sync::mpsc;
use std::thread;
use std::time::{Duration, Instant};

const CODEX_NAME: &str = "codex";
const LOGIN_SHELL_TIMEOUT: Duration = Duration::from_secs(2);

/// Resolved codex executable plus the `PATH` that should be passed to the child process.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CodexLaunch {
    pub binary: PathBuf,
    pub path: OsString,
}

pub fn resolve_codex_launch(
    explicit: Option<&Path>,
    inherited_path: Option<&OsStr>,
    home: &Path,
    login_shell_path: impl FnOnce() -> Option<OsString>,
) -> Result<CodexLaunch, String> {
    let inherited = split_paths(inherited_path);
    let fallbacks = fallback_dirs(home);

    // 1) Explicit override always wins.
    if let Some(path) = explicit.filter(|path| !path.as_os_str().is_empty()) {
        let mut entries = inherited.clone();
        extend_unique(&mut entries, fallbacks);
        return Ok(CodexLaunch {
            binary: path.to_path_buf(),
            path: join_paths(&entries),
        });
    }

    // 2) Respect the inherited PATH order (terminal launches, explicit env).
    if let Some(found) = find_executable(&inherited) {
        let mut entries = inherited.clone();
        extend_unique(&mut entries, fallbacks);
        return Ok(CodexLaunch {
            binary: found,
            path: join_paths(&entries),
        });
    }

    // 3) Finder/Dock launches get a minimal PATH; ask the user's login shell.
    let mut attempted = inherited.clone();
    if let Some(shell_path) = login_shell_path() {
        let shell_entries = split_paths(Some(&shell_path));
        if let Some(found) = find_executable(&shell_entries) {
            let mut entries = shell_entries;
            extend_unique(&mut entries, inherited.clone());
            extend_unique(&mut entries, fallbacks);
            return Ok(CodexLaunch {
                binary: found,
                path: join_paths(&entries),
            });
        }
        extend_unique(&mut attempted, shell_entries);
    }

    // 4) Common install directories as a last resort.
    let mut combined = inherited;
    extend_unique(&mut combined, fallbacks);
    if let Some(found) = find_executable(&combined) {
        return Ok(CodexLaunch {
            binary: found,
            path: join_paths(&combined),
        });
    }
    extend_unique(&mut attempted, combined);

    Err(format!(
        "找不到 codex 可执行文件：已尝试 {}。请安装 codex（并确保在 PATH 中），或设置 CDX_CODEX_BIN 指定可执行文件路径。",
        describe_dirs(&attempted)
    ))
}

pub fn login_shell_path() -> Option<OsString> {
    let shell = std::env::var_os("SHELL")
        .filter(|value| !value.is_empty())
        .map(PathBuf::from)
        .unwrap_or_else(|| PathBuf::from("/bin/zsh"));
    query_shell_path_with(&shell, LOGIN_SHELL_TIMEOUT)
}

fn fallback_dirs(home: &Path) -> Vec<PathBuf> {
    vec![
        home.join(".local/bin"),
        home.join(".cargo/bin"),
        home.join(".npm-global/bin"),
        PathBuf::from("/opt/homebrew/bin"),
        PathBuf::from("/usr/local/bin"),
        PathBuf::from("/usr/bin"),
        PathBuf::from("/bin"),
    ]
}

fn split_paths(value: Option<&OsStr>) -> Vec<PathBuf> {
    let Some(value) = value else {
        return Vec::new();
    };
    std::env::split_paths(value)
        .filter(|path| !path.as_os_str().is_empty())
        .collect()
}

fn join_paths(entries: &[PathBuf]) -> OsString {
    std::env::join_paths(entries).unwrap_or_default()
}

fn extend_unique(base: &mut Vec<PathBuf>, extra: impl IntoIterator<Item = PathBuf>) {
    for path in extra {
        if !base.contains(&path) {
            base.push(path);
        }
    }
}

fn find_executable(dirs: &[PathBuf]) -> Option<PathBuf> {
    dirs.iter()
        .map(|dir| dir.join(CODEX_NAME))
        .find(|path| is_executable(path))
}

fn is_executable(path: &Path) -> bool {
    let Ok(meta) = std::fs::metadata(path) else {
        return false;
    };
    if !meta.is_file() {
        return false;
    }
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        meta.permissions().mode() & 0o111 != 0
    }
    #[cfg(not(unix))]
    {
        true
    }
}

fn describe_dirs(dirs: &[PathBuf]) -> String {
    dirs.iter()
        .map(|dir| dir.display().to_string())
        .collect::<Vec<_>>()
        .join(", ")
}

fn query_shell_path_with(shell: &Path, timeout: Duration) -> Option<OsString> {
    let deadline = Instant::now() + timeout;
    for flag in ["-lc", "-lic"] {
        let Some(remaining) = deadline.checked_duration_since(Instant::now()) else {
            break;
        };
        if remaining.is_zero() {
            break;
        }
        if let Some(path) = run_shell_print_path(shell, flag, remaining) {
            return Some(path);
        }
    }
    None
}

fn shell_path_command(shell: &Path) -> &'static str {
    let name = shell.file_name().and_then(|name| name.to_str()).unwrap_or("");
    if name == "fish" {
        "string join : $PATH"
    } else {
        "printf '%s\\n' \"$PATH\""
    }
}

fn run_shell_print_path(shell: &Path, flag: &str, timeout: Duration) -> Option<OsString> {
    let mut child = Command::new(shell)
        .arg(flag)
        .arg(shell_path_command(shell))
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .spawn()
        .ok()?;
    let mut stdout = child.stdout.take()?;
    let (tx, rx) = mpsc::channel();
    thread::spawn(move || {
        let mut buf = Vec::new();
        if stdout.read_to_end(&mut buf).is_ok() {
            let _ = tx.send(buf);
        }
    });

    let deadline = Instant::now() + timeout;
    loop {
        match child.try_wait() {
            Ok(Some(_)) => break,
            Ok(None) => {
                if Instant::now() >= deadline {
                    let _ = child.kill();
                    let _ = child.wait();
                    return None;
                }
                thread::sleep(Duration::from_millis(5));
            }
            Err(_) => {
                let _ = child.kill();
                let _ = child.wait();
                return None;
            }
        }
    }

    let bytes = rx.recv_timeout(Duration::from_millis(200)).ok()?;
    let text = String::from_utf8_lossy(&bytes);
    let line = text
        .lines()
        .rev()
        .map(str::trim)
        .find(|line| line.contains('/'))?;
    if line.is_empty() {
        None
    } else {
        Some(OsString::from(line))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::os::unix::fs::PermissionsExt;

    fn write_file(dir: &Path, name: &str, mode: u32) -> PathBuf {
        std::fs::create_dir_all(dir).unwrap();
        let path = dir.join(name);
        std::fs::write(&path, "#!/bin/sh\n").unwrap();
        std::fs::set_permissions(&path, std::fs::Permissions::from_mode(mode)).unwrap();
        path
    }

    fn path_env(dirs: &[&Path]) -> OsString {
        std::env::join_paths(dirs.iter().map(|d| d.to_path_buf())).unwrap()
    }

    #[test]
    fn explicit_binary_wins_over_inherited_path() {
        let home = tempfile::tempdir().unwrap();
        let bin = home.path().join("bin");
        write_file(&bin, "codex", 0o755);
        let explicit = home.path().join("custom/codex");

        let launch = resolve_codex_launch(
            Some(&explicit),
            Some(&path_env(&[&bin])),
            home.path(),
            || panic!("login shell must not be queried for explicit binary"),
        )
        .unwrap();

        assert_eq!(launch.binary, explicit);
        let entries: Vec<PathBuf> = std::env::split_paths(&launch.path).collect();
        assert_eq!(entries.first(), Some(&bin));
    }

    #[test]
    fn inherited_path_order_is_respected() {
        let home = tempfile::tempdir().unwrap();
        let dir_a = home.path().join("a");
        let dir_b = home.path().join("b");
        let codex_b = write_file(&dir_b, "codex", 0o755);
        write_file(&dir_a, "codex", 0o755);
        let inherited = path_env(&[&dir_b, &dir_a]);

        let launch = resolve_codex_launch(None, Some(&inherited), home.path(), || {
            panic!("login shell must not be queried when inherited PATH resolves codex")
        })
        .unwrap();

        assert_eq!(launch.binary, codex_b);
        let entries: Vec<PathBuf> = std::env::split_paths(&launch.path).collect();
        assert_eq!(entries[0], dir_b);
        assert_eq!(entries[1], dir_a);
    }

    #[test]
    fn login_shell_path_is_used_when_inherited_path_has_no_codex() {
        let home = tempfile::tempdir().unwrap();
        let inherited_dir = home.path().join("min-bin");
        std::fs::create_dir_all(&inherited_dir).unwrap();
        let shell_dir = home.path().join("shell-bin");
        let codex = write_file(&shell_dir, "codex", 0o755);
        let shell_path = path_env(&[&shell_dir]);
        let inherited = path_env(&[&inherited_dir]);

        let launch = resolve_codex_launch(None, Some(&inherited), home.path(), || {
            Some(shell_path.clone())
        })
        .unwrap();

        assert_eq!(launch.binary, codex);
        let entries: Vec<PathBuf> = std::env::split_paths(&launch.path).collect();
        assert_eq!(entries[0], shell_dir);
        assert!(entries.contains(&inherited_dir));
    }

    #[test]
    fn falls_back_to_common_dirs_when_shell_path_unavailable() {
        let home = tempfile::tempdir().unwrap();
        let inherited_dir = home.path().join("min-bin");
        std::fs::create_dir_all(&inherited_dir).unwrap();
        let local_bin = home.path().join(".local/bin");
        let codex = write_file(&local_bin, "codex", 0o755);
        let inherited = path_env(&[&inherited_dir]);

        let launch = resolve_codex_launch(None, Some(&inherited), home.path(), || None).unwrap();

        assert_eq!(launch.binary, codex);
        let entries: Vec<PathBuf> = std::env::split_paths(&launch.path).collect();
        assert_eq!(entries[0], inherited_dir);
        assert!(entries.contains(&local_bin));
    }

    #[test]
    fn skips_non_executable_codex() {
        let home = tempfile::tempdir().unwrap();
        let inherited_dir = home.path().join("min-bin");
        write_file(&inherited_dir, "codex", 0o644);
        let local_bin = home.path().join(".local/bin");
        let expected = write_file(&local_bin, "codex", 0o755);
        let inherited = path_env(&[&inherited_dir]);

        let launch = resolve_codex_launch(None, Some(&inherited), home.path(), || None).unwrap();

        assert_eq!(launch.binary, expected);
    }

    #[test]
    fn not_found_reports_attempted_dirs_and_hint() {
        let home = tempfile::tempdir().unwrap();
        let inherited_dir = home.path().join("only-dir");
        std::fs::create_dir_all(&inherited_dir).unwrap();
        let inherited = path_env(&[&inherited_dir]);

        let err = resolve_codex_launch(None, Some(&inherited), home.path(), || None).unwrap_err();

        assert!(err.contains("CDX_CODEX_BIN"), "{err}");
        assert!(err.contains("only-dir"), "{err}");
        assert!(err.contains(".local/bin"), "{err}");
    }

    #[test]
    #[ignore = "uses the local login shell and installed codex"]
    fn resolves_codex_from_minimal_finder_path_using_login_shell() {
        let home = PathBuf::from(std::env::var_os("HOME").expect("HOME"));
        let launch = resolve_codex_launch(
            None,
            Some(OsStr::new("/usr/bin:/bin:/usr/sbin:/sbin")),
            &home,
            login_shell_path,
        )
        .unwrap();

        assert!(launch.binary.is_absolute(), "expected a resolved path: {:?}", launch.binary);
        assert!(launch.binary.exists(), "resolved binary missing: {:?}", launch.binary);
        let entries: Vec<PathBuf> = std::env::split_paths(&launch.path).collect();
        assert!(entries.contains(&home.join(".local/bin")), "{entries:?}");
    }

    #[test]
    fn query_shell_path_reads_printed_path() {
        let dir = tempfile::tempdir().unwrap();
        let script = dir.path().join("fake-shell");
        std::fs::write(
            &script,
            "#!/bin/sh\nprintf 'noise line\\n'\nprintf '%s\\n' '/fake/a:/fake/b'\nprintf 'job control notice\\n'\n",
        )
        .unwrap();
        std::fs::set_permissions(&script, std::fs::Permissions::from_mode(0o755)).unwrap();

        assert_eq!(
            query_shell_path_with(&script, Duration::from_secs(2)),
            Some(OsString::from("/fake/a:/fake/b"))
        );
    }

    #[test]
    fn query_shell_path_times_out() {
        let dir = tempfile::tempdir().unwrap();
        let script = dir.path().join("slow-shell");
        std::fs::write(&script, "#!/bin/sh\nsleep 5\n").unwrap();
        std::fs::set_permissions(&script, std::fs::Permissions::from_mode(0o755)).unwrap();

        let started = Instant::now();
        assert!(query_shell_path_with(&script, Duration::from_millis(150)).is_none());
        assert!(started.elapsed() < Duration::from_secs(2));
    }
}
