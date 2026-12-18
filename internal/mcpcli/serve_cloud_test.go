package mcpcli

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// TestCloudRelayToolSetNeverIncludesAskResolvers is the hard guard for the
// self-escalation rule on the public cloud relay: the relay tool set must be
// exactly the hard-coded allowlist and must never contain an ask resolver.
func TestCloudRelayToolSetNeverIncludesAskResolvers(t *testing.T) {
	forbidden := []string{"resolve_permission", "answer_question", "dismiss_question"}
	for _, name := range cloudRelayToolNames {
		for _, bad := range forbidden {
			if name == bad {
				t.Fatalf("cloudRelayToolNames must not contain ask resolver %q", bad)
			}
		}
	}
	want := append([]string(nil), cloudRelayToolNames...)
	sort.Strings(want)

	r := NewCloudRelay()
	if got := r.ToolNames(); !reflect.DeepEqual(got, want) {
		t.Fatalf("cloud relay tools = %v, want allowlist %v", got, want)
	}

	reply, ok := r.Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if !ok {
		t.Fatal("tools/list returned no reply")
	}
	var listed struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(reply, &listed); err != nil {
		t.Fatalf("decode tools/list: %v\n%s", err, reply)
	}
	got := make([]string, 0, len(listed.Result.Tools))
	for _, tool := range listed.Result.Tools {
		got = append(got, tool.Name)
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tools/list names = %v, want allowlist %v", got, want)
	}
	for _, name := range got {
		for _, bad := range forbidden {
			if name == bad {
				t.Fatalf("tools/list exposed ask resolver %q", bad)
			}
		}
	}

	// Calling a resolver through the relay must be rejected as an unknown tool.
	for i, bad := range forbidden {
		req := `{"jsonrpc":"2.0","id":` + string(rune('0'+i+2)) + `,"method":"tools/call","params":{"name":"` + bad + `","arguments":{}}}`
		reply, ok := r.Handle(context.Background(), []byte(req))
		if !ok {
			t.Fatalf("tools/call %s returned no reply", bad)
		}
		var rpc struct {
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(reply, &rpc); err != nil {
			t.Fatalf("decode tools/call %s: %v\n%s", bad, err, reply)
		}
		if rpc.Error == nil || !strings.Contains(rpc.Error.Message, "unknown tool") {
			t.Fatalf("tools/call %s = %s, want unknown tool error", bad, reply)
		}
	}
}
