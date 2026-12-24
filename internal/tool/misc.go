package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/skill"
)

const (
	SentinelQuestionPrompt = "QUESTION_PROMPT:"
	SentinelWaitingForUser = "WAITING_FOR_USER_RESPONSE"
	SentinelPermissionAsk  = "PERMISSION_ASK:"
)

// QuestionDismissedResult is the tool result written in place of an unanswered
// `question` prompt when the user dismisses it (web/desktop Cancel, TUI Esc).
// It deliberately carries no sentinel, so the transcript stops reading as a
// pending ask (no dialog reopens on reload/reconcile) while the model still
// learns that the question went unanswered when the next turn runs. The turn
// is NOT resumed on dismissal — the user's next message starts a fresh turn.
// The web transcript card can reopen a dismissed question, and POST
// /api/questions accepts the answer while the dismissed result is still the
// trailing tool round.
const QuestionDismissedResult = "The user dismissed the question prompt without answering."

// ToolCancelledResult is the tool result written for a tool call that the user
// interrupted (Stop / Escape) before it produced a result of its own.
//
// It exists because an assistant tool_call with no matching tool message is an
// ORPHAN: every surface renders it as still in flight (the web ToolBlock shows
// a pulsing "running…" because resultContent is undefined), and
// Agent.recoverOrphanedToolCalls RE-EXECUTES it on the next turn — so a tool
// the user deliberately stopped silently ran again. Answering every call keeps
// the transcript protocol-valid and the round terminal.
//
// Like QuestionDismissedResult it carries no sentinel prefix on purpose: a new
// prefix would have to be threaded through every consumer that pattern-matches
// tool content (web isSentinelToolContent hides PERMISSION_ASK/QUESTION_PROMPT,
// tool.UnansweredAsk keys dialogs off them) and a mismatch in any one of them
// would suppress the block or fake a dialog. Plain prose needs no such
// coordination — any non-empty content already clears "pending".
const ToolCancelledResult = "Cancelled by the user before this tool call finished. It did not complete; do not assume any result."

type SkillTool struct{}

func (t SkillTool) Name() string        { return "skill" }
func (t SkillTool) Description() string { return "Load a skill definition" }
func (t SkillTool) Parallel() bool      { return true }
func (t SkillTool) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name":        "skill",
		"description": "Load a skill definition from a SKILL.md file",
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name": map[string]interface{}{
					"type":        "string",
					"description": "Name of the skill to load",
				},
			},
			"required": []string{"name"},
		},
	}
}

func (t SkillTool) Execute(args json.RawMessage) (string, error) {
	return t.ExecuteCtx(context.Background(), args)
}

// ExecuteCtx resolves the skill against the session's project root carried
// by WithWorkDir — not the process cwd, which is "/" for the desktop app — and
// returns it with its base directory (skill.ForModel).
func (t SkillTool) ExecuteCtx(ctx context.Context, args json.RawMessage) (string, error) {
	var params struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}

	if strings.Contains(params.Name, "/") || strings.Contains(params.Name, "\\") || strings.Contains(params.Name, "..") {
		return "", fmt.Errorf("invalid skill name %q", params.Name)
	}

	s, err := skill.LoadEnabledSkillForRoot(params.Name, workDirFromContext(ctx))
	if err != nil {
		return "", err
	}
	if s == nil {
		return "", fmt.Errorf("skill %s not found", params.Name)
	}

	return s.ForModel(), nil
}

// SkillAliasTool registers "load_skill" as an alias for SkillTool. Models
// (including Claude Code itself, which names its own skill tool "Skill")
// sometimes guess this name instead of "skill" — register it so that guess
// works instead of tripping the unregistered-tool hallucination guard.
type SkillAliasTool struct{ SkillTool }

func (t SkillAliasTool) Name() string { return "load_skill" }
func (t SkillAliasTool) Definition() map[string]interface{} {
	def := t.SkillTool.Definition()
	def["name"] = "load_skill"
	return def
}

type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

type QuestionPrompt struct {
	Header   string           `json:"header"`
	Question string           `json:"question"`
	Options  []QuestionOption `json:"options"`
	Multiple bool             `json:"multiple"`
	// Kind is "ui" for the one element of a model-composed UI ask (ui_ask), and
	// absent or "question" for a question. Spec, Hook and SubmitLabel are set only
	// on a ui element. All four are omitted when empty, so a question's bytes do
	// not change. The `question` tool refuses them (see QuestionTool.Execute).
	Kind        string          `json:"kind,omitempty"`
	Spec        json.RawMessage `json:"spec,omitempty"`
	Hook        string          `json:"hook,omitempty"`
	SubmitLabel string          `json:"submit_label,omitempty"`
}

