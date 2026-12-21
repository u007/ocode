package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// lcxCapture records what a fake TypeSafe server received: the long-context
// header value and the raw request body, one entry per request.
type lcxCapture struct {
	mu      sync.Mutex
	headers []string
	bodies  [][]byte
}

func (c *lcxCapture) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.bodies)
}

// lcxServer answers every request with a valid noul answer and captures it.
func lcxServer(t *testing.T) (*httptest.Server, *lcxCapture) {
	t.Helper()
	capt := &lcxCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		capt.mu.Lock()
		capt.headers = append(capt.headers, r.Header.Get(TypesafeLongContextHeader))
		capt.bodies = append(capt.bodies, raw)
		capt.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"jev","answers":{"q":{"type":"noul","noul":0.9,"confidence":0.9}},"usage":{}}`))
	}))
	t.Cleanup(srv.Close)
	return srv, capt
}

// lcxQuestions is the one-question set every request in these tests sends.
func lcxQuestions() map[string]TypesafeQuestion {
	return map[string]TypesafeQuestion{"q": {Type: "noul", Instructions: "done?"}}
}

// lcxBodyState decodes a captured request body and returns its state object.
func lcxBodyState(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode captured body: %v", err)
	}
	state, ok := body["state"].(map[string]any)
	if !ok {
		t.Fatalf("captured body has no state object: %s", raw[:min(len(raw), 200)])
	}
	return state
}

// lcxFiller returns a state whose only bulk is a non-bulky key, so projection
// cannot clip it and the state is either sent whole or refused.
func lcxFiller(n int) map[string]any {
	return map[string]any{"tool": "write", "filler": strings.Repeat("x", n)}
}

// lcxBulky returns a state whose bulk sits in an allowlisted bulky key, so
// projection can clip it.
func lcxBulky(n int) map[string]any {
	return map[string]any{"tool": "write", "content": strings.Repeat("x", n)}
}

func TestLongContext_1_16_SmallStateUnchanged(t *testing.T) {
	srv, capt := lcxServer(t)
	c := newTypesafeClient("k", "jev-1.16.0", srv.URL)
	state := map[string]any{"tool": "bash", "command": "ls -la"}

	if _, err := c.DecideCtx(context.Background(), state, lcxQuestions()); err != nil {
		t.Fatalf("DecideCtx: %v", err)
	}
	if capt.count() != 1 {
		t.Fatalf("requests = %d, want 1", capt.count())
	}
	if capt.headers[0] != "" {
		t.Fatalf("long-context header = %q on a small state, want none", capt.headers[0])
	}
	want, err := json.Marshal(map[string]any{
		"state":     state,
		"model":     "jev-1.16.0",
		"questions": lcxQuestions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(capt.bodies[0], want) {
		t.Fatalf("small-state body changed:\n got %s\nwant %s", capt.bodies[0], want)
	}
}

func TestLongContext_1_16_200KBStateSendsHeaderAndNoProjection(t *testing.T) {
	srv, capt := lcxServer(t)
	c := newTypesafeClient("k", "jev-1.16.0", srv.URL)
	state := lcxFiller(200_000)

	if _, err := c.DecideCtx(context.Background(), state, lcxQuestions()); err != nil {
		t.Fatalf("DecideCtx on a 200 KB state: %v", err)
	}
	if capt.count() != 1 {
		t.Fatalf("requests = %d, want 1", capt.count())
	}
	if capt.headers[0] != "true" {
		t.Fatalf("long-context header = %q, want true", capt.headers[0])
	}
	sent := lcxBodyState(t, capt.bodies[0])
	if _, ok := sent[stateProjectionKey]; ok {
		t.Fatalf("200 KB state was projected; long context must send it whole")
	}
	if got := len(sent["filler"].(string)); got != 200_000 {
		t.Fatalf("filler sent as %d bytes, want 200000 (whole)", got)
	}
}

// lcxDigits returns a state whose bulk is digits, a non-bulky key, so it is sent
// whole. Digit lists are the densest content measured (about 1 byte per token).
func lcxDigits(n int) map[string]any {
	return map[string]any{"tool": "write", "digits": strings.Repeat("1234567890", n/10)}
}

// lcxManyQuestions returns n noul questions of instrLen bytes each, so the
// question set alone can push a request past the long-context threshold.
func lcxManyQuestions(n, instrLen int) map[string]TypesafeQuestion {
	out := make(map[string]TypesafeQuestion, n)
	for i := 0; i < n; i++ {
		out[fmt.Sprintf("q%02d", i)] = TypesafeQuestion{Type: "noul", Instructions: strings.Repeat("a", instrLen)}
	}
	return out
}

func TestLongContext_1_16_DigitDenseStateOver28KBSendsHeader(t *testing.T) {
	srv, capt := lcxServer(t)
	c := newTypesafeClient("k", "jev-1.16.0", srv.URL)

	if _, err := c.DecideCtx(context.Background(), lcxDigits(30_000), lcxQuestions()); err != nil {
		t.Fatalf("DecideCtx: %v", err)
	}
	if capt.headers[0] != "true" {
		t.Fatalf("long-context header = %q for a 30 KB digit state, want true", capt.headers[0])
	}
	sent := lcxBodyState(t, capt.bodies[0])
	if _, ok := sent[stateProjectionKey]; ok {
		t.Fatalf("30 KB digit state was projected; it is under the 256 KB budget and must be sent whole")
	}
}

func TestLongContext_1_16_SmallStateManyQuestionsSendHeader(t *testing.T) {
	srv, capt := lcxServer(t)
	c := newTypesafeClient("k", "jev-1.16.0", srv.URL)
	questions := lcxManyQuestions(40, 1500) // about 60 KB of questions, state is tiny
	state := map[string]any{"tool": "bash", "command": "ls -la"}

	if _, err := c.DecideCtx(context.Background(), state, questions); err != nil {
		t.Fatalf("DecideCtx: %v", err)
	}
	if capt.headers[0] != "true" {
		t.Fatalf("long-context header = %q for a small state with 60 KB of questions, want true", capt.headers[0])
	}
	sent := lcxBodyState(t, capt.bodies[0])
	if len(sent) != len(state) {
		t.Fatalf("small state was altered: sent %v", sent)
	}
}

func TestLongContext_1_16_StatePlusLongestQuestionOver28KBSendsHeader(t *testing.T) {
	srv, capt := lcxServer(t)
	c := newTypesafeClient("k", "jev-1.16.0", srv.URL)
	state := lcxDigits(27_500) // about 27.5 KB of state
	questions := map[string]TypesafeQuestion{
		"q": {Type: "noul", Instructions: strings.Repeat("a", 1000)}, // about 1 KB
	}

	if _, err := c.DecideCtx(context.Background(), state, questions); err != nil {
		t.Fatalf("DecideCtx: %v", err)
	}
	if capt.headers[0] != "true" {
		t.Fatalf("long-context header = %q for state + longest question over 28 KB, want true", capt.headers[0])
	}
}

func TestLongContext_1_16_MediumQuestionsBetween28And56KBNoHeader(t *testing.T) {
	srv, capt := lcxServer(t)
	c := newTypesafeClient("k", "jev-1.16.0", srv.URL)
	questions := lcxManyQuestions(20, 1500) // about 31 KB of questions, each about 1.5 KB
	state := map[string]any{"tool": "bash", "command": "ls -la"}

	if _, err := c.DecideCtx(context.Background(), state, questions); err != nil {
		t.Fatalf("DecideCtx: %v", err)
	}
	if n := len(capt.bodies[0]); n <= 28_000 || n > 56_000 {
		t.Fatalf("test body is %d bytes, want it between 28000 and 56000 to exercise the total-body limit", n)
	}
	if capt.headers[0] != "" {
		t.Fatalf("long-context header = %q for a body between the two limits, want none", capt.headers[0])
	}
}

func TestLongContext_1_16_SmallStateLargeImageSendsNoLongContextHeader(t *testing.T) {
	srv, capt := lcxServer(t)
	c := newTypesafeClient("k", "jev-1.16.0", srv.URL)
	state := map[string]any{"tool": "view", "image": "IMG_1"}
	assets := map[string]TypesafeAsset{
		"IMG_1": {Type: "image", Format: "png", DataBase64: strings.Repeat("QUJD", 10_000)}, // 40 KB base64
	}

	if _, err := c.DecideWithAssetsCtx(context.Background(), state, lcxQuestions(), assets); err != nil {
		t.Fatalf("DecideWithAssetsCtx: %v", err)
	}
	if capt.count() != 1 {
		t.Fatalf("requests = %d, want 1", capt.count())
	}
	if capt.headers[0] != "" {
		t.Fatalf("long-context header = %q for a small text state with an image, want none", capt.headers[0])
	}
	var body map[string]any
	if err := json.Unmarshal(capt.bodies[0], &body); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["assets"]; !ok {
		t.Fatalf("image request sent no assets key: %s", capt.bodies[0][:min(len(capt.bodies[0]), 200)])
	}
}

func TestLongContext_OtherModelsNeverSendHeaderOverThreshold(t *testing.T) {
	for _, model := range []string{"jev-1.14.0", "jev-latest"} {
		t.Run(model, func(t *testing.T) {
			srv, capt := lcxServer(t)
			c := newTypesafeClient("k", model, srv.URL)
			if _, err := c.DecideCtx(context.Background(), lcxDigits(30_000), lcxManyQuestions(20, 1500)); err != nil {
				t.Fatalf("DecideCtx: %v", err)
			}
			if capt.headers[0] != "" {
				t.Fatalf("long-context header = %q for %s over the threshold, want none", capt.headers[0], model)
			}
		})
	}

	// Clef has no long-context header at all; a request over the threshold must
	// still build under the default budget.
	c := &ClefClient{Model: "@cf/cloudflare/clef-flash"}
	if _, err := c.buildBody(lcxDigits(30_000), lcxManyQuestions(20, 1500)); err != nil {
		t.Fatalf("clef buildBody over the threshold: %v", err)
	}
}

func TestLongContext_1_16_Over256KBIsClippedOrRefused(t *testing.T) {
	t.Run("bulky field is clipped with _projection and no header", func(t *testing.T) {
		srv, capt := lcxServer(t)
		c := newTypesafeClient("k", "jev-1.16.0", srv.URL)
		if _, err := c.DecideCtx(context.Background(), lcxBulky(500_000), lcxQuestions()); err != nil {
			t.Fatalf("DecideCtx: %v", err)
		}
		if capt.headers[0] != "" {
			t.Fatalf("header = %q after projection to a preview under the long-context threshold, want none", capt.headers[0])
		}
		sent := lcxBodyState(t, capt.bodies[0])
		proj, ok := sent[stateProjectionKey].(map[string]any)
		if !ok {
			t.Fatalf("clipped state carries no _projection: %v", sent[stateProjectionKey])
		}
		if proj["applied"] != true {
			t.Fatalf("_projection.applied = %v, want true", proj["applied"])
		}
	})

	t.Run("unclippable field is refused and never sent", func(t *testing.T) {
		srv, capt := lcxServer(t)
		c := newTypesafeClient("k", "jev-1.16.0", srv.URL)
		_, err := c.DecideCtx(context.Background(), lcxFiller(500_000), lcxQuestions())
		if err == nil {
			t.Fatal("500 KB unclippable state was sent; want a refusal")
		}
		if !strings.Contains(err.Error(), fmt.Sprint(decisionStateLongContextBudgetBytes)) {
			t.Fatalf("refusal names the wrong budget: %v", err)
		}
		if capt.count() != 0 {
			t.Fatalf("refused state reached the server %d time(s)", capt.count())
		}
	})
}

func TestLongContext_OtherModelsKeepDefaultBudget(t *testing.T) {
	for _, model := range []string{"jev-1.14.0", "jev-latest"} {
		t.Run(model, func(t *testing.T) {
			srv, capt := lcxServer(t)
			c := newTypesafeClient("k", model, srv.URL)

			// A 200 KB bulky state is clipped as it was before long context.
			if _, err := c.DecideCtx(context.Background(), lcxBulky(200_000), lcxQuestions()); err != nil {
				t.Fatalf("DecideCtx bulky: %v", err)
			}
			if capt.headers[0] != "" {
				t.Fatalf("header = %q for %s, want none", capt.headers[0], model)
			}
			sent := lcxBodyState(t, capt.bodies[0])
			if _, ok := sent[stateProjectionKey]; !ok {
				t.Fatalf("%s did not clip a 200 KB bulky state", model)
			}

			// A 200 KB unclippable state is refused and never sent.
			before := capt.count()
			if _, err := c.DecideCtx(context.Background(), lcxFiller(200_000), lcxQuestions()); err == nil {
				t.Fatalf("%s sent a 200 KB unclippable state; want a refusal", model)
			}
			if capt.count() != before {
				t.Fatalf("%s refused state still reached the server", model)
			}
		})
	}
}

func TestLongContext_ClefKeepsDefaultBudget(t *testing.T) {
	c := &ClefClient{Model: "@cf/cloudflare/clef-flash"}
	if got := deciderStateBudget(c); got != decisionStateBudgetBytes {
		t.Fatalf("clef budget = %d, want %d", got, decisionStateBudgetBytes)
	}

	body, err := c.buildBody(lcxBulky(200_000), lcxQuestions())
	if err != nil {
		t.Fatalf("clef buildBody on a 200 KB bulky state: %v", err)
	}
	var sent map[string]any
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatal(err)
	}
	state, _ := sent["state"].(map[string]any)
	if _, ok := state[stateProjectionKey]; !ok {
		t.Fatalf("clef did not clip a 200 KB bulky state: %v", state)
	}

	if _, err := c.buildBody(lcxFiller(200_000), lcxQuestions()); err == nil {
		t.Fatal("clef sent a 200 KB unclippable state; want a refusal")
	}
}

func TestLongContext_BudgetIsExactModelMatch(t *testing.T) {
	cases := map[string]int{
		"jev-1.16.0":   decisionStateLongContextBudgetBytes,
		"jev-1.16":     decisionStateBudgetBytes,
		"jev-1.16.0-x": decisionStateBudgetBytes,
		"jev-1.14.0":   decisionStateBudgetBytes,
		"jev-latest":   decisionStateBudgetBytes,
		"":             decisionStateBudgetBytes,
	}
	for model, want := range cases {
		if got := decisionBudgetFor(model); got != want {
			t.Errorf("decisionBudgetFor(%q) = %d, want %d", model, got, want)
		}
		if got := supportsLongContext(model); got != (model == "jev-1.16.0") {
			t.Errorf("supportsLongContext(%q) = %v", model, got)
		}
	}
}

func TestLongContext_FitTranscriptKeepsMoreWith1_16Than1_14(t *testing.T) {
	big := strings.Repeat("z", 6000)
	var kept []typesafeSelected
	kept = append(kept, typesafeSelected{msg: Message{Role: "user", Content: "orig"}, pinned: true, keep: true})
	for i := 0; i < 60; i++ {
		kept = append(kept, typesafeSelected{
			msg:    Message{Role: "assistant", Content: fmt.Sprintf("s%d %s", i, big)},
			keep:   true,
			scored: true,
			score:  float64(i) / 100,
		})
	}
	build := func(tail []Message) map[string]any {
		return map[string]any{"transcript_tail": typesafeTranscriptEntries(tail)}
	}

	c14 := &TypesafeClient{Model: "jev-1.14.0"}
	c16 := &TypesafeClient{Model: "jev-1.16.0"}
	tail14, err := fitTypesafeTranscript(kept, build, deciderStateBudget(c14))
	if err != nil {
		t.Fatalf("fit with 1.14: %v", err)
	}
	tail16, err := fitTypesafeTranscript(kept, build, deciderStateBudget(c16))
	if err != nil {
		t.Fatalf("fit with 1.16: %v", err)
	}
	if len(tail16) <= len(tail14) {
		t.Fatalf("1.16 kept %d messages, 1.14 kept %d; want 1.16 to keep more", len(tail16), len(tail14))
	}
	if got := mustMarshalledSize(t, build(tail14)); got > decisionStateBudgetBytes {
		t.Fatalf("1.14 fit is %d bytes, over the 64 KB default", got)
	}
	if got := mustMarshalledSize(t, build(tail16)); got > decisionStateLongContextBudgetBytes {
		t.Fatalf("1.16 fit is %d bytes, over the 256 KB long-context budget", got)
	}
}

// mustMarshalledSize measures the marshalled size of v, failing the test on error.
func mustMarshalledSize(t *testing.T, v any) int {
	t.Helper()
	n, err := marshalledDecisionStateSize(v)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
