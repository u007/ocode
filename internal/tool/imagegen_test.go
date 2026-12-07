package tool

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// tiny 1x1 transparent PNG
const tinyPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="

func TestNormalizeProvider(t *testing.T) {
	cases := map[string]string{
		"gemini":    "google",
		"GEMINI":    "google",
		"google":    "google",
		"openai":    "openai",
		"novita":    "novita-ai",
		"novita-ai": "novita-ai",
		"deepinfra": "deepinfra",
		"opencode":  "opencode",
	}
	for in, want := range cases {
		p, ok := normalizeProvider(in)
		if !ok {
			t.Errorf("normalizeProvider(%q) not found", in)
			continue
		}
		if p.id != want {
			t.Errorf("normalizeProvider(%q).id = %q, want %q", in, p.id, want)
		}
	}
	if _, ok := normalizeProvider("totally-unknown"); ok {
		t.Errorf("normalizeProvider(unknown) should not be found")
	}
}

func TestExtForMIME(t *testing.T) {
	cases := map[string]string{
		"image/png":  "png",
		"image/jpeg": "jpg",
		"image/webp": "webp",
		"image/gif":  "gif",
		"":           "png",
	}
	for mime, want := range cases {
		if got := extForMIME(mime); got != want {
			t.Errorf("extForMIME(%q) = %q, want %q", mime, got, want)
		}
	}
}

func TestWithExtAndInsertIndex(t *testing.T) {
	if got := withExt("/tmp/out", "png"); got != "/tmp/out.png" {
		t.Errorf("withExt = %q", got)
	}
	if got := withExt("/tmp/out.png", "png"); got != "/tmp/out.png" {
		t.Errorf("withExt existing ext = %q", got)
	}
	if got := insertIndex("/tmp/out.png", 2, "png"); got != "/tmp/out_2.png" {
		t.Errorf("insertIndex = %q", got)
	}
}

func TestParseGeminiResponse(t *testing.T) {
	body := `{
		"candidates": [{
			"content": {
				"parts": [
					{"text": "Here is your image."},
					{"inlineData": {"mimeType": "image/png", "data": "` + tinyPNG + `"}}
				]
			}
		}]
	}`
	imgs, text, err := parseGeminiResponse([]byte(body))
	if err != nil {
		t.Fatalf("parseGeminiResponse error: %v", err)
	}
	if len(imgs) != 1 {
		t.Fatalf("expected 1 image, got %d", len(imgs))
	}
	if imgs[0].mimeType != "image/png" {
		t.Errorf("mimeType = %q", imgs[0].mimeType)
	}
	if len(imgs[0].data) == 0 {
		t.Errorf("image data empty")
	}
	if text != "Here is your image." {
		t.Errorf("text = %q", text)
	}
}

func TestParseOpenAIResponse(t *testing.T) {
	body := `{
		"data": [
			{"b64_json": "` + tinyPNG + `", "revised_prompt": "a cat"},
			{"b64_json": "` + tinyPNG + `"}
		]
	}`
	imgs, revised, err := parseOpenAIResponse([]byte(body), "https://api.example.com")
	if err != nil {
		t.Fatalf("parseOpenAIResponse error: %v", err)
	}
	if len(imgs) != 2 {
		t.Fatalf("expected 2 images, got %d", len(imgs))
	}
	if imgs[0].revised != "a cat" {
		t.Errorf("revised = %q", imgs[0].revised)
	}
	if revised != "a cat" {
		t.Errorf("returned revised = %q", revised)
	}
}

