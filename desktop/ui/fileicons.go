package ui

import (
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/gfx"
)

// fileIconKind classifies a file name into one of the icon buckets the file
// tree paints. Unknown extensions fall back to "file".
func fileIconKind(name string) string {
	base := strings.ToLower(filepath.Base(name))
	ext := strings.ToLower(filepath.Ext(base))
	switch base {
	case ".gitignore", ".gitattributes", ".gitmodules", ".dockerignore", ".npmrc", ".editorconfig":
		return "lock"
	case "makefile", "dockerfile", "cmakelists.txt", "gradlew":
		return "code"
	}
	switch ext {
	case ".go", ".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx", ".py", ".rb", ".rs", ".c", ".h", ".cc", ".cpp", ".hpp",
		".java", ".kt", ".kts", ".aidl", ".swift", ".php", ".cs", ".sh", ".bash", ".zsh", ".css", ".scss", ".less",
		".html", ".htm", ".xml", ".svg", ".vue", ".svelte", ".gradle", ".cmake", ".proto", ".pro", ".sql", ".lua":
		return "code"
	case ".md", ".markdown", ".txt", ".rst", ".log", ".csv", ".tsv":
		return "text"
	case ".json", ".jsonc", ".yaml", ".yml", ".toml", ".ini", ".properties", ".conf", ".env":
		return "json"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".ico", ".tiff", ".avif", ".pdf":
		return "image"
	case ".zip", ".tar", ".gz", ".tgz", ".bz2", ".xz", ".7z", ".rar", ".jar", ".war", ".apk", ".dmg":
		return "archive"
	case ".lock", ".sum":
		return "lock"
	}
	return "file"
}

// FileIconFor returns the icon painted next to a file in the tree and tabs.
func FileIconFor(name string) gfx.Icon {
	switch fileIconKind(name) {
	case "code":
		return FileCode
	case "text":
		return FileText
	case "json":
		return FileJson
	case "image":
		return FileImage
	case "archive":
		return FileArchive
	case "lock":
		return FileLock
	}
	return File
}

// FolderIconFor returns the folder icon; open folders use the open variant.
func FolderIconFor(open bool) gfx.Icon {
	if open {
		return FolderOpen
	}
	return Folder
}
