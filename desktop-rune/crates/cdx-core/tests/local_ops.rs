//! Local operations: workspace persistence, filesystem listing/reading, unified
//! diff parsing and Git status/diff.
//!
//! The integration test includes the source modules directly with `#[path]` so
//! this task can be tested before `lib.rs` exports them (module declarations in
//! `lib.rs` are owned by another change).

#[path = "../src/files.rs"]
mod files;
#[path = "../src/git.rs"]
mod git;
#[path = "../src/persist.rs"]
mod persist;

use cdx_contract::WorkspaceId;
use files::{list_dir, parse_unified_diff, read_file};
use git::{git_diff, git_status};
use persist::{
    SharedSettings, Store, WorkspaceRecord, WorkspaceState, move_records, normalize_path,
    partition_pinned, pin_records, trim_pinned_to_max, unpin_records, workspace_id_for_path,
};
use serde_json::{Value, json};
use std::collections::HashMap;
use std::fs;
use std::path::{Path, PathBuf};
use std::process::{Command, Output};
use tempfile::TempDir;

fn tempdir() -> TempDir {
    tempfile::tempdir().expect("create tempdir")
}

fn write(path: &Path, bytes: &[u8]) {
    if let Some(parent) = path.parent() {
        fs::create_dir_all(parent).expect("create parent dirs");
    }
    fs::write(path, bytes).expect("write file");
}

fn write_text(path: &Path, text: &str) {
    write(path, text.as_bytes());
}

fn canonical(path: &Path) -> String {
    fs::canonicalize(path)
        .expect("canonicalize path")
        .to_string_lossy()
        .into_owned()
}

fn path_str(path: &Path) -> String {
    path.to_string_lossy().into_owned()
}

#[cfg(unix)]
fn symlink(target: &Path, link: &Path) {
    std::os::unix::fs::symlink(target, link).expect("create symlink");
}

fn git_output(dir: &Path, args: &[&str]) -> Output {
    Command::new("git")
        .arg("-C")
        .arg(dir)
        .args(args)
        .output()
        .expect("spawn git")
}

fn git(dir: &Path, args: &[&str]) -> String {
    let output = git_output(dir, args);
    assert!(
        output.status.success(),
        "git {:?} failed: stdout={} stderr={}",
        args,
        String::from_utf8_lossy(&output.stdout),
        String::from_utf8_lossy(&output.stderr)
    );
    String::from_utf8_lossy(&output.stdout).trim().to_string()
}

fn init_repo(dir: &Path) {
    fs::create_dir_all(dir).expect("create repo dir");
    git(dir, &["init", "-q"]);
    git(dir, &["symbolic-ref", "HEAD", "refs/heads/main"]);
    git(dir, &["config", "user.email", "test@example.com"]);
    git(dir, &["config", "user.name", "Test User"]);
}

// ---------------------------------------------------------------------------
// persist.rs
// ---------------------------------------------------------------------------

#[test]
fn normalize_path_expands_home_resolves_symlinks_and_cleans() {
    let tmp = tempdir();
    let home = tmp.path().join("home");
    let project = home.join("project");
    fs::create_dir_all(&project).expect("create project");
    #[cfg(unix)]
    let alias = home.join("alias");
    #[cfg(unix)]
    symlink(&project, &alias);

    assert_eq!(normalize_path("~/project", &home), canonical(&project));
    #[cfg(unix)]
    assert_eq!(
        normalize_path(&path_str(&alias), &home),
        canonical(&project)
    );
    assert_eq!(normalize_path("", &home), canonical(&home));
    assert_eq!(
        normalize_path("~/project/../project/./", &home),
        canonical(&project)
    );

    let missing = normalize_path("~/missing/../nope", &home);
    assert!(Path::new(&missing).is_absolute());
    assert!(!missing.split('/').any(|part| part == ".."));
    assert_eq!(
        workspace_id_for_path("/some/path"),
        WorkspaceId::new("/some/path")
    );
}

#[test]
fn loads_v2_workspaces_preserves_aliases_partitions_and_views_dedup_canonically() {
    let tmp = tempdir();
    let state_dir = tmp.path().join("state");
    let home = tmp.path().join("home");
    let one = home.join("one");
    let two = home.join("two");
    fs::create_dir_all(&one).expect("create one");
    fs::create_dir_all(&two).expect("create two");
    #[cfg(unix)]
    let alias = home.join("alias");
    #[cfg(unix)]
    symlink(&one, &alias);

    let alias_path = {
        #[cfg(unix)]
        {
            path_str(&alias)
        }
        #[cfg(not(unix))]
        {
            path_str(&one)
        }
    };
    let raw = json!({
        "version": 2,
        "workspaces": [
            {"path": path_str(&one), "addedAt": 100, "pinned": false, "pinnedAt": 0},
            {"path": alias_path, "addedAt": 150, "pinned": false, "pinnedAt": 0},
            {"path": path_str(&two), "addedAt": 200, "pinned": true, "pinnedAt": 250},
            {"path": "   ", "addedAt": 1, "pinned": true, "pinnedAt": 2}
        ],
        "hidden": [path_str(&one), alias_path, "", path_str(&two), path_str(&two)]
    });
    write_text(
        &state_dir.join("workspaces.json"),
        &serde_json::to_string_pretty(&raw).unwrap(),
    );

    let store = Store::new(&state_dir, &home);
    let loaded = store.load_workspaces();

    assert_eq!(loaded.version, 2);
    assert_eq!(
        loaded.workspaces.len(),
        3,
        "load preserves every non-empty record"
    );
    assert_eq!(
        loaded.workspaces[0].path,
        path_str(&two),
        "pinned block is first"
    );
    assert!(loaded.workspaces[0].pinned);
    assert_eq!(loaded.workspaces[0].pinned_at, 250);
    assert_eq!(loaded.workspaces[1].path, path_str(&one));
    assert_eq!(loaded.workspaces[2].path, alias_path);
    assert_eq!(
        loaded.hidden,
        vec![path_str(&one), alias_path.clone(), path_str(&two)],
        "hidden keeps aliases, removes blanks and exact duplicates"
    );
    assert!(store.is_hidden(&loaded, &alias_path));

    let views = store.workspace_views(&loaded);
    assert_eq!(
        views.len(),
        2,
        "output views collapse canonical-equivalent rows"
    );
    assert_eq!(views[0].path, path_str(&two));
    assert!(views[0].exists);
    assert_eq!(views[0].added_at, 200);
    assert!(views[0].pinned);
    assert_eq!(views[0].pinned_at, 250);
    assert_eq!(views[1].path, path_str(&one));
    assert!(views[1].exists);
    assert_eq!(views[1].added_at, 100);

    store.save_workspaces(&loaded).expect("save workspaces");
    let saved: Value =
        serde_json::from_slice(&fs::read(state_dir.join("workspaces.json")).unwrap()).unwrap();
    assert_eq!(saved["version"], 2);
    assert_eq!(saved["workspaces"].as_array().unwrap().len(), 3);
    assert_eq!(saved["workspaces"][0]["path"], path_str(&two));
    assert_eq!(saved["workspaces"][0]["pinned"], true);
    assert_eq!(saved["workspaces"][0]["pinnedAt"], 250);
    assert_eq!(
        saved["hidden"],
        json!([path_str(&one), alias_path, path_str(&two)])
    );
    assert_eq!(store.load_workspaces(), loaded);
}

