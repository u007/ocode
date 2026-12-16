package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/cloudconnect"
	"github.com/u007/ocode/internal/cloudhub"
	"github.com/u007/ocode/internal/cloudkeystore"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/encryption"
)

// hubClient is the narrow surface the kakiit handlers need. *cloudhub.Client
// satisfies it; tests inject a fake through newHubCloudClient.
type hubClient interface {
	RegisterCallback(ctx context.Context, installID, callbackURL string) error
	StartOAuth(ctx context.Context, provider, connectorID, installID, clientState, challenge string) (string, error)
	Redeem(ctx context.Context, code, verifier, clientState string) (cloudhub.TokenBundle, error)
	ListConnections(ctx context.Context) ([]cloudhub.ConnectionMeta, error)
	Disconnect(ctx context.Context, connectionID string) error
	RefreshToken(ctx context.Context, connectionID string) (string, time.Time, error)
}

var (
	newHubCloudClient = func() (hubClient, error) { return cloudhub.NewFromSync() }
	resolveHubKey     = cloudkeystore.Resolve
)

// hubOAuthFlow binds the opaque client_state to the project/host that opened
// the flow and to the PKCE verifier for the redeem hop. The verifier is created
// here (not sent at start) so the challenge forwarded to kakiit always matches
// the verifier used at /oauth/redeem.
type hubOAuthFlow struct {
	provider  string
	project   string
	host      string
	verifier  string
	createdAt time.Time
}

const hubFlowTTL = 5 * time.Minute

var (
	hubFlowsMu sync.Mutex
	hubFlows   = map[string]hubOAuthFlow{}
)

func storeHubFlow(state string, flow hubOAuthFlow) {
	hubFlowsMu.Lock()
	defer hubFlowsMu.Unlock()
	now := time.Now()
	for k, f := range hubFlows {
		if now.Sub(f.createdAt) > hubFlowTTL {
			delete(hubFlows, k)
		}
	}
	hubFlows[state] = flow
}

func lookupHubFlow(state string) (hubOAuthFlow, bool) {
	hubFlowsMu.Lock()
	defer hubFlowsMu.Unlock()
	f, ok := hubFlows[state]
	if !ok {
		return hubOAuthFlow{}, false
	}
	if time.Since(f.createdAt) > hubFlowTTL {
		delete(hubFlows, state)
		return hubOAuthFlow{}, false
	}
	return f, true
}

func consumeHubFlow(state string) (hubOAuthFlow, bool) {
	hubFlowsMu.Lock()
	defer hubFlowsMu.Unlock()
	f, ok := hubFlows[state]
	delete(hubFlows, state)
	if !ok || time.Since(f.createdAt) > hubFlowTTL {
		return hubOAuthFlow{}, false
	}
	return f, true
}

// kakiitProject validates the project param against this server's allowed
// roots. host is only a binding value for remote projects — the owning host's
// server receives the request directly, so this server never dials it here.
func (h *Handler) kakiitProject(w http.ResponseWriter, r *http.Request) (root, host string, ok bool) {
	project := r.URL.Query().Get("project")
	host = r.URL.Query().Get("host")
	if project == "" {
		http.Error(w, "project required", http.StatusBadRequest)
		return "", "", false
	}
	for _, allowed := range h.allowedProjectRoots() {
		if allowed == project {
			return allowed, host, true
		}
	}
	http.Error(w, "project not allowed", http.StatusBadRequest)
	return "", "", false
}

// clientStateBinding checks the web UI's client_state shape:
// encodeURIComponent(project) + "." + encodeURIComponent(host) + "." + nonce.
// It is a binding check, not a trust decision: the in-memory flow lookup is
// authoritative. Rejecting a state that names a different project or host
// stops a callback captured on one project being replayed on another.
func clientStateBinding(state, project, host string) bool {
	parts := strings.Split(state, ".")
	if len(parts) < 3 {
		return false
	}
	stateProject, err := url.QueryUnescape(strings.Join(parts[:len(parts)-2], "."))
	if err != nil || stateProject != project {
		return false
	}
	stateHost, err := url.QueryUnescape(parts[len(parts)-2])
	return err == nil && stateHost == host
}

