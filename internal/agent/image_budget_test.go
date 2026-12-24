package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const imageBudgetMiB = 1 << 20

// imageBudgetMsg is one user message carrying one image of size bytes.
func imageBudgetMsg(content, path string, size int) Message {
	return Message{
		Role:    "user",
		Content: content,
		Images:  []Image{{Path: path, MIMEType: "image/png", Data: strings.Repeat("A", size)}},
	}
}

// imageBudgetHistory builds n user messages, each with one image of size bytes,
// with an assistant reply between them. Image k (0-based) is at index 2k.
func imageBudgetHistory(n, size int) []Message {
	out := make([]Message, 0, 2*n)
	for i := 1; i <= n; i++ {
		out = append(out, imageBudgetMsg(fmt.Sprintf("shot %d", i), fmt.Sprintf("shot-%d.png", i), size))
		if i < n {
			out = append(out, Message{Role: "assistant", Content: "ok"})
		}
	}
	return out
}

func TestCapRequestImagesUnderBudgetUnchanged(t *testing.T) {
	cases := map[string][]Message{
		"small images": {
			imageBudgetMsg("a", "a.png", 3*imageBudgetMiB),
			{Role: "assistant", Content: "ok"},
			imageBudgetMsg("b", "b.png", 3*imageBudgetMiB),
		},
		// Exactly the high mark is not over it.
		"exactly high mark": {
			imageBudgetMsg("a", "a.png", 8*imageBudgetMiB),
			{Role: "assistant", Content: "ok"},
			imageBudgetMsg("b", "b.png", 8*imageBudgetMiB),
		},
		"no images": {{Role: "user", Content: "hi"}},
		"nil":       nil,
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			got := capRequestImages(in)
			if len(in) > 0 && &got[0] != &in[0] {
				t.Fatal("expected the input slice to be returned unchanged")
			}
			if !reflect.DeepEqual(got, in) {
				t.Fatalf("expected messages unchanged")
			}
		})
	}
}

func TestCapRequestImagesOverBudgetDropsOldestToLowMark(t *testing.T) {
	// 5 x 4 MiB images, one per round, is 20 MiB: over the 16 MiB high mark.
	// Dropping the oldest until the total is at or below 8 MiB removes shot-1,
	// shot-2 and shot-3 (indices 0, 2, 4) and keeps shot-4 and shot-5.
	in := imageBudgetHistory(5, 4*imageBudgetMiB)
	in[0].Content = "" // the note must not start with a stray newline

	got := capRequestImages(in)

	wantNote := func(path string) string { return imageRemovedNote + " Path: " + path }
	if len(got[0].Images) != 0 || got[0].Content != wantNote("shot-1.png") {
		t.Errorf("shot-1: images=%d content=%q", len(got[0].Images), got[0].Content)
	}
	for _, n := range []int{2, 3} {
		idx := 2 * (n - 1)
		if len(got[idx].Images) != 0 || got[idx].Content != fmt.Sprintf("shot %d\n%s", n, wantNote(fmt.Sprintf("shot-%d.png", n))) {
			t.Errorf("shot-%d: images=%d content=%q", n, len(got[idx].Images), got[idx].Content)
		}
	}
	kept := 0
	for _, n := range []int{4, 5} {
		idx := 2 * (n - 1)
		if len(got[idx].Images) != 1 || got[idx].Content != fmt.Sprintf("shot %d", n) {
			t.Errorf("shot-%d should be kept unchanged: images=%d content=%q", n, len(got[idx].Images), got[idx].Content)
		}
		kept += len(got[idx].Images[0].Data)
	}
	if kept != 8*imageBudgetMiB {
		t.Errorf("kept bytes = %d, want %d (low mark)", kept, 8*imageBudgetMiB)
	}
}

func TestCapRequestImagesNoAssistantKeepsAll(t *testing.T) {
	// A history with no assistant message is one unseen round, so nothing in it
	// is dropped: eight 4 MiB screenshots (32 MiB) all go to the model.
	var in []Message
	for i := 1; i <= 8; i++ {
		in = append(in, imageBudgetMsg(fmt.Sprintf("shot %d", i), fmt.Sprintf("shot-%d.png", i), 4*imageBudgetMiB))
	}
	got := capRequestImages(in)
	if &got[0] != &in[0] {
		t.Fatal("nothing may be dropped from an unanswered history; input should be returned unchanged")
	}
	for i := range got {
		if len(got[i].Images) != 1 {
			t.Errorf("message %d lost its image (has %d)", i, len(got[i].Images))
		}
	}
}