#[test]
fn loads_go_workspaces_without_optional_fields() {
    let tmp = tempdir();
    let state_dir = tmp.path().join("state");
    let home = tmp.path().join("home");
    let one = home.join("one");
    fs::create_dir_all(&one).unwrap();
    let raw = json!({
        "version": 2,
        "workspaces": [{"path": path_str(&one), "addedAt": 123}],
        "hidden": []
    });
    write_text(
        &state_dir.join("workspaces.json"),
        &serde_json::to_string(&raw).unwrap(),
    );

    let loaded = Store::new(&state_dir, &home).load_workspaces();
    assert_eq!(loaded.workspaces.len(), 1);
    assert_eq!(loaded.workspaces[0].added_at, 123);
    assert!(!loaded.workspaces[0].pinned);
    assert_eq!(loaded.workspaces[0].pinned_at, 0);
}

#[test]
fn bad_json_falls_back_and_names_sidecar_roundtrips() {
    let tmp = tempdir();
    let state_dir = tmp.path().join("state");
    fs::create_dir_all(&state_dir).unwrap();
    write_text(&state_dir.join("workspaces.json"), "{ broken");
    write_text(&state_dir.join("rune-state.json"), "definitely not json");

    let store = Store::new(&state_dir, tmp.path());
    let loaded = store.load_workspaces();
    assert_eq!(loaded, WorkspaceState::default());
    assert_eq!(loaded.version, 2);
    assert!(loaded.workspaces.is_empty());
    assert!(loaded.hidden.is_empty());
    assert!(store.load_names().is_empty());

    let mut names = HashMap::new();
    names.insert("/abs/project".to_string(), "我的项目".to_string());
    store.save_names(&names).expect("save names");

    assert_eq!(store.load_names(), names);
    let raw: Value =
        serde_json::from_slice(&fs::read(state_dir.join("rune-state.json")).unwrap()).unwrap();
    assert_eq!(raw["version"], 1);
    assert_eq!(raw["workspaceNames"]["/abs/project"], "我的项目");
    assert_eq!(
        fs::read_to_string(state_dir.join("workspaces.json")).unwrap(),
        "{ broken",
        "saving names must not touch the Go workspaces file"
    );

    write_text(
        &state_dir.join("workspaces.json"),
        r#"{"version":2,"workspaces":{},"hidden":[]}"#,
    );
    assert_eq!(store.load_workspaces(), WorkspaceState::default());

    store
        .save_workspaces(&WorkspaceState::default())
        .expect("save empty workspaces");
    assert_eq!(
        store.load_names(),
        names,
        "saving workspaces must not touch names"
    );
}

#[cfg(unix)]
#[test]
fn save_is_atomic_private_and_leaves_no_temp_files() {
    use std::os::unix::fs::PermissionsExt;

    let tmp = tempdir();
    let state_dir = tmp.path().join("nested").join("state");
    let home = tmp.path().join("home");
    let store = Store::new(&state_dir, &home);

    let first = WorkspaceState {
        version: 2,
        workspaces: vec![WorkspaceRecord {
            path: "/first".into(),
            added_at: 1,
            pinned: false,
            pinned_at: 0,
        }],
        hidden: vec!["/hidden".into()],
    };
    store.save_workspaces(&first).unwrap();

    assert_eq!(
        fs::metadata(&state_dir).unwrap().permissions().mode() & 0o777,
        0o700
    );
    assert_eq!(
        fs::metadata(state_dir.join("workspaces.json"))
            .unwrap()
            .permissions()
            .mode()
            & 0o777,
        0o600
    );
    let leftovers: Vec<String> = fs::read_dir(&state_dir)
        .unwrap()
        .map(|entry| entry.unwrap().file_name().to_string_lossy().into_owned())
        .filter(|name| name.ends_with(".tmp"))
        .collect();
    assert!(leftovers.is_empty(), "unexpected temp files: {leftovers:?}");

    store
        .save_names(&HashMap::from([(
            "/first".to_string(),
            "First".to_string(),
        )]))
        .unwrap();
    assert_eq!(
        fs::metadata(state_dir.join("rune-state.json"))
            .unwrap()
            .permissions()
            .mode()
            & 0o777,
        0o600
    );

    let second = WorkspaceState {
        version: 2,
        workspaces: vec![WorkspaceRecord {
            pinned: true,
            pinned_at: 3,
            ..WorkspaceRecord::new("/second", 2)
        }],
        hidden: vec![],
    };
    store.save_workspaces(&second).unwrap();
    assert_eq!(store.load_workspaces(), second);
    let leftovers: Vec<String> = fs::read_dir(&state_dir)
        .unwrap()
        .map(|entry| entry.unwrap().file_name().to_string_lossy().into_owned())
        .filter(|name| name.ends_with(".tmp"))
        .collect();
    assert!(leftovers.is_empty(), "unexpected temp files: {leftovers:?}");
}

#[test]
fn workspace_add_validates_directory_is_idempotent_and_clears_equivalent_hidden() {
    let tmp = tempdir();
    let state_dir = tmp.path().join("state");
    let home = tmp.path().join("home");
    let one = home.join("one");
    let two = home.join("two");
    fs::create_dir_all(&one).unwrap();
    fs::create_dir_all(&two).unwrap();
    #[cfg(unix)]
    let alias = home.join("alias");
    #[cfg(unix)]
    symlink(&one, &alias);
    let alias_path = {
        #[cfg(unix)]
        {
            path_str(&alias)
        }
        #[cfg(not(unix))]
        {
            path_str(&one)
        }
    };
    let store = Store::new(&state_dir, &home);
    let state = WorkspaceState {
        version: 2,
        workspaces: vec![WorkspaceRecord::new(path_str(&two), 10)],
        hidden: vec![canonical(&one), alias_path.clone()],
    };
    store.save_workspaces(&state).unwrap();

    let added = store.add_workspace(&state, &alias_path).unwrap();
    assert_eq!(added.path, canonical(&one));
    assert_eq!(added.state.workspaces.len(), 2);
    assert_eq!(added.state.workspaces[0].path, path_str(&two));
    assert_eq!(added.state.workspaces[1].path, canonical(&one));
    assert!(
        added.state.hidden.is_empty(),
        "canonical-equivalent hidden entries are removed"
    );

    let again = store.add_workspace(&added.state, &alias_path).unwrap();
    assert_eq!(
        again.state.workspaces, added.state.workspaces,
        "adding twice does not reorder"
    );

    let file = tmp.path().join("not-a-dir.txt");
    write_text(&file, "x");
    let before = fs::read(store.workspaces_path()).unwrap();
    assert!(store.add_workspace(&added.state, &path_str(&file)).is_err());
    assert_eq!(
        fs::read(store.workspaces_path()).unwrap(),
        before,
        "failed add does not write"
    );
}

