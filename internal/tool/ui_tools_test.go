package tool

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func uiSpecWith(elements string, root string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"root":%q,"elements":{%s}}`, root, elements))
}

func TestValidateUISpecAcceptsWellFormedTree(t *testing.T) {
	spec := uiSpecWith(`"r":{"type":"Stack","children":["t"]},"t":{"type":"Text","props":{"text":"hi"}}`, "r")
	if err := ValidateUISpec(spec); err != nil {
		t.Fatalf("valid spec rejected: %v", err)
	}
}

func TestValidateUISpecRejections(t *testing.T) {
	many := make([]string, 0, UISpecMaxElements+1)
	for i := 0; i <= UISpecMaxElements; i++ {
		many = append(many, fmt.Sprintf(`"e%d":{"type":"Text"}`, i))
	}
	big := uiSpecWith(`"r":{"type":"Text","props":{"text":"`+strings.Repeat("x", UISpecMaxBytes)+`"}}`, "r")
	cases := []struct {
		name string
		spec json.RawMessage
		want string
	}{
		{"empty", json.RawMessage(``), ""},
		{"null", json.RawMessage(`null`), ""},
		{"bad root", uiSpecWith(`"r":{"type":"Text"}`, "missing"), "root"},
		{"dangling child", uiSpecWith(`"r":{"type":"Stack","children":["ghost"]}`, "r"), "ghost"},
		{"cycle", uiSpecWith(`"r":{"type":"Stack","children":["a"]},"a":{"type":"Stack","children":["r"]}`, "r"), "ancestor"},
		{"element without type", uiSpecWith(`"r":{"props":{}}`, "r"), "type"},
		{"too many elements", uiSpecWith(strings.Join(many, ","), "e0"), "elements"},
		{"over byte cap", big, "bytes"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateUISpec(tc.spec)
			if err == nil {
				t.Fatalf("spec accepted; want rejection")
			}
			if tc.want != "" && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v; want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestUIDefinitionsAreStaticAndNamed(t *testing.T) {
	for _, pair := range []struct {
		name string
		def  func() map[string]interface{}
	}{
		{"ui_render", func() map[string]interface{} { return UIRenderTool{}.Definition() }},
		{"ui_ask", func() map[string]interface{} { return UIAskTool{}.Definition() }},
	} {
		a, err := json.Marshal(pair.def())
		if err != nil {
			t.Fatalf("%s: marshal: %v", pair.name, err)
		}
		b, _ := json.Marshal(pair.def())
		if string(a) != string(b) {
			t.Fatalf("%s: Definition is not byte-stable across calls", pair.name)
		}
		if !IsUIToolName(pair.name) {
			t.Fatalf("%s: IsUIToolName = false", pair.name)
		}
	}
	if IsUIToolName("question") {
		t.Fatal("IsUIToolName(question) = true; question is not a ui tool")
	}
}

func TestUIAskEmitsOneKindUIElementInArray(t *testing.T) {
	out, err := UIAskTool{}.Execute(json.RawMessage(`{"spec":{"root":"r","elements":{"r":{"type":"Text"}}},"title":"Pick","hook":"save","submit_label":"Go"}`))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.HasPrefix(out, SentinelQuestionPrompt+"\n") || !strings.HasSuffix(out, SentinelWaitingForUser) {
		t.Fatalf("payload not wrapped in the question sentinel: %q", out)
	}
	body := strings.TrimSuffix(strings.TrimPrefix(out, SentinelQuestionPrompt+"\n"), "\n\n"+SentinelWaitingForUser)
	var arr []map[string]interface{}
	if err := json.Unmarshal([]byte(body), &arr); err != nil || len(arr) != 1 {
		t.Fatalf("payload is not a one-element array: %v %q", err, body)
	}
	if arr[0]["kind"] != AskKindUI || arr[0]["hook"] != "save" {
		t.Fatalf("element = %v; want kind ui and hook save", arr[0])
	}
}

func TestUIAskRejectsBadHookName(t *testing.T) {
	_, err := UIAskTool{}.Execute(json.RawMessage(`{"spec":{"root":"r","elements":{"r":{"type":"Text"}}},"title":"x","hook":"Bad Name!"}`))
	if err == nil {
		t.Fatal("hook name with spaces and punctuation accepted")
	}
}

func TestQuestionRefusesUIFields(t *testing.T) {
	for _, field := range []string{`"kind":"ui"`, `"hook":"save"`, `"spec":{}`, `"submit_label":"Go"`} {
		args := fmt.Sprintf(`{"questions":[{"header":"h","question":"q","options":[{"label":"a","description":"d"}],%s}]}`, field)
		if _, err := (QuestionTool{}).Execute(json.RawMessage(args)); err == nil {
			t.Fatalf("question accepted %s; a ui field must be refused on the question path", field)
		}
	}
}
