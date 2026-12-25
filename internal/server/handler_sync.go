package server

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/crashguard"
	ocodesync "github.com/u007/ocode/internal/sync"
)

// SyncLoginStartResponse is the response for POST /api/sync/login/start.
type SyncLoginStartResponse struct {
	DeviceCode string `json:"deviceCode"`
	UserCode   string `json:"userCode"`
	VerifyURL  string `json:"verifyUrl"`
	ExpiresIn  int    `json:"expiresIn"`
}

// SyncLoginPollRequest is the request body for POST /api/sync/login/poll.
type SyncLoginPollRequest struct {
	DeviceCode string `json:"deviceCode"`
}

// SyncLoginPollResponse is the response for POST /api/sync/login/poll.
type SyncLoginPollResponse struct {
	Status string `json:"status"` // "pending" | "approved" | "expired"
}

// SyncBlobStatus reports the last-synced state of one blob type.
type SyncBlobStatus struct {
	Version  int       `json:"version"`
	SyncedAt time.Time `json:"syncedAt"`
	Synced   bool      `json:"synced"`
}

// SyncStatusResponse is the response for GET /api/sync/status.
type SyncStatusResponse struct {
	LoggedIn     bool           `json:"loggedIn"`
	SyncEnabled  bool           `json:"syncEnabled"`
	Config       SyncBlobStatus `json:"config"`
	Auth         SyncBlobStatus `json:"auth"`
	AuthProfiles SyncBlobStatus `json:"authProfiles"`
}

// syncBlobs is the blob set every sync operation pulls, pushes, and reports.
var syncBlobs = []ocodesync.BlobType{
	ocodesync.BlobTypeConfig,
	ocodesync.BlobTypeAuth,
	ocodesync.BlobTypeAuthProfiles,
}

// syncEnabledRequest is the request body for PUT /api/sync/enabled.
type syncEnabledRequest struct {
	Enabled bool `json:"enabled"`
}

// syncClient returns h.syncClient, creating it on first use and rebuilding
// it if the configured sync URL (Settings > Backend > Sync server, or
// ocodeconfig.json's sync_url) has changed since the client was last built.
// Comparing against the last-seen *setting* (syncConfiguredURL) rather than
// the client's own BaseURL means a client built out-of-band (e.g. tests
// pointing it at a mock server) is left alone as long as the setting itself
// hasn't changed.
//
// Unlike the old syncClientLocked (which required callers to hold
// syncMu), this method OWNs the h.syncMu lock
// internally — callers must NOT hold h.syncMu. This centralizes the lock
// contract in one place so a future caller cannot forget the Lock/Unlock
// dance and race on the shared *sync.Client / syncConfiguredURL. The brief
// critical section (read cfg under h.mu, compare, maybe rebuild under
// syncMu) never makes a network call; the returned client is used AFTER the
// lock is released. Lock order: syncMu -> mu (never the reverse).
func (h *Handler) syncClient() *ocodesync.Client {
	h.syncMu.Lock()
	h.mu.Lock()
	configured := ""
	if h.cfg != nil {
		configured = h.cfg.Ocode.SyncURL
	}
	h.mu.Unlock()
	if h.syncClientInst == nil || h.syncConfiguredURL != configured {
		resolved, src := ocodesync.ResolveBaseURLWithSource(configured)
		h.syncClientInst = ocodesync.NewClient(resolved)
		h.syncConfiguredURL = configured
		ocodesync.LogBaseURLNotice(resolved, src)
	}
	client := h.syncClientInst
	h.syncMu.Unlock()
	return client
}

// detachSyncClientForLogout stops the background watcher and clears the
// in-memory client pointer under h.syncMu, then returns the now-detached
// client for the caller to use (e.g. to revoke the token) AFTER releasing
// the lock. Centralizing the stop+detach here preserves the logout invariant
// (watcher stopped exactly once, client pointer cleared before revoke) and
// keeps the lock contract in one place. Returns nil if there is no client.
func (h *Handler) detachSyncClientForLogout() *ocodesync.Client {
	h.syncMu.Lock()
	if h.syncStop != nil {
		h.syncStop()
		h.syncStop = nil
	}
	client := h.syncClientInst
	h.syncClientInst = nil
	h.syncMu.Unlock()
	return client
}

// SyncURLConfigResponse is the response for GET/PUT /api/config/ocode/sync-url.
type SyncURLConfigResponse struct {
	// SyncURL is the persisted override, empty when unset.
	SyncURL string `json:"sync_url"`
	// ResolvedURL is what the sync client actually uses right now: SyncURL
	// if set, else OCODE_SYNC_URL, else the production default.
	ResolvedURL string `json:"resolved_url"`
}