// QuestionOptionIsCustom reports whether a question option is the free-text
// escape hatch: "something else", "other", "own answer" or "custom". Such an
// option is answered by typing, so the TUI renders it as the text row and the
// auto-continue judge never offers it. This is the one definition both use.
func QuestionOptionIsCustom(label string) bool {
	lower := strings.ToLower(strings.TrimSpace(label))
	return strings.Contains(lower, "something else") || strings.Contains(lower, "other") || strings.Contains(lower, "own answer") || strings.Contains(lower, "custom")
}

// QuestionAnswer is a single selected answer to a QuestionPrompt. It is the
// shared wire type between the agent, the TUI, the web UI, and external clients
// (e.g. the Telegram bot) so every surface submits answers identically.
type QuestionAnswer struct {
	Label  string `json:"label"`
	Text   string `json:"text,omitempty"`
	Custom bool   `json:"custom,omitempty"`
}

// QuestionAnswerSet is the full answer to one QuestionPrompt: every selected
// option (multiple when the prompt allows it). It is the RC bridge wire type so
// multi-question prompts and multi-select questions survive end-to-end, instead
// of collapsing to a single answer per question.
type QuestionAnswerSet struct {
	Header   string           `json:"header,omitempty"`
	Question string           `json:"question"`
	Answers  []QuestionAnswer `json:"answers"`
}

type QuestionTool struct{}

func (t QuestionTool) Name() string        { return "question" }
func (t QuestionTool) Description() string { return "Ask the user questions during execution" }
func (t QuestionTool) Parallel() bool      { return false }
func (t QuestionTool) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name":        "question",
		"description": "Ask the user one or more questions with selectable options. Users can pick from options or type a custom answer. Returns the user's selections.",
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"questions": map[string]interface{}{
					"type": "array",
					"items": map[string]interface{}{
						"type": "object",
						"properties": map[string]interface{}{
							"header": map[string]interface{}{
								"type":        "string",
								"description": "Very short label (max 30 chars) shown as the question header.",
							},
							"question": map[string]interface{}{
								"type":        "string",
								"description": "The full question text shown to the user.",
							},
							"options": map[string]interface{}{
								"type": "array",
								"items": map[string]interface{}{
									"type": "object",
									"properties": map[string]interface{}{
										"label": map[string]interface{}{
											"type":        "string",
											"description": "Display text for the option (1-5 words, concise).",
										},
										"description": map[string]interface{}{
											"type":        "string",
											"description": "Explanation of what selecting this option does.",
										},
									},
									"required": []string{"label", "description"},
								},
								"description": "Available choices. A 'Type your own answer' option is added automatically.",
							},
							"multiple": map[string]interface{}{
								"type":        "boolean",
								"description": "Allow selecting multiple choices (default: false).",
							},
						},
						"required": []string{"question", "header", "options"},
					},
					"description": "One or more questions to ask the user.",
				},
			},
			"required": []string{"questions"},
		},
	}
}