#[test]
fn workspace_remove_hides_canonical_and_ui_alias_without_touching_other_rows() {
    let tmp = tempdir();
    let state_dir = tmp.path().join("state");
    let home = tmp.path().join("home");
    let one = home.join("one");
    let two = home.join("two");
    fs::create_dir_all(&one).unwrap();
    fs::create_dir_all(&two).unwrap();
    #[cfg(unix)]
    let alias = home.join("alias");
    #[cfg(unix)]
    symlink(&one, &alias);
    let alias_path = {
        #[cfg(unix)]
        {
            path_str(&alias)
        }
        #[cfg(not(unix))]
        {
            path_str(&one)
        }
    };
    let store = Store::new(&state_dir, &home);
    let state = WorkspaceState {
        version: 2,
        workspaces: vec![
            WorkspaceRecord::new(canonical(&one), 10),
            WorkspaceRecord::new(canonical(&two), 20),
        ],
        hidden: Vec::new(),
    };

    let removed = store.remove_workspace(&state, &alias_path).unwrap();
    assert_eq!(removed.path, canonical(&one));
    assert_eq!(removed.state.workspaces.len(), 1);
    assert_eq!(removed.state.workspaces[0].path, canonical(&two));
    assert!(removed.state.hidden.contains(&canonical(&one)));
    assert!(
        removed.state.hidden.contains(&alias_path),
        "original symlink alias is retained"
    );
    assert_eq!(store.load_workspaces().workspaces, removed.state.workspaces);
}

#[test]
fn pin_unpin_and_trim_follow_the_go_ordering_invariants() {
    let tmp = tempdir();
    let state_dir = tmp.path().join("state");
    let home = tmp.path().join("home");
    for name in ["p1", "p2", "p3", "u"] {
        fs::create_dir_all(home.join(name)).unwrap();
    }
    let p1 = canonical(&home.join("p1"));
    let p2 = canonical(&home.join("p2"));
    let p3 = canonical(&home.join("p3"));
    let u = canonical(&home.join("u"));
    let store = Store::new(&state_dir, &home);
    let state = WorkspaceState {
        version: 2,
        workspaces: vec![
            WorkspaceRecord {
                path: p1.clone(),
                added_at: 1,
                pinned: true,
                pinned_at: 3000,
            },
            WorkspaceRecord {
                path: p2.clone(),
                added_at: 2,
                pinned: true,
                pinned_at: 2000,
            },
            WorkspaceRecord {
                path: p3.clone(),
                added_at: 3,
                pinned: true,
                pinned_at: 1000,
            },
            WorkspaceRecord::new(u.clone(), 4),
        ],
        hidden: Vec::new(),
    };

    let trimmed = trim_pinned_to_max(&state.workspaces, 2);
    assert_eq!(trimmed.1, 1);
    assert_eq!(trimmed.0[0].path, p1);
    assert_eq!(trimmed.0[1].path, p2);
    assert!(!trimmed.0[2].pinned, "oldest pinned entry is unpinned");
    assert_eq!(trimmed.0[2].path, p3);

    let pinned = store.pin_workspace(&state, &u, 2, 4000).unwrap();
    assert_eq!(pinned.evicted, 1);
    let paths: Vec<&str> = pinned
        .state
        .workspaces
        .iter()
        .map(|w| w.path.as_str())
        .collect();
    assert_eq!(
        paths,
        vec![u.as_str(), p1.as_str(), p2.as_str(), p3.as_str()]
    );
    assert_eq!(pinned.state.workspaces[0].pinned_at, 4000);
    assert!(!pinned.state.workspaces[3].pinned);
    assert_eq!(pinned.state.workspaces[3].pinned_at, 0);

    let unpinned = store.unpin_workspace(&pinned.state, &p1).unwrap();
    let paths: Vec<&str> = unpinned
        .state
        .workspaces
        .iter()
        .map(|w| w.path.as_str())
        .collect();
    assert_eq!(
        paths,
        vec![u.as_str(), p2.as_str(), p1.as_str(), p3.as_str()]
    );
    assert!(!unpinned.state.workspaces[2].pinned);
    assert_eq!(unpinned.state.workspaces[2].pinned_at, 0);

    let again = store.pin_workspace(&pinned.state, &p1, 2, 5000).unwrap();
    assert_eq!(
        again.state, pinned.state,
        "pinning an already pinned row is idempotent"
    );
}