// syncURLConfig reports the persisted sync_url override (empty when unset) and
// the URL actually in use: the override, else OCODE_SYNC_URL, else the
// production hub. Both are read together under h.mu so a concurrent save
// cannot tear the pair.
func (h *Handler) syncURLConfig() (configured, resolved string) {
	h.mu.Lock()
	if h.cfg != nil {
		configured = h.cfg.Ocode.SyncURL
	}
	h.mu.Unlock()
	return configured, ocodesync.ResolveBaseURL(configured)
}

// HandleGetSyncURLConfig reports the configured (if any) and effective sync
// server URL.
func (h *Handler) HandleGetSyncURLConfig(w http.ResponseWriter, r *http.Request) {
	configured, resolved := h.syncURLConfig()
	writeJSON(w, http.StatusOK, SyncURLConfigResponse{
		SyncURL:     configured,
		ResolvedURL: resolved,
	})
}

// HandleSetSyncURLConfig persists a sync server URL override. Changing it to a
// different URL signs this machine out of sync before the new URL is saved:
// the client is detached, the watcher stopped, the old token revoked
// best-effort, and the token cleared locally. Saving the URL that is already
// set changes nothing. Sync stays logged out until the user logs in against
// the new server.
func (h *Handler) HandleSetSyncURLConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SyncURL string `json:"sync_url"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	normalized, err := config.NormalizeSyncURL(req.SyncURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.mu.Lock()
	previous := ""
	if h.cfg != nil {
		previous = h.cfg.Ocode.SyncURL
	}
	h.mu.Unlock()
	// Sign out before the new URL is in effect: a client rebuilt against the
	// new URL would revoke or send the old token to the new server.
	if normalized != previous {
		token, loggedIn, err := ocodesync.LoadToken()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "load sync token: "+err.Error())
			return
		}
		if loggedIn {
			if err := h.signOutSync(r, token); err != nil {
				writeError(w, http.StatusInternalServerError, "clear sync token: "+err.Error())
				return
			}
		} else {
			h.detachSyncClientForLogout()
		}
	}
	if err := config.SaveSyncURL(normalized); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.SyncURL = normalized
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, SyncURLConfigResponse{
		SyncURL:     normalized,
		ResolvedURL: ocodesync.ResolveBaseURL(normalized),
	})
}

// HandleSyncLoginStart begins a device-code flow and returns the code/URL
// for the web UI to display, without blocking on approval.
func (h *Handler) HandleSyncLoginStart(w http.ResponseWriter, r *http.Request) {
	client := h.syncClient()

	result, err := client.StartDevice(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "start device flow: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, SyncLoginStartResponse{
		DeviceCode: result.DeviceCode,
		UserCode:   result.UserCode,
		VerifyURL:  result.VerifyURL,
		ExpiresIn:  result.ExpiresIn,
	})
}

// HandleSyncLoginPoll checks a device code once. On approval it saves the
// token, pulls all blobs to bootstrap local state, and (re)starts the
// background sync watcher.
func (h *Handler) HandleSyncLoginPoll(w http.ResponseWriter, r *http.Request) {
	var req SyncLoginPollRequest
	if err := readBodyJSON(r, &req); err != nil || req.DeviceCode == "" {
		writeError(w, http.StatusBadRequest, "deviceCode is required")
		return
	}

	client := h.syncClient()

	result, err := client.PollDevice(r.Context(), req.DeviceCode)
	if err != nil {
		writeError(w, http.StatusBadGateway, "poll device flow: "+err.Error())
		return
	}

	if result.Status == "approved" {
		if err := ocodesync.SaveToken(result.Token); err != nil {
			writeError(w, http.StatusInternalServerError, "save sync token: "+err.Error())
			return
		}
		// Only start the background watcher if this machine has auto-sync on.
		h.syncMu.Lock()
		enabled := h.syncEnabled
		h.syncMu.Unlock()
		if enabled {
			h.startSyncWatcher(client)
		}
		h.syncMCPCloudRelay()
	}

	writeJSON(w, http.StatusOK, SyncLoginPollResponse{Status: result.Status})
}

// HandleSyncStatus reports whether the machine is logged in and the
// last-synced version/time for each blob, plus this machine's
// automatic-sync intent.
func (h *Handler) HandleSyncStatus(w http.ResponseWriter, r *http.Request) {
	_, loggedIn, err := ocodesync.LoadToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load sync token: "+err.Error())
		return
	}

	h.syncMu.Lock()
	syncEnabled := h.syncEnabled
	h.syncMu.Unlock()

	resp := SyncStatusResponse{LoggedIn: loggedIn, SyncEnabled: syncEnabled}
	if v, t, ok := ocodesync.SnapshotInfo(ocodesync.BlobTypeConfig); ok {
		resp.Config = SyncBlobStatus{Version: v, SyncedAt: t, Synced: true}
	}
	if v, t, ok := ocodesync.SnapshotInfo(ocodesync.BlobTypeAuth); ok {
		resp.Auth = SyncBlobStatus{Version: v, SyncedAt: t, Synced: true}
	}
	if v, t, ok := ocodesync.SnapshotInfo(ocodesync.BlobTypeAuthProfiles); ok {
		resp.AuthProfiles = SyncBlobStatus{Version: v, SyncedAt: t, Synced: true}
	}
	writeJSON(w, http.StatusOK, resp)
}

// syncBlobBoth pulls then pushes one blob, logging each step. It returns the
// first error encountered so HandleSyncNow can surface it. Pulling brings
// server changes down; pushing uploads local changes up and (on success)
// writes the snapshot that marks the blob "synced". Doing both means a
// machine that has never synced reaches "synced" even when the server has no
// blob yet.
func syncBlobBoth(client *ocodesync.Client, parent context.Context, blob ocodesync.BlobType) error {
	// One deadline per blob, so a slow pull of one cannot starve the other.
	ctx, cancel := context.WithTimeout(parent, syncBlobTimeout)
	defer cancel()
	if err := client.Pull(ctx, blob); err != nil {
		log.Printf("sync: pull %s failed: %v", blob, err)
		return err
	}
	if err := client.PushLocal(ctx, blob); err != nil {
		log.Printf("sync: push %s failed: %v", blob, err)
		return err
	}
	return nil
}

// syncBlobTimeout bounds one startup pull or push of one blob.
const syncBlobTimeout = 30 * time.Second

func syncBlobPull(client *ocodesync.Client, blob ocodesync.BlobType) error {
	ctx, cancel := context.WithTimeout(context.Background(), syncBlobTimeout)
	defer cancel()
	return client.Pull(ctx, blob)
}

func syncBlobPushLocal(client *ocodesync.Client, blob ocodesync.BlobType) error {
	ctx, cancel := context.WithTimeout(context.Background(), syncBlobTimeout)
	defer cancel()
	return client.PushLocal(ctx, blob)
}

// HandleSyncNow triggers an immediate pull+push of every sync blob, then
// reports the updated sync status, or answers 502 with the first pull or push
// error. It backs the manual "Sync now" button and the auto-sync catch-up, so
// a machine that is "not synced yet" converges on the server without the user
// re-logging in. A machine that is not logged in answers 409 and contacts no
// server.
//
// A concurrent call (double-click, or a poll racing a click) does not start a
// second overlapping sync: it reports the current status instead. The guard is
// held only for the flag flip; the network pulls run outside syncMu.
func (h *Handler) HandleSyncNow(w http.ResponseWriter, r *http.Request) {
	_, loggedIn, err := ocodesync.LoadToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load sync token: "+err.Error())
		return
	}
	if !loggedIn {
		writeError(w, http.StatusConflict, "not logged in to sync")
		return
	}

	h.syncMu.Lock()
	if h.syncNowInFlight {
		h.syncMu.Unlock()
		// A sync is already in flight; report current status without starting
		// another sync.
		h.HandleSyncStatus(w, r)
		return
	}
	h.syncNowInFlight = true
	h.syncMu.Unlock()

	defer func() {
		h.syncMu.Lock()
		h.syncNowInFlight = false
		h.syncMu.Unlock()
	}()

	client := h.syncClient()
	var firstErr error
	for _, blob := range syncBlobs {
		if err := syncBlobBoth(client, r.Context(), blob); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		writeError(w, http.StatusBadGateway, "sync failed: "+firstErr.Error())
		return
	}
	h.HandleSyncStatus(w, r)
}

// HandleSyncEnabledSetter persists this machine's automatic-sync intent and
// starts or stops the background watcher to match. It is reachable whether or
// not the machine is logged in: a logged-out machine stores the intent and
// applies it on the next login (or boot). "Sync now" still works when auto-sync
// is off.
func (h *Handler) HandleSyncEnabledSetter(w http.ResponseWriter, r *http.Request) {
	var req syncEnabledRequest
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := ocodesync.SaveSyncEnabled(req.Enabled); err != nil {
		writeError(w, http.StatusInternalServerError, "save auto-sync intent: "+err.Error())
		return
	}
	h.syncMu.Lock()
	h.syncEnabled = req.Enabled
	h.syncMu.Unlock()

	// Apply immediately: start the watcher when enabled and logged in, stop it
	// when disabled. When logged out there is no watcher to start; the stored
	// intent takes effect at the next login (or boot).
	_, loggedIn, err := ocodesync.LoadToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load sync token: "+err.Error())
		return
	}
	client := h.syncClient()
	h.syncMu.Lock()
	watcherRunning := h.syncStop != nil
	h.syncMu.Unlock()
	if req.Enabled && loggedIn && !watcherRunning {
		// startSyncWatcher pulls every blob and can block up to 30s per blob;
		// run it in the background so the toggle responds without delay.
		crashguard.Go(func() { h.startSyncWatcher(client) })
	} else if !req.Enabled {
		h.stopSyncWatcher()
	}
	// Report the full current status so the widget mirrors it exactly.
	h.HandleSyncStatus(w, r)
}

// HandleSyncLogout stops the background watcher, revokes the token
// server-side (best-effort), and clears it locally. The watcher is stopped
// and the client pointer is detached under syncMu (via
// detachSyncClientForLogout); the actual revoke happens AFTER the lock is
// released so the blocking network call never sits inside a critical
// section. Clearing the token is intentionally the last step so a failed
// revoke does not leave the machine logged-out locally while the token is
// still live server-side.
func (h *Handler) HandleSyncLogout(w http.ResponseWriter, r *http.Request) {
	token, ok, err := ocodesync.LoadToken()
	if err != nil || !ok {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if err := h.signOutSync(r, token); err != nil {
		writeError(w, http.StatusInternalServerError, "clear sync token: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// signOutSync detaches the sync client (stopping its watcher), revokes the
// token on the server when a client existed (best-effort, outside any lock),
// then clears the token locally.
func (h *Handler) signOutSync(r *http.Request, token string) error {
	client := h.detachSyncClientForLogout()
	if client != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		_ = client.Revoke(ctx, token) // best-effort; token is cleared locally either way
	}
	if err := ocodesync.ClearToken(); err != nil {
		return err
	}
	h.stopMCPCloudRelay()
	return nil
}

// startSyncWatcher pulls all blobs and (re)starts the background watcher.
// Stops any previously running watcher first so repeated logins (or a login
// after a prior process-lifetime login) don't double-wire the save hooks.
//
// The client identity is captured BEFORE the (network-bound) Pull so that,
// after acquiring syncMu, we can verify this client is still the current one.
// If logout (or a reconfigured syncClient) replaced h.syncStop/h.syncClient
// while Pull was in flight, installing a watcher here would silently undo the
// logout. The identity check makes startSyncWatcher a no-op in that case —
// the already-detached client's watcher is not resurrected.
func (h *Handler) startSyncWatcher(client *ocodesync.Client) {
	for _, blob := range syncBlobs {
		if err := syncBlobPull(client, blob); err != nil {
			log.Printf("sync: startup pull %s failed: %v", blob, err)
		}
	}

	// Confirm this client is still current and auto-sync is on before pushing
	// or installing the watcher. Release syncMu for the network calls below.
	h.syncMu.Lock()
	if h.syncClientInst != client || !h.syncEnabled || h.syncStop != nil {
		h.syncMu.Unlock()
		return
	}
	h.syncMu.Unlock()

	// Push any local differences the pull didn't cover. This picks up edits
	// made while sync was off or during the pull itself, so a batch dropped by
	// stop() is still sent on the next startup/login.
	for _, blob := range syncBlobs {
		if err := syncBlobPushLocal(client, blob); err != nil {
			log.Printf("sync: startup push %s failed: %v", blob, err)
		}
	}

	// Re-check identity under the lock before installing the watcher: logout
	// or a reconfigured client may have detached us while we were pushing.
	h.syncMu.Lock()
	if h.syncClientInst != client || !h.syncEnabled || h.syncStop != nil {
		h.syncMu.Unlock()
		return
	}
	if h.syncStop != nil {
		h.syncStop()
	}
	h.syncStop = ocodesync.StartWatcher(client)
	h.syncMu.Unlock()
}

// stopSyncWatcher stops the background watcher if one is running. Safe to call
// when none is running; used at shutdown and on logout/reconfigure.
func (h *Handler) stopSyncWatcher() {
	h.syncMu.Lock()
	defer h.syncMu.Unlock()
	if h.syncStop != nil {
		h.syncStop()
		h.syncStop = nil
	}
}

// startSyncWatcherIfEnabled resumes the background watcher at boot when this
// machine is logged in and auto-sync is on. Safe to call multiple times:
// startSyncWatcher dedupes via the client identity check, and a logged-out or
// auto-sync-off machine is a no-op.
func (h *Handler) startSyncWatcherIfEnabled() {
	_, loggedIn, err := ocodesync.LoadToken()
	if err != nil || !loggedIn {
		return
	}
	h.syncMu.Lock()
	enabled := h.syncEnabled
	h.syncMu.Unlock()
	if !enabled {
		return
	}
	client := h.syncClient()
	h.startSyncWatcher(client)
}
