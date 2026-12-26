package server

import "testing"

// TestPeerHiddenPathIsCaseInsensitive pins the case-insensitive hidden-directory
// check: on a case-insensitive filesystem ".GIT/config" and ".Velo/state.json"
// are the same directories as ".git/config" and ".velo/state.json".
func TestPeerHiddenPathIsCaseInsensitive(t *testing.T) {
	for _, rel := range []string{
		".git/config",
		".GIT/config",
		".Git/HEAD",
		"sub/.GIT/config",
		".velo/state.json",
		".Velo/state.json",
		".VELO",
	} {
		if !peerHiddenPath(rel) {
			t.Errorf("peerHiddenPath(%q) = false, want true", rel)
		}
	}
	for _, rel := range []string{"src/main.go", ".github/ci.yml", "gitignore/.git-keep", "docs/git.md"} {
		if peerHiddenPath(rel) {
			t.Errorf("peerHiddenPath(%q) = true, want false", rel)
		}
	}
}