#[test]
fn pin_collapses_canonical_aliases_and_clamps_the_limit() {
    let tmp = tempdir();
    let state_dir = tmp.path().join("state");
    let home = tmp.path().join("home");
    let one = home.join("one");
    let two = home.join("two");
    fs::create_dir_all(&one).unwrap();
    fs::create_dir_all(&two).unwrap();
    #[cfg(unix)]
    let alias = home.join("alias");
    #[cfg(unix)]
    symlink(&one, &alias);
    let alias_path = {
        #[cfg(unix)]
        {
            path_str(&alias)
        }
        #[cfg(not(unix))]
        {
            path_str(&one)
        }
    };
    let store = Store::new(&state_dir, &home);
    let state = WorkspaceState {
        version: 2,
        workspaces: vec![
            WorkspaceRecord::new(alias_path.clone(), 10),
            WorkspaceRecord::new(canonical(&one), 20),
            WorkspaceRecord::new(canonical(&two), 30),
        ],
        hidden: vec!["".into(), alias_path.clone(), alias_path.clone()],
    };

    let (_, hidden) = store.workspace_views_and_hidden(&state);
    assert_eq!(hidden, vec![alias_path.clone()]);

    let pinned = store.pin_workspace(&state, &alias_path, 2, 1000).unwrap();
    assert_eq!(pinned.evicted, 0);
    assert_eq!(pinned.state.workspaces.len(), 2);
    assert_eq!(pinned.state.workspaces[0].path, canonical(&one));
    assert!(pinned.state.workspaces[0].pinned);
    assert_eq!(pinned.state.workspaces[0].pinned_at, 1000);
    assert_eq!(
        pinned.state.workspaces[0].added_at, 10,
        "the first matching spelling keeps its addedAt"
    );
    assert_eq!(pinned.state.workspaces[1].path, canonical(&two));
    assert!(!pinned.state.workspaces[1].pinned);

    let clamped = store
        .pin_workspace(&pinned.state, &canonical(&two), 0, 2000)
        .unwrap();
    assert_eq!(
        clamped.evicted, 1,
        "max=0 clamps to 1 and evicts the oldest pin"
    );
    assert_eq!(clamped.state.workspaces.len(), 2);
    assert_eq!(clamped.state.workspaces[0].path, canonical(&two));
    assert!(clamped.state.workspaces[0].pinned);
    assert_eq!(clamped.state.workspaces[1].path, canonical(&one));
    assert!(!clamped.state.workspaces[1].pinned);
    assert_eq!(clamped.state.workspaces[1].pinned_at, 0);

    let three = home.join("three");
    fs::create_dir_all(&three).unwrap();
    let fresh = store
        .pin_workspace(&clamped.state, &canonical(&three), 3, 3000)
        .unwrap();
    assert_eq!(fresh.evicted, 0);
    assert_eq!(fresh.state.workspaces.len(), 3);
    assert_eq!(fresh.state.workspaces[0].path, canonical(&three));
    assert!(fresh.state.workspaces[0].pinned);
    assert_eq!(fresh.state.workspaces[0].added_at, 3000);
    assert_eq!(fresh.state.workspaces[0].pinned_at, 3000);
    assert_eq!(fresh.state.workspaces[1].path, canonical(&two));
    assert!(fresh.state.workspaces[1].pinned);

    let before = fs::read(store.workspaces_path()).unwrap();
    assert!(
        store
            .pin_workspace(&fresh.state, &path_str(&home.join("missing")), 3, 4000)
            .is_err(),
        "a missing directory cannot be pinned"
    );
    assert_eq!(
        fs::read(store.workspaces_path()).unwrap(),
        before,
        "a failed pin leaves the persisted file untouched"
    );
}

#[test]
fn reorder_uses_canonical_names_appends_missing_and_partitions_pinned() {
    let tmp = tempdir();
    let state_dir = tmp.path().join("state");
    let home = tmp.path().join("home");
    let a = home.join("a");
    let b = home.join("b");
    let c = home.join("c");
    for dir in [&a, &b, &c] {
        fs::create_dir_all(dir).unwrap();
    }
    #[cfg(unix)]
    let alias = home.join("alias");
    #[cfg(unix)]
    symlink(&a, &alias);
    let alias_path = {
        #[cfg(unix)]
        {
            path_str(&alias)
        }
        #[cfg(not(unix))]
        {
            path_str(&a)
        }
    };
    let store = Store::new(&state_dir, &home);
    let state = WorkspaceState {
        version: 2,
        workspaces: vec![
            WorkspaceRecord::new(canonical(&a), 1),
            WorkspaceRecord {
                path: canonical(&b),
                added_at: 2,
                pinned: true,
                pinned_at: 10,
            },
            WorkspaceRecord::new(canonical(&c), 3),
        ],
        hidden: Vec::new(),
    };

    let reordered = store
        .reorder_workspaces(
            &state,
            &[
                canonical(&c),
                alias_path.clone(),
                canonical(&c),
                "/missing".into(),
            ],
        )
        .unwrap();
    let paths: Vec<&str> = reordered
        .state
        .workspaces
        .iter()
        .map(|w| w.path.as_str())
        .collect();
    assert_eq!(
        paths,
        vec![
            canonical(&b).as_str(),
            canonical(&c).as_str(),
            canonical(&a).as_str()
        ],
        "unknown/duplicate submissions are ignored, leftovers appended, pinned block restored"
    );

    let empty = store.reorder_workspaces(&reordered.state, &[]).unwrap();
    assert_eq!(empty.state.workspaces, reordered.state.workspaces);
}

#[test]
fn move_records_only_moves_within_one_pinned_block() {
    let list = vec![
        WorkspaceRecord {
            path: "/p1".into(),
            added_at: 1,
            pinned: true,
            pinned_at: 20,
        },
        WorkspaceRecord {
            path: "/p2".into(),
            added_at: 2,
            pinned: true,
            pinned_at: 10,
        },
        WorkspaceRecord::new("/a", 3),
        WorkspaceRecord::new("/b", 4),
        WorkspaceRecord::new("/c", 5),
    ];
    let moved = move_records(&list, 2, 4, true).unwrap();
    let paths: Vec<&str> = moved.iter().map(|w| w.path.as_str()).collect();
    assert_eq!(paths, vec!["/p1", "/p2", "/b", "/c", "/a"]);
    assert!(
        move_records(&list, 0, 2, true).is_err(),
        "cross-block moves are rejected"
    );
    assert!(move_records(&list, 1, 9, true).is_err());
    let partitioned = partition_pinned(&list);
    assert_eq!(partitioned, list);
    let _ = (pin_records(&list, "/d", 2, 30), unpin_records(&list, "/p1"));
}

#[test]
fn shared_settings_merge_preserves_other_and_unknown_fields_and_clamps_values() {
    let tmp = tempdir();
    let state_dir = tmp.path().join("state");
    fs::create_dir_all(&state_dir).unwrap();
    let store = Store::new(&state_dir, tmp.path());
    assert_eq!(store.load_settings(), SharedSettings::default());

    write_text(
        &state_dir.join("settings.json"),
        &serde_json::to_string_pretty(&json!({
            "version": 1,
            "gitIgnoreFilter": false,
            "changesTab": true,
            "defaultPermission": "full-access",
            "pinnedMax": 99,
            "attentionReadLimit": -4,
            "futureField": {"keep": [1, 2, 3]}
        }))
        .unwrap(),
    );
    assert_eq!(
        store.load_settings(),
        SharedSettings {
            pinned_max: 9,
            attention_read_limit: 0
        }
    );

    store
        .save_settings(&SharedSettings {
            pinned_max: 0,
            attention_read_limit: 99,
        })
        .unwrap();
    let saved: Value =
        serde_json::from_slice(&fs::read(state_dir.join("settings.json")).unwrap()).unwrap();
    assert_eq!(saved["version"], 1);
    assert_eq!(saved["gitIgnoreFilter"], false);
    assert_eq!(saved["changesTab"], true);
    assert_eq!(saved["defaultPermission"], "full-access");
    assert_eq!(saved["futureField"], json!({"keep": [1, 2, 3]}));
    assert_eq!(saved["pinnedMax"], 1);
    assert_eq!(saved["attentionReadLimit"], 9);

    write_text(&state_dir.join("settings.json"), "not json");
    assert_eq!(store.load_settings(), SharedSettings::default());
    store
        .save_settings(&SharedSettings {
            pinned_max: 4,
            attention_read_limit: 2,
        })
        .unwrap();
    let saved: Value =
        serde_json::from_slice(&fs::read(state_dir.join("settings.json")).unwrap()).unwrap();
    assert_eq!(saved["pinnedMax"], 4);
    assert_eq!(saved["attentionReadLimit"], 2);
}