func (t QuestionTool) Execute(args json.RawMessage) (string, error) {
	var params struct {
		Questions []QuestionPrompt `json:"questions"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}

	if len(params.Questions) == 0 {
		return "", fmt.Errorf("at least one question is required")
	}
	// A ui element can only come from ui_ask. Letting the question tool set one
	// would turn a question into a model-composed form with no validation.
	for _, q := range params.Questions {
		if (q.Kind != "" && q.Kind != AskKindQuestion) || len(q.Spec) > 0 || q.Hook != "" || q.SubmitLabel != "" {
			return "", fmt.Errorf("question prompts cannot set kind, spec, hook or submit_label; use ui_ask for a model-composed form")
		}
	}

	var b strings.Builder
	b.WriteString(SentinelQuestionPrompt + "\n")
	data, _ := json.Marshal(params.Questions)
	b.Write(data)
	b.WriteString("\n\n" + SentinelWaitingForUser)

	return b.String(), nil
}

// AskKindQuestion and AskKindUI tag the payload of a QUESTION_PROMPT ask. A
// question's payload is the bare JSON array the `question` tool has always
// written, so its bytes do not change; a ui ask's payload is a JSON object with
// kind "ui". One sentinel serves both, so every consumer that keys on the prefix
// (UnansweredAsk, the TUI, the web transcript filter) keeps seeing one ask family.
const (
	AskKindQuestion = "question"
	AskKindUI       = "ui"
)

// UI spec limits. One validator (ValidateUISpec) applies them to ui_render,
// ui_ask and any result_spec a hook returns.
const (
	UISpecMaxElements     = 200
	UISpecMaxBytes        = 64 << 10
	UITitleMaxBytes       = 200
	UISubmitLabelMaxBytes = 64
	UIHookNameMaxBytes    = 64
)

// UICatalogComponents and UICatalogActions are the vocabulary a model may use
// in a ui spec. The web catalog (web/src/components/Chat/genui/catalog.ts) must
// list exactly these names; catalog.drift.test.ts enforces it.
var (
	UICatalogComponents = []string{"Badge", "Button", "Card", "Checkbox", "Divider", "Heading", "Link", "Select", "Stack", "Text", "TextArea", "TextField"}
	UICatalogActions    = []string{"open_link", "submit"}
)

// IsUIToolName reports whether name is one of the model-composed UI tools. Those
// tools are main-agent only and are excluded from headless and side-query loops.
func IsUIToolName(name string) bool {
	return name == "ui_render" || name == "ui_ask"
}

// DropUITools returns tools without the model-composed UI tools. Every headless
// agent builder (no web session to render a form) uses it, so the exclusion is
// one rule rather than a copy per call site. The result is a new slice: the
// caller's slice is never written to, so it can still be read after the call.
func DropUITools(tools []Tool) []Tool {
	kept := make([]Tool, 0, len(tools))
	for _, t := range tools {
		if !IsUIToolName(t.Name()) {
			kept = append(kept, t)
		}
	}
	return kept
}

// uiSpecElement is the structural view of one element in a flat spec.
type uiSpecElement struct {
	Type     string                     `json:"type"`
	Props    json.RawMessage            `json:"props"`
	Children []string                   `json:"children"`
	On       map[string]json.RawMessage `json:"on"`
}

// ValidateUISpec checks the structure of a json-render flat spec: a JSON object
// whose root names an element, whose elements object holds at most
// UISpecMaxElements entries, whose every element has a type and resolvable
// children, whose reachable graph is acyclic, and whose bytes stay under
// UISpecMaxBytes. It also checks the vocabulary: each element's type must be in
// UICatalogComponents, each event's action in UICatalogActions, and a $bindState
// on a bindable prop must not point at an initial state value of the wrong kind.
// requireBinding (true for ui_ask) rejects bindable components with no binding.
// Anything the catalog cannot express is an error the model can fix.
func ValidateUISpec(raw json.RawMessage, requireBinding ...bool) error {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return fmt.Errorf("spec is required")
	}
	if len(raw) > UISpecMaxBytes {
		return fmt.Errorf("spec is %d bytes; the limit is %d", len(raw), UISpecMaxBytes)
	}
	var spec struct {
		Root     string                     `json:"root"`
		Elements map[string]json.RawMessage `json:"elements"`
		State    json.RawMessage            `json:"state"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		return fmt.Errorf("spec must be a JSON object with root and elements: %w", err)
	}
	var state map[string]json.RawMessage
	if len(spec.State) > 0 && strings.TrimSpace(string(spec.State)) != "null" {
		if err := json.Unmarshal(spec.State, &state); err != nil {
			return fmt.Errorf("spec.state must be an object: %w", err)
		}
	}
	if len(spec.Elements) == 0 {
		return fmt.Errorf("spec.elements must hold at least one element")
	}
	if len(spec.Elements) > UISpecMaxElements {
		return fmt.Errorf("spec has %d elements; the limit is %d", len(spec.Elements), UISpecMaxElements)
	}
	if spec.Root == "" {
		return fmt.Errorf("spec.root is required")
	}
	if _, ok := spec.Elements[spec.Root]; !ok {
		return fmt.Errorf("spec.root %q names no element", spec.Root)
	}
	// Elements are visited in id order so the first error is the same every run.
	for _, id := range slices.Sorted(maps.Keys(spec.Elements)) {
		raw := spec.Elements[id]
		if id == "" {
			return fmt.Errorf("element ids must not be empty")
		}
		var el uiSpecElement
		if err := json.Unmarshal(raw, &el); err != nil {
			return fmt.Errorf("element %q: %w", id, err)
		}
		if el.Type == "" {
			return fmt.Errorf("element %q has no type", id)
		}
		if !slices.Contains(UICatalogComponents, el.Type) {
			return fmt.Errorf("element %q has type %q, which is not a catalog component (%s)", id, el.Type, strings.Join(UICatalogComponents, ", "))
		}
		var props map[string]json.RawMessage
		if p := strings.TrimSpace(string(el.Props)); p != "" && p != "null" {
			if err := json.Unmarshal(el.Props, &props); err != nil {
				return fmt.Errorf("element %q: props must be an object: %w", id, err)
			}
		}
		require := len(requireBinding) > 0 && requireBinding[0]
		if err := checkUIElementBindings(id, el.Type, props, state, require); err != nil {
			return err
		}
		if err := checkUIElementActions(id, el.On); err != nil {
			return err
		}
		for _, child := range el.Children {
			if _, ok := spec.Elements[child]; !ok {
				return fmt.Errorf("element %q lists child %q, which is not in elements", id, child)
			}
		}
	}
	return validateUISpecAcyclic(spec.Root, spec.Elements)
}