// loadHubV2File migrates a v1 file exactly once before any hub write. Without
// this guard LoadV2 would decode v1 metadata as an empty v2 file and SaveV2
// would destroy root_path/settings/max_cache_bytes.
func loadHubV2File(root string) (*config.StorageConnectorsFileV2, error) {
	f, err := config.LoadV2(root)
	if errors.Is(err, config.ErrV2MigrationRequired) {
		if migrateErr := cloudconnect.MigrateV1ToV2(root); migrateErr != nil {
			return nil, fmt.Errorf("migrate v1 connectors: %w", migrateErr)
		}
		f, err = config.LoadV2(root)
	}
	return f, err
}

// updateHubV2 is the one read-modify-write of a project's v2 connectors file for
// the kakiit handlers. It runs config.UpdateV2, which reads the live file under
// the connectors lock, and hands mutate that file with its decrypted credentials.
// The credentials are sealed again after mutate returns.
//
// mutate runs under the lock, so every hub call and resolveHubKey must finish
// before this is called. mutate applies only the caller's own change to the
// fresh file. As loadHubV2File does, a v1 file is migrated once and the update
// retried once.
//
// Errors come back as *hubHTTPError (500) with the wording each handler always
// used: "load connector settings: " for a read or migration failure, the raw
// message for a credentials failure, and "save connector settings: " for a write
// failure.
func updateHubV2(root string, key []byte, mutate func(f *config.StorageConnectorsFileV2, creds map[string]cloudconnect.Credentials) error) error {
	// stage records how far the attempt got, so a failure gets the right wording.
	stage := "load"
	attempt := func() error {
		stage = "load"
		return config.UpdateV2(root, func(f *config.StorageConnectorsFileV2) error {
			stage = "mutate"
			creds, err := hubCredentials(f, key)
			if err != nil {
				return err
			}
			if err := mutate(f, creds); err != nil {
				return err
			}
			if err := sealHubCredentials(f, creds, key); err != nil {
				return err
			}
			stage = "save"
			return nil
		})
	}
	err := attempt()
	if errors.Is(err, config.ErrV2MigrationRequired) {
		if migrateErr := cloudconnect.MigrateV1ToV2(root); migrateErr != nil {
			return &hubHTTPError{status: http.StatusInternalServerError, message: "load connector settings: migrate v1 connectors: " + migrateErr.Error(), err: migrateErr}
		}
		err = attempt()
	}
	switch {
	case err == nil:
		return nil
	case stage == "mutate":
		return &hubHTTPError{status: http.StatusInternalServerError, message: err.Error(), err: err}
	case stage == "save":
		return &hubHTTPError{status: http.StatusInternalServerError, message: "save connector settings: " + err.Error(), err: err}
	default:
		return &hubHTTPError{status: http.StatusInternalServerError, message: "load connector settings: " + err.Error(), err: err}
	}
}

func hubCredentials(f *config.StorageConnectorsFileV2, key []byte) (map[string]cloudconnect.Credentials, error) {
	creds := map[string]cloudconnect.Credentials{}
	if f.CredentialsEnvelope == "" {
		return creds, nil
	}
	plain, err := encryption.OpenWithKey(f.CredentialsEnvelope, key)
	if err != nil {
		return nil, fmt.Errorf("open credentials envelope: %w", err)
	}
	if err := json.Unmarshal(plain, &creds); err != nil {
		return nil, fmt.Errorf("decode credentials: %w", err)
	}
	return creds, nil
}

// registerHubToken makes a cached hub access token available to browse/read.
// It is in-memory only: the v2 file remains the authoritative copy.
func (h *Handler) registerHubToken(root, provider, connectionID, access string, expires time.Time) {
	mgr := h.cloudManager(root)
	if mgr == nil || access == "" {
		return
	}
	if err := mgr.RegisterTransient(
		cloudconnect.Config{ID: connectionID, Provider: provider},
		cloudconnect.SecretBundle{AccessToken: access, AccessTokenExpiresAt: expires},
	); err != nil {
		log.Printf("cloud connectors: register transient hub token for %s: %v", provider, err)
	}
}

