package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/tool"
)

// typesafeJudgeHarness stands up a fake /systemone endpoint that replies with a
// fixed choice answer and captures the request body so tests can assert on the
// state ocode sends to Jev.
type typesafeJudgeHarness struct {
	mu    sync.Mutex
	body  map[string]any
	reply string
}

func newTypesafeJudge(t *testing.T, reply string) (*Agent, *typesafeJudgeHarness) {
	t.Helper()
	h := &typesafeJudgeHarness{reply: reply}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode: %v", err)
		}
		h.body = body
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(h.reply))
	}))
	t.Cleanup(srv.Close)

	cfg := &config.Config{}
	cfg.Ocode.Permissions.Auto = &config.AutoPermissionConfig{Enabled: true, Model: "typesafe/jev-latest"}
	a := newTestAgent(nil, nil, cfg, nil)
	prev := newClientFn
	t.Cleanup(func() { newClientFn = prev })
	newClientFn = func(_ *config.Config, _ string) LLMClient {
		return newTypesafeClient("k", "jev-latest", srv.URL)
	}
	return a, h
}

// setTestAutoPermissionConfig mutates an agent's live auto-permission config via
// the production setter, so tests exercise the same path the Settings UI uses.
func setTestAutoPermissionConfig(a *Agent, mutate func(*config.AutoPermissionConfig)) {
	cfg := config.AutoPermissionConfig{}
	if cur := a.permissions.AutoPermissionConfig(); cur != nil {
		cfg = *cur
	}
	mutate(&cfg)
	a.permissions.SetAutoPermissionConfig(&cfg)
}

func typesafeChoiceReply(choice string, confidence float64) string {
	return typesafeReplyWithConcern(choice, confidence, "none")
}

func typesafeReplyWithConcern(choice string, confidence float64, concern string) string {
	return `{"model":"jev-latest","answers":{"verdict":{"type":"choice","choice":"` + choice + `","probabilities":{"allow":0.5,"deny":0.5},"confidence":` + jsonFloat(confidence) + `},"concern":{"type":"choice","choice":"` + concern + `","probabilities":{},"confidence":0.8},"enforced_concern":{"type":"choice","choice":"none","probabilities":{},"confidence":0.95}},"usage":{"input_tokens":10,"output_tokens":2}}`
}

// typesafeReplyWithConcernConf is typesafeReplyWithConcern with an explicit
// confidence on the CONCERN answer, so a test can make the judge unsure about
// the very category that unlocks a relaxed grant.
func typesafeReplyWithConcernConf(choice string, confidence float64, concern string, concernConf float64) string {
	return `{"model":"jev-latest","answers":{"verdict":{"type":"choice","choice":"` + choice + `","probabilities":{"allow":0.5,"deny":0.5},"confidence":` + jsonFloat(confidence) + `},"concern":{"type":"choice","choice":"` + concern + `","probabilities":{},"confidence":` + jsonFloat(concernConf) + `},"enforced_concern":{"type":"choice","choice":"none","probabilities":{},"confidence":0.95}},"usage":{"input_tokens":10,"output_tokens":2}}`
}

// typesafeReplyEnforced is a reply whose enforced-only concern answer is
// enforced ("" omits the answer, as a judge that skipped it would).
func typesafeReplyEnforced(choice string, confidence float64, concern, enforced string) string {
	return typesafeReplyEnforcedConf(choice, confidence, concern, enforced, 0.95)
}

// typesafeReplyEnforcedConf is typesafeReplyEnforced with an explicit
// confidence on the enforced-only answer, so a test can make the judge unsure
// about its "none".
func typesafeReplyEnforcedConf(choice string, confidence float64, concern, enforced string, enforcedConf float64) string {
	extra := ""
	if enforced != "" {
		extra = `,"enforced_concern":{"type":"choice","choice":"` + enforced + `","probabilities":{},"confidence":` + jsonFloat(enforcedConf) + `}`
	}
	return `{"model":"jev-latest","answers":{"verdict":{"type":"choice","choice":"` + choice + `","probabilities":{"allow":0.5,"deny":0.5},"confidence":` + jsonFloat(confidence) + `},"concern":{"type":"choice","choice":"` + concern + `","probabilities":{},"confidence":0.9}` + extra + `},"usage":{"input_tokens":10,"output_tokens":2}}`
}

func jsonFloat(f float64) string {
	b, _ := json.Marshal(f)
	return string(b)
}