func TestCapRequestImagesDropsPartiallyWithinMessage(t *testing.T) {
	big := func(path string) Image {
		return Image{Path: path, MIMEType: "image/png", Data: strings.Repeat("A", 4*imageBudgetMiB)}
	}
	// 5 x 4 MiB images, 20 MiB in total: x, y and z go (20 -> 8 MiB), p and q stay.
	// msg0 loses both of its images, msg1 loses only its first, msg2 is untouched.
	in := []Message{
		{Role: "user", Images: []Image{big(""), big("y.png")}},
		{Role: "assistant", Content: "ok"},
		{Role: "user", Content: "m1", Images: []Image{big("z.png"), big("p.png")}},
		{Role: "assistant", Content: "ok"},
		{Role: "user", Content: "m2", Images: []Image{big("q.png")}},
	}
	before := make([]Message, len(in))
	for i := range in {
		before[i] = in[i]
		before[i].Images = append([]Image(nil), in[i].Images...)
	}

	got := capRequestImages(in)

	if len(got[0].Images) != 0 {
		t.Fatalf("msg0 images = %d, want 0", len(got[0].Images))
	}
	// The first note has no Path because the dropped image has none.
	if want := imageRemovedNote + "\n" + imageRemovedNote + " Path: y.png"; got[0].Content != want {
		t.Errorf("msg0 content = %q, want %q", got[0].Content, want)
	}
	if len(got[2].Images) != 1 || got[2].Images[0].Path != "p.png" {
		t.Fatalf("msg1 images = %+v, want only p.png", got[2].Images)
	}
	if want := "m1\n" + imageRemovedNote + " Path: z.png"; got[2].Content != want {
		t.Errorf("msg1 content = %q, want %q", got[2].Content, want)
	}
	if len(got[4].Images) != 1 || got[4].Images[0].Path != "q.png" || got[4].Content != "m2" {
		t.Errorf("msg2 should be unchanged: images=%+v content=%q", got[4].Images, got[4].Content)
	}
	// A filter that reuses the input's Images backing array would move p.png
	// into slot 0 of in[2] and fail here.
	if !reflect.DeepEqual(in, before) {
		t.Fatal("capRequestImages modified the input Images backing arrays")
	}
}

func TestCapRequestImagesRoundStaysWhole(t *testing.T) {
	// Two older images, then one assistant tool call and four large tool results
	// in the same round. The fourth result takes the total to 16 MiB + 4 MiB,
	// over the high mark, but the round is never dropped: all four survive, the
	// older images go, and the total stays at 16 MiB (not over the mark).
	tool := func(id string) Message {
		return Message{Role: "tool", ToolID: id, Content: "[image file: " + id + "]",
			Images: []Image{{Path: id, MIMEType: "image/png", Data: strings.Repeat("A", 4*imageBudgetMiB)}}}
	}
	in := []Message{
		imageBudgetMsg("old-1", "old-1.png", 4*imageBudgetMiB),
		{Role: "assistant", Content: "reading"},
		imageBudgetMsg("old-2", "old-2.png", 4*imageBudgetMiB),
		{Role: "assistant", Content: "calling tools"},
		tool("r1.png"), tool("r2.png"), tool("r3.png"), tool("r4.png"),
	}
	got := capRequestImages(in)

	for _, idx := range []int{0, 2} {
		if len(got[idx].Images) != 0 {
			t.Errorf("older image at %d should be dropped, has %d", idx, len(got[idx].Images))
		}
	}
	for idx := 4; idx < 8; idx++ {
		if len(got[idx].Images) != 1 {
			t.Errorf("round image at %d should survive, has %d images", idx, len(got[idx].Images))
		}
		if got[idx].Content != in[idx].Content {
			t.Errorf("round image at %d content changed: %q", idx, got[idx].Content)
		}
	}
}