// sealHubCredentials writes the credentials back with NO refresh token: hub
// mode keeps only the short-lived access token locally. An empty map clears
// the envelope entirely (used when a central connection is revoked).
func sealHubCredentials(f *config.StorageConnectorsFileV2, creds map[string]cloudconnect.Credentials, key []byte) error {
	if len(creds) == 0 {
		f.CredentialsEnvelope = ""
		return nil
	}
	plain, err := json.Marshal(creds)
	if err != nil {
		return fmt.Errorf("encode credentials: %w", err)
	}
	env, err := encryption.SealWithKey(plain, key)
	if err != nil {
		return fmt.Errorf("seal credentials: %w", err)
	}
	f.CredentialsEnvelope = env
	return nil
}

// handleKakiitCallbackRegister registers this install's loopback callback.
// PUT /api/cloud/oauth/kakiit/callback/register?project=...
func (h *Handler) handleKakiitCallbackRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if _, _, ok := h.kakiitProject(w, r); !ok {
		return
	}
	var in struct {
		InstallID   string `json:"install_id"`
		CallbackURL string `json:"callback_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if in.InstallID == "" || in.CallbackURL == "" {
		http.Error(w, "install_id and callback_url required", http.StatusBadRequest)
		return
	}
	client, err := newHubCloudClient()
	if err != nil {
		http.Error(w, "hub unavailable: "+err.Error(), http.StatusBadGateway)
		return
	}
	if err := client.RegisterCallback(r.Context(), in.InstallID, in.CallbackURL); err != nil {
		http.Error(w, "hub callback registration failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleKakiitStart starts the hub->provider OAuth hop.
// POST /api/cloud/oauth/kakiit/start?project=...&host=...
func (h *Handler) handleKakiitStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	root, host, ok := h.kakiitProject(w, r)
	if !ok {
		return
	}
	var in struct {
		Provider      string `json:"provider"`
		ConnectorID   string `json:"connector_id"`
		InstallID     string `json:"install_id"`
		ClientState   string `json:"client_state"`
		CodeChallenge string `json:"code_challenge"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if in.Provider == "" || in.ConnectorID == "" || in.InstallID == "" || in.ClientState == "" || in.CodeChallenge == "" {
		http.Error(w, "provider, connector_id, install_id, client_state and code_challenge required", http.StatusBadRequest)
		return
	}
	if !clientStateBinding(in.ClientState, root, host) {
		http.Error(w, "client_state does not bind this project and host", http.StatusBadRequest)
		return
	}
	client, err := newHubCloudClient()
	if err != nil {
		http.Error(w, "hub unavailable: "+err.Error(), http.StatusBadGateway)
		return
	}
	// The web never sends its PKCE verifier, so generate the verifier/challenge
	// pair here; only the matching challenge goes to kakiit for the redeem hop.
	verifier := randomVerifier()
	authURL, err := client.StartOAuth(r.Context(), in.Provider, in.ConnectorID, in.InstallID, in.ClientState, challengeFor(verifier))
	if err != nil {
		http.Error(w, "hub oauth start failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	storeHubFlow(in.ClientState, hubOAuthFlow{
		provider: in.Provider, project: root, host: host, verifier: verifier, createdAt: time.Now(),
	})
	writeJSON(w, http.StatusOK, map[string]string{"auth_url": authURL, "client_state": in.ClientState})
}

const kakiitClosePopupHTML = `<!doctype html><html><head><meta charset="utf-8"><title>Connected</title></head>` +
	`<body><p>Cloud connection established. You can close this window.</p>` +
	`<script>window.close();</script></body></html>`

