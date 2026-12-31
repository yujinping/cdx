package materialicons

import "testing"

func TestLookupFallback(t *testing.T) {
	if len(FileIcon("definitely-not-a-real-extension.zzz").Layers) == 0 {
		t.Fatal("file fallback should be a Material icon")
	}
	if len(FolderIcon("definitely-not-a-folder", false).Layers) == 0 {
		t.Fatal("folder fallback should be a Material icon")
	}
}
