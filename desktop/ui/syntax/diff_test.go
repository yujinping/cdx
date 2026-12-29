package syntax

import "testing"

const sampleDiff = `diff --git a/main.go b/main.go
index 1111111..2222222 100644
--- a/main.go
+++ b/main.go
@@ -1,4 +1,5 @@
 package main
 
-func old() {}
+func fresh() {}
+func added() {}
 // tail
`

func TestParseGitDiffCountsAndSides(t *testing.T) {
	d := ParseGitDiff(sampleDiff)
	if d.Added != 2 || d.Removed != 1 {
		t.Fatalf("added=%d removed=%d, want 2/1", d.Added, d.Removed)
	}
	if d.Hunks != 1 || d.Binary || d.NewFile || d.DeletedFile || d.RenamedFrom != "" {
		t.Fatalf("unexpected metadata: %+v", d)
	}
	wantLeft := "package main\n\nfunc old() {}\n// tail"
	wantRight := "package main\n\nfunc fresh() {}\nfunc added() {}\n// tail"
	if d.Left != wantLeft {
		t.Errorf("left = %q, want %q", d.Left, wantLeft)
	}
	if d.Right != wantRight {
		t.Errorf("right = %q, want %q", d.Right, wantRight)
	}
}

func TestParseGitDiffRenameBinaryAndNewFile(t *testing.T) {
	raw := `diff --git a/a.txt b/b.txt
similarity index 90%
rename from a.txt
rename to b.txt
index 111..222 100644
--- a/a.txt
+++ b/b.txt
@@ -1 +1 @@
-old
+new
`
	d := ParseGitDiff(raw)
	if d.RenamedFrom != "a.txt" || d.Added != 1 || d.Removed != 1 {
		t.Fatalf("rename diff = %+v", d)
	}
	bin := ParseGitDiff("diff --git a/x.png b/x.png\nBinary files a/x.png and b/x.png differ\n")
	if !bin.Binary {
		t.Fatalf("binary diff not detected: %+v", bin)
	}
	nf := ParseGitDiff("diff --git a/n.txt b/n.txt\nnew file mode 100644\n--- /dev/null\n+++ b/n.txt\n@@ -0,0 +1 @@\n+hi\n")
	if !nf.NewFile || nf.Added != 1 || nf.Removed != 0 {
		t.Fatalf("new file diff = %+v", nf)
	}
}

func TestParseHunkHeader(t *testing.T) {
	h, ok := ParseHunkHeader("@@ -1,4 +1,5 @@ func main() {")
	if !ok || h.OldStart != 1 || h.OldLines != 4 || h.NewStart != 1 || h.NewLines != 5 {
		t.Fatalf("hunk = %+v ok=%v", h, ok)
	}
	h, ok = ParseHunkHeader("@@ -1 +1 @@")
	if !ok || h.OldLines != 1 || h.NewLines != 1 {
		t.Fatalf("single line hunk = %+v ok=%v", h, ok)
	}
	if _, ok := ParseHunkHeader("not a hunk"); ok {
		t.Fatal("non-hunk line should not parse")
	}
}

func TestDiffRowsForFallsBackToTexts(t *testing.T) {
	raw := sampleDiff
	d := ParseGitDiff(raw)
	res := d.Result("main.go")
	if len(res.Rows) == 0 {
		t.Fatal("expected aligned rows")
	}
	if res.Stats.Added == 0 && res.Stats.Removed == 0 {
		t.Fatalf("expected changed rows, got %+v", res.Stats)
	}
	fallback := DiffRowsFor("main.go", "", "a\nb", "a\nc")
	if len(fallback.Rows) == 0 {
		t.Fatal("fallback should produce rows")
	}
}