// validateUISpecAcyclic rejects a cycle reachable from root. A cycle would make
// the renderer recurse without end.
func validateUISpecAcyclic(root string, elements map[string]json.RawMessage) error {
	const (
		inProgress = iota + 1
		done
	)
	marks := make(map[string]int, len(elements))
	var visit func(id string) error
	visit = func(id string) error {
		switch marks[id] {
		case inProgress:
			return fmt.Errorf("element %q is its own ancestor", id)
		case done:
			return nil
		}
		marks[id] = inProgress
		var el uiSpecElement
		if err := json.Unmarshal(elements[id], &el); err != nil {
			return fmt.Errorf("element %q: %w", id, err)
		}
		for _, child := range el.Children {
			if err := visit(child); err != nil {
				return err
			}
		}
		marks[id] = done
		return nil
	}
	return visit(root)
}

// ValidUIHookName reports whether name is a legal ui hook name. It delegates to
// config.ValidUIHookName, the rule that keys ui.hooks in the user's config, so
// the name a model asks for and the name the config defines cannot disagree.
func ValidUIHookName(name string) bool {
	return config.ValidUIHookName(name)
}

// validateUIFields checks the non-spec arguments shared by ui_render and ui_ask.
func validateUIFields(title, hook, submitLabel string) error {
	if len(title) > UITitleMaxBytes {
		return fmt.Errorf("title is %d bytes; the limit is %d", len(title), UITitleMaxBytes)
	}
	if len(submitLabel) > UISubmitLabelMaxBytes {
		return fmt.Errorf("submit_label is %d bytes; the limit is %d", len(submitLabel), UISubmitLabelMaxBytes)
	}
	if hook != "" && !ValidUIHookName(hook) {
		return fmt.Errorf("hook %q must be 1-%d characters of a-z, 0-9, '-' or '_'", hook, UIHookNameMaxBytes)
	}
	return nil
}

// uiSpecParameter is the schema of the spec argument. Built from the catalog
// constants, so the description is deterministic and cacheable.
func uiSpecParameter() map[string]interface{} {
	return map[string]interface{}{
		"type": "object",
		"description": "A json-render flat spec: {\"root\": \"<element id>\", \"elements\": {\"<id>\": {\"type\": \"<component>\", \"props\": {...}, \"children\": [\"<id>\"]}}, \"state\": {\"<key>\": <initial value>}}. " +
			"Components: " + strings.Join(UICatalogComponents, ", ") + ". Actions: " + strings.Join(UICatalogActions, ", ") + ". " +
			"Bind an input with props.<prop>.$bindState (e.g. props.value.$bindState for TextField/TextArea/Select, props.checked.$bindState for Checkbox); a top-level props.$bindState is rejected. " +
			"At most 200 elements and 64 KB; children must name existing elements; no cycles.",
	}
}

// UIRenderTool shows a model-composed UI card in the chat. It does not pause the
// turn: the spec lives in this call's arguments and the web renders it from the
// assistant's tool call.
type UIRenderTool struct{}