func TestCapRequestImagesKeepsOversizedNewestImage(t *testing.T) {
	// The 17 MiB image is above the high mark on its own, but it is the newest,
	// so it is kept. The older 1 MiB image is the one dropped.
	in := []Message{
		imageBudgetMsg("small", "small.png", imageBudgetMiB),
		{Role: "assistant", Content: "reading"},
		imageBudgetMsg("huge", "huge.png", 17*imageBudgetMiB),
	}
	got := capRequestImages(in)
	if len(got[0].Images) != 0 {
		t.Errorf("older image should be dropped, got %d images", len(got[0].Images))
	}
	if len(got[2].Images) != 1 || got[2].Content != "huge" {
		t.Errorf("newest oversized image should be kept: images=%d content=%q", len(got[2].Images), got[2].Content)
	}

	alone := []Message{imageBudgetMsg("huge", "huge.png", 17*imageBudgetMiB)}
	if got := capRequestImages(alone); &got[0] != &alone[0] {
		t.Error("a lone oversized image has nothing older to drop; input should be returned unchanged")
	}
}

func TestCapRequestImagesDoesNotMutateInput(t *testing.T) {
	in := imageBudgetHistory(5, 4*imageBudgetMiB)
	before := make([]Message, len(in))
	for i := range in {
		before[i] = in[i]
		before[i].Images = append([]Image(nil), in[i].Images...)
	}

	got := capRequestImages(in)
	if len(got[0].Images) != 0 {
		t.Fatal("precondition: the over-budget case must drop shot-1 in the copy")
	}
	if !reflect.DeepEqual(in, before) {
		t.Fatal("capRequestImages modified its input messages or their Images")
	}
	if len(in[0].Images) != 1 || in[0].Content != "shot 1" {
		t.Fatalf("input shot-1 changed: images=%d content=%q", len(in[0].Images), in[0].Content)
	}
}

func TestCapRequestImagesStableAsHistoryGrows(t *testing.T) {
	// 3 MiB images, one per round: the high mark is crossed at images 6, 10 and
	// 14, so the test sees several crossings and the identical-prefix stretches
	// between them.
	const total = 14
	history := imageBudgetHistory(total, 3*imageBudgetMiB)

	// A message counts as dropped when the history had an image there and the
	// capped copy has none. Assistant messages never count.
	dropped := func(out []Message, i int) bool { return len(history[i].Images) > 0 && len(out[i].Images) == 0 }
	countDropped := func(out []Message) int {
		n := 0
		for i := range out {
			if dropped(out, i) {
				n++
			}
		}
		return n
	}

	var prev []Message
	crossings := 0
	for n := 1; n <= total; n++ {
		end := 2*n - 1 // the prefix ends with the n-th image
		out := capRequestImages(history[:end])
		if dropped(out, end-1) {
			t.Fatalf("n=%d: the newest image must never be dropped", n)
		}
		if prev != nil {
			for i := 0; i < end-2; i++ {
				if len(prev[i].Images) == 0 && len(out[i].Images) != 0 {
					t.Fatalf("n=%d: message %d lost its image and got it back", n, i)
				}
			}
			if countDropped(out) == countDropped(prev) {
				// No new drop: the messages that prev already had must be byte-identical.
				if !reflect.DeepEqual(out[:len(prev)], prev) {
					t.Fatalf("n=%d: no new drop, but the capped prefix changed", n)
				}
			} else {
				crossings++
			}
		}
		prev = out
	}
	if crossings < 2 {
		t.Fatalf("crossings = %d, want at least 2 so the test covers drops", crossings)
	}
}

