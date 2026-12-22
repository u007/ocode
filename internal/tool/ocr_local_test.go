package tool

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/config"
)

// writeOCRConfig writes an ocodeconfig.json with the given OCR block into a
// fake home tree and points every path variable at it.
func writeOCRConfig(t *testing.T, ocrJSON string) {
	t.Helper()
	home := t.TempDir()
	setHomeTree(t, home)
	dir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"ocr":` + ocrJSON + `}`
	if err := os.WriteFile(filepath.Join(dir, "ocodeconfig.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeOCRImage(t *testing.T) string {
	t.Helper()
	img := filepath.Join(t.TempDir(), "sample.png")
	if err := os.WriteFile(img, []byte("fake image"), 0o600); err != nil {
		t.Fatal(err)
	}
	return img
}

func ocrArgs(t *testing.T, img string) json.RawMessage {
	t.Helper()
	args, err := json.Marshal(map[string]string{"image_path": img})
	if err != nil {
		t.Fatal(err)
	}
	return args
}

// newChatServer answers an OpenAI-compatible /v1/chat/completions request.
func newChatServer(t *testing.T, reply string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected path %q", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"` + reply + `"}}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestOcrToolNilConfigDoesNotPanic(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	img := writeOCRImage(t)

	// No config file and no in-memory config: the tool must report "not
	// enabled", never dereference a nil Config.
	got, err := (&OcrTool{}).Execute(ocrArgs(t, img))
	if err == nil {
		t.Fatalf("expected an error, got output %q", got)
	}
	if !strings.Contains(err.Error(), "OCR is not enabled") {
		t.Fatalf("error = %v, want OCR is not enabled", err)
	}
}

func TestOcrToolReadsConfigFromDiskNotTheCapturedCopy(t *testing.T) {
	srv := newChatServer(t, "disk-wins")
	writeOCRConfig(t, `{"enabled":true,"backend":"openai-compat","openai":{"base_url":"`+srv.URL+`","model":"deepseek-ocr"}}`)
	img := writeOCRImage(t)

	// The captured Config says disabled; the disk copy is enabled and wins.
	tool := &OcrTool{Config: &config.Config{}}
	got, err := tool.Execute(ocrArgs(t, img))
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if got != "disk-wins" {
		t.Fatalf("output = %q, want %q", got, "disk-wins")
	}
}

func TestOcrToolExplicitLocalModelUsesResolver(t *testing.T) {
	srv := newChatServer(t, "local-text")
	writeOCRConfig(t, `{"enabled":true,"backend":"openai-compat","openai":{"model":"local/paddleocr-vl-1.8"}}`)
	img := writeOCRImage(t)

	var asked string
	tool := &OcrTool{
		LocalOCRResolve: func(id string) (LocalOCRModel, error) {
			asked = id
			return LocalOCRModel{ID: id, BaseURL: srv.URL, ServeID: "paddleocr-vl-1.8"}, nil
		},
	}
	got, err := tool.Execute(ocrArgs(t, img))
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if asked != "local/paddleocr-vl-1.8" {
		t.Fatalf("resolver asked for %q", asked)
	}
	// An explicit pick is not a fallback: no "used the local model" notice.
	if got != "local-text" {
		t.Fatalf("output = %q, want %q", got, "local-text")
	}
}

func TestOcrToolExplicitLocalModelWithoutResolverFails(t *testing.T) {
	writeOCRConfig(t, `{"enabled":true,"backend":"openai-compat","openai":{"model":"local/paddleocr-vl-1.8"}}`)
	img := writeOCRImage(t)

	_, err := (&OcrTool{}).Execute(ocrArgs(t, img))
	if err == nil || !strings.Contains(err.Error(), "local OCR models are unavailable") {
		t.Fatalf("error = %v, want the unavailable-local error", err)
	}
}

func TestOcrToolAutoBindsExactlyOneRunningLocalModel(t *testing.T) {
	srv := newChatServer(t, "auto-text")
	// No OCR model configured anywhere.
	writeOCRConfig(t, `{"enabled":true,"backend":"openai-compat","openai":{"base_url":"http://127.0.0.1:1/v1"}}`)
	img := writeOCRImage(t)

	tool := &OcrTool{
		RunningOCRLocalModels: func() []LocalOCRModel {
			return []LocalOCRModel{{ID: "local/paddleocr-vl-1.8", BaseURL: srv.URL, ServeID: "paddleocr-vl-1.8"}}
		},
	}
	got, err := tool.Execute(ocrArgs(t, img))
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if !strings.Contains(got, "OCR used the local model local/paddleocr-vl-1.8") || !strings.Contains(got, "auto-text") {
		t.Fatalf("output = %q, want the auto-bind notice plus the model text", got)
	}
}

func TestOcrToolRefusesWhenSeveralLocalModelsRun(t *testing.T) {
	writeOCRConfig(t, `{"enabled":true,"backend":"openai-compat","openai":{}}`)
	img := writeOCRImage(t)

	tool := &OcrTool{
		RunningOCRLocalModels: func() []LocalOCRModel {
			return []LocalOCRModel{
				{ID: "local/b-vl", BaseURL: "http://127.0.0.1:2/v1", ServeID: "b-vl"},
				{ID: "local/a-vl", BaseURL: "http://127.0.0.1:3/v1", ServeID: "a-vl"},
			}
		},
	}
	_, err := tool.Execute(ocrArgs(t, img))
	var noticed *NoticedError
	if !errors.As(err, &noticed) {
		t.Fatalf("error = %v, want a NoticedError", err)
	}
	// Both candidates are named, sorted, so the user can pick one.
	if !strings.Contains(noticed.Notice, "local/a-vl, local/b-vl") {
		t.Fatalf("notice = %q, want both ids listed in sorted order", noticed.Notice)
	}
}

func TestOcrToolExplicitConfigWinsOverAutoBind(t *testing.T) {
	srv := newChatServer(t, "configured-text")
	writeOCRConfig(t, `{"enabled":true,"backend":"openai-compat","openai":{"base_url":"`+srv.URL+`","model":"deepseek-ocr"}}`)
	img := writeOCRImage(t)

	autoBound := false
	tool := &OcrTool{
		RunningOCRLocalModels: func() []LocalOCRModel {
			autoBound = true
			return []LocalOCRModel{{ID: "local/a-vl", BaseURL: "http://127.0.0.1:1/v1", ServeID: "a-vl"}}
		},
	}
	got, err := tool.Execute(ocrArgs(t, img))
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if autoBound {
		t.Fatal("the running-local list was consulted although an OCR model is configured")
	}
	if got != "configured-text" {
		t.Fatalf("output = %q, want %q", got, "configured-text")
	}
}

// Auto-bind must not carry the configured endpoint's token or LM Studio native
// mode over to the local llama-server (plain OpenAI-compatible, no key).
func TestOcrToolAutoBindDropsConfiguredKeyAndNativeMode(t *testing.T) {
	var gotAuth, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath = r.Header.Get("Authorization"), r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	t.Cleanup(srv.Close)

	// The configured endpoint looks like LM Studio and carries a key, but no
	// model is set, so auto-bind takes over.
	writeOCRConfig(t, `{"enabled":true,"backend":"openai-compat","openai":{"base_url":"http://127.0.0.1:1/v1","api_key":"secret-key"}}`)
	img := writeOCRImage(t)

	tool := &OcrTool{
		RunningOCRLocalModels: func() []LocalOCRModel {
			return []LocalOCRModel{{ID: "local/vl", BaseURL: srv.URL, ServeID: "vl"}}
		},
	}
	if _, err := tool.Execute(ocrArgs(t, img)); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if gotAuth != "" {
		t.Fatalf("Authorization = %q, want none for a local server", gotAuth)
	}
	if gotPath != "/v1/chat/completions" {
		t.Fatalf("path = %q, want the OpenAI-compatible route", gotPath)
	}
}

// Stop during a slow local resolve returns promptly instead of waiting for the
// resolver's own deadline.
func TestOcrToolLocalResolveHonoursCancellation(t *testing.T) {
	writeOCRConfig(t, `{"enabled":true,"backend":"openai-compat","openai":{"model":"local/slow"}}`)
	img := writeOCRImage(t)

	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	tool := &OcrTool{
		LocalOCRResolve: func(id string) (LocalOCRModel, error) {
			<-block
			return LocalOCRModel{ID: id}, nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	_, err := tool.ExecuteCtx(ctx, ocrArgs(t, img))
	if err == nil {
		t.Fatal("expected the cancelled resolve to fail")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("ExecuteCtx took %s after cancellation", elapsed)
	}
}
