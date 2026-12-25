package sync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/u007/ocode/internal/auth"
	"github.com/u007/ocode/internal/config"
)

func TestWatcherDebouncesRapidSaves(t *testing.T) {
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
	stop := StartWatcher(c, WithDebounce(20*time.Millisecond))
	defer stop()

	for i := 0; i < 5; i++ {
		config.OnConfigSaved.Fire()
		time.Sleep(time.Millisecond)
	}

	time.Sleep(60 * time.Millisecond)
	if got := atomic.LoadInt32(&pushCount); got != 1 {
		t.Errorf("expected exactly one debounced push for 5 rapid saves, got %d", got)
	}
	_ = context.Background()
}

func TestWatcherCredentialSavePushesAuthAndAuthProfiles(t *testing.T) {
	withTempHome(t)

	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "version": 1})
	}))
	defer srv.Close()

	if err := SaveToken("tok"); err != nil {
		t.Fatalf("SaveToken: %v", err)
	}

	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	stop := StartWatcher(c, WithDebounce(20*time.Millisecond))
	defer stop()

	auth.OnCredentialsSaved.Fire()
	time.Sleep(80 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	got := map[string]int{}
	for _, p := range paths {
		got[p]++
	}
	if got["/api/ocode/sync/authsecrets"] != 1 || got["/api/ocode/sync/authprofiles"] != 1 {
		t.Errorf("expected one push each for auth and auth profiles, got %v", paths)
	}
}
