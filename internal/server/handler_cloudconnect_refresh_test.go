package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/cloudconnect"
	"github.com/u007/ocode/internal/cloudhub"
	"github.com/u007/ocode/internal/config"
)

// seedHubConnection writes a v2 project file holding one kakiit connection and
// its sealed access token. The hub is never called: tests stub newHubCloudClient.
func seedHubConnection(t *testing.T, root, provider, connectionID string, expires time.Time) {
	t.Helper()
	f := &config.StorageConnectorsFileV2{
		Version: "v2",
		Central: config.CentralConnector{
			ConnectorID: "kakiit",
			Mode:        "hub",
			Connections: map[string]config.ConnectionMeta{
				provider: {
					Provider:     provider,
					ConnectionID: connectionID,
					ExpiresAt:    expires.UTC().Format(time.RFC3339),
					Status:       "active",
				},
			},
		},
	}
	if err := sealHubCredentials(f, map[string]cloudconnect.Credentials{
		provider: {AccessToken: "old-access", ExpiresAt: expires},
	}, kakiitTestKey); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveV2(root, f); err != nil {
		t.Fatal(err)
	}
}

// blockingHubClient answers RefreshToken only when its context ends, so a test
// can prove the refresh is bounded by a deadline rather than the hub.
type blockingHubClient struct{ fakeHubClient }

func (b *blockingHubClient) RefreshToken(ctx context.Context, _ string) (string, time.Time, error) {
	<-ctx.Done()
	return "", time.Time{}, ctx.Err()
}

func TestKakiitConnectionsNotLoggedInAnswers409AndWritesNothing(t *testing.T) {
	root := t.TempDir()
	h, _ := newKakiitTestHandler(t, root)
	newHubCloudClient = func() (hubClient, error) { return nil, cloudhub.ErrNoSyncToken }

	r := httptest.NewRequest(http.MethodGet, "/api/cloud/connections?project="+url.QueryEscape(root), nil)
	w := httptest.NewRecorder()
	h.handleKakiitConnections(w, r)

	if w.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409 (never 401/403, which sign the user out): %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "not logged in to kakiit") {
		t.Fatalf("body = %q, want the not-logged-in message", w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, ".ocode", "storage-connectors.json")); !os.IsNotExist(err) {
		t.Fatalf("settings file written on a not-logged-in answer: stat err = %v", err)
	}
}

func TestKakiitConnectionsEmptyHubWritesNoFile(t *testing.T) {
	root := t.TempDir()
	h, fake := newKakiitTestHandler(t, root)
	fake.conns = nil

	r := httptest.NewRequest(http.MethodGet, "/api/cloud/connections?project="+url.QueryEscape(root), nil)
	w := httptest.NewRecorder()
	h.handleKakiitConnections(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, ".ocode", "storage-connectors.json")); !os.IsNotExist(err) {
		t.Fatalf("empty hub listing created the settings file: stat err = %v", err)
	}
}

func TestCloudRouteRefreshesExpiredHubConnection(t *testing.T) {
	root := t.TempDir()
	h, fake := newKakiitTestHandler(t, root)
	seedHubConnection(t, root, "dropbox", "cid-exp", time.Now().Add(-time.Minute))
	fake.refreshToken = "fresh-access"
	fresh := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	fake.refreshExp = fresh

	if err := h.ensureHubConnection(context.Background(), root, "cid-exp"); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if fake.refreshCalls != 1 {
		t.Fatalf("refresh calls = %d, want 1", fake.refreshCalls)
	}
	if _, ok := h.cloudManager(root).Get("cid-exp"); !ok {
		t.Fatal("refreshed connection was not registered for the file route")
	}
	f, err := config.LoadV2(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Central.Connections["dropbox"].ExpiresAt; got != fresh.Format(time.RFC3339) {
		t.Fatalf("persisted expiry = %q, want %q", got, fresh.Format(time.RFC3339))
	}
}

func TestCloudRouteSkipsRefreshWhenRegisteredAndFresh(t *testing.T) {
	root := t.TempDir()
	h, fake := newKakiitTestHandler(t, root)
	seedHubConnection(t, root, "dropbox", "cid-ok", time.Now().Add(time.Hour))
	h.registerHubToken(root, "dropbox", "cid-ok", "live", time.Now().Add(time.Hour))

	if err := h.ensureHubConnection(context.Background(), root, "cid-ok"); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if fake.refreshCalls != 0 {
		t.Fatalf("refresh calls = %d, want 0 for a registered, unexpired connection", fake.refreshCalls)
	}
}

func TestCloudRouteLeavesUnknownConnectionAlone(t *testing.T) {
	root := t.TempDir()
	h, fake := newKakiitTestHandler(t, root)
	seedHubConnection(t, root, "dropbox", "cid-known", time.Now().Add(-time.Minute))

	// A local connector id (or a stale one) is not in the project's hub settings.
	if err := h.ensureHubConnection(context.Background(), root, "gdrive-main"); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if fake.refreshCalls != 0 {
		t.Fatalf("refresh calls = %d, want 0 for a connector the project does not hold", fake.refreshCalls)
	}
}

func TestCloudRouteNotLoggedInAnswers409WithoutHub(t *testing.T) {
	root := t.TempDir()
	h, fake := newKakiitTestHandler(t, root)
	seedHubConnection(t, root, "dropbox", "cid-nl", time.Now().Add(-time.Minute))
	newHubCloudClient = func() (hubClient, error) { return nil, cloudhub.ErrNoSyncToken }

	r := httptest.NewRequest(http.MethodGet,
		"/api/cloud/read?id=cid-nl&path=a.txt&project="+url.QueryEscape(root), nil)
	w := httptest.NewRecorder()
	h.handleCloudConnectRead(w, r)

	if w.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "not logged in to kakiit") {
		t.Fatalf("body = %q, want the not-logged-in message", w.Body.String())
	}
	if fake.refreshCalls != 0 {
		t.Fatalf("refresh calls = %d, want 0 when no sync token exists", fake.refreshCalls)
	}
}

func TestCloudRouteRefreshIsBoundedByDeadline(t *testing.T) {
	old := hubRouteRefreshTimeout
	hubRouteRefreshTimeout = 50 * time.Millisecond
	t.Cleanup(func() { hubRouteRefreshTimeout = old })

	root := t.TempDir()
	h, _ := newKakiitTestHandler(t, root)
	seedHubConnection(t, root, "dropbox", "cid-slow", time.Now().Add(-time.Minute))
	newHubCloudClient = func() (hubClient, error) { return &blockingHubClient{}, nil }

	start := time.Now()
	err := h.ensureHubConnection(context.Background(), root, "cid-slow")
	if err == nil {
		t.Fatal("ensure returned nil for a refresh that never answers")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("refresh took %v, want it bounded by the route deadline", elapsed)
	}
}
