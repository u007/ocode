package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/u007/ocode/internal/config"
)

// An LM Studio OCR endpoint must be reported as "lmstudio" so the web OCR
// model picker lists its models.
func TestHandleGetOcrModelsNamesLMStudioBackend(t *testing.T) {
	lm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"deepseek-ocr"}]}`))
	}))
	defer lm.Close()

	for _, tc := range []struct {
		backend string
		want    string
	}{
		{"lmstudio", "lmstudio"},
		{"openai-compat", "openai-compat"},
	} {
		cfg := &config.Config{}
		cfg.Ocode.Ocr.Backend = tc.backend
		cfg.Ocode.Ocr.OpenAI.BaseURL = lm.URL + "/v1"
		cfg.Ocode.Ocr.OpenAI.APIKey = "test-key"
		h := &Handler{cfg: cfg}

		rec := httptest.NewRecorder()
		h.HandleGetOcrModels(rec, httptest.NewRequest(http.MethodGet, "/api/ocr/models", nil))
		var resp struct {
			Backends []struct {
				Name   string   `json:"name"`
				Models []string `json:"models"`
			} `json:"backends"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		found := false
		for _, b := range resp.Backends {
			if b.Name == tc.want && len(b.Models) == 1 && b.Models[0] == "deepseek-ocr" {
				found = true
			}
		}
		if !found {
			t.Fatalf("backend %q: want %q with deepseek-ocr, got %+v", tc.backend, tc.want, resp.Backends)
		}
	}
}
