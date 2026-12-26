package main

// quickpanel_client.go is the Quick Panel's HTTP client. It is a plain client of
// the local server that is already running: it never touches handle.Srv (nil in
// remote mode) and never uses the in-process session registry. Every request
// carries the launch token as a Bearer header; ?token= is never used.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/u007/ocode/internal/server"
)

const (
	quickPageLimit = 100
	quickMaxPages  = 20
	// quickMaxBody bounds every response read; the largest reply here is a page
	// of pulse rows, far below this.
	quickMaxBody = 4 << 20
)

// quickClient talks to one local server. base is handle.HTTPURL, the plain-HTTP
// form of the same port the webview uses.
type quickClient struct {
	base  string
	token string
	hc    *http.Client
}

func newQuickClient(base, token string) *quickClient {
	return &quickClient{base: strings.TrimRight(base, "/"), token: token, hc: &http.Client{}}
}

// quickHTTPError is a non-2xx answer. Message is the server's {"error"} text when
// it sent one, so the panel can show the reason rather than a bare status.
type quickHTTPError struct {
	Status  int
	Message string
}

func (e *quickHTTPError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.Status, e.Message)
}

// do sends one request. in is JSON-encoded when non-nil; out is decoded from a
// 2xx body when non-nil. The caller bounds the time with ctx.
func (c *quickClient) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, quickMaxBody))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &quickHTTPError{Status: resp.StatusCode, Message: quickErrorText(raw, resp.StatusCode)}
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode %s: %w", path, err)
		}
	}
	return nil
}

// quickErrorText is the server's {"error": "..."} message, or the trimmed body,
// or the status text when there is neither.
func quickErrorText(raw []byte, status int) string {
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Error != "" {
		return e.Error
	}
	if text := strings.TrimSpace(string(raw)); text != "" {
		if len(text) > 300 {
			text = text[:300] + "..."
		}
		return text
	}
	return http.StatusText(status)
}

// listPulse returns every live row, following next_cursor. A session can shift
// between pages, so rows are deduplicated by session id.
func (c *quickClient) listPulse(ctx context.Context) ([]server.PulseRow, error) {
	var rows []server.PulseRow
	seen := map[string]bool{}
	cursor := ""
	for page := 0; page < quickMaxPages; page++ {
		q := url.Values{}
		q.Set("limit", strconv.Itoa(quickPageLimit))
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var resp server.PulsePageResponse
		if err := c.do(ctx, http.MethodGet, "/api/pulse?"+q.Encode(), nil, &resp); err != nil {
			return nil, err
		}
		for _, row := range resp.Items {
			if row.SessionID == "" || seen[row.SessionID] {
				continue
			}
			seen[row.SessionID] = true
			rows = append(rows, row)
		}
		if resp.NextCursor == nil || *resp.NextCursor == "" {
			return rows, nil
		}
		cursor = *resp.NextCursor
	}
	return nil, errors.New("pulse listing has more pages than the panel reads")
}

// quickSessionState is the part of GET /api/sessions/{id}/state the panel reads.
type quickSessionState struct {
	PendingAsks         *server.PendingAsks `json:"pending_asks,omitempty"`
	PendingAsksComplete bool                `json:"pending_asks_complete,omitempty"`
}

// sessionPendingPermissions returns the session's live permission asks and whether
// that list is complete. An incomplete list must not be read as "no ask".
func (c *quickClient) sessionPendingPermissions(ctx context.Context, sessionID string) ([]server.PermissionEvent, bool, error) {
	var st quickSessionState
	if err := c.do(ctx, http.MethodGet, "/api/sessions/"+url.PathEscape(sessionID)+"/state", nil, &st); err != nil {
		return nil, false, err
	}
	var perms []server.PermissionEvent
	if st.PendingAsks != nil {
		perms = st.PendingAsks.Permissions
	}
	return perms, st.PendingAsksComplete, nil
}

// quickResolveBody is the POST /api/permissions/resolve payload. The field names
// are the server's; decision is "allow" or "deny" only.
type quickResolveBody struct {
	RequestID string `json:"request_id"`
	SessionID string `json:"session_id"`
	Decision  string `json:"decision"`
}

// resolvePermission answers one plain permission ask. The panel offers only these
// two decisions, so anything else is refused before it is sent.
func (c *quickClient) resolvePermission(ctx context.Context, requestID, sessionID, decision string) error {
	if requestID == "" || sessionID == "" {
		return errors.New("resolve needs a request and a session id")
	}
	if decision != "allow" && decision != "deny" {
		return fmt.Errorf("resolve decision %q is not offered by the panel", decision)
	}
	return c.do(ctx, http.MethodPost, "/api/permissions/resolve", quickResolveBody{
		RequestID: requestID,
		SessionID: sessionID,
		Decision:  decision,
	}, nil)
}

// quickSendBody is the POST /api/sessions/{id}/message payload. async makes the
// server answer 202 once the message is accepted instead of holding the request
// for the whole turn.
type quickSendBody struct {
	Content  string `json:"content"`
	WindowID string `json:"windowId"`
	Async    bool   `json:"async"`
}

// sendMessage posts one user message to a session. A non-2xx answer comes back as
// a *quickHTTPError with the server's reason; the caller keeps the text.
func (c *quickClient) sendMessage(ctx context.Context, sessionID, content string) error {
	if strings.TrimSpace(content) == "" {
		return errors.New("message is empty")
	}
	return c.do(ctx, http.MethodPost, "/api/sessions/"+url.PathEscape(sessionID)+"/message", quickSendBody{
		Content:  content,
		WindowID: desktopWindowName,
		Async:    true,
	}, nil)
}