func TestExecuteGeminiViaTestServer(t *testing.T) {
	var gotURL, gotKey, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.Path
		gotKey = r.Header.Get("x-goog-api-key")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"`+tinyPNG+`"}}]}}]}`)
	}))
	defer srv.Close()

	outDir := t.TempDir()
	tool := &ImageGenTool{}
	args, _ := json.Marshal(map[string]interface{}{
		"prompt":      "a cyberpunk city",
		"provider":    "gemini",
		"model":       "gemini-3.1-flash-image",
		"base_url":    srv.URL,
		"api_key":     "test-key",
		"output_path": outDir,
	})
	res, err := tool.Execute(args)
	if err != nil {
		t.Fatalf("Execute error: %v", err)
	}
	if gotURL != "/v1beta/models/gemini-3.1-flash-image:generateContent" {
		t.Errorf("url = %q", gotURL)
	}
	if gotKey != "test-key" {
		t.Errorf("api key header = %q", gotKey)
	}
	if !strings.Contains(gotBody, "responseModalities") || !strings.Contains(gotBody, "IMAGE") {
		t.Errorf("request body missing responseModalities: %q", gotBody)
	}

	if idx := strings.Index(res, SuccessNoticeSeparator); idx >= 0 {
		res = res[idx+len(SuccessNoticeSeparator):]
	}
	var summary struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Count    int    `json:"count"`
		Images   []struct {
			Path   string `json:"path"`
			Format string `json:"format"`
			Bytes  int    `json:"bytes"`
		} `json:"images"`
	}
	if err := json.Unmarshal([]byte(res), &summary); err != nil {
		t.Fatalf("unmarshal summary: %v", err)
	}
	if summary.Count != 1 || len(summary.Images) != 1 {
		t.Fatalf("expected 1 image in summary, got %+v", summary)
	}
	if summary.Images[0].Format != "png" {
		t.Errorf("format = %q", summary.Images[0].Format)
	}
	if _, err := os.Stat(summary.Images[0].Path); err != nil {
		t.Errorf("saved file missing: %v", err)
	}
}

func TestExecuteOpenAIViaTestServer(t *testing.T) {
	var gotURL, gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"b64_json":"`+tinyPNG+`","revised_prompt":"an orange cat"}]}`)
	}))
	defer srv.Close()

	outDir := t.TempDir()
	tool := &ImageGenTool{}
	args, _ := json.Marshal(map[string]interface{}{
		"prompt":      "an orange cat",
		"provider":    "openai",
		"model":       "gpt-image-1",
		"size":        "1024x1024",
		"base_url":    srv.URL,
		"api_key":     "sk-test",
		"output_path": outDir,
	})
	res, err := tool.Execute(args)
	if err != nil {
		t.Fatalf("Execute error: %v", err)
	}
	if gotURL != "/images/generations" {
		t.Errorf("url = %q", gotURL)
	}
	if gotAuth != "Bearer sk-test" {
		t.Errorf("auth = %q", gotAuth)
	}
	if !strings.Contains(gotBody, `"model":"gpt-image-1"`) {
		t.Errorf("body missing model: %q", gotBody)
	}
	if !strings.Contains(gotBody, `"size":"1024x1024"`) {
		t.Errorf("body missing size: %q", gotBody)
	}
	if !strings.Contains(gotBody, `"response_format":"b64_json"`) {
		t.Errorf("body missing response_format: %q", gotBody)
	}
	_ = filepath.Base(res) // ensure summary is returned
}

func TestExecuteMissingKeyReturnsNotice(t *testing.T) {
	// Unknown provider without base_url and no key -> NoticedError.
	tool := &ImageGenTool{}
	args, _ := json.Marshal(map[string]interface{}{
		"prompt":   "x",
		"provider": "does-not-exist",
	})
	_, err := tool.Execute(args)
	if err == nil {
		t.Fatalf("expected error for unknown provider without base_url")
	}
	ne, ok := err.(*NoticedError)
	if !ok {
		t.Fatalf("expected NoticedError, got %T: %v", err, err)
	}
	if ne.Notice == "" {
		t.Errorf("NoticedError missing Notice")
	}
}

func TestDefinitionSchema(t *testing.T) {
	tool := &ImageGenTool{}
	def := tool.Definition()
	if def["name"] != "imagegen" {
		t.Errorf("name = %v", def["name"])
	}
	props, ok := def["parameters"].(map[string]interface{})["properties"].(map[string]interface{})
	if !ok {
		t.Fatalf("parameters.properties missing")
	}
	if _, ok := props["prompt"]; !ok {
		t.Errorf("prompt param missing")
	}
	if _, ok := props["provider"]; !ok {
		t.Errorf("provider param missing")
	}
}

