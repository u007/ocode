package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBrowseEmptyFolderEncodesEmptyList pins the RAW JSON, not a decoded Go
// value: a nil slice decodes back into an empty one, so only the bytes show a
// null that would crash the web folder picker.
func TestBrowseEmptyFolderEncodesEmptyList(t *testing.T) {
	h := NewHandler()
	empty := t.TempDir()
	rec := httptest.NewRecorder()
	h.HandleBrowseDirectory(rec, httptest.NewRequest(http.MethodGet, "/api/browse?path="+empty, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"directories":[]`) {
		t.Fatalf("body %s, want \"directories\":[] in the raw JSON", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"directories":null`) {
		t.Fatalf("body %s encodes directories as null", rec.Body.String())
	}
}

// TestBrowseEmptyFolderWithFileOnlyEncodesEmptyList: a folder holding only
// files and a hidden directory has no browsable subfolders, so the list is [].
func TestBrowseEmptyFolderWithFileOnlyEncodesEmptyList(t *testing.T) {
	h := NewHandler()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".hidden"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.HandleBrowseDirectory(rec, httptest.NewRequest(http.MethodGet, "/api/browse?path="+dir, nil))
	if !strings.Contains(rec.Body.String(), `"directories":[]`) {
		t.Fatalf("body %s, want \"directories\":[]", rec.Body.String())
	}
}

// TestBrowseRootListingEncodesEmptyList: the no-path listing never encodes
// directories as null, whatever the platform returns.
func TestBrowseRootListingEncodesEmptyList(t *testing.T) {
	h := NewHandler()
	rec := httptest.NewRecorder()
	h.HandleBrowseDirectory(rec, httptest.NewRequest(http.MethodGet, "/api/browse", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d (%s)", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"directories":null`) {
		t.Fatalf("root listing encodes directories as null: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"directories":[`) {
		t.Fatalf("root listing has no directories array: %s", rec.Body.String())
	}
}