#[test]
fn shared_settings_write_failure_leaves_no_partial_file() {
    let tmp = tempdir();
    let state_dir = tmp.path().join("state");
    fs::create_dir_all(state_dir.join("settings.json")).unwrap();
    let store = Store::new(&state_dir, tmp.path());
    assert!(
        store
            .save_settings(&SharedSettings {
                pinned_max: 4,
                attention_read_limit: 2
            })
            .is_err()
    );
    assert!(state_dir.join("settings.json").is_dir());
    let leftovers: Vec<String> = fs::read_dir(&state_dir)
        .unwrap()
        .map(|entry| entry.unwrap().file_name().to_string_lossy().into_owned())
        .filter(|name| name.ends_with(".tmp"))
        .collect();
    assert!(
        leftovers.is_empty(),
        "failed write left temp files: {leftovers:?}"
    );
}

// ---------------------------------------------------------------------------
// files.rs — list_dir
// ---------------------------------------------------------------------------

#[test]
fn list_dir_is_lazy_sorted_and_skips_vcs_and_ds_store() {
    let tmp = tempdir();
    let root = tmp.path();
    fs::create_dir_all(root.join("alpha")).unwrap();
    write_text(&root.join("alpha/nested.txt"), "nested\n");
    fs::create_dir_all(root.join(".hidden_dir")).unwrap();
    write_text(&root.join(".hidden_dir/hidden.txt"), "hidden\n");
    fs::create_dir_all(root.join(".git")).unwrap();
    write_text(&root.join(".git/config"), "[core]\n");
    write_text(&root.join(".DS_Store"), "junk");
    write_text(&root.join(".hidden.txt"), "hidden\n");
    write_text(&root.join("Beta.txt"), "beta\n");
    write_text(&root.join("alpha.txt"), "alpha\n");
    write_text(&root.join("Zed.txt"), "zed\n");

    let node = list_dir(&path_str(root), "").expect("list root");
    assert!(node.is_dir);
    assert_eq!(node.path, canonical(root));
    assert_eq!(
        node.name,
        fs::canonicalize(root)
            .unwrap()
            .file_name()
            .unwrap()
            .to_string_lossy()
    );
    let names: Vec<&str> = node
        .children
        .iter()
        .map(|child| child.name.as_str())
        .collect();
    assert_eq!(
        names,
        vec![
            "alpha",
            ".hidden_dir",
            "alpha.txt",
            "Beta.txt",
            "Zed.txt",
            ".hidden.txt"
        ]
    );
    for child in &node.children {
        assert_eq!(
            PathBuf::from(&child.path),
            Path::new(&node.path).join(&child.name)
        );
        assert!(Path::new(&child.path).is_absolute());
        if child.is_dir {
            assert!(child.children.is_empty(), "children must be loaded lazily");
        }
    }

    let alpha = list_dir(&path_str(root), "alpha").expect("list alpha");
    assert_eq!(alpha.name, "alpha");
    assert_eq!(
        alpha.path,
        Path::new(&node.path).join("alpha").to_string_lossy()
    );
    assert_eq!(alpha.children.len(), 1);
    assert_eq!(alpha.children[0].name, "nested.txt");
    assert_eq!(
        alpha.children[0].path,
        Path::new(&node.path)
            .join("alpha/nested.txt")
            .to_string_lossy()
    );
}

#[test]
fn list_dir_rejects_escapes_and_non_directories() {
    let tmp = tempdir();
    let root = tmp.path().join("root");
    fs::create_dir_all(root.join("sub")).unwrap();
    write_text(&tmp.path().join("outside.txt"), "outside\n");
    let file = root.join("file.txt");
    write_text(&file, "file\n");

    assert!(list_dir(&path_str(&root), "..").is_err());
    assert!(list_dir(&path_str(&root), "sub/../..").is_err());
    assert!(list_dir(&path_str(&root), "/etc").is_err());
    assert!(list_dir(&path_str(&root), "missing").is_err());
    assert!(list_dir(&path_str(&file), "").is_err());
    assert!(list_dir(&path_str(&tmp.path().join("no-root")), "").is_err());

    #[cfg(unix)]
    {
        let outside_dir = tmp.path().join("outside-dir");
        fs::create_dir_all(&outside_dir).unwrap();
        write_text(&outside_dir.join("secret.txt"), "secret\n");
        symlink(&outside_dir, &root.join("escape"));
        symlink(&tmp.path().join("outside.txt"), &root.join("escape.txt"));
        let listed = list_dir(&path_str(&root), "").expect("list root");
        assert!(
            listed
                .children
                .iter()
                .all(|c| c.name != "escape" && c.name != "escape.txt"),
            "symlink escapes must not be listed: {:?}",
            listed.children.iter().map(|c| &c.name).collect::<Vec<_>>()
        );
    }
}

#[test]
fn list_dir_gitignore_filter_is_best_effort() {
    let tmp = tempdir();
    init_repo(tmp.path());
    write_text(&tmp.path().join(".gitignore"), "ignored.txt\nsecret/\n");
    write_text(&tmp.path().join("ignored.txt"), "ignored\n");
    write_text(&tmp.path().join("secret/inside.txt"), "inside\n");
    write_text(&tmp.path().join("keep.txt"), "keep\n");

    let listed = list_dir(&path_str(tmp.path()), "").expect("list repo root");
    let names: Vec<&str> = listed.children.iter().map(|c| c.name.as_str()).collect();
    assert!(names.contains(&".gitignore"), "{names:?}");
    assert!(names.contains(&"keep.txt"), "{names:?}");
    assert!(!names.contains(&"ignored.txt"), "{names:?}");
    assert!(!names.contains(&"secret"), "{names:?}");
    assert!(!names.contains(&".git"), "{names:?}");
}

#[test]
fn list_dir_caps_a_directory_at_2000_entries() {
    let tmp = tempdir();
    for i in 0..2005 {
        write_text(&tmp.path().join(format!("f{i:04}.txt")), "x");
    }
    let listed = list_dir(&path_str(tmp.path()), "").expect("list many files");
    assert_eq!(listed.children.len(), 2000);
    assert_eq!(listed.children.first().unwrap().name, "f0000.txt");
    assert_eq!(listed.children.last().unwrap().name, "f1999.txt");
}

// ---------------------------------------------------------------------------
// files.rs — read_file
// ---------------------------------------------------------------------------