func TestImgPerImagePriceUSD(t *testing.T) {
	cases := []struct {
		provider, model, size, quality string
		want                           float64
	}{
		{"openai", "dall-e-3", "1024x1024", "", 0.040},
		{"openai", "dall-e-3", "1024x1024", "hd", 0.080},
		{"openai", "dall-e-2", "", "", 0.020},
		{"openai", "gpt-image-1", "", "low", 0.011},
		{"openai", "gpt-image-1", "", "high", 0.083},
		{"openai", "gpt-image-1", "", "medium", 0.016},
		{"gemini", "gemini-3.1-flash-image", "", "", 0.039},
		{"gemini", "gemini-3-pro-image", "", "", 0.10},
		{"novita", "dall-e-3", "", "", 0.040},
		{"novita", "flux-schnell", "", "", 0.012},
		{"deepinfra", "flux-schnell", "", "", 0.003},
		{"mystery", "unknown-model", "", "", 0}, // unknown provider -> $0
	}
	for _, c := range cases {
		got := imgPerImagePriceUSD(c.provider, c.model, c.size, c.quality)
		if got != c.want {
			t.Errorf("imgPerImagePriceUSD(%q,%q,%q,%q) = %.4f, want %.4f", c.provider, c.model, c.size, c.quality, got, c.want)
		}
	}
}

func TestImageGenToolNotice(t *testing.T) {
	tool := &ImageGenTool{}
	notice := tool.recordCost(imgGenParams{Provider: "openai", Model: "dall-e-3", Quality: "hd", Size: "1024x1024"}, "dall-e-3", 2)
	if notice == "" {
		t.Fatal("expected non-empty notice after recordCost")
	}
	if !strings.Contains(notice, "provider=openai") || !strings.Contains(notice, "model=dall-e-3") {
		t.Errorf("notice missing provider/model: %q", notice)
	}
	if !strings.Contains(notice, "$0.1600") {
		t.Errorf("notice missing expected total for 2x $0.08 images: %q", notice)
	}

	// Unknown provider yields an "unknown" notice rather than a dollar amount.
	tool2 := &ImageGenTool{}
	if notice2 := tool2.recordCost(imgGenParams{Provider: "mystery"}, "x", 1); !strings.Contains(notice2, "unknown") {
		t.Errorf("expected unknown-price notice, got %q", notice2)
	}
}