func (t UIRenderTool) Name() string        { return "ui_render" }
func (t UIRenderTool) Description() string { return "Render a model-composed UI card in the chat" }
func (t UIRenderTool) Parallel() bool      { return true }
func (t UIRenderTool) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name":        "ui_render",
		"description": "Show a small interactive UI (a json-render flat spec) in the chat without waiting for an answer. Use it to present a summary, a table, or a status card. The spec is checked for structure only.",
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"spec":  uiSpecParameter(),
				"title": map[string]interface{}{"type": "string", "description": "Short heading shown above the card (max 200 bytes)."},
			},
			"required": []string{"spec"},
		},
	}
}

func (t UIRenderTool) Execute(args json.RawMessage) (string, error) {
	var params struct {
		Spec  json.RawMessage `json:"spec"`
		Title string          `json:"title"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}
	if err := ValidateUISpec(params.Spec, false); err != nil {
		return "", fmt.Errorf("ui_render: %w", err)
	}
	if err := validateUIFields(params.Title, "", ""); err != nil {
		return "", fmt.Errorf("ui_render: %w", err)
	}
	return "UI rendered in the chat.", nil
}

// UIAskTool shows a model-composed UI and BLOCKS the turn until the user submits
// it, the same way the question tool does. The result is the user's answers,
// plus the output of the named answer hook when one is configured.
type UIAskTool struct{}

func (t UIAskTool) Name() string        { return "ui_ask" }
func (t UIAskTool) Description() string { return "Ask the user through a model-composed UI form." }
func (t UIAskTool) Parallel() bool      { return false }
func (t UIAskTool) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name":        "ui_ask",
		"description": "Show an interactive form (a json-render flat spec whose state holds the input values) and wait for the user to submit it. Returns the submitted state. Use ui_render instead when no answer is needed. Example: {\"spec\":{\"root\":\"card\",\"state\":{\"name\":\"\",\"rating\":\"5\"},\"elements\":{\"card\":{\"type\":\"Card\",\"children\":[\"name\",\"rating\"]},\"name\":{\"type\":\"TextField\",\"children\":[],\"props\":{\"label\":\"Name\",\"value\":{\"$bindState\":\"/name\"}}},\"rating\":{\"type\":\"Select\",\"children\":[],\"props\":{\"label\":\"Rating\",\"value\":{\"$bindState\":\"/rating\"},\"options\":[{\"value\":\"5\",\"label\":\"5 stars\"}]}}}},\"title\":\"Feedback\",\"submit_label\":\"Submit\"}. Bind inputs with props.<prop>.$bindState (e.g. props.value.$bindState for TextField/TextArea/Select); a top-level props.$bindState is rejected.",
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"spec":         uiSpecParameter(),
				"title":        map[string]interface{}{"type": "string", "description": "Short heading shown above the form (max 200 bytes)."},
				"hook":         map[string]interface{}{"type": "string", "description": "Optional name of an answer hook configured by the user (a-z, 0-9, '-', '_'). The model cannot set the command."},
				"submit_label": map[string]interface{}{"type": "string", "description": "Text for the submit button (max 64 bytes)."},
			},
			"required": []string{"spec"},
		},
	}
}

func (t UIAskTool) Execute(args json.RawMessage) (string, error) {
	var params struct {
		Spec        json.RawMessage `json:"spec"`
		Title       string          `json:"title"`
		Hook        string          `json:"hook"`
		SubmitLabel string          `json:"submit_label"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}
	if err := ValidateUISpec(params.Spec, true); err != nil {
		return "", fmt.Errorf("ui_ask: %w", err)
	}
	if err := validateUIFields(params.Title, params.Hook, params.SubmitLabel); err != nil {
		return "", fmt.Errorf("ui_ask: %w", err)
	}
	// The payload stays the question tool's JSON array: one element, kind "ui".
	// Every pending-ask reader parses this tool result, so the spec and hook
	// travel here, copied from the arguments.
	data, err := json.Marshal([]QuestionPrompt{{
		Kind:        AskKindUI,
		Header:      params.Title,
		Options:     []QuestionOption{},
		Spec:        params.Spec,
		Hook:        params.Hook,
		SubmitLabel: params.SubmitLabel,
	}})
	if err != nil {
		return "", fmt.Errorf("ui_ask: %w", err)
	}
	var b strings.Builder
	b.WriteString(SentinelQuestionPrompt + "\n")
	b.Write(data)
	b.WriteString("\n\n" + SentinelWaitingForUser)
	return b.String(), nil
}
