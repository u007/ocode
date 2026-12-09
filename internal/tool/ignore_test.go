package tool

import (
	"os"
	"path/filepath"
	"testing"
)

// Lines are trimmed before parsing so CRLF line endings, padded patterns and
// indented comments behave the same as internal/tui/files_search.go's loader:
// a trailing \r or spaces would otherwise become part of the pattern and
// silently stop matching, and an indented "#" would parse as a pattern.
func TestNewIgnoreMatcherTrimsLines(t *testing.T) {
	root := t.TempDir()
	content := "  *.log  \r\n   # indented comment\r\n\tsecret.txt\r\n"
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	ign := NewIgnoreMatcher(root, nil)
	if !ign.IsIgnored("a/b/other.log", false) {
		t.Error("expected *.log to match at any depth despite padding/CRLF")
	}
	if !ign.IsIgnored("secret.txt", false) {
		t.Error("expected secret.txt to match")
	}
	if ign.IsIgnored("main.go", false) {
		t.Error("expected main.go not to be ignored")
	}
}

// The .ignore file (ripgrep's standard) is loaded alongside .gitignore.
func TestNewIgnoreMatcherLoadsIgnoreFile(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".ignore"), []byte("generated/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ign := NewIgnoreMatcher(root, nil)
	if !ign.IsIgnored("generated/out.js", false) {
		t.Error("expected .ignore pattern generated/ to exclude its subtree")
	}
	if ign.IsIgnored("src/main.go", false) {
		t.Error("expected src/main.go not to be ignored")
	}
}

// Without an ignore file nothing is ignored (the server builds this matcher
// per search anchor; a missing file must stay a no-op, not an error).
func TestNewIgnoreMatcherNoFilesIsNoop(t *testing.T) {
	ign := NewIgnoreMatcher(t.TempDir(), nil)
	if ign.IsIgnored("anything.txt", false) {
		t.Error("expected no patterns to ignore anything")
	}
}
