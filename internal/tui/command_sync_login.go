package tui

import (
	"context"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/u007/ocode/internal/sync"
)

// runSyncLoginCmd starts the device-code login flow and displays the auth
// code immediately in the transcript. Polling for approval runs in the
// background via tea.Tick messages driven by the model's Update loop.
func runSyncLoginCmd(m *model, args []string) tea.Cmd {
	return func() tea.Msg {
		var syncURL string
		if m.config != nil {
			syncURL = m.config.Ocode.SyncURL
		}
		resolved, src := sync.ResolveBaseURLWithSource(syncURL)
		sync.LogBaseURLNotice(resolved, src)
		client := sync.NewClient(resolved)
		ctx := context.Background()

		// Start device flow (fast HTTP call — no blocking).
		result, err := client.StartDevice(ctx)
		if err != nil {
			return statusMsg{
				text: fmt.Sprintf("Sync login failed to start: %v", err),
			}
		}

		// Open the browser to the verification page.
		if err := openBrowser(result.VerifyURL); err != nil {
			// Non-fatal — the user can manually visit the URL.
		}

		return syncLoginStartedMsg{
			client:     client,
			deviceCode: result.DeviceCode,
			expiresAt:  time.Now().Add(time.Duration(result.ExpiresIn) * time.Second),
			userCode:   result.UserCode,
			verifyURL:  result.VerifyURL,
		}
	}
}

func runSyncLogoutCmd(m *model, args []string) tea.Cmd {
	// The live-state half runs here, synchronously, on the model Update owns.
	// Done inside the returned closure it would touch a stale copy from another
	// goroutine, and the watcher would keep running.
	hadSyncState := m.syncStop != nil || m.syncClient != nil || m.syncDeviceCode != ""
	// Stop the background watcher to unhook config/auth save hooks.
	if m.syncStop != nil {
		m.syncStop()
		m.syncStop = nil
	}
	// A boot resume still running belongs to the login that just ended.
	m.syncGen++
	m.clearSyncLoginState()
	var logoutURL string
	if m.config != nil {
		logoutURL = m.config.Ocode.SyncURL
	}

	return func() tea.Msg {
		token, ok, err := sync.LoadToken()
		if err != nil {
			if hadSyncState {
				return statusMsg{text: "Logged out of sync — sync stopped."}
			}
			return statusMsg{text: fmt.Sprintf("Sync logout failed: %v", err)}
		}
		if !ok {
			if hadSyncState {
				return statusMsg{text: "Logged out of sync — sync stopped."}
			}
			return statusMsg{text: "Not logged in to sync."}
		}
		logoutResolved, logoutSrc := sync.ResolveBaseURLWithSource(logoutURL)
		sync.LogBaseURLNotice(logoutResolved, logoutSrc)
		client := sync.NewClient(logoutResolved)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := client.Revoke(ctx, token); err != nil {
			// Non-fatal; server may be unreachable. Token is cleared locally either way.
		}
		if err := sync.ClearToken(); err != nil {
			return statusMsg{text: fmt.Sprintf("Sync logout failed: %v", err)}
		}
		return statusMsg{text: "Logged out of sync — sync stopped."}
	}
}
