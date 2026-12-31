// Package materialicons contains the Material Icon Theme file and folder
// icons compiled for the desktop application. The generated icons and mapping
// tables are derived from material-icon-theme@5.41.0 (MIT).
package materialicons

import (
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/gfx"
)

// FileIcon returns the Material Icon Theme icon for a file name or path.
func FileIcon(name string) gfx.Icon {
	base := fileBase(name)
	if base == "" {
		return iconByID["file"]
	}
	if id, ok := mitFileNames[base]; ok {
		return iconByID[id]
	}
	// Try every dot boundary from left to right so compound extensions such as
	// ".d.ts" win over their shorter suffix.
	for i := 0; i < len(base); i++ {
		if base[i] != '.' || i == len(base)-1 {
			continue
		}
		if id, ok := mitFileExtensions[base[i+1:]]; ok {
			return iconByID[id]
		}
	}
	return iconByID["file"]
}

// FolderIcon returns the Material Icon Theme icon for a folder name.
func FolderIcon(name string, expanded bool) gfx.Icon {
	base := fileBase(name)
	if base == "" {
		return genericFolder(expanded)
	}
	table := mitFolderNames
	if expanded {
		table = mitFolderNamesExpanded
	}
	if id, ok := table[base]; ok {
		return iconByID[id]
	}
	return genericFolder(expanded)
}

// GenericFolderIcon returns the default Material folder icon for a state.
func GenericFolderIcon(expanded bool) gfx.Icon {
	return genericFolder(expanded)
}

func genericFolder(expanded bool) gfx.Icon {
	if expanded {
		return iconByID["folder-open"]
	}
	return iconByID["folder"]
}

func fileBase(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	base := filepath.Base(strings.TrimRight(name, `/\`))
	if base == "." || base == string(filepath.Separator) {
		return ""
	}
	return strings.ToLower(base)
}
