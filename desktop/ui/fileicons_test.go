package ui

import "testing"

func TestFileIconKind(t *testing.T) {
	cases := map[string]string{
		"main.go":       "code",
		"app.tsx":       "code",
		"gradlew":       "code",
		"README.md":     "text",
		"notes.txt":     "text",
		"package.json":  "json",
		"config.yaml":   "json",
		"logo.png":      "image",
		"bundle.tar.gz": "archive",
		".gitignore":    "lock",
		"go.sum":        "lock",
		"mystery.zzz":   "file",
		"dockerfile":    "code",
	}
	for name, want := range cases {
		if got := fileIconKind(name); got != want {
			t.Errorf("fileIconKind(%q) = %q, want %q", name, got, want)
		}
	}
}
