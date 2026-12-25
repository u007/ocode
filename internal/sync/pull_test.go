package sync

import (
	"context"
	"encoding/json"
	"github.com/u007/ocode/internal/auth"
	"github.com/u007/ocode/internal/config"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestPullBootstrapsEmptyLocalFile(t *testing.T) {
	withTempHome(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]interface{}{"version": 3, "blob": `{"theme":"dark"}`})
	}))
	defer srv.Close()

	if err := SaveToken("tok"); err != nil {
		t.Fatalf("SaveToken: %v", err)
	}

	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	if err := c.Pull(context.Background(), BlobTypeConfig); err != nil {
		t.Fatalf("Pull: %v", err)
	}

	localPath, err := localConfigPathFor(BlobTypeConfig)
	if err != nil {
		t.Fatalf("localConfigPathFor: %v", err)
	}
	data, err := os.ReadFile(localPath)
	if err != nil {
		t.Fatalf("expected local file written by Pull: %v", err)
	}
	var out map[string]string
	json.Unmarshal(data, &out)
	if out["theme"] != "dark" {
		t.Errorf("expected theme=dark, got %v", out)
	}
}

func TestPullAuthProfilesWritesSidecarAndRefreshesCache(t *testing.T) {
	withTempHome(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/ocode/sync/authprofiles" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"version": 1,
			"blob":    `{"work":{"anthropic":{"type":"api_key","key":"sk-work"}}}`,
		})
	}))
	defer srv.Close()

	if err := SaveToken("tok"); err != nil {
		t.Fatalf("SaveToken: %v", err)
	}
	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	if err := c.Pull(context.Background(), BlobTypeAuthProfiles); err != nil {
		t.Fatalf("Pull: %v", err)
	}

	localPath, err := localConfigPathFor(BlobTypeAuthProfiles)
	if err != nil {
		t.Fatalf("localConfigPathFor: %v", err)
	}
	data, err := os.ReadFile(localPath)
	if err != nil {
		t.Fatalf("expected auth.profiles.json written by Pull: %v", err)
	}
	var out map[string]map[string]map[string]string
	json.Unmarshal(data, &out)
	if out["work"]["anthropic"]["key"] != "sk-work" {
		t.Errorf("expected profile key written, got %s", data)
	}

	cred, ok := auth.GetProfileCredential("work", "anthropic")
	if !ok || cred.Key != "sk-work" {
		t.Errorf("expected refreshed profile credential in cache, got ok=%v cred=%+v", ok, cred)
	}
}

func TestPullNoTokenIsNoop(t *testing.T) {
	withTempHome(t)

	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	if err := c.Pull(context.Background(), BlobTypeConfig); err != nil {
		t.Fatalf("Pull without token: %v", err)
	}
	if hit {
		t.Fatal("expected no request when not logged in")
	}
}

func TestPullEmptyBlobIsNoop(t *testing.T) {
	withTempHome(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]interface{}{"version": 0, "blob": ""})
	}))
	defer srv.Close()

	if err := SaveToken("tok"); err != nil {
		t.Fatalf("SaveToken: %v", err)
	}

	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	if err := c.Pull(context.Background(), BlobTypeConfig); err != nil {
		t.Fatalf("Pull with empty blob: %v", err)
	}
}