// TestOpenAIURLImageFetchGuard drives provider-returned image URLs through
// parseOpenAIResponse, the real call path, and checks which ones fetchBytes
// downloads for a given API base. Refused URLs must never reach the server.
func TestOpenAIURLImageFetchGuard(t *testing.T) {
	pngBytes := "\x89PNG\r\n\x1a\nfake-image"
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "http://169.254.169.254/x", http.StatusFound)
			return
		}
		io.WriteString(w, pngBytes)
	}))
	defer srv.Close()

	cases := []struct {
		name     string
		base     string // "" means the test server itself
		image    string // "{srv}" is replaced by the test server URL
		wantErr  string // substring of the error; "" means success
		wantHits int32
	}{
		{
			name:     "public base refuses loopback image",
			base:     "https://api.example.com",
			image:    "{srv}/img.png",
			wantErr:  "loopback or private address",
			wantHits: 0,
		},
		{
			name:     "public base refuses localhost name",
			base:     "https://api.example.com",
			image:    strings.Replace("{srv}/img.png", "127.0.0.1", "localhost", 1),
			wantErr:  "loopback or private address",
			wantHits: 0,
		},
		{
			name:     "loopback base fetches its own image",
			image:    "{srv}/img.png",
			wantHits: 1,
		},
		{
			name:     "metadata refused under loopback base",
			image:    "http://169.254.169.254/latest/meta-data/",
			wantErr:  "link-local or cloud-metadata",
			wantHits: 0,
		},
		{
			name:     "decimal-form metadata refused",
			image:    "http://2852039166/latest/meta-data/",
			wantErr:  "link-local or cloud-metadata",
			wantHits: 0,
		},
		{
			name:     "file scheme refused",
			image:    "file:///etc/passwd",
			wantErr:  "only http and https",
			wantHits: 0,
		},
		{
			name:     "redirect to metadata refused",
			image:    "{srv}/redirect",
			wantErr:  "link-local or cloud-metadata",
			wantHits: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits.Store(0)
			base := tc.base
			if base == "" {
				base = srv.URL
			}
			image := strings.ReplaceAll(tc.image, "{srv}", srv.URL)
			body, err := json.Marshal(map[string]interface{}{
				"data": []map[string]string{{"url": image}},
			})
			if err != nil {
				t.Fatalf("marshal body: %v", err)
			}

			imgs, _, err := parseOpenAIResponse(body, base)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if len(imgs) != 1 || string(imgs[0].data) != pngBytes {
					t.Fatalf("expected the served bytes back, got %d image(s)", len(imgs))
				}
			} else {
				if err == nil {
					t.Fatalf("expected error containing %q, got none", tc.wantErr)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error %q does not contain %q", err, tc.wantErr)
				}
			}
			if got := hits.Load(); got != tc.wantHits {
				t.Fatalf("server received %d request(s), want %d", got, tc.wantHits)
			}
		})
	}
}

var _ ContextualTool = (*ImageGenTool)(nil)

// assertInsideDir fails unless path resolves to a location under dir. Symlinks
// are resolved on both sides (on darwin t.TempDir() lives under /var, which
// links to /private/var).
func assertInsideDir(t *testing.T, path, dir string) {
	t.Helper()
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("resolve dir: %v", err)
	}
	realPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("saved file missing: %v", err)
	}
	if !strings.HasPrefix(realPath, realDir+string(filepath.Separator)) {
		t.Fatalf("saved file %q is outside output dir %q", realPath, realDir)
	}
}

