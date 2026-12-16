package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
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
	if _, err := os.Stat(config.StorageConnectorsPath(root)); !os.IsNotExist(err) {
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
	if _, err := os.Stat(config.StorageConnectorsPath(root)); !os.IsNotExist(err) {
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

// hookHubClient runs hook inside RefreshToken. That is the window in which
// another writer can change the connectors file: the handler has read the file
// and has not written it yet.
type hookHubClient struct {
	fakeHubClient
	hook func()
}

func (c *hookHubClient) RefreshToken(ctx context.Context, connectionID string) (string, time.Time, error) {
	if c.hook != nil {
		c.hook()
	}
	return c.fakeHubClient.RefreshToken(ctx, connectionID)
}

// installHookHub makes the hook client the handler's hub client for one test.
func installHookHub(t *testing.T, hook func(), token string, expires time.Time) {
	t.Helper()
	hc := &hookHubClient{hook: hook}
	hc.refreshToken = token
	hc.refreshExp = expires
	old := newHubCloudClient
	newHubCloudClient = func() (hubClient, error) { return hc, nil }
	t.Cleanup(func() { newHubCloudClient = old })
}

// A connection another request saves while RefreshToken is in flight must
// survive the refresh, and the refreshed token must still be written.
func TestKakiitRefreshKeepsConnectionSavedWhileRefreshInFlight(t *testing.T) {
	root := t.TempDir()
	h, _ := newKakiitTestHandler(t, root)
	seedHubConnection(t, root, "dropbox", "conn-dropbox", time.Now().Add(-time.Minute))
	installHookHub(t, func() {
		if err := config.UpdateV2(root, func(f *config.StorageConnectorsFileV2) error {
			f.Central.Connections["google-drive"] = config.ConnectionMeta{
				Provider: "google-drive", ConnectionID: "conn-drive", Status: "active",
			}
			return nil
		}); err != nil {
			t.Errorf("concurrent connector save: %v", err)
		}
	}, "new-access", time.Now().Add(time.Hour))

	access, _, err := h.refreshHubConnection(context.Background(), root, "conn-dropbox")
	if err != nil {
		t.Fatalf("refreshHubConnection: %v", err)
	}
	if access != "new-access" {
		t.Fatalf("access = %q, want new-access", access)
	}
	got, err := config.LoadV2(root)
	if err != nil {
		t.Fatal(err)
	}
	if got.Central.Connections["google-drive"].ConnectionID != "conn-drive" {
		t.Fatalf("google-drive saved during the refresh was lost: %+v", got.Central.Connections)
	}
	if got.Central.Connections["dropbox"].ConnectionID != "conn-dropbox" {
		t.Fatalf("dropbox connection = %+v, want conn-dropbox", got.Central.Connections["dropbox"])
	}
	if kakiitReadAccess(t, root, "dropbox") != "new-access" {
		t.Fatal("refreshed dropbox token was not written")
	}
}

// A connection removed while RefreshToken is in flight must not be resurrected
// by the refresh's write.
func TestKakiitRefreshDoesNotResurrectConnectionRemovedWhileRefreshInFlight(t *testing.T) {
	root := t.TempDir()
	h, _ := newKakiitTestHandler(t, root)
	seedHubConnection(t, root, "dropbox", "conn-dropbox", time.Now().Add(-time.Minute))
	installHookHub(t, func() {
		if err := config.UpdateV2(root, func(f *config.StorageConnectorsFileV2) error {
			delete(f.Central.Connections, "dropbox")
			return nil
		}); err != nil {
			t.Errorf("concurrent connector removal: %v", err)
		}
	}, "new-access", time.Now().Add(time.Hour))

	if _, _, err := h.refreshHubConnection(context.Background(), root, "conn-dropbox"); err != nil {
		t.Fatalf("refreshHubConnection: %v", err)
	}
	got, err := config.LoadV2(root)
	if err != nil {
		t.Fatal(err)
	}
	if meta, ok := got.Central.Connections["dropbox"]; ok {
		t.Fatalf("dropbox removed while the refresh was in flight was resurrected: %+v", meta)
	}
}

// A connection replaced with a new ConnectionID while RefreshToken is in flight
// must not be overwritten by the refresh, which matches on the old ID.
func TestKakiitRefreshDoesNotOverwriteReplacedConnection(t *testing.T) {
	root := t.TempDir()
	h, _ := newKakiitTestHandler(t, root)
	seedHubConnection(t, root, "dropbox", "conn-dropbox", time.Now().Add(-time.Minute))
	installHookHub(t, func() {
		if err := config.UpdateV2(root, func(f *config.StorageConnectorsFileV2) error {
			f.Central.Connections["dropbox"] = config.ConnectionMeta{
				Provider: "dropbox", ConnectionID: "conn-dropbox-2", Status: "active",
			}
			return nil
		}); err != nil {
			t.Errorf("concurrent connector replace: %v", err)
		}
	}, "new-access", time.Now().Add(time.Hour))

	if _, _, err := h.refreshHubConnection(context.Background(), root, "conn-dropbox"); err != nil {
		t.Fatalf("refreshHubConnection: %v", err)
	}
	got, err := config.LoadV2(root)
	if err != nil {
		t.Fatal(err)
	}
	if id := got.Central.Connections["dropbox"].ConnectionID; id != "conn-dropbox-2" {
		t.Fatalf("dropbox ConnectionID = %q, want the replacement conn-dropbox-2", id)
	}
}
