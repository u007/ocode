package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A text-only model on the Anthropic Messages API must never receive an image
// block for a user message: neither an attached image nor an @path token. Each
// becomes the same text stub the OpenAI builder emits, and no base64 is sent.
func TestBuildAnthropicMessages_TextOnlyStubsUserImages(t *testing.T) {
	if ModelSupportsVision("anthropic/" + textOnlyImageModel) {
		t.Fatalf("precondition: %s must be text-only", textOnlyImageModel)
	}
	dir := t.TempDir()
	pngPath := filepath.Join(dir, "pic.png")
	if err := os.WriteFile(pngPath, makePNG(t, 8, 8), 0o600); err != nil {
		t.Fatal(err)
	}

	c := &GenericClient{Provider: "anthropic", Model: textOnlyImageModel}
	msgs := []Message{
		{
			Role:    "user",
			Content: "attached shot",
			Images:  []Image{{Path: "shot.png", MIMEType: "image/png", Data: "ZmFrZS1hdHRhY2hlZC1ieXRlcw=="}},
		},
		{Role: "assistant", Content: "ok"},
		{Role: "user", Content: "and this one @" + pngPath},
	}
	out, err := c.buildAnthropicMessages(msgs)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	s := marshalForTest(t, out)

	if strings.Contains(s, `"type":"image"`) || strings.Contains(s, "media_type") || strings.Contains(s, "base64") {
		t.Fatalf("text-only anthropic request carries an image block: %s", s)
	}
	if strings.Contains(s, "ZmFrZS1hdHRhY2hlZC1ieXRlcw==") {
		t.Fatalf("attached image bytes reached the wire: %s", s)
	}
	for _, want := range []string{
		imageStubForTextModel("shot.png"),
		imageStubForTextModel(pngPath),
	} {
		if !strings.Contains(s, want) {
			t.Errorf("request is missing the stub %q: %s", want, s)
		}
	}
	if strings.Contains(s, "@"+pngPath) {
		t.Errorf("the raw @path token reached the wire: %s", s)
	}
}

// The same two user messages on a vision Claude model keep their image blocks,
// so the text-only gate does not suppress images that the model can read.
func TestBuildAnthropicMessages_VisionModelSendsUserImages(t *testing.T) {
	if !ModelSupportsVision("anthropic/claude-sonnet-5-6") {
		t.Fatal("precondition: claude-sonnet-5-6 must be a vision model")
	}
	dir := t.TempDir()
	pngPath := filepath.Join(dir, "pic.png")
	if err := os.WriteFile(pngPath, makePNG(t, 8, 8), 0o600); err != nil {
		t.Fatal(err)
	}

	c := &GenericClient{Provider: "anthropic", Model: "claude-sonnet-5-6"}
	msgs := []Message{
		{
			Role:    "user",
			Content: "attached shot",
			Images:  []Image{{Path: "shot.png", MIMEType: "image/png", Data: "ZmFrZS1hdHRhY2hlZC1ieXRlcw=="}},
		},
		{Role: "assistant", Content: "ok"},
		{Role: "user", Content: "and this one @" + pngPath},
	}
	out, err := c.buildAnthropicMessages(msgs)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	s := marshalForTest(t, out)

	if n := strings.Count(s, `"type":"image"`); n != 2 {
		t.Fatalf("vision anthropic request has %d image blocks, want 2: %s", n, s)
	}
	if !strings.Contains(s, "ZmFrZS1hdHRhY2hlZC1ieXRlcw==") {
		t.Errorf("attached image bytes missing from a vision request: %s", s)
	}
	if strings.Contains(s, "image omitted") {
		t.Errorf("vision request carries a text-only stub: %s", s)
	}
}