// handleKakiitReturn is the fixed callback kakiit redirects the popup to. The
// one-time code is redeemed here, the v2 file is written, and the popup closes.
// GET carries code/client_state in the query (browser redirect); POST accepts
// the pinned JSON body for callers that redeem explicitly.
// /api/cloud/oauth/kakiit/return?project=...&host=...
func (h *Handler) handleKakiitReturn(w http.ResponseWriter, r *http.Request) {
	var code, state string
	switch r.Method {
	case http.MethodGet:
		code = r.URL.Query().Get("code")
		state = r.URL.Query().Get("client_state")
	case http.MethodPost:
		var in struct {
			Code         string `json:"code"`
			CodeVerifier string `json:"code_verifier"`
			ClientState  string `json:"client_state"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		code, state = in.Code, in.ClientState
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	root, host, ok := h.kakiitProject(w, r)
	if !ok {
		return
	}
	if code == "" || state == "" {
		http.Error(w, "code and client_state required", http.StatusBadRequest)
		return
	}
	// Verify the binding BEFORE consuming the flow or writing any file, so a
	// mismatched callback leaves the real project's state untouched.
	if !clientStateBinding(state, root, host) {
		http.Error(w, "client_state does not bind this project and host", http.StatusBadRequest)
		return
	}
	flow, ok := consumeHubFlow(state)
	if !ok || flow.project != root || flow.host != host {
		http.Error(w, "unknown or expired client_state", http.StatusBadRequest)
		return
	}
	client, err := newHubCloudClient()
	if err != nil {
		http.Error(w, "hub unavailable: "+err.Error(), http.StatusBadGateway)
		return
	}
	bundle, err := client.Redeem(r.Context(), code, flow.verifier, state)
	if err != nil {
		http.Error(w, "hub code redeem failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	key, _, err := resolveHubKey()
	if err != nil {
		http.Error(w, "resolve connector key: "+err.Error(), http.StatusInternalServerError)
		return
	}
	err = updateHubV2(root, key, func(f *config.StorageConnectorsFileV2, creds map[string]cloudconnect.Credentials) error {
		// Hub mode: access token + expiry ONLY — no refresh token, no client secret.
		creds[flow.provider] = cloudconnect.Credentials{AccessToken: bundle.AccessToken, ExpiresAt: bundle.ExpiresAt}
		f.Central.ConnectorID = "kakiit"
		f.Central.Mode = "hub"
		f.Central.Connections[flow.provider] = config.ConnectionMeta{
			Provider:     flow.provider,
			ConnectionID: bundle.ConnectionID,
			ExpiresAt:    bundle.ExpiresAt.UTC().Format(time.RFC3339),
			Status:       "active",
		}
		return nil
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// Register the cached access token with this root's manager so browse/read
	// work immediately. It carries no refresh token; expiry forces /refresh.
	if mgr := h.cloudManager(root); mgr != nil {
		if err := mgr.RegisterTransient(
			cloudconnect.Config{ID: bundle.ConnectionID, Provider: flow.provider},
			cloudconnect.SecretBundle{
				AccessToken:          bundle.AccessToken,
				AccessTokenExpiresAt: bundle.ExpiresAt,
			},
		); err != nil {
			log.Printf("cloud connectors: register transient hub token for %s: %v", flow.provider, err)
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(kakiitClosePopupHTML))
}

type hubConnectionView struct {
	Provider     string `json:"provider"`
	ConnectionID string `json:"connection_id"`
	RootPath     string `json:"root_path"`
	ExpiresAt    string `json:"expires_at"`
}

// handleKakiitConnections lists central connections for a project.
// GET /api/cloud/connections?project=...
func (h *Handler) handleKakiitConnections(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	root, _, ok := h.kakiitProject(w, r)
	if !ok {
		return
	}
	f, err := loadHubV2File(root)
	if err != nil {
		http.Error(w, "load connector settings: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if len(f.Central.Connections) > 0 {
		key, _, err := resolveHubKey()
		if err != nil {
			http.Error(w, "resolve connector key: "+err.Error(), http.StatusInternalServerError)
			return
		}
		creds, err := hubCredentials(f, key)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		views := make([]hubConnectionView, 0, len(f.Central.Connections))
		for _, meta := range f.Central.Connections {
			if c := creds[meta.Provider]; c.AccessToken != "" && time.Now().Before(c.ExpiresAt) {
				h.registerHubToken(root, meta.Provider, meta.ConnectionID, c.AccessToken, c.ExpiresAt)
			}
			views = append(views, hubConnectionView{meta.Provider, meta.ConnectionID, meta.RootPath, meta.ExpiresAt})
		}
		writeJSON(w, http.StatusOK, views)
		return
	}

	// First use in this project: discover the central connection and fetch a
	// valid token from the hub. A refresh failure is explicit — never fall back
	// to a stale local token when the hub is unreachable.
	client, err := newHubCloudClient()
	if err != nil {
		writeHubError(w, hubUnavailable(err))
		return
	}
	conns, err := client.ListConnections(r.Context())
	if err != nil {
		http.Error(w, "hub connections list failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	key, _, err := resolveHubKey()
	if err != nil {
		http.Error(w, "resolve connector key: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if _, err := hubCredentials(f, key); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// Every hub call happens here, before the connectors lock is taken.
	type fetchedConnection struct {
		meta    config.ConnectionMeta
		access  string
		expires time.Time
	}
	fetched := make([]fetchedConnection, 0, len(conns))
	views := make([]hubConnectionView, 0, len(conns))
	for _, c := range conns {
		access, expires, err := client.RefreshToken(r.Context(), c.ConnectionID)
		if err != nil {
			http.Error(w, fmt.Sprintf("hub token refresh for %s failed: %v", c.Provider, err), http.StatusBadGateway)
			return
		}
		meta := config.ConnectionMeta{
			Provider:     c.Provider,
			ConnectionID: c.ConnectionID,
			RootPath:     c.RootPath,
			ExpiresAt:    expires.UTC().Format(time.RFC3339),
			Status:       "active",
		}
		fetched = append(fetched, fetchedConnection{meta: meta, access: access, expires: expires})
		h.registerHubToken(root, c.Provider, c.ConnectionID, access, expires)
		views = append(views, hubConnectionView{c.Provider, c.ConnectionID, c.RootPath, meta.ExpiresAt})
	}
	// An empty hub listing has nothing to record: do not create the settings file.
	if len(fetched) == 0 {
		writeJSON(w, http.StatusOK, views)
		return
	}
	err = updateHubV2(root, key, func(f *config.StorageConnectorsFileV2, creds map[string]cloudconnect.Credentials) error {
		for _, d := range fetched {
			// Another request may have added this provider since the first load.
			// Keep its entry rather than overwrite it with this one.
			if _, exists := f.Central.Connections[d.meta.Provider]; exists {
				continue
			}
			creds[d.meta.Provider] = cloudconnect.Credentials{AccessToken: d.access, ExpiresAt: d.expires}
			f.Central.Connections[d.meta.Provider] = d.meta
		}
		f.Central.ConnectorID = "kakiit"
		f.Central.Mode = "hub"
		return nil
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, views)
}

// hubRouteRefreshTimeout bounds the hub call a cloud file route makes to
// refresh an expired connection. A var so a test can shorten it.
var hubRouteRefreshTimeout = 15 * time.Second

// hubHTTPError is a kakiit failure with the status and message its HTTP caller
// should answer with. The refresh endpoint and the cloud file routes share it,
// so the status and the wording live in one place.
type hubHTTPError struct {
	status  int
	message string
	err     error
}

func (e *hubHTTPError) Error() string { return e.message }
func (e *hubHTTPError) Unwrap() error { return e.err }

// writeHubError answers a kakiit failure with its status. An error that did not
// come through hubHTTPError is answered as a 500.
func writeHubError(w http.ResponseWriter, err error) {
	var he *hubHTTPError
	if errors.As(err, &he) {
		http.Error(w, he.message, he.status)
		return
	}
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

// hubUnavailable maps a hub client construction failure. A machine with no sync
// token is not logged in: 409, which contacts nothing and does not sign the user
// out (401 and 403 do). The sync endpoint answers the same way.
func hubUnavailable(err error) error {
	if errors.Is(err, cloudhub.ErrNoSyncToken) {
		return &hubHTTPError{status: http.StatusConflict, message: "not logged in to kakiit", err: err}
	}
	return &hubHTTPError{status: http.StatusBadGateway, message: "hub unavailable: " + err.Error(), err: err}
}

// handleKakiitTokenRefresh refreshes a central connection for this project.
// POST /api/cloud/token/refresh?project=...
func (h *Handler) handleKakiitTokenRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	root, _, ok := h.kakiitProject(w, r)
	if !ok {
		return
	}
	var in struct {
		ConnectionID string `json:"connection_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if in.ConnectionID == "" {
		http.Error(w, "connection_id required", http.StatusBadRequest)
		return
	}
	access, expires, err := h.refreshHubConnection(r.Context(), root, in.ConnectionID)
	if err != nil {
		writeHubError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"access_token": access,
		"expires_at":   expires.UTC().Format(time.RFC3339),
	})
}

