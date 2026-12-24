package server

import (
	"path/filepath"
	"testing"
)

// browsePartitionForProject must pool ONLY an exact allowedProjectRoots
// match. A forged path, a traversal, or an unknown project degrades to ""
// (per-surface), never to another project's pool.
func TestBrowsePartitionForProjectValidates(t *testing.T) {
	root := t.TempDir()
	s := &Server{handler: &Handler{workDir: root}}

	if got, want := s.browsePartitionForProject(root), "local:"+filepath.Clean(root); got != want {
		t.Fatalf("valid root: got %q want %q", got, want)
	}
	// Trailing-slash and ./ spellings of the same root still pool.
	if got := s.browsePartitionForProject(root + "/"); got == "" {
		t.Fatal("trailing slash spelling must pool")
	}
	if got := s.browsePartitionForProject(filepath.Join(root, ".", "sub", "..")); got == "" {
		t.Fatal("dot-segment spelling of the root must pool")
	}
	for _, forged := range []string{
		"",
		"/etc",
		root + "/subdir",
		root + "/../" + "sibling",
		"~root-not-home",
		"/tmp/project-a",
	} {
		if got := s.browsePartitionForProject(forged); got != "" {
			t.Errorf("forged %q pooled as %q, want per-surface", forged, got)
		}
	}
}