#[test]
fn read_file_reads_text_and_flags_binary() {
    let tmp = tempdir();
    let root = tmp.path().join("root");
    fs::create_dir_all(&root).unwrap();
    let notes = root.join("notes.txt");
    write_text(&notes, "hello\n");
    let binary = root.join("blob.bin");
    write(&binary, &[0x00, 0x01, 0xff]);
    let invalid = root.join("invalid.txt");
    write(&invalid, &[0xff, 0xfe, 0xfd]);

    let by_abs = read_file(&path_str(&root), &path_str(&notes)).expect("read abs");
    assert_eq!(by_abs.path, canonical(&notes));
    assert_eq!(by_abs.content.as_deref(), Some("hello\n"));
    assert!(!by_abs.binary);
    assert_eq!(by_abs.size, 6);

    let by_rel = read_file(&path_str(&root), "notes.txt").expect("read rel");
    assert_eq!(by_rel, by_abs);

    let bin = read_file(&path_str(&root), &path_str(&binary)).expect("read binary");
    assert!(bin.binary);
    assert_eq!(bin.content, None);
    assert_eq!(bin.size, 3);

    let invalid_utf8 = read_file(&path_str(&root), "invalid.txt").expect("read invalid utf8");
    assert!(invalid_utf8.binary);
    assert_eq!(invalid_utf8.content, None);
    assert_eq!(invalid_utf8.size, 3);
}

#[test]
fn read_file_enforces_size_limit_and_workspace_root() {
    let tmp = tempdir();
    let root = tmp.path().join("root");
    fs::create_dir_all(&root).unwrap();
    let outside = tmp.path().join("outside.txt");
    write_text(&outside, "outside\n");
    let big = root.join("big.txt");
    let limit = 2 * 1024 * 1024;
    write(&big, &vec![b'a'; limit + 1]);

    let err = read_file(&path_str(&root), &path_str(&big)).expect_err("too large");
    assert!(
        err.contains("2 MiB") || err.contains("2MB"),
        "unexpected error: {err}"
    );

    let limit_file = root.join("limit.txt");
    write(&limit_file, &vec![b'a'; limit]);
    let at_limit = read_file(&path_str(&root), "limit.txt").expect("exactly 2 MiB is allowed");
    assert_eq!(at_limit.size, limit as u64);
    assert!(!at_limit.binary);
    assert_eq!(
        at_limit.content.as_ref().map(|text| text.len()),
        Some(limit)
    );
    assert!(read_file(&path_str(&root), "../outside.txt").is_err());
    assert!(read_file(&path_str(&root), &path_str(&outside)).is_err());
    assert!(read_file(&path_str(&root), &path_str(&root)).is_err());
    assert!(read_file(&path_str(&root), "").is_err());
    assert!(read_file(&path_str(&root), "bad\0path").is_err());
    assert!(read_file(&path_str(&root), "missing.txt").is_err());

    #[cfg(unix)]
    {
        symlink(&outside, &root.join("link.txt"));
        let linked = root.join("link.txt");
        assert!(read_file(&path_str(&root), &path_str(&linked)).is_err());
        let inside_dir = root.join("dir");
        fs::create_dir_all(&inside_dir).unwrap();
        write_text(&inside_dir.join("ok.txt"), "ok\n");
        symlink(&inside_dir, &root.join("dir-link"));
        // A symlink that stays inside the workspace is allowed.
        let ok = read_file(&path_str(&root), "dir-link/ok.txt").expect("inside symlink");
        assert_eq!(ok.content.as_deref(), Some("ok\n"));
    }
}

// ---------------------------------------------------------------------------
// files.rs — parse_unified_diff
// ---------------------------------------------------------------------------