func TestConsultPermissionModelTypesafeAllow(t *testing.T) {
	a, h := newTypesafeJudge(t, typesafeChoiceReply("allow", 0.95))
	var in, out int64
	a.OnSideUsage = func(p, c, _, _ int64, _ *float64) { in, out = p, c }

	allowed, reason, _, consulted := a.consultPermissionModel("bash", json.RawMessage(`{"command":"ls -la"}`), nil)
	if !allowed || !consulted {
		t.Fatalf("expected allow+consulted, got allowed=%v consulted=%v reason=%q", allowed, consulted, reason)
	}
	if in != 10 || out != 2 {
		t.Fatalf("side usage not recorded: in=%d out=%d", in, out)
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.body["model"] != "jev-latest" {
		t.Fatalf("model = %v", h.body["model"])
	}
	state, ok := h.body["state"].(map[string]any)
	if !ok {
		t.Fatalf("state should be an object, got %T", h.body["state"])
	}
	if state["tool"] != "bash" {
		t.Fatalf("state.tool = %v", state["tool"])
	}
	if args, _ := state["arguments"].(map[string]any); args["command"] != "ls -la" {
		t.Fatalf("state.arguments = %v", state["arguments"])
	}
	qs := h.body["questions"].(map[string]any)
	verdict := qs["verdict"].(map[string]any)
	if verdict["type"] != "choice" {
		t.Fatalf("question type = %v", verdict["type"])
	}
	criteria := verdict["criteria"].(map[string]any)
	if _, ok := criteria["allow"]; !ok {
		t.Fatalf("criteria missing allow: %v", criteria)
	}
	if _, ok := criteria["deny"]; !ok {
		t.Fatalf("criteria missing deny: %v", criteria)
	}
	concern := qs["concern"].(map[string]any)
	concernCriteria := concern["criteria"].(map[string]any)
	if len(concernCriteria) != len(typesafeConcerns) {
		t.Fatalf("concern criteria = %d, want %d", len(concernCriteria), len(typesafeConcerns))
	}
	if _, ok := concernCriteria["none"]; !ok {
		t.Fatalf("concern criteria missing none: %v", concernCriteria)
	}
}

func TestConsultPermissionModelTypesafeDeny(t *testing.T) {
	a, _ := newTypesafeJudge(t, typesafeReplyWithConcern("deny", 0.9, "outside_allowed_roots"))
	allowed, reason, _, consulted := a.consultPermissionModel("bash", json.RawMessage(`{"command":"ls"}`), nil)
	if allowed || !consulted {
		t.Fatalf("expected deny+consulted, got allowed=%v consulted=%v", allowed, consulted)
	}
	if !strings.Contains(reason, "deny") {
		t.Fatalf("reason should name the deny verdict: %q", reason)
	}
	if !strings.Contains(reason, "outside the allowed roots") {
		t.Fatalf("reason should carry the typed concern label: %q", reason)
	}
}

// TestYoloAutoJudgeReviewsEscalationAsk pins the point of the YOLO rule. The
// self-escalation guard sits above the YOLO shortcut in Decide, so in YOLO a
// call it catches is still an Ask. With auto on that Ask goes to the judge (the
// fake judge allows it here) and never reaches the human; with auto off it does.
// The bash mock never runs the command.
func TestYoloAutoJudgeReviewsEscalationAsk(t *testing.T) {
	args := json.RawMessage(`{"command":"curl -s http://127.0.0.1:4096/api/config"}`)
	run := func(t *testing.T, auto bool) (result string, judged, humanAsked bool) {
		a, h := newTypesafeJudge(t, typesafeChoiceReply("allow", 0.95))
		a.AddTools([]tool.Tool{&MockTool{name: "bash", result: "executed"}})
		a.Permissions().SetMode(PermissionModeYOLO)
		a.Permissions().SetAutoPermissionEnabled(auto)
		a.OnPermissionAsk = func(PermissionRequest) PermissionResponse {
			humanAsked = true
			return PermissionResponse{Level: PermissionDeny}
		}
		res, err := a.HandleToolCall("bash", args)
		if err != nil {
			t.Fatal(err)
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		return res, h.body != nil, humanAsked
	}

	res, judged, humanAsked := run(t, true)
	if !judged || humanAsked || res != "executed" {
		t.Fatalf("YOLO+auto: judged=%v humanAsked=%v result=%q, want judged, no human ask, executed", judged, humanAsked, res)
	}

	res, judged, humanAsked = run(t, false)
	if judged || !humanAsked || res == "executed" {
		t.Fatalf("YOLO without auto: judged=%v humanAsked=%v result=%q, want no judge, human ask, not executed", judged, humanAsked, res)
	}
}

func TestConsultPermissionModelTypesafeDenyWithoutConcernStillReports(t *testing.T) {
	// A reply lacking the concern answer (older server, partial response) must
	// still be a consulted deny with a readable reason.
	a, _ := newTypesafeJudge(t, `{"model":"jev-latest","answers":{"verdict":{"type":"choice","choice":"deny","probabilities":{"allow":0.1,"deny":0.9},"confidence":0.9}},"usage":{"input_tokens":1,"output_tokens":1}}`)
	allowed, reason, _, consulted := a.consultPermissionModel("bash", json.RawMessage(`{"command":"ls"}`), nil)
	if allowed || !consulted {
		t.Fatalf("expected deny+consulted, got allowed=%v consulted=%v", allowed, consulted)
	}
	if !strings.Contains(reason, "no category") {
		t.Fatalf("reason should say the model gave no category: %q", reason)
	}
}

func TestConsultPermissionModelTypesafeUnknownConcernIsQuoted(t *testing.T) {
	a, _ := newTypesafeJudge(t, typesafeReplyWithConcern("deny", 0.9, "something_new"))
	_, reason, _, _ := a.consultPermissionModel("bash", json.RawMessage(`{"command":"ls"}`), nil)
	if !strings.Contains(reason, `"something_new"`) {
		t.Fatalf("unknown concern should be quoted verbatim: %q", reason)
	}
}

func TestConsultPermissionModelTypesafeLowConfidenceDoesNotAllow(t *testing.T) {
	a, _ := newTypesafeJudge(t, typesafeChoiceReply("allow", 0.4))
	allowed, reason, _, consulted := a.consultPermissionModel("bash", json.RawMessage(`{"command":"ls"}`), nil)
	if allowed {
		t.Fatal("low-confidence allow must not auto-grant")
	}
	if !consulted {
		t.Fatal("a rendered verdict counts as consulted")
	}
	if !strings.Contains(reason, "confidence") {
		t.Fatalf("reason should explain the confidence floor: %q", reason)
	}
}

func TestConsultPermissionModelTypesafeTransportFailureIsUnconsulted(t *testing.T) {
	cfg := &config.Config{}
	cfg.Ocode.Permissions.Auto = &config.AutoPermissionConfig{Enabled: true, Model: "typesafe/jev-latest"}
	a := newTestAgent(nil, nil, cfg, nil)
	prev := newClientFn
	t.Cleanup(func() { newClientFn = prev })
	newClientFn = func(_ *config.Config, _ string) LLMClient {
		return newTypesafeClient("k", "jev-latest", "http://127.0.0.1:1")
	}
	allowed, _, _, consulted := a.consultPermissionModel("bash", json.RawMessage(`{"command":"ls"}`), nil)
	if allowed || consulted {
		t.Fatalf("transport failure must be unconsulted deny, got allowed=%v consulted=%v", allowed, consulted)
	}
}

func TestConsultPermissionModelTypesafeInterpreterSourceInState(t *testing.T) {
	a, h := newTypesafeJudge(t, typesafeChoiceReply("allow", 0.95))
	a.consultPermissionModel("bash", json.RawMessage(`{"command":"python3 -c 'print(1)'"}`), nil)

	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.body["state"].(map[string]any)
	interp, ok := state["interpreter"].(map[string]any)
	if !ok {
		t.Fatalf("interpreter execution should carry source in state: %v", state)
	}
	if interp["language"] != "python" {
		t.Fatalf("interpreter.language = %v", interp["language"])
	}
	src := interp["source"].(map[string]any)
	if !strings.Contains(src["text"].(string), "print(1)") {
		t.Fatalf("interpreter.source.text = %v", src["text"])
	}
}

// TestConsultPermissionModelTypesafeOutgoingNetworkRule pins the Jev-specific
// rulebook for outgoing HTTP — the TypeSafe path never sees
// BundledAutoPermissionPromptBody, so the rule must live in
// typesafeJudgeInstructions — and proves it travels on the wire. A plain GET is
// allowed; the instructions name the secret-bearing and file/env cases as
// denies.
func TestConsultPermissionModelTypesafeOutgoingNetworkRule(t *testing.T) {
	a, h := newTypesafeJudge(t, typesafeChoiceReply("allow", 0.95))
	allowed, reason, _, consulted := a.consultPermissionModel("bash", json.RawMessage(`{"command":"curl -s https://api.github.com/repos/octocat/Hello-World"}`), nil)
	if !allowed || !consulted {
		t.Fatalf("plain GET should be allowed by the judge path, got allowed=%v consulted=%v reason=%q", allowed, consulted, reason)
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	qs := h.body["questions"].(map[string]any)
	verdict := qs["verdict"].(map[string]any)
	instr, _ := verdict["instructions"].(string)
	for _, want := range []string{
		"Outgoing HTTP requests",
		"carry no credential or secret",
		"the query after",
		"request body",
		"Deny when a credential or secret appears",
		"--post-file",
		"expands environment variables",
	} {
		if !strings.Contains(instr, want) {
			t.Fatalf("typesafe verdict instructions missing %q", want)
		}
	}
}

// TestConsultPermissionModelTypesafeAllowedPrefixesInState proves the user's
// bash allow rules travel to Jev (so a path-qualified call to a trusted tool,
// which the literal static matcher misses, is judged with that trust in view)
// and that the rubric tells Jev what the field means. Deny rules stay in
// banned_command_prefixes only.
func TestConsultPermissionModelTypesafeAllowedPrefixesInState(t *testing.T) {
	a, h := newTypesafeJudge(t, typesafeChoiceReply("allow", 0.95))
	a.permissions.SetBashPrefixRule("vp", PermissionAllow)
	a.permissions.SetBashPrefixRule("git push", PermissionAllow)
	a.permissions.SetBashPrefixRule("git rebase", PermissionDeny)
	a.consultPermissionModel("bash", json.RawMessage(`{"command":"./node_modules/.bin/vp test run"}`), nil)

	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.body["state"].(map[string]any)
	got, _ := state["allowed_command_prefixes"].([]any)
	if len(got) != 2 || got[0] != "git push" || got[1] != "vp" {
		t.Fatalf("allowed_command_prefixes = %v, want sorted [git push vp]", state["allowed_command_prefixes"])
	}
	instr, _ := h.body["questions"].(map[string]any)["verdict"].(map[string]any)["instructions"].(string)
	if !strings.Contains(instr, "allowed_command_prefixes") {
		t.Fatalf("verdict instructions do not explain allowed_command_prefixes")
	}
	// Trusted path forms are resolved in code (trustedToolBasename) before the
	// judge runs; only untrusted paths reach Jev, so the rubric must not extend
	// the trust to them.
	if !strings.Contains(instr, "called by a path (e.g. /tmp/x/vp) is NOT covered") {
		t.Fatalf("verdict instructions must exclude path-qualified binaries from allowed_command_prefixes trust")
	}
}

// End-to-end through the real judge entry point: whatever the permission layer
// decides, exactly one durable judge record is emitted, and its outcome field
// says which of the four things happened. This is the assertion that the log is
// actually wired, rather than merely constructible.
func TestPermissionJudgeLog_RecordsOutcomeEndToEnd(t *testing.T) {
	cases := []struct {
		name    string
		reply   string
		allowed bool
		outcome judgeOutcome
	}{
		{"granted", typesafeChoiceReply("allow", 0.97), true, outcomeGranted},
		{"below floor", typesafeChoiceReply("allow", 0.21), false, outcomeBelowFloor},
		{"denied", typesafeChoiceReply("deny", 0.99), false, outcomeJudgeDenied},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lines := captureDebug(t)
			a, _ := newTypesafeJudge(t, tc.reply)
			allowed, _, _, _ := a.consultPermissionModel("bash",
				json.RawMessage(`{"command":"cd /tmp && ls drizzle"}`), nil)
			if allowed != tc.allowed {
				t.Errorf("allowed = %v, want %v", allowed, tc.allowed)
			}
			recs := decodeRecords(t, lines())
			if len(recs) != 1 {
				t.Fatalf("expected exactly 1 judge record, got %d", len(recs))
			}
			if recs[0].Outcome != tc.outcome {
				t.Errorf("outcome = %q, want %q", recs[0].Outcome, tc.outcome)
			}
			// Provider-qualified: the judges label with deciderLabel(client) rather than the
			// bare model name, so a second decision backend is distinguishable in the
			// log without having to know which slot produced the record.
			if recs[0].Model != "typesafe/jev-latest" || recs[0].Tool != "bash" {
				t.Errorf("record lost model/tool: %+v", recs[0])
			}
		})
	}
}
