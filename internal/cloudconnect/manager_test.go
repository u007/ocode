package cloudconnect

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
)

func TestManagerRegisterAndList(t *testing.T) {
	m := NewManager(t.TempDir(), t.TempDir(), "")
	err := m.Register(Config{ID: "g1", Provider: "google-drive"}, SecretBundle{AccessKey: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.List()) != 1 {
		t.Fatalf("expected 1, got %d", len(m.List()))
	}
	c, ok := m.Get("g1")
	if !ok || c.Provider() != "google-drive" {
		t.Fatal("get failed")
	}
}

func TestManagerBrowse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"files":[{"id":"f1","name":"a.txt","mimeType":"text/plain","size":"10","modifiedTime":"2026-01-01T00:00:00Z"}]}`))
	}))
	defer srv.Close()
	old := driveAPIBase
	driveAPIBase = srv.URL
	defer func() { driveAPIBase = old }()

	m := NewManager(t.TempDir(), t.TempDir(), "")
	_ = m.Register(Config{ID: "g1", Provider: "google-drive"}, SecretBundle{AccessKey: "tok"})
	entries, err := m.Browse(context.Background(), "g1", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name != "a.txt" {
		t.Fatalf("bad: %+v", entries)
	}
	// unknown connector
	_, err = m.Browse(context.Background(), "nope", "")
	if err == nil {
		t.Fatal("expected error")
	}
	_ = strings.HasPrefix
}

func TestManagerRemove(t *testing.T) {
	m := NewManager(t.TempDir(), t.TempDir(), "")
	_ = m.Register(Config{ID: "g1", Provider: "google-drive"}, SecretBundle{AccessKey: "tok"})
	if err := m.Remove("g1"); err != nil {
		t.Fatal(err)
	}
	if len(m.List()) != 0 {
		t.Fatal("expected empty")
	}
}

func TestManagerUnsupportedProvider(t *testing.T) {
	m := NewManager(t.TempDir(), t.TempDir(), "")
	err := m.Register(Config{ID: "x", Provider: "box"}, SecretBundle{})
	if err == nil {
		t.Fatal("expected error for unsupported provider")
	}
}

func TestRegisterTransientDoesNotWriteV1Metadata(t *testing.T) {
	root := t.TempDir()
	m := NewManager(filepath.Join(root, "data"), root, "")
	if err := m.RegisterTransient(Config{ID: "hub-cid", Provider: "dropbox"}, SecretBundle{
		AccessToken: "access-only",
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Get("hub-cid"); !ok {
		t.Fatal("transient connector not registered")
	}
	if _, err := os.Stat(config.StorageConnectorsPath(root)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("transient registration wrote v1 metadata: %v", err)
	}
}

// snapshotFiles maps every regular file under dir to its bytes.
func snapshotFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[p] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRemoveTransientLeavesProjectFilesByteIdentical(t *testing.T) {
	root := t.TempDir()
	dataDir := t.TempDir()
	v2 := &config.StorageConnectorsFileV2{
		Version: "v2",
		Central: config.CentralConnector{
			ConnectorID: "kakiit",
			Mode:        "hub",
			Connections: map[string]config.ConnectionMeta{
				"dropbox":      {Provider: "dropbox", ConnectionID: "cid-dropbox", Status: "active"},
				"google-drive": {Provider: "google-drive", ConnectionID: "cid-drive", Status: "active"},
			},
		},
	}
	if err := config.SaveV2(root, v2); err != nil {
		t.Fatal(err)
	}
	m := NewManager(dataDir, root, "")
	if err := m.RegisterTransient(Config{ID: "cid-dropbox", Provider: "dropbox"}, SecretBundle{AccessToken: "tok-dropbox"}); err != nil {
		t.Fatal(err)
	}
	if err := m.RegisterTransient(Config{ID: "cid-drive", Provider: "google-drive"}, SecretBundle{AccessToken: "tok-drive"}); err != nil {
		t.Fatal(err)
	}
	before := snapshotFiles(t, root)
	beforeData := snapshotFiles(t, dataDir)

	m.RemoveTransient("cid-dropbox")

	if _, ok := m.Get("cid-dropbox"); ok {
		t.Fatal("RemoveTransient left the connector in memory")
	}
	if _, ok := m.Get("cid-drive"); !ok {
		t.Fatal("RemoveTransient removed the other connector")
	}
	if got := len(m.List()); got != 1 {
		t.Fatalf("List() has %d connectors, want 1", got)
	}
	after := snapshotFiles(t, root)
	if len(after) != len(before) {
		t.Fatalf("project file set changed: before %d files, after %d", len(before), len(after))
	}
	for p, content := range before {
		if after[p] != content {
			t.Fatalf("project file %s changed by RemoveTransient", p)
		}
	}
	afterData := snapshotFiles(t, dataDir)
	if len(afterData) != len(beforeData) {
		t.Fatalf("data dir file set changed: before %d files, after %d", len(beforeData), len(afterData))
	}
	for p, content := range beforeData {
		if afterData[p] != content {
			t.Fatalf("data dir file %s changed by RemoveTransient", p)
		}
	}
}