func TestUnexpandImageTokens(t *testing.T) {
	cases := map[string]string{
		"":                       "",
		"@":                      "@",
		"@a.png":                 "a.png",
		"look @a.PNG now":        "look a.PNG now",
		"@main.go and @b.png":    "@main.go and b.png",
		"  @a.png\t@b.txt\n":     "  a.png\t@b.txt\n",
		"@a.png\u00a0@b.jpg":     "a.png\u00a0b.jpg", // NBSP splits tokens, as strings.Fields does
		"naïve @ö.png":           "naïve ö.png",
		"me@x.png stays":         "me@x.png stays",
		"@dir/shot.webp, @x.gif": "@dir/shot.webp, x.gif", // "shot.webp," has no image extension
	}
	for in, want := range cases {
		if got := unexpandImageTokens(in); got != want {
			t.Errorf("unexpandImageTokens(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCapRequestImagesDroppedAttachmentNotReembedded(t *testing.T) {
	png := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(png, makePNG(t, 8, 8), 0o600); err != nil {
		t.Fatal(err)
	}
	// The TUI shape: the @path token stays in Content and the image is also
	// attached. The image is the oldest, so the cap drops it and its message keeps
	// only the token.
	in := []Message{
		{Role: "user", Content: "look @" + png, Images: []Image{{Path: png, MIMEType: "image/png", Data: strings.Repeat("A", 4*imageBudgetMiB)}}},
		{Role: "assistant", Content: "ok"},
	}
	for i := 1; i <= 4; i++ {
		in = append(in, imageBudgetMsg(fmt.Sprintf("shot %d", i+1), fmt.Sprintf("x%d.png", i), 4*imageBudgetMiB))
		if i < 4 {
			in = append(in, Message{Role: "assistant", Content: "ok"})
		}
	}
	capped := capRequestImages(in)
	if len(capped[0].Images) != 0 {
		t.Fatalf("precondition: the oldest image must be dropped, has %d", len(capped[0].Images))
	}
	if !strings.HasPrefix(capped[0].Content, "look "+png+"\n"+imageRemovedNote) {
		t.Fatalf("content = %q, want the un-expanded token then the note", capped[0].Content)
	}

	// Control: a message with the bare token and no images re-embeds the file.
	// That is the bug the un-expansion prevents.
	c := &GenericClient{Provider: "openai", Model: "gpt-4o"}
	control, err := c.convertToOpenAIMessages([]Message{{Role: "user", Content: "look @" + png}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(marshalForTest(t, control), "image_url") {
		t.Fatal("control: a bare @image token should produce an image_url block")
	}

	out, err := c.convertToOpenAIMessages(capped[:1])
	if err != nil {
		t.Fatal(err)
	}
	if s := marshalForTest(t, out); strings.Contains(s, "image_url") || strings.Contains(s, "data:image") {
		t.Fatalf("dropped attachment was re-embedded: %s", s)
	}

	// The kept image still converts, so the check above is not vacuous.
	kept, err := c.convertToOpenAIMessages(capped[len(capped)-1:])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(marshalForTest(t, kept), "image_url") {
		t.Fatal("a kept image must still produce an image_url block")
	}

	// The Anthropic builder shares the rule: the same dropped message must not
	// produce an image block.
	ac := &GenericClient{Provider: "anthropic", Model: "claude-sonnet-5-6"}
	aout, err := ac.buildAnthropicMessages(capped[:1])
	if err != nil {
		t.Fatal(err)
	}
	if s := marshalForTest(t, aout); strings.Contains(s, "media_type") {
		t.Fatalf("anthropic: dropped attachment was re-embedded: %s", s)
	}
}

// TestChatWithContextCapsImagesOnTheWire drives the real call site: an
// over-budget history goes through ChatWithContext to an httptest server. The
// dropped images must not reach the wire, the newest round must, and the
// caller's messages must come back unchanged.
func TestChatWithContextCapsImagesOnTheWire(t *testing.T) {
	var reqBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fw := w.(http.Flusher)
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n")
		fw.Flush()
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
		fw.Flush()
	}))
	defer srv.Close()

	// markedImage is a 4 MiB image whose bytes begin with "DATA-<name>", a marker
	// that can be searched for in the request body. The path is "<name>.png" and
	// deliberately differs, because a drop note legitimately carries the path.
	markedImage := func(name string) Image {
		marker := "DATA-" + name
		return Image{Path: name + ".png", MIMEType: "image/png",
			Data: marker + strings.Repeat("x", 4*imageBudgetMiB-len(marker))}
	}
	// Three older user images, then one tool round with two images: five
	// 4 MiB images (20 MiB) cross the high mark at the last one. The round
	// after the assistant tool call must survive; the three older images go.
	history := []Message{
		{Role: "user", Content: "first", Images: []Image{markedImage("old-a")}},
		{Role: "assistant", Content: "ok"},
		{Role: "user", Content: "second", Images: []Image{markedImage("old-b")}},
		{Role: "assistant", Content: "ok"},
		{Role: "user", Content: "third", Images: []Image{markedImage("old-c")}},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "call_1", Type: "function"}, {ID: "call_2", Type: "function"}}},
		{Role: "tool", ToolID: "call_1", Content: "[image file: d.png]", Images: []Image{markedImage("new-d")}},
		{Role: "tool", ToolID: "call_2", Content: "[image file: e.png]", Images: []Image{markedImage("new-e")}},
	}
	before := make([]Message, len(history))
	for i := range history {
		before[i] = history[i]
		before[i].Images = append([]Image(nil), history[i].Images...)
	}

	c := &GenericClient{APIKey: "test", Model: "gpt-4o", BaseURL: srv.URL, Provider: "openai"}
	if _, err := c.ChatWithContext(context.Background(), history, nil); err != nil {
		t.Fatalf("ChatWithContext: %v", err)
	}

	body := string(reqBody)
	for _, old := range []string{"DATA-old-a", "DATA-old-b", "DATA-old-c"} {
		if strings.Contains(body, old) {
			t.Errorf("dropped image bytes %s were sent in the request body", old)
		}
	}
	for _, kept := range []string{"DATA-new-d", "DATA-new-e"} {
		if !strings.Contains(body, kept) {
			t.Errorf("newest-round image bytes %s are missing from the request body", kept)
		}
	}
	if !strings.Contains(body, "old-a.png") {
		t.Error("the drop note should still name the dropped image's path")
	}
	if !reflect.DeepEqual(history, before) {
		t.Fatal("ChatWithContext changed the caller's messages")
	}
}