// TestImageGenOpencodeSessionHeader runs the opencode provider through the agent
// path (ExecuteCtx with a session-scoped context). The URL has no /v1beta, the
// key goes in x-goog-api-key, and the context's session id is the
// X-Opencode-Session header.
func TestImageGenOpencodeSessionHeader(t *testing.T) {
	var gotURL, gotKey string
	var gotSession []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.Path
		gotKey = r.Header.Get("x-goog-api-key")
		gotSession = r.Header.Values("X-Opencode-Session")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"`+tinyPNG+`"}}]}}]}`)
	}))
	defer srv.Close()

	outDir := t.TempDir()
	ctx := WithTodoScope(context.Background(), TodoScope{SessionID: "ses_opencode_test"})
	ctx = WithOpencodeSessionStamp(ctx, func(r *http.Request) {
		r.Header.Set("X-Opencode-Session", "ses_opencode_test")
	})
	tool := &ImageGenTool{}
	args, _ := json.Marshal(map[string]interface{}{
		"prompt":      "a lighthouse at dusk",
		"provider":    "opencode",
		"base_url":    srv.URL + "/zen/v1",
		"api_key":     "oc-test-key",
		"output_path": outDir,
	})
	res, err := tool.ExecuteCtx(ctx, args)
	if err != nil {
		t.Fatalf("ExecuteCtx error: %v", err)
	}
	if want := "/zen/v1/models/gemini-nano-banana-2.1:generateContent"; gotURL != want {
		t.Errorf("url = %q, want %q", gotURL, want)
	}
	if gotKey != "oc-test-key" {
		t.Errorf("api key header = %q", gotKey)
	}
	if len(gotSession) != 1 || gotSession[0] != "ses_opencode_test" {
		t.Errorf("X-Opencode-Session = %v, want [ses_opencode_test]", gotSession)
	}

	if idx := strings.Index(res, SuccessNoticeSeparator); idx >= 0 {
		res = res[idx+len(SuccessNoticeSeparator):]
	}
	var summary struct {
		Model  string `json:"model"`
		Count  int    `json:"count"`
		Images []struct {
			Path string `json:"path"`
		} `json:"images"`
	}
	if err := json.Unmarshal([]byte(res), &summary); err != nil {
		t.Fatalf("unmarshal summary: %v", err)
	}
	if summary.Model != "gemini-nano-banana-2.1" || summary.Count != 1 || len(summary.Images) != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	assertInsideDir(t, summary.Images[0].Path, outDir)
}

// TestImageGenOpencodeRefusesEmptySession: with no session id the opencode
// provider must fail before any request. Execute (no context) and a context
// with an empty scope are both covered.
func TestImageGenOpencodeRefusesEmptySession(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	args, _ := json.Marshal(map[string]interface{}{
		"prompt":      "x",
		"provider":    "opencode",
		"base_url":    srv.URL + "/zen/v1",
		"api_key":     "oc-test-key",
		"output_path": t.TempDir(),
	})
	cases := []struct {
		name string
		run  func() (string, error)
	}{
		{"Execute without context", func() (string, error) {
			return (&ImageGenTool{}).Execute(args)
		}},
		{"context with empty session id", func() (string, error) {
			return (&ImageGenTool{}).ExecuteCtx(WithTodoScope(context.Background(), TodoScope{}), args)
		}},
		{"session id but no header stamp", func() (string, error) {
			return (&ImageGenTool{}).ExecuteCtx(WithTodoScope(context.Background(), TodoScope{SessionID: "ses_x"}), args)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.run()
			ne, ok := err.(*NoticedError)
			if !ok {
				t.Fatalf("expected NoticedError, got %T: %v", err, err)
			}
			if ne.Notice == "" {
				t.Errorf("NoticedError missing Notice")
			}
		})
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("%d request(s) reached the server; an empty session must be refused before any request", n)
	}
}

// The X-Opencode-Session value is whatever the agent's stamp writes, not the
// todo-scope id: a tool call cannot send an id the chat client would not.
func TestImageGenOpencodeHeaderComesFromStamp(t *testing.T) {
	var gotSession []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSession = r.Header.Values("X-Opencode-Session")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"`+tinyPNG+`"}}]}}]}`)
	}))
	defer srv.Close()

	ctx := WithTodoScope(context.Background(), TodoScope{SessionID: "ses_todo_scope"})
	ctx = WithOpencodeSessionStamp(ctx, func(r *http.Request) {
		r.Header.Set("X-Opencode-Session", "ses_stamped")
	})
	args, _ := json.Marshal(map[string]interface{}{
		"prompt":      "a lighthouse at dusk",
		"provider":    "opencode",
		"base_url":    srv.URL + "/zen/v1",
		"api_key":     "oc-test-key",
		"output_path": t.TempDir(),
	})
	if _, err := (&ImageGenTool{}).ExecuteCtx(ctx, args); err != nil {
		t.Fatalf("ExecuteCtx error: %v", err)
	}
	if len(gotSession) != 1 || gotSession[0] != "ses_stamped" {
		t.Fatalf("X-Opencode-Session = %v, want [ses_stamped] from the stamp", gotSession)
	}
}

