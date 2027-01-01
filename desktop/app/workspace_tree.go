package app

import "strings"

// WorkspaceTreeNode is one node in the sidebar's workspace forest. Synthetic
// nodes only group real workspaces; they never represent a saved workspace.
type WorkspaceTreeNode struct {
	Path           string
	Name           string
	Pinned         bool
	Exists         bool
	Threads        []ThreadRow
	Children       []WorkspaceTreeNode
	Total          int
	CandidateTotal int
	Synthetic      bool
}

type workspaceVolume struct {
	key  string
	root string
	ci   bool
}

type parsedWorkspacePath struct {
	volume   workspaceVolume
	segments []string
}

type workspaceTreeBuilder struct {
	path      string
	name      string
	children  []*workspaceTreeBuilder
	synthetic bool
	group     *WorkspaceGroup
}

// NormalizeWorkspacePath applies the Web tree's separator, drive-letter and
// trailing-slash normalisation while preserving the spelling of path segments.
func NormalizeWorkspacePath(path string) string {
	s := strings.ReplaceAll(path, `\`, "/")
	if s == "" {
		return ""
	}
	if len(s) >= 2 && s[0] >= 'a' && s[0] <= 'z' && s[1] == ':' {
		s = string(s[0]-'a'+'A') + s[1:]
	}
	if strings.HasPrefix(s, "//") {
		rest := s[2:]
		for strings.Contains(rest, "//") {
			rest = strings.ReplaceAll(rest, "//", "/")
		}
		s = "//" + rest
	} else {
		for strings.Contains(s, "//") {
			s = strings.ReplaceAll(s, "//", "/")
		}
	}
	if s == "/" || (len(s) == 3 && s[1] == ':' && s[2] == '/') {
		return s
	}
	if len(s) > 1 {
		s = strings.TrimRight(s, "/")
	}
	return s
}

func parseWorkspacePath(path string) (parsedWorkspacePath, bool) {
	s := NormalizeWorkspacePath(path)
	if s == "" {
		return parsedWorkspacePath{}, false
	}
	if len(s) >= 2 && s[1] == ':' && s[0] >= 'A' && s[0] <= 'Z' {
		drive := s[:2]
		rest := strings.TrimLeft(s[2:], "/")
		out := parsedWorkspacePath{volume: workspaceVolume{key: drive, root: drive + "/", ci: true}}
		if rest != "" {
			out.segments = strings.Split(rest, "/")
		}
		return out, true
	}
	if strings.HasPrefix(s, "//") {
		parts := splitWorkspaceSegments(s[2:])
		rootParts := parts
		if len(rootParts) > 2 {
			rootParts = rootParts[:2]
		}
		root := "//" + strings.Join(rootParts, "/")
		out := parsedWorkspacePath{volume: workspaceVolume{key: strings.ToLower(root), root: root, ci: true}}
		if len(parts) > 2 {
			out.segments = parts[2:]
		}
		return out, true
	}
	if strings.HasPrefix(s, "/") {
		return parsedWorkspacePath{volume: workspaceVolume{key: "/", root: "/"}, segments: splitWorkspaceSegments(s[1:])}, true
	}
	return parsedWorkspacePath{volume: workspaceVolume{key: "rel"}, segments: splitWorkspaceSegments(s)}, true
}

func splitWorkspaceSegments(s string) []string {
	raw := strings.Split(s, "/")
	out := make([]string, 0, len(raw))
	for _, part := range raw {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func workspaceSegmentKey(segment string, volume workspaceVolume) string {
	if volume.ci {
		return strings.ToLower(segment)
	}
	return segment
}

func workspaceSegmentsKey(segments []string, volume workspaceVolume) string {
	parts := make([]string, len(segments))
	for i := range segments {
		parts[i] = workspaceSegmentKey(segments[i], volume)
	}
	return strings.Join(parts, "/")
}

func joinWorkspaceVolume(root string, segments []string) string {
	if len(segments) == 0 {
		return root
	}
	if root == "" {
		return strings.Join(segments, "/")
	}
	if strings.HasSuffix(root, "/") {
		return root + strings.Join(segments, "/")
	}
	return root + "/" + strings.Join(segments, "/")
}

// WorkspacePathIsAncestor reports whether ancestor is a strict directory
// ancestor of path, comparing complete path segments.
func WorkspacePathIsAncestor(ancestor, path string) bool {
	a, okA := parseWorkspacePath(ancestor)
	b, okB := parseWorkspacePath(path)
	if !okA || !okB || a.volume.key != b.volume.key || len(a.segments) >= len(b.segments) {
		return false
	}
	for i := range a.segments {
		if workspaceSegmentKey(a.segments[i], a.volume) != workspaceSegmentKey(b.segments[i], b.volume) {
			return false
		}
	}
	return true
}

// CommonWorkspaceDir is the longest common directory prefix at path-segment
// boundaries. A single path returns itself; different volumes return "".
func CommonWorkspaceDir(paths []string) string {
	list := make([]string, 0, len(paths))
	for _, path := range paths {
		if normalized := NormalizeWorkspacePath(path); normalized != "" {
			list = append(list, normalized)
		}
	}
	if len(list) == 0 {
		return ""
	}
	if len(list) == 1 {
		return list[0]
	}
	first, ok := parseWorkspacePath(list[0])
	if !ok {
		return ""
	}
	common := append([]string(nil), first.segments...)
	for _, path := range list[1:] {
		next, ok := parseWorkspacePath(path)
		if !ok || next.volume.key != first.volume.key {
			return ""
		}
		n := 0
		for n < len(common) && n < len(next.segments) && workspaceSegmentKey(common[n], first.volume) == workspaceSegmentKey(next.segments[n], first.volume) {
			n++
		}
		common = common[:n]
	}
	if len(common) == 0 {
		return first.volume.root
	}
	return joinWorkspaceVolume(first.volume.root, common)
}

func newSyntheticWorkspaceNode(path string, segments []string) *workspaceTreeBuilder {
	name := path
	if len(segments) > 0 {
		name = segments[len(segments)-1]
	}
	return &workspaceTreeBuilder{path: path, name: name, synthetic: true}
}

func compressWorkspaceNodes(nodes []WorkspaceTreeNode) []WorkspaceTreeNode {
	out := make([]WorkspaceTreeNode, 0, len(nodes))
	for _, node := range nodes {
		node.Children = compressWorkspaceNodes(node.Children)
		if node.Synthetic && len(node.Children) == 1 {
			out = append(out, node.Children[0])
			continue
		}
		out = append(out, node)
	}
	return out
}

func convertWorkspaceNode(node *workspaceTreeBuilder) WorkspaceTreeNode {
	children := make([]WorkspaceTreeNode, len(node.children))
	for i, child := range node.children {
		children[i] = convertWorkspaceNode(child)
	}
	children = compressWorkspaceNodes(children)
	if node.group != nil {
		group := *node.group
		return WorkspaceTreeNode{
			Path: group.Path, Name: WorkspaceName(group.Path), Pinned: group.Pinned,
			Exists: group.Exists, Threads: append([]ThreadRow(nil), group.Threads...),
			Children: children, CandidateTotal: group.CandidateTotal, Synthetic: false,
		}
	}
	return WorkspaceTreeNode{
		Path: node.path, Name: node.name, Exists: true, Children: children, Synthetic: true,
	}
}

func applyWorkspaceTotals(node *WorkspaceTreeNode) {
	candidate := node.CandidateTotal
	if candidate < len(node.Threads) {
		candidate = len(node.Threads)
	}
	total := len(node.Threads)
	for i := range node.Children {
		applyWorkspaceTotals(&node.Children[i])
		total += node.Children[i].Total
		candidate += node.Children[i].CandidateTotal
	}
	node.Total = total
	node.CandidateTotal = candidate
}

// BuildWorkspaceTree converts flat workspace groups into the same compressed
// directory forest as public/wstree.js: synthetic only at branches, single
// synthetic wrappers flattened, and volume roots hidden.
func BuildWorkspaceTree(groups []WorkspaceGroup) []WorkspaceTreeNode {
	type volumeBuilder struct {
		volume workspaceVolume
		root   *workspaceTreeBuilder
		byKey  map[string]*workspaceTreeBuilder
	}
	volumes := make([]*volumeBuilder, 0)
	byVolume := map[string]*volumeBuilder{}
	for i := range groups {
		group := groups[i]
		if group.Path == "" {
			continue
		}
		parsed, ok := parseWorkspacePath(group.Path)
		if !ok {
			continue
		}
		vol := byVolume[parsed.volume.key]
		if vol == nil {
			vol = &volumeBuilder{
				volume: parsed.volume,
				root:   &workspaceTreeBuilder{path: parsed.volume.root, synthetic: true},
				byKey:  map[string]*workspaceTreeBuilder{},
			}
			byVolume[parsed.volume.key] = vol
			volumes = append(volumes, vol)
		}
		if len(parsed.segments) == 0 {
			if vol.root.group == nil {
				copyGroup := group
				vol.root.group = &copyGroup
			}
			continue
		}
		current := vol.root
		prefix := make([]string, 0, len(parsed.segments))
		for _, segment := range parsed.segments {
			prefix = append(prefix, segment)
			key := workspaceSegmentsKey(prefix, parsed.volume)
			next := vol.byKey[key]
			if next == nil {
				next = newSyntheticWorkspaceNode(joinWorkspaceVolume(parsed.volume.root, prefix), prefix)
				vol.byKey[key] = next
				current.children = append(current.children, next)
			}
			current = next
		}
		if current.group == nil {
			copyGroup := group
			current.group = &copyGroup
		}
	}

	forest := make([]WorkspaceTreeNode, 0)
	for _, vol := range volumes {
		root := convertWorkspaceNode(vol.root)
		if !root.Synthetic {
			forest = append(forest, root)
			continue
		}
		roots := root.Children
		if len(roots) == 1 && roots[0].Synthetic {
			roots = roots[0].Children
		}
		forest = append(forest, roots...)
	}
	for i := range forest {
		applyWorkspaceTotals(&forest[i])
	}
	return forest
}

// ParentWorkspacePath returns the parent in a built forest. A root has a nil
// parent; an unknown path returns nil as well.
func ParentWorkspacePath(roots []WorkspaceTreeNode, path string) *string {
	var walk func([]WorkspaceTreeNode, *string) (string, bool, bool)
	walk = func(nodes []WorkspaceTreeNode, parent *string) (string, bool, bool) {
		for i := range nodes {
			node := &nodes[i]
			if node.Path == path {
				if parent == nil {
					return "", true, true
				}
				return *parent, true, true
			}
			if found, ok, root := walk(node.Children, &node.Path); ok {
				if root {
					return found, true, false
				}
				return found, true, false
			}
		}
		return "", false, false
	}
	found, ok, root := walk(roots, nil)
	if !ok || root {
		return nil
	}
	return &found
}

// WorkspaceAncestors returns the parent chain of path in a built forest,
// nearest ancestor first. A root or an unknown path has no ancestors.
func WorkspaceAncestors(roots []WorkspaceTreeNode, path string) []string {
	var walk func([]WorkspaceTreeNode, []string) ([]string, bool)
	walk = func(nodes []WorkspaceTreeNode, parents []string) ([]string, bool) {
		for i := range nodes {
			node := &nodes[i]
			if node.Path == path {
				out := make([]string, len(parents))
				for j := range parents {
					out[len(parents)-1-j] = parents[j]
				}
				return out, true
			}
			childParents := make([]string, len(parents)+1)
			copy(childParents, parents)
			childParents[len(parents)] = node.Path
			if found, ok := walk(node.Children, childParents); ok {
				return found, true
			}
		}
		return nil, false
	}
	found, _ := walk(roots, nil)
	return found
}

// WorkspaceName is the basename shown by the sidebar and workspace picker.
func WorkspaceName(path string) string {
	raw := strings.ReplaceAll(path, `\`, "/")
	if raw == "" {
		return ""
	}
	if strings.Trim(raw, "/") == "" {
		return "/"
	}
	parts := splitWorkspaceSegments(strings.TrimRight(raw, "/"))
	if len(parts) == 0 {
		return path
	}
	return parts[len(parts)-1]
}