// refreshHubConnection is the one kakiit token refresh. It asks the hub for a new
// access token, persists it in the project's v2 settings, and registers it in the
// project's manager. The refresh endpoint and the cloud file routes both call it.
// It takes no Handler lock, and the caller bounds ctx.
func (h *Handler) refreshHubConnection(ctx context.Context, root, connectionID string) (string, time.Time, error) {
	client, err := newHubCloudClient()
	if err != nil {
		return "", time.Time{}, hubUnavailable(err)
	}
	// Read once so an unreadable or v1 file is answered before the hub rotates
	// anything. The write below re-reads the file under the lock.
	if _, err := loadHubV2File(root); err != nil {
		return "", time.Time{}, &hubHTTPError{status: http.StatusInternalServerError, message: "load connector settings: " + err.Error(), err: err}
	}
	key, _, err := resolveHubKey()
	if err != nil {
		return "", time.Time{}, &hubHTTPError{status: http.StatusInternalServerError, message: "resolve connector key: " + err.Error(), err: err}
	}
	access, expires, err := client.RefreshToken(ctx, connectionID)
	if err != nil {
		// A revoked central connection (404/410) invalidates every project's
		// cached copy; clear this project's copy so the next list starts fresh.
		var hubErr *cloudhub.HubError
		if errors.As(err, &hubErr) && (hubErr.StatusCode == 404 || hubErr.StatusCode == 410) {
			if clearErr := h.clearHubConnection(root, connectionID, key); clearErr != nil {
				log.Printf("cloud connectors: clear revoked hub connection %s in %s: %v", connectionID, root, clearErr)
			}
		}
		return "", time.Time{}, &hubHTTPError{status: http.StatusBadGateway, message: "hub token refresh failed: " + err.Error(), err: err}
	}
	// Only the connection with this ConnectionID in the FRESH file is updated: one
	// removed while the hub call was in flight is not resurrected, and one
	// replaced with a new ConnectionID is not overwritten.
	refreshedProvider := ""
	err = updateHubV2(root, key, func(f *config.StorageConnectorsFileV2, creds map[string]cloudconnect.Credentials) error {
		refreshedProvider = ""
		for provider, meta := range f.Central.Connections {
			if meta.ConnectionID == connectionID {
				creds[provider] = cloudconnect.Credentials{AccessToken: access, ExpiresAt: expires}
				meta.ExpiresAt = expires.UTC().Format(time.RFC3339)
				f.Central.Connections[provider] = meta
				refreshedProvider = provider
			}
		}
		return nil
	})
	if err != nil {
		return "", time.Time{}, err
	}
	if refreshedProvider != "" {
		if mgr := h.cloudManager(root); mgr != nil {
			if err := mgr.RegisterTransient(
				cloudconnect.Config{ID: connectionID, Provider: refreshedProvider},
				cloudconnect.SecretBundle{AccessToken: access, AccessTokenExpiresAt: expires},
			); err != nil {
				log.Printf("cloud connectors: register refreshed hub token for %s: %v", refreshedProvider, err)
			}
		}
	}
	return access, expires, nil
}