// TestPullPreservesChangedLocalEdit verifies that a local edit to an existing
// key survives a repeated pull when the server has also changed that key.
// The snapshot must hold the remote blob (not the merged result), otherwise
// the second pull treats the local edit as a remote change and reverts it.
func TestPullPreservesChangedLocalEdit(t *testing.T) {
	withTempHome(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]interface{}{"version": 2, "blob": `{"existing_key":"v3"}`})
	}))
	defer srv.Close()

	if err := SaveToken("tok"); err != nil {
		t.Fatalf("SaveToken: %v", err)
	}

	// Seed the local file and snapshot as if previously synced at v1.
	localPath, err := localConfigPathFor(BlobTypeConfig)
	if err != nil {
		t.Fatalf("localConfigPathFor: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(localPath), 0700); err != nil {
		t.Fatalf("mkdir local dir: %v", err)
	}
	if err := os.WriteFile(localPath, []byte(`{"existing_key":"v1"}`), 0600); err != nil {
		t.Fatalf("write local: %v", err)
	}
	snapPath, err := SnapshotPath(BlobTypeConfig)
	if err != nil {
		t.Fatalf("SnapshotPath: %v", err)
	}
	if err := writeSnapshot(snapPath, json.RawMessage(`{"existing_key":"v1"}`), 1); err != nil {
		t.Fatalf("write snapshot: %v", err)
	}

	// Make a local edit to the existing key (not yet pushed).
	if err := os.WriteFile(localPath, []byte(`{"existing_key":"v2"}`), 0600); err != nil {
		t.Fatalf("write local edit: %v", err)
	}

	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	if err := c.Pull(context.Background(), BlobTypeConfig); err != nil {
		t.Fatalf("first Pull: %v", err)
	}
	if err := c.Pull(context.Background(), BlobTypeConfig); err != nil {
		t.Fatalf("second Pull: %v", err)
	}

	data, err := os.ReadFile(localPath)
	if err != nil {
		t.Fatalf("read local after pulls: %v", err)
	}
	if string(data) != `{"existing_key":"v2"}` {
		t.Errorf("expected local edit v2 to survive repeated pulls, got %s", data)
	}
}

// TestPullPreservesNewLocalKey verifies that a brand-new local key survives a
// repeated pull when the server does not have that key.
func TestPullPreservesNewLocalKey(t *testing.T) {
	withTempHome(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]interface{}{"version": 2, "blob": `{"existing_key":"v3"}`})
	}))
	defer srv.Close()

	if err := SaveToken("tok"); err != nil {
		t.Fatalf("SaveToken: %v", err)
	}

	localPath, err := localConfigPathFor(BlobTypeConfig)
	if err != nil {
		t.Fatalf("localConfigPathFor: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(localPath), 0700); err != nil {
		t.Fatalf("mkdir local dir: %v", err)
	}
	if err := os.WriteFile(localPath, []byte(`{"existing_key":"v1","new_key":"local_val"}`), 0600); err != nil {
		t.Fatalf("write local: %v", err)
	}
	snapPath, err := SnapshotPath(BlobTypeConfig)
	if err != nil {
		t.Fatalf("SnapshotPath: %v", err)
	}
	if err := writeSnapshot(snapPath, json.RawMessage(`{"existing_key":"v1"}`), 1); err != nil {
		t.Fatalf("write snapshot: %v", err)
	}

	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	if err := c.Pull(context.Background(), BlobTypeConfig); err != nil {
		t.Fatalf("first Pull: %v", err)
	}
	if err := c.Pull(context.Background(), BlobTypeConfig); err != nil {
		t.Fatalf("second Pull: %v", err)
	}

	data, err := os.ReadFile(localPath)
	if err != nil {
		t.Fatalf("read local after pulls: %v", err)
	}
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("decode local: %v", err)
	}
	if m["new_key"] != "local_val" {
		t.Errorf("expected new local key to survive repeated pulls, got %v", m)
	}
}

// TestWatcherPushesWithinFixedWindow verifies that steady saves push within
// the fixed debounce window rather than being postponed indefinitely.
func TestWatcherPushesWithinFixedWindow(t *testing.T) {
	withTempHome(t)

	var pushCount int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&pushCount, 1)
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "version": 1})
	}))
	defer srv.Close()

	if err := SaveToken("tok"); err != nil {
		t.Fatalf("SaveToken: %v", err)
	}

	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	stop := StartWatcher(c, WithDebounce(50*time.Millisecond))
	defer stop()

	// Fire many saves in quick succession, then wait longer than the window.
	// With a fixed window, exactly one push should fire after the window closes.
	for i := 0; i < 10; i++ {
		config.OnConfigSaved.Fire()
	}
	time.Sleep(200 * time.Millisecond)

	if got := atomic.LoadInt32(&pushCount); got != 1 {
		t.Errorf("expected exactly one push within the fixed window, got %d", got)
	}
}