// TestChatWithContextCapsImagesTextOnlyModel drives a text-only OpenAI model
// through ChatWithContext. Its images go out as text stubs, never as bytes, so
// the over-budget history must not gain a removal note for images that are
// never sent.
func TestChatWithContextCapsImagesTextOnlyModel(t *testing.T) {
	if ModelSupportsVision("openai/" + textOnlyImageModel) {
		t.Fatalf("precondition: %s must be text-only", textOnlyImageModel)
	}
	var reqBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fw := w.(http.Flusher)
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n")
		fw.Flush()
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
		fw.Flush()
	}))
	defer srv.Close()

	// Five 4 MiB images cross the high mark, so the oldest would be dropped.
	history := imageBudgetHistory(5, 4*imageBudgetMiB)
	c := &GenericClient{APIKey: "test", Model: textOnlyImageModel, BaseURL: srv.URL, Provider: "openai"}
	if _, err := c.ChatWithContext(context.Background(), history, nil); err != nil {
		t.Fatalf("ChatWithContext: %v", err)
	}

	body := string(reqBody)
	if strings.Contains(body, "earlier image removed") {
		t.Errorf("text-only request carries a removal note for an image it never received: %s", body)
	}
	if !strings.Contains(body, "[image omitted: shot-5.png") {
		t.Error("the newest image should reach a text-only model as a text stub")
	}
	if len(body) > imageBudgetMiB {
		t.Errorf("request is %d bytes; a text-only model must receive no image bytes", len(body))
	}
}

// TestCapImagesForWire checks which transports the cap applies to. Each
// transport that puts user images on the wire must be capped even for a
// text-only model id; a transport that stubs images for text-only models must
// get the messages back as the same slice.
func TestCapImagesForWire(t *testing.T) {
	if ModelSupportsVision("openai/" + textOnlyImageModel) {
		t.Fatalf("precondition: %s must be text-only", textOnlyImageModel)
	}
	cases := []struct {
		name   string
		client *GenericClient
		capped bool
	}{
		{"openai vision model", &GenericClient{Provider: "openai", Model: "gpt-4o"}, true},
		{"openai text-only model stubs images", &GenericClient{Provider: "openai", Model: textOnlyImageModel}, false},
		{"google text-only model sends images", &GenericClient{Provider: "google", Model: textOnlyImageModel}, true},
		{"claude-code text-only model sends images", &GenericClient{Provider: "claude-code", Model: textOnlyImageModel}, true},
		{"anthropic vision model caps", &GenericClient{Provider: "anthropic", Model: "claude-sonnet-5-6"}, true},
		{"anthropic text-only model stubs images", &GenericClient{Provider: "anthropic", Model: textOnlyImageModel}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			history := imageBudgetHistory(5, 4*imageBudgetMiB)
			out := tc.client.capImagesForWire(history)
			capped := strings.Contains(marshalForTest(t, out), "earlier image removed")
			if capped != tc.capped {
				t.Fatalf("capped = %v, want %v", capped, tc.capped)
			}
			if !tc.capped && (len(out) == 0 || &out[0] != &history[0]) {
				t.Error("an uncapped history must come back as the same slice")
			}
		})
	}
}

// textOnlyImageModel is an id no vision heuristic matches, so ModelSupportsVision
// is false for it. TestCapImagesForWire and the text-only wire test assert that.
const textOnlyImageModel = "ocode-text-only-test"

func marshalForTest(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