// ensureHubConnection makes a kakiit connection usable for a cloud file route. A
// connection this process has not registered, or whose token has expired, is
// refreshed from the project's settings first. A connector the project does not
// hold (a local one, or a stale id) is left alone; the route reports it. The
// refresh is bounded by hubRouteRefreshTimeout.
func (h *Handler) ensureHubConnection(ctx context.Context, root, connectorID string) error {
	if root == "" || connectorID == "" {
		return nil
	}
	// LoadV2, not loadHubV2File: a file route must not migrate a v1 file.
	f, err := config.LoadV2(root)
	if err != nil {
		log.Printf("cloud connectors: read connectors before hub refresh in %s: %v", root, err)
		return nil
	}
	known := false
	var expires time.Time
	for _, meta := range f.Central.Connections {
		if meta.ConnectionID == connectorID {
			known = true
			expires, _ = time.Parse(time.RFC3339, meta.ExpiresAt)
		}
	}
	if !known {
		return nil
	}
	if _, registered := h.cloudManager(root).Get(connectorID); registered && time.Now().Before(expires) {
		return nil
	}
	rctx, cancel := context.WithTimeout(ctx, hubRouteRefreshTimeout)
	defer cancel()
	_, _, err = h.refreshHubConnection(rctx, root, connectorID)
	return err
}