#[test]
fn parse_unified_diff_tracks_hunks_line_numbers_and_counts() {
    let diff = "\
diff --git a/src/lib.rs b/src/lib.rs
index 1111111..2222222 100644
--- a/src/lib.rs
+++ b/src/lib.rs
@@ -10,4 +20,5 @@ fn demo() {
 ctx-start
-del-a
-del-b
+add-a
+add-b
+add-c
 ctx-end
@@ -40,2 +50,2 @@
-remove
+insert
 shared
";
    let parsed = parse_unified_diff("src/lib.rs", diff);
    assert_eq!(parsed.path, "src/lib.rs");
    assert_eq!(parsed.added, 4);
    assert_eq!(parsed.removed, 3);
    assert!(!parsed.binary);
    assert_eq!(parsed.hunks.len(), 2);

    let first = &parsed.hunks[0];
    assert_eq!(first.header, "@@ -10,4 +20,5 @@ fn demo() {");
    let kinds: Vec<(files::DiffLineKind, Option<u32>, Option<u32>, &str)> = first
        .lines
        .iter()
        .map(|line| (line.kind, line.old_line, line.new_line, line.text.as_str()))
        .collect();
    assert_eq!(
        kinds,
        vec![
            (files::DiffLineKind::Ctx, Some(10), Some(20), "ctx-start"),
            (files::DiffLineKind::Del, Some(11), None, "del-a"),
            (files::DiffLineKind::Del, Some(12), None, "del-b"),
            (files::DiffLineKind::Add, None, Some(21), "add-a"),
            (files::DiffLineKind::Add, None, Some(22), "add-b"),
            (files::DiffLineKind::Add, None, Some(23), "add-c"),
            (files::DiffLineKind::Ctx, Some(13), Some(24), "ctx-end"),
        ]
    );

    let second = &parsed.hunks[1];
    assert_eq!(second.header, "@@ -40,2 +50,2 @@");
    assert_eq!(second.lines.len(), 3);
    assert_eq!(
        (
            second.lines[0].kind,
            second.lines[0].old_line,
            second.lines[0].new_line
        ),
        (files::DiffLineKind::Del, Some(40), None)
    );
    assert_eq!(
        (
            second.lines[1].kind,
            second.lines[1].old_line,
            second.lines[1].new_line
        ),
        (files::DiffLineKind::Add, None, Some(50))
    );
    assert_eq!(
        (
            second.lines[2].kind,
            second.lines[2].old_line,
            second.lines[2].new_line
        ),
        (files::DiffLineKind::Ctx, Some(41), Some(51))
    );
}

#[test]
fn parse_unified_diff_handles_omitted_counts_and_no_newline_markers() {
    let diff = "\
@@ -1 +1 @@
-old
\\ No newline at end of file
+new
\\ No newline at end of file
";
    let parsed = parse_unified_diff("a.txt", diff);
    assert_eq!(parsed.added, 1);
    assert_eq!(parsed.removed, 1);
    assert!(!parsed.binary);
    assert_eq!(parsed.hunks.len(), 1);
    assert_eq!(parsed.hunks[0].header, "@@ -1 +1 @@");
    assert_eq!(parsed.hunks[0].lines.len(), 2);
    assert_eq!(parsed.hunks[0].lines[0].kind, files::DiffLineKind::Del);
    assert_eq!(parsed.hunks[0].lines[0].old_line, Some(1));
    assert_eq!(parsed.hunks[0].lines[1].kind, files::DiffLineKind::Add);
    assert_eq!(parsed.hunks[0].lines[1].new_line, Some(1));
}

#[test]
fn parse_unified_diff_detects_binary_and_empty_diffs() {
    let binary = "\
diff --git a/img.png b/img.png
index 1111111..2222222 100644
Binary files a/img.png and b/img.png differ
";
    let parsed = parse_unified_diff("img.png", binary);
    assert!(parsed.binary);
    assert_eq!(parsed.added, 0);
    assert_eq!(parsed.removed, 0);
    assert!(parsed.hunks.is_empty());

    let git_binary = "diff --git a/x b/x\nGIT binary patch\nliteral 0\n";
    assert!(parse_unified_diff("x", git_binary).binary);

    let singular = "diff --git a/x b/x\nBinary file x differs\n";
    assert!(parse_unified_diff("x", singular).binary);

    let nul = parse_unified_diff("nul.txt", "diff --git a/nul.txt b/nul.txt\n+abc\0def\n");
    assert!(nul.binary);
    assert_eq!((nul.added, nul.removed), (0, 0));
    assert!(nul.hunks.is_empty());

    let empty = parse_unified_diff("empty.txt", "");
    assert!(!empty.binary);
    assert_eq!(empty.added, 0);
    assert_eq!(empty.removed, 0);
    assert!(empty.hunks.is_empty());

    let headers_only = "\
diff --git a/a b/a
--- a/a
+++ b/a
";
    let parsed = parse_unified_diff("a", headers_only);
    assert_eq!(parsed.added, 0);
    assert_eq!(parsed.removed, 0);
    assert!(parsed.hunks.is_empty());
}

// ---------------------------------------------------------------------------
// git.rs
// ---------------------------------------------------------------------------

#[test]
fn git_status_reports_non_repo_branch_dirty_and_detached_head() {
    let tmp = tempdir();
    let plain = tmp.path().join("plain");
    fs::create_dir_all(&plain).unwrap();
    assert_eq!(git_status(&path_str(&plain)).unwrap(), None);
    assert!(git_status(&path_str(&tmp.path().join("missing"))).is_err());

    let repo = tmp.path().join("repo");
    init_repo(&repo);
    write_text(&repo.join("a.txt"), "one\n");
    git(&repo, &["add", "a.txt"]);
    git(&repo, &["commit", "-qm", "init"]);

    let status = git_status(&path_str(&repo)).unwrap().expect("repo status");
    assert_eq!(status.branch, "main");
    assert!(!status.dirty);
    assert_eq!((status.ahead, status.behind), (0, 0));

    write_text(&repo.join("a.txt"), "changed\n");
    let dirty = git_status(&path_str(&repo)).unwrap().unwrap();
    assert!(dirty.dirty);
    assert_eq!(dirty.branch, "main");

    git(&repo, &["checkout", "-q", "--", "a.txt"]);
    assert!(!git_status(&path_str(&repo)).unwrap().unwrap().dirty);

    git(&repo, &["checkout", "-q", "--detach", "HEAD"]);
    let detached = git_status(&path_str(&repo)).unwrap().unwrap();
    assert_eq!(detached.branch, "HEAD");
    assert!(!detached.dirty);
}

#[test]
fn git_status_counts_ahead_and_behind_against_upstream() {
    let tmp = tempdir();
    let repo = tmp.path().join("repo");
    let remote = tmp.path().join("remote.git");
    let other = tmp.path().join("other");
    init_repo(&repo);
    write_text(&repo.join("a.txt"), "one\n");
    git(&repo, &["add", "a.txt"]);
    git(&repo, &["commit", "-qm", "init"]);
    git(
        &tmp.path().join("."),
        &["init", "-q", "--bare", &path_str(&remote)],
    );
    git(&remote, &["symbolic-ref", "HEAD", "refs/heads/main"]);
    git(&repo, &["remote", "add", "origin", &path_str(&remote)]);
    git(&repo, &["push", "-q", "-u", "origin", "main"]);

    let status = git_status(&path_str(&repo)).unwrap().unwrap();
    assert_eq!((status.ahead, status.behind), (0, 0));

    write_text(&repo.join("local.txt"), "local\n");
    git(&repo, &["add", "local.txt"]);
    git(&repo, &["commit", "-qm", "local"]);
    let status = git_status(&path_str(&repo)).unwrap().unwrap();
    assert_eq!((status.ahead, status.behind), (1, 0));

    git(
        &tmp.path().join("."),
        &["clone", "-q", &path_str(&remote), &path_str(&other)],
    );
    git(&other, &["config", "user.email", "other@example.com"]);
    git(&other, &["config", "user.name", "Other"]);
    write_text(&other.join("remote.txt"), "remote\n");
    git(&other, &["add", "remote.txt"]);
    git(&other, &["commit", "-qm", "remote"]);
    git(&other, &["push", "-q", "origin", "main"]);

    git(&repo, &["fetch", "-q", "origin"]);
    let status = git_status(&path_str(&repo)).unwrap().unwrap();
    assert_eq!((status.ahead, status.behind), (1, 1));
}

#[test]
fn git_diff_handles_tracked_staged_untracked_binary_and_clean_files() {
    let tmp = tempdir();
    let repo = tmp.path().join("repo");
    init_repo(&repo);
    write_text(&repo.join("tracked.txt"), "one\ntwo\n");
    write_text(&repo.join("clean.txt"), "same\n");
    write(&repo.join("bin.dat"), &[0, 1, 2, 3]);
    git(&repo, &["add", "."]);
    git(&repo, &["commit", "-qm", "init"]);

    write_text(&repo.join("tracked.txt"), "one\nTWO\n");
    let diff = git_diff(&path_str(&repo), "tracked.txt").unwrap();
    assert_eq!(diff.path, "tracked.txt");
    assert_eq!((diff.added, diff.removed), (1, 1));
    assert!(!diff.binary);
    assert_eq!(diff.hunks.len(), 1);
    assert_eq!(diff.hunks[0].lines.len(), 3);
    assert_eq!(diff.hunks[0].lines[1].kind, files::DiffLineKind::Del);
    assert_eq!(diff.hunks[0].lines[1].text, "two");
    assert_eq!(diff.hunks[0].lines[2].kind, files::DiffLineKind::Add);
    assert_eq!(diff.hunks[0].lines[2].text, "TWO");

    let absolute = path_str(&repo.join("tracked.txt"));
    let from_abs = git_diff(&path_str(&repo), &absolute).unwrap();
    assert_eq!(
        from_abs, diff,
        "absolute path should be stripped to workspace-relative"
    );

    git(&repo, &["add", "tracked.txt"]);
    let staged = git_diff(&path_str(&repo), "tracked.txt").unwrap();
    assert_eq!(staged, diff, "staged changes should still be visible");

    write_text(&repo.join("newstaged.txt"), "brand new\n");
    git(&repo, &["add", "newstaged.txt"]);
    let staged_new = git_diff(&path_str(&repo), "newstaged.txt").unwrap();
    assert_eq!(staged_new.path, "newstaged.txt");
    assert_eq!((staged_new.added, staged_new.removed), (1, 0));
    assert!(!staged_new.binary);
    assert_eq!(staged_new.hunks.len(), 1);
    assert_eq!(staged_new.hunks[0].lines[0].kind, files::DiffLineKind::Add);
    assert_eq!(staged_new.hunks[0].lines[0].text, "brand new");

    write_text(&repo.join("untracked.txt"), "hello\nworld\n");
    let untracked = git_diff(&path_str(&repo), "untracked.txt").unwrap();
    assert_eq!(untracked.path, "untracked.txt");
    assert_eq!((untracked.added, untracked.removed), (2, 0));
    assert!(!untracked.binary);
    assert_eq!(untracked.hunks.len(), 1);
    assert_eq!(untracked.hunks[0].lines.len(), 2);
    assert_eq!(untracked.hunks[0].lines[0].kind, files::DiffLineKind::Add);
    assert_eq!(untracked.hunks[0].lines[0].new_line, Some(1));
    assert_eq!(untracked.hunks[0].lines[0].text, "hello");
    assert_eq!(untracked.hunks[0].lines[1].new_line, Some(2));
    assert_eq!(untracked.hunks[0].lines[1].text, "world");

    write(&repo.join("blob.bin"), &[0, 1, 2]);
    let untracked_bin = git_diff(&path_str(&repo), "blob.bin").unwrap();
    assert!(untracked_bin.binary);
    assert_eq!((untracked_bin.added, untracked_bin.removed), (0, 0));
    assert!(untracked_bin.hunks.is_empty());

    let clean = git_diff(&path_str(&repo), "clean.txt").unwrap();
    assert_eq!(clean.path, "clean.txt");
    assert_eq!((clean.added, clean.removed), (0, 0));
    assert!(!clean.binary);
    assert!(clean.hunks.is_empty());

    write(&repo.join("bin.dat"), &[0, 1, 2, 4]);
    let tracked_bin = git_diff(&path_str(&repo), "bin.dat").unwrap();
    assert!(tracked_bin.binary);
    assert_eq!((tracked_bin.added, tracked_bin.removed), (0, 0));
    assert!(tracked_bin.hunks.is_empty());

    fs::remove_file(repo.join("clean.txt")).unwrap();
    let deleted = git_diff(&path_str(&repo), "clean.txt").unwrap();
    assert_eq!((deleted.added, deleted.removed), (0, 1));
    assert!(!deleted.binary);
    assert_eq!(deleted.hunks.len(), 1);
    assert_eq!(deleted.hunks[0].lines[0].kind, files::DiffLineKind::Del);

    write_text(&repo.join("-dash.txt"), "dash\n");
    let dash = git_diff(&path_str(&repo), "-dash.txt").unwrap();
    assert_eq!((dash.added, dash.removed), (1, 0));
}

#[test]
fn git_status_and_diff_work_in_a_repo_without_commits() {
    let tmp = tempdir();
    let repo = tmp.path().join("repo");
    init_repo(&repo);
    write_text(&repo.join("first.txt"), "first\nsecond\n");
    git(&repo, &["add", "first.txt"]);

    let status = git_status(&path_str(&repo))
        .unwrap()
        .expect("unborn repo status");
    assert_eq!(status.branch, "main");
    assert!(status.dirty);
    assert_eq!((status.ahead, status.behind), (0, 0));

    let diff = git_diff(&path_str(&repo), "first.txt").unwrap();
    assert_eq!(diff.path, "first.txt");
    assert_eq!((diff.added, diff.removed), (2, 0));
    assert!(!diff.binary);
    assert_eq!(diff.hunks.len(), 1);
    assert_eq!(diff.hunks[0].lines[0].text, "first");
    assert_eq!(diff.hunks[0].lines[1].text, "second");
}

#[test]
fn git_diff_synthesizes_ignored_untracked_files_too() {
    let tmp = tempdir();
    let repo = tmp.path().join("repo");
    init_repo(&repo);
    write_text(&repo.join(".gitignore"), "ignored.txt\n");
    write_text(&repo.join("ignored.txt"), "ignored but readable\n");

    let diff = git_diff(&path_str(&repo), "ignored.txt").unwrap();
    assert_eq!((diff.added, diff.removed), (1, 0));
    assert_eq!(diff.hunks.len(), 1);
    assert_eq!(diff.hunks[0].lines[0].text, "ignored but readable");
}

#[test]
fn git_diff_rejects_escapes_and_non_repos() {
    let tmp = tempdir();
    let plain = tmp.path().join("plain");
    fs::create_dir_all(&plain).unwrap();
    write_text(&plain.join("a.txt"), "a\n");
    assert!(git_diff(&path_str(&plain), "a.txt").is_err());

    let repo = tmp.path().join("repo");
    init_repo(&repo);
    write_text(&repo.join("a.txt"), "a\n");
    write_text(&repo.join("sub/inside.txt"), "inside\n");
    git(&repo, &["add", "a.txt", "sub/inside.txt"]);
    git(&repo, &["commit", "-qm", "init"]);

    let outside = tmp.path().join("outside.txt");
    write_text(&outside, "outside\n");
    assert!(git_diff(&path_str(&repo), "../outside.txt").is_err());
    assert!(git_diff(&path_str(&repo), &path_str(&outside)).is_err());
    assert!(git_diff(&path_str(&repo), "").is_err());
    assert!(
        git_diff(&path_str(&repo), "sub").is_err(),
        "directories are not files"
    );
}

#[test]
fn git_diff_disables_external_diff_config() {
    let tmp = tempdir();
    let repo = tmp.path().join("repo");
    init_repo(&repo);
    write_text(&repo.join("a.txt"), "one\n");
    git(&repo, &["add", "a.txt"]);
    git(&repo, &["commit", "-qm", "init"]);
    git(&repo, &["config", "diff.external", "/usr/bin/false"]);
    write_text(&repo.join("a.txt"), "two\n");

    let diff = git_diff(&path_str(&repo), "a.txt").expect("external diff must be ignored");
    assert_eq!((diff.added, diff.removed), (1, 1));
    assert!(!diff.binary);
}
