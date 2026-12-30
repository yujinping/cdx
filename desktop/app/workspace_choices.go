package app

import "github.com/yujinping/cdx/api"

// WorkspaceChoice is one option in the composer's workspace picker.
type WorkspaceChoice struct {
	Value string
	Label string
	Desc  string
}

// WorkspaceChoices matches public/workspaces.js: preserve saved order, skip
// hidden and missing directories, keep the current directory, and append it
// when it is not in the saved list.
func WorkspaceChoices(workspaces []api.WorkspaceView, current string, hidden []string) []WorkspaceChoice {
	skip := make(map[string]bool, len(hidden))
	for _, path := range hidden {
		skip[path] = true
	}
	seen := map[string]bool{}
	out := make([]WorkspaceChoice, 0, len(workspaces)+1)
	add := func(path string, exists bool) {
		if path == "" || seen[path] {
			return
		}
		isCurrent := path == current
		if !exists && !isCurrent {
			return
		}
		if skip[path] && !isCurrent {
			return
		}
		seen[path] = true
		out = append(out, WorkspaceChoice{Value: path, Label: WorkspaceName(path), Desc: path})
	}
	for _, w := range workspaces {
		add(w.Path, w.Exists)
	}
	add(current, true)
	return out
}
