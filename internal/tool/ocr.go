package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"

	"github.com/u007/ocode/internal/auth"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/ocr"
)

// LocalOCRModel is one running local model that can serve OCR: its id
// ("local/<name>"), the live OpenAI-compatible base URL, and the id its
// llama-server reports.
type LocalOCRModel struct {
	ID      string
	BaseURL string
	ServeID string
}

// OcrTool performs OCR on an image by delegating to the configured
// OCR backend (openai-compat, paddle, etc.).
//
// Config is captured when the tool is built, so it is only a fallback: Execute
// re-reads the OCR settings from disk (a /ocr model change in another session
// or the web UI must take effect). The Local* fields are injected by the agent
// because internal/discovery imports internal/tool, so this package cannot
// resolve a running local model itself.
type OcrTool struct {
	Config *config.Config
	// LocalOCRResolve waits for a registered local model to be live and returns
	// its base URL and serve id. Nil means local OCR models are unavailable.
	LocalOCRResolve func(id string) (LocalOCRModel, error)
	// RunningOCRLocalModels lists the running local models that can OCR (they
	// have a vision projector), sorted by id.
	RunningOCRLocalModels func() []LocalOCRModel
}

// resolveLocalOCRModel runs the resolver but stops waiting when ctx ends, so a
// cancelled turn does not sit through the resolver's own start timeout. The
// resolver's goroutine finishes on its own bounded deadline.
func resolveLocalOCRModel(ctx context.Context, resolve func(string) (LocalOCRModel, error), id string) (LocalOCRModel, error) {
	type result struct {
		lm  LocalOCRModel
		err error
	}
	done := make(chan result, 1)
	crashguard.Go(func() {
		lm, err := resolve(id)
		done <- result{lm, err}
	})
	select {
	case r := <-done:
		return r.lm, r.err
	case <-ctx.Done():
		return LocalOCRModel{}, ctx.Err()
	}
}

func (t *OcrTool) Name() string { return "ocr" }

func (t *OcrTool) Description() string {
	return "Extract text from an image using the configured OCR backend. " +
		"Provide an image_path to an image file. Supports multiple backends: " +
		"openai-compat (LM Studio, vLLM) and paddle (PaddleOCR native API)."
}

func (t *OcrTool) Parallel() bool { return false }

func (t *OcrTool) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name":        "ocr",
		"description": "Extract text from an image file using the configured OCR backend. Provide image_path pointing to a screenshot or photo. The tool reads the file, sends it to the OCR backend, and returns the extracted text.",
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"image_path": map[string]interface{}{
					"type":        "string",
					"description": "Absolute or relative path to the image file to OCR (PNG, JPG, etc.)",
				},
			},
			"required": []string{"image_path"},
		},
	}
}

func (t *OcrTool) Execute(args json.RawMessage) (string, error) {
	return t.ExecuteCtx(context.Background(), args)
}

