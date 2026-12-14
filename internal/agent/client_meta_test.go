package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
)

func TestNewClientMetaAPIKey(t *testing.T) {
	t.Setenv("MODEL_API_KEY", "meta-test-key")
	cfg := &config.Config{}
	client := NewClient(cfg, "meta/muse-spark-1.3")
	if client == nil {
		t.Fatal("expected non-nil client for meta/muse-spark-1.3")
	}
	gc, ok := client.(*GenericClient)
	if !ok {
		t.Fatalf("expected *GenericClient, got %T", client)
	}
	if gc.Provider != "meta" {
		t.Errorf("Provider = %q, want meta", gc.Provider)
	}
	if gc.Model != "muse-spark-1.3" {
		t.Errorf("Model = %q, want muse-spark-1.3", gc.Model)
	}
	if gc.BaseURL != "https://api.meta.ai/v1" {
		t.Errorf("BaseURL = %q, want https://api.meta.ai/v1", gc.BaseURL)
	}
	if gc.APIKey != "meta-test-key" {
		t.Errorf("APIKey = %q, want meta-test-key", gc.APIKey)
	}
	if gc.UseOAuth {
		t.Error("UseOAuth should be false for an API-key credential")
	}
}

func TestNewClientMetaEmber(t *testing.T) {
	t.Setenv("MODEL_API_KEY", "meta-test-key")
	cfg := &config.Config{}
	client := NewClient(cfg, "meta/muse-ember-1.1")
	if client == nil {
		t.Fatal("expected non-nil client for meta/muse-ember-1.1")
	}
	gc, ok := client.(*GenericClient)
	if !ok {
		t.Fatalf("expected *GenericClient, got %T", client)
	}
	if gc.Provider != "meta" {
		t.Errorf("Provider = %q, want meta", gc.Provider)
	}
	if gc.BaseURL != "https://api.meta.ai/v1" {
		t.Errorf("BaseURL = %q, want https://api.meta.ai/v1", gc.BaseURL)
	}
}

// TestMetaResponsesKeepsInclude pins that Meta's Model API receives the full
// Responses payload (include: ["reasoning.encrypted_content"]) — unlike the Zen
// providers which omit it. Regression guard: this must not be scoped away by a
// future Zen-only change.
func TestMetaResponsesKeepsInclude(t *testing.T) {
	var payload map[string]interface{}
	var capturedURL string
	stubLLMHTTP(t, roundTripFunc(func(req *http.Request) (*http.Response, error) {
		var p map[string]interface{}
		if err := json.NewDecoder(req.Body).Decode(&p); err != nil {
			return nil, err
		}
		payload = p
		capturedURL = req.URL.String()
		return statusResponse(http.StatusOK, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\ndata: [DONE]\n"), nil
	}))
	client := &GenericClient{Provider: "meta", Model: "muse-spark-1.3", BaseURL: "https://api.meta.ai/v1"}
	_, err := client.chatOpenAIResponses(context.Background(), []Message{
		{Role: "user", Content: "hi"},
	}, nil)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	include, ok := payload["include"]
	if !ok {
		t.Fatal("include missing from meta payload; Meta's API expects include: [\"reasoning.encrypted_content\"]")
	}
	inc, _ := include.([]interface{})
	if len(inc) != 1 || inc[0] != "reasoning.encrypted_content" {
		t.Errorf("include = %#v, want [\"reasoning.encrypted_content\"]", include)
	}
	text, ok := payload["text"]
	if !ok {
		t.Fatal("text missing from meta payload; Meta's API expects text.verbosity")
	}
	txt, _ := text.(map[string]interface{})
	if txt["verbosity"] != "medium" {
		t.Errorf("text.verbosity = %#v, want \"medium\"", txt["verbosity"])
	}
	if !strings.HasSuffix(capturedURL, "/responses") {
		t.Errorf("url = %q, want .../responses", capturedURL)
	}
}

// TestMetaRoutesToResponses pins that chatOpenAI dispatches meta+muse models to
// the Responses API. Regression guard: the routing branch must not be dropped
// by a future refactor.
func TestMetaRoutesToResponses(t *testing.T) {
	var capturedURL string
	stubLLMHTTP(t, roundTripFunc(func(req *http.Request) (*http.Response, error) {
		capturedURL = req.URL.String()
		return statusResponse(http.StatusOK, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\ndata: [DONE]\n"), nil
	}))
	client := &GenericClient{Provider: "meta", Model: "muse-spark-1.3", BaseURL: "https://api.meta.ai/v1"}
	_, err := client.chatOpenAI(context.Background(), []Message{
		{Role: "user", Content: "hi"},
	}, nil)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	if !strings.HasSuffix(capturedURL, "/responses") {
		t.Errorf("url = %q, want .../responses", capturedURL)
	}
}

// TestMetaDoesNotRouteNonMuseModels pins that chatOpenAI falls through to
// chat/completions for meta providers with non-Muse models (no Responses-only
// routing for them).
func TestMetaDoesNotRouteNonMuseModels(t *testing.T) {
	var capturedURL string
	stubLLMHTTP(t, roundTripFunc(func(req *http.Request) (*http.Response, error) {
		capturedURL = req.URL.String()
		return statusResponse(http.StatusOK, openAIChatOKStream), nil
	}))
	client := &GenericClient{Provider: "meta", Model: "some-other-model", BaseURL: "https://api.meta.ai/v1"}
	_, err := client.chatOpenAI(context.Background(), []Message{
		{Role: "user", Content: "hi"},
	}, nil)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	if strings.HasSuffix(capturedURL, "/responses") {
		t.Errorf("url = %q, non-Muse model should not route to /responses", capturedURL)
	}
}
