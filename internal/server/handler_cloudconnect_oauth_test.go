package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestCloudConnectOAuthStartGoogleDrive(t *testing.T) {
	h := NewHandler()

	body, _ := json.Marshal(map[string]string{
		"provider":     "google-drive",
		"connector_id": "gd1",
		"client_id":    "cid-1",
	})
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/cloud/oauth/start", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	h.handleCloudConnectOAuthStart(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("oauth start: got %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var out struct {
		AuthURL string `json:"auth_url"`
		State   string `json:"state"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response: %v; body=%s", err, w.Body.String())
	}
	if !strings.HasPrefix(out.AuthURL, "https://accounts.google.com/") {
		t.Fatalf("auth_url = %q, want accounts.google.com prefix", out.AuthURL)
	}
	u, err := url.Parse(out.AuthURL)
	if err != nil {
		t.Fatalf("parse auth_url: %v", err)
	}
	if scope := u.Query().Get("scope"); scope == "" {
		t.Fatalf("auth_url has empty scope: %q", out.AuthURL)
	}
	// Without access_type=offline Google issues no refresh token, and without
	// prompt=consent a re-consent may skip it: the connector then cannot refresh.
	if got := u.Query().Get("access_type"); got != "offline" {
		t.Fatalf("access_type = %q, want offline", got)
	}
	if got := u.Query().Get("prompt"); got != "consent" {
		t.Fatalf("prompt = %q, want consent", got)
	}
	if out.State == "" {
		t.Fatal("expected non-empty state")
	}
}