// ExecuteCtx is Execute bound to ctx. Only the wait for a local model to start
// honours cancellation (Stop must not leave an OCR call parked for minutes);
// the OCR request itself keeps its own long timeout.
func (t *OcrTool) ExecuteCtx(ctx context.Context, args json.RawMessage) (string, error) {
	var params struct {
		ImagePath string `json:"image_path"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if params.ImagePath == "" {
		return "", fmt.Errorf("image_path is required")
	}

	// Read the OCR settings fresh: t.Config was captured when the tool was built
	// and misses a later /ocr enable or model change. The in-memory copy is only
	// the fallback when the disk read fails.
	var ocrCfg ocr.OcrConfig
	if t.Config != nil {
		ocrCfg = t.Config.Ocode.Ocr
	}
	if disk, err := config.LoadOcodeConfigCopy(); err != nil {
		log.Printf("ocr: read config from disk failed, using the session copy: %v", err)
	} else {
		ocrCfg = disk.Ocr
	}

	// Check if OCR is enabled
	if !ocrCfg.Enabled {
		return "", &NoticedError{
			Err:    fmt.Errorf("OCR is not enabled"),
			Notice: "OCR is not enabled. Use /ocr enable to turn it on, then set an OCR model with /ocr model <name>.",
		}
	}

	be := ocr.Get(ocrCfg.Backend)
	if be == nil {
		be = ocr.Get("openai-compat")
	}
	if be == nil {
		return "", &NoticedError{
			Err:    fmt.Errorf("no OCR backend available"),
			Notice: "No OCR backend available. Check your configuration.",
		}
	}

	// Build BackendConfig from the active backend's config sub-tree
	var beCfg ocr.BackendConfig
	notBoundLocal := ""
	switch {
	case ocrCfg.Backend == "paddle":
		beCfg.BaseURL = ocrCfg.Paddle.Endpoint
		beCfg.Model = ocrCfg.Paddle.Variant
	case strings.HasPrefix(ocrCfg.OpenAI.Model, "local/"):
		// An explicitly picked ocode local model: resolve its live server on
		// every call (a restarted model can come back on a different port).
		if t.LocalOCRResolve == nil {
			return "", fmt.Errorf("OCR model %q is a local model, but local OCR models are unavailable in this session", ocrCfg.OpenAI.Model)
		}
		lm, err := resolveLocalOCRModel(ctx, t.LocalOCRResolve, ocrCfg.OpenAI.Model)
		if err != nil {
			return "", fmt.Errorf("OCR local model %q is unavailable: %w", ocrCfg.OpenAI.Model, err)
		}
		beCfg.BaseURL, beCfg.Model = lm.BaseURL, lm.ServeID
	default:
		beCfg.BaseURL = ocrCfg.OpenAI.BaseURL
		beCfg.Model = ocrCfg.OpenAI.Model
		beCfg.APIKey = auth.ResolveOpenAICompatKey(
			ocrCfg.OpenAI.APIKey,
			beCfg.BaseURL,
			ocrCfg.Backend == "lmstudio" || ocr.LooksLikeLMStudioBaseURL(beCfg.BaseURL),
		)
		beCfg.LMStudioNative = ocrCfg.Backend == "lmstudio" || ocr.LooksLikeLMStudioBaseURL(beCfg.BaseURL)
		// Auto-bind: nothing usable is configured, but exactly one OCR-capable
		// local model is running, so use it rather than failing. Two or more
		// candidates refuse instead of guessing.
		if beCfg.Model == "" && t.RunningOCRLocalModels != nil {
			running := t.RunningOCRLocalModels()
			if len(running) == 1 {
				beCfg.BaseURL, beCfg.Model = running[0].BaseURL, running[0].ServeID
				// The token and native mode were derived from the CONFIGURED
				// endpoint: llama-server is plain OpenAI-compatible and needs no
				// key, so carrying either over would send the wrong request (or
				// leak a configured key to localhost).
				beCfg.APIKey, beCfg.LMStudioNative = "", false
				notBoundLocal = running[0].ID
			} else if len(running) > 1 {
				ids := make([]string, 0, len(running))
				for _, m := range running {
					ids = append(ids, m.ID)
				}
				sort.Strings(ids)
				return "", &NoticedError{
					Err:    fmt.Errorf("several local OCR models are running"),
					Notice: "Several local OCR models are running (" + strings.Join(ids, ", ") + "). Pick one with /ocr model local/<name>.",
				}
			}
		}
	}
	if beCfg.Model == "" {
		return "", &NoticedError{
			Err:    fmt.Errorf("no OCR model configured"),
			Notice: "No OCR model configured. Use /ocr model <name> to select a model.",
		}
	}

	// Check file exists before delegating
	if _, err := os.Stat(params.ImagePath); err != nil {
		return "", fmt.Errorf("image file not found: %w", err)
	}

	text, err := be.Execute(context.Background(), params.ImagePath, beCfg)
	if err != nil {
		return "", fmt.Errorf("OCR failed: %w", err)
	}
	if notBoundLocal != "" {
		// Say which model did the work: an auto-bound local model is a
		// fallback the user did not configure, so it must never be silent.
		return fmt.Sprintf("OCR used the local model %s (not saved as the OCR model).\n\n%s", notBoundLocal, text), nil
	}
	return text, nil
}
