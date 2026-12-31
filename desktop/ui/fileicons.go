package ui

import (
	"github.com/vivaui/viva/gfx"
	"github.com/yujinping/cdx/desktop/ui/materialicons"
)

// FileIconFor returns the Material Icon Theme icon for a file name or path.
func FileIconFor(name string) gfx.Icon {
	return materialicons.FileIcon(name)
}

// FolderIconForName returns the Material Icon Theme icon for a named folder.
func FolderIconForName(name string, open bool) gfx.Icon {
	return materialicons.FolderIcon(name, open)
}

// FolderIconFor returns the generic Material folder icon.
func FolderIconFor(open bool) gfx.Icon {
	return materialicons.GenericFolderIcon(open)
}