// clearHubConnection removes one connection the hub has revoked from a project's
// v2 file, together with its cached credentials. The hub already refused the
// token, so keeping a stale cached copy is never an acceptable fallback. It
// returns the v2 update's error and leaves the caller to decide: the refresh path
// logs it and returns the hub's error, and the disconnect handler reports it.
func (h *Handler) clearHubConnection(root, connectionID string, key []byte) error {
	return updateHubV2(root, key, func(f *config.StorageConnectorsFileV2, creds map[string]cloudconnect.Credentials) error {
		for provider, meta := range f.Central.Connections {
			if meta.ConnectionID == connectionID {
				delete(creds, provider)
				delete(f.Central.Connections, provider)
			}
		}
		return nil
	})
}

// handleKakiitDisconnect revokes a central connection globally.
// DELETE /api/cloud/oauth/kakiit/disconnect?project=...&connection_id=...
func (h *Handler) handleKakiitDisconnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	root, _, ok := h.kakiitProject(w, r)
	if !ok {
		return
	}
	connectionID := r.URL.Query().Get("connection_id")
	if connectionID == "" {
		http.Error(w, "connection_id required", http.StatusBadRequest)
		return
	}
	client, err := newHubCloudClient()
	if err != nil {
		http.Error(w, "hub unavailable: "+err.Error(), http.StatusBadGateway)
		return
	}
	// The key is resolved before the hub call: if it fails, the hub is never told
	// to revoke anything and nothing local changes.
	key, _, err := resolveHubKey()
	if err != nil {
		http.Error(w, "resolve connector key: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if err := client.Disconnect(r.Context(), connectionID); err != nil {
		http.Error(w, "hub disconnect failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	// The hub has revoked the connection, so the local copy is cleared whatever
	// happens next. Only this connection leaves the v2 file; the in-memory copy
	// is dropped with RemoveTransient, which touches no disk or keychain.
	clearErr := h.clearHubConnection(root, connectionID, key)
	if mgr := h.cloudManager(root); mgr != nil {
		mgr.RemoveTransient(connectionID)
	}
	if clearErr != nil {
		log.Printf("cloud connectors: clear disconnected hub connection %s in %s: %v", connectionID, root, clearErr)
		http.Error(w, "hub disconnected the account but the local copy could not be cleared: "+clearErr.Error(), http.StatusInternalServerError)
		return
	}
	// Other projects' cached copies intentionally stay on disk: each goes stale
	// and is cleared on its next refresh (see handleKakiitTokenRefresh).
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