// TestImageGenGeminiDoesNotSendOpencodeSession: the session header is for the
// opencode provider only. A gemini call carrying a session id keeps the /v1beta
// path and sends no X-Opencode-Session.
func TestImageGenGeminiDoesNotSendOpencodeSession(t *testing.T) {
	var gotURL string
	var gotSession []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.Path
		gotSession = r.Header.Values("X-Opencode-Session")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"`+tinyPNG+`"}}]}}]}`)
	}))
	defer srv.Close()

	outDir := t.TempDir()
	ctx := WithTodoScope(context.Background(), TodoScope{SessionID: "ses_should_not_leak"})
	args, _ := json.Marshal(map[string]interface{}{
		"prompt":      "a red bicycle",
		"provider":    "gemini",
		"base_url":    srv.URL,
		"api_key":     "test-key",
		"output_path": outDir,
	})
	if _, err := (&ImageGenTool{}).ExecuteCtx(ctx, args); err != nil {
		t.Fatalf("ExecuteCtx error: %v", err)
	}
	if want := "/v1beta/models/gemini-3.1-flash-image:generateContent"; gotURL != want {
		t.Errorf("url = %q, want %q", gotURL, want)
	}
	if len(gotSession) != 0 {
		t.Errorf("gemini request carried X-Opencode-Session = %v", gotSession)
	}
}

// newWorkDirImageServer answers every request with one tiny PNG in the Gemini
// response shape.
func newWorkDirImageServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"`+tinyPNG+`"}}]}}]}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// savedImagePaths decodes the images list from an ExecuteCtx result.
func savedImagePaths(t *testing.T, res string) []string {
	t.Helper()
	if idx := strings.Index(res, SuccessNoticeSeparator); idx >= 0 {
		res = res[idx+len(SuccessNoticeSeparator):]
	}
	var summary struct {
		Images []struct {
			Path string `json:"path"`
		} `json:"images"`
	}
	if err := json.Unmarshal([]byte(res), &summary); err != nil {
		t.Fatalf("unmarshal summary: %v", err)
	}
	var paths []string
	for _, img := range summary.Images {
		paths = append(paths, img.Path)
	}
	return paths
}

// TestImageGenDefaultOutputUsesWorkDir: with no output_path the image lands in
// the session project root carried by the context, not the process cwd (which
// is the package directory under go test).
func TestImageGenDefaultOutputUsesWorkDir(t *testing.T) {
	srv := newWorkDirImageServer(t)
	root := t.TempDir()
	ctx := WithWorkDir(context.Background(), root)
	args, _ := json.Marshal(map[string]interface{}{
		"prompt":   "a cyberpunk city",
		"provider": "gemini",
		"model":    "gemini-3.1-flash-image",
		"base_url": srv.URL,
		"api_key":  "test-key",
	})
	res, err := (&ImageGenTool{}).ExecuteCtx(ctx, args)
	if err != nil {
		t.Fatalf("ExecuteCtx error: %v", err)
	}
	paths := savedImagePaths(t, res)
	if len(paths) != 1 {
		t.Fatalf("expected 1 saved image, got %v", paths)
	}
	assertInsideDir(t, paths[0], root)
}

// TestImageGenAbsoluteOutputPathInWorkDirHonoured: an absolute output_path that
// sits inside the project root is written exactly there, including a missing
// subdirectory, rather than being rebased to the bare file name.
func TestImageGenAbsoluteOutputPathInWorkDirHonoured(t *testing.T) {
	srv := newWorkDirImageServer(t)
	root := t.TempDir()
	want := filepath.Join(root, "assets", "hero.png")
	ctx := WithWorkDir(context.Background(), root)
	args, _ := json.Marshal(map[string]interface{}{
		"prompt":      "a lighthouse at dusk",
		"provider":    "gemini",
		"model":       "gemini-3.1-flash-image",
		"base_url":    srv.URL,
		"api_key":     "test-key",
		"output_path": want,
	})
	res, err := (&ImageGenTool{}).ExecuteCtx(ctx, args)
	if err != nil {
		t.Fatalf("ExecuteCtx error: %v", err)
	}
	paths := savedImagePaths(t, res)
	if len(paths) != 1 {
		t.Fatalf("expected 1 saved image, got %v", paths)
	}
	assertInsideDir(t, paths[0], root)
	got, err := os.Stat(paths[0])
	if err != nil {
		t.Fatalf("stat saved image: %v", err)
	}
	wantInfo, err := os.Stat(want)
	if err != nil {
		t.Fatalf("requested output path was not written: %v", err)
	}
	if !os.SameFile(got, wantInfo) {
		t.Errorf("saved to %q, want %q", paths[0], want)
	}
}
