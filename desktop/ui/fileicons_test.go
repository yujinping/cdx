package ui

import (
	"reflect"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func sameIcon(a, b gfx.Icon) bool { return reflect.DeepEqual(a, b) }

func TestFileIconForUsesMaterialIcons(t *testing.T) {
	files := []string{
		"main.go", "app.tsx", "app.ts", "README.md", "notes.md", "package.json",
		"style.css", "logo.png", "data.yaml", ".gitignore", "Dockerfile", "mystery.zzz",
	}
	for _, name := range files {
		icon := FileIconFor(name)
		if len(icon.Layers) == 0 {
			t.Errorf("FileIconFor(%q) has no Material color layers", name)
		}
	}
}

func TestFileIconForMatchesMaterialNamesAndExtensions(t *testing.T) {
	if sameIcon(FileIconFor("main.go"), FileIconFor("mystery.zzz")) {
		t.Error("Go source should not use the generic file icon")
	}
	if sameIcon(FileIconFor("app.tsx"), FileIconFor("app.ts")) {
		t.Error("tsx should use the React TypeScript icon, not the plain TypeScript icon")
	}
	if sameIcon(FileIconFor("README.md"), FileIconFor("notes.md")) {
		t.Error("README.md exact-name icon should take priority over the markdown extension icon")
	}
	if sameIcon(FileIconFor("types.d.ts"), FileIconFor("types.ts")) {
		t.Error("the longest extension (.d.ts) should win over .ts")
	}
	if !sameIcon(FileIconFor("Dockerfile"), FileIconFor("dockerfile")) {
		t.Error("file-name matching should be case-insensitive")
	}
	if !sameIcon(FileIconFor("src/main.go"), FileIconFor("main.go")) {
		t.Error("file paths should match on their basename")
	}
	if !sameIcon(FileIconFor("UNKNOWN.ZZZ"), FileIconFor("mystery.zzz")) {
		t.Error("unknown extensions should share the generic file fallback")
	}
}

func TestFolderIconForNameUsesMaterialFolderIcons(t *testing.T) {
	src := FolderIconForName("src", false)
	docs := FolderIconForName("docs", false)
	if len(src.Layers) == 0 || len(docs.Layers) == 0 {
		t.Fatal("named folder icons should carry Material color layers")
	}
	if sameIcon(src, docs) {
		t.Error("src and docs should use different Material folder icons")
	}
	if sameIcon(src, FolderIconForName("src", true)) {
		t.Error("open and closed named folders should use different icon variants")
	}
	if !sameIcon(FolderIconForName("mystery-folder", false), FolderIconFor(false)) {
		t.Error("unknown folder names should use the generic closed folder fallback")
	}
	if !sameIcon(FolderIconForName("mystery-folder", true), FolderIconFor(true)) {
		t.Error("unknown folder names should use the generic open folder fallback")
	}
}
