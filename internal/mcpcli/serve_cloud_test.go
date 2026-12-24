package mcpcli

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
)

var cloudResolverTools = []string{"resolve_permission", "answer_question", "dismiss_question"}

type cloudReply struct {
	Result struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
		IsError bool `json:"isError"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	} `json:"result"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func cloudRPC(t *testing.T, r *CloudRelay, scopes []string, body string) cloudReply {
	t.Helper()
	reply, ok := r.Handle(context.Background(), []byte(body), scopes)
	if !ok {
		t.Fatalf("%s returned no reply", body)
	}
	var out cloudReply
	if err := json.Unmarshal(reply, &out); err != nil {
		t.Fatalf("decode reply to %s: %v\n%s", body, err, reply)
	}
	return out
}

func cloudListed(t *testing.T, r *CloudRelay, scopes []string) []string {
	t.Helper()
	reply := cloudRPC(t, r, scopes, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if reply.Error != nil {
		t.Fatalf("tools/list error: %s", reply.Error.Message)
	}
	names := make([]string, 0, len(reply.Result.Tools))
	for _, tool := range reply.Result.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	return names
}

func cloudCall(name string) string {
	return `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"` + name + `","arguments":{}}}`
}

// cloudScopeTools returns the sorted allowlist tools that need exactly scopes.
func cloudScopeTools(scopes ...string) []string {
	var names []string
	for name, need := range cloudRelayScopes {
		for _, s := range scopes {
			if need == s {
				names = append(names, name)
			}
		}
	}
	sort.Strings(names)
	return names
}

// The ask resolvers need ocode:approve. Without it they are not listed and a
// direct call is refused with the missing permission named.
func TestCloudRelayResolversNeedApproveScope(t *testing.T) {
	for _, name := range cloudResolverTools {
		if cloudRelayScopes[name] != "ocode:approve" {
			t.Fatalf("%s needs ocode:approve, maps to %q", name, cloudRelayScopes[name])
		}
	}
	r := NewCloudRelay()
	scopes := []string{"ocode:read", "ocode:control"}
	for _, name := range cloudListed(t, r, scopes) {
		for _, bad := range cloudResolverTools {
			if name == bad {
				t.Fatalf("resolver %q listed without ocode:approve", bad)
			}
		}
	}
	for _, name := range cloudResolverTools {
		reply := cloudRPC(t, r, scopes, cloudCall(name))
		if reply.Error == nil || !strings.Contains(reply.Error.Message, "ocode:approve") {
			t.Fatalf("tools/call %s with read+control = %+v, want a refusal naming ocode:approve", name, reply)
		}
		if !strings.Contains(reply.Error.Message, "Reconnect") {
			t.Fatalf("refusal for %s does not tell the user to reconnect: %q", name, reply.Error.Message)
		}
	}
}

// With ocode:approve granted the resolvers are listed and their calls reach the
// unchanged run functions, which refuse bad arguments on their own.
func TestCloudRelayResolversListedWithApprove(t *testing.T) {
	r := NewCloudRelay()
	scopes := []string{"ocode:approve"}
	if got, want := cloudListed(t, r, scopes), cloudScopeTools("ocode:approve"); !reflect.DeepEqual(got, want) {
		t.Fatalf("approve-only tools = %v, want %v", got, want)
	}
	for _, name := range cloudResolverTools {
		reply := cloudRPC(t, r, scopes, cloudCall(name))
		if reply.Error != nil {
			t.Fatalf("tools/call %s with ocode:approve refused: %s", name, reply.Error.Message)
		}
		if !reply.Result.IsError || len(reply.Result.Content) == 0 {
			t.Fatalf("tools/call %s = %+v, want the run function's own argument error", name, reply.Result)
		}
		if strings.Contains(reply.Result.Content[0].Text, "needs the") {
			t.Fatalf("tools/call %s hit the scope gate despite ocode:approve: %q", name, reply.Result.Content[0].Text)
		}
	}
}

// Every scope lists exactly its own tools; all three together list the whole
// allowlist. Each allowlisted name must exist in mcpToolSpecs, so a typo cannot
// silently drop a tool.
func TestCloudRelayToolsFollowScopes(t *testing.T) {
	defined := map[string]bool{}
	for _, spec := range mcpToolSpecs() {
		defined[spec.name] = true
	}
	for name := range cloudRelayScopes {
		if !defined[name] {
			t.Fatalf("cloudRelayScopes names %q, which is not in mcpToolSpecs", name)
		}
	}

	r := NewCloudRelay()
	if got, want := cloudListed(t, r, []string{"ocode:read"}), cloudScopeTools("ocode:read"); !reflect.DeepEqual(got, want) {
		t.Fatalf("read-only tools = %v, want %v", got, want)
	}
	if got, want := cloudListed(t, r, []string{"ocode:read", "ocode:control"}), cloudScopeTools("ocode:read", "ocode:control"); !reflect.DeepEqual(got, want) {
		t.Fatalf("read+control tools = %v, want %v", got, want)
	}
	all := []string{"ocode:read", "ocode:control", "ocode:approve"}
	if got, want := cloudListed(t, r, all), cloudScopeTools(all...); !reflect.DeepEqual(got, want) {
		t.Fatalf("all-scope tools = %v, want %v", got, want)
	}
	if got := cloudListed(t, r, all); len(got) != len(cloudRelayScopes) {
		t.Fatalf("all-scope tools = %d, want the whole allowlist (%d)", len(got), len(cloudRelayScopes))
	}
}

// Missing or empty scopes, and scopes the relay does not know, serve nothing.
func TestCloudRelayNoScopesServesNothing(t *testing.T) {
	r := NewCloudRelay()
	for _, scopes := range [][]string{nil, {}, {"ocode:admin", ""}} {
		if got := cloudListed(t, r, scopes); len(got) != 0 {
			t.Fatalf("scopes %v listed %v, want no tools", scopes, got)
		}
		reply := cloudRPC(t, r, scopes, cloudCall("list_sessions"))
		if reply.Error == nil || !strings.Contains(reply.Error.Message, "ocode:read") {
			t.Fatalf("scopes %v: tools/call list_sessions = %+v, want a refusal naming ocode:read", scopes, reply)
		}
	}
}

// Concurrent calls (the relay runs one goroutine per request) must not share
// state. Run under -race.
func TestCloudRelayConcurrentCalls(t *testing.T) {
	r := NewCloudRelay()
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ok := r.Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"chatgpt"}}}`), []string{"ocode:read"}); !ok {
				t.Error("initialize returned no reply")
			}
			_, _ = r.Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`), []string{"ocode:read"})
			_, _ = r.Handle(context.Background(), []byte(cloudCall("resolve_permission")), []string{"ocode:read"})
		}()
	}
	wg.Wait()
	if got := r.from; got != "chatgpt" {
		t.Fatalf("client name after concurrent initialize = %q, want chatgpt", got)
	}
}

// The remote-session tools reach other machines through the local server, so
// they are local-only: the public cloud relay must never serve them, and
// send_message must not be widened to cover remote hosts.
func TestCloudRelayExcludesRemoteSessionTools(t *testing.T) {
	defined := map[string]bool{}
	for _, spec := range mcpToolSpecs() {
		defined[spec.name] = true
	}
	for _, name := range []string{"list_remote_sessions", "send_remote_message"} {
		if !defined[name] {
			t.Fatalf("remote tool %q is not in mcpToolSpecs; this test would pass vacuously", name)
		}
		for allowed := range cloudRelayScopes {
			if allowed == name {
				t.Fatalf("cloudRelayScopes must not contain remote tool %q", name)
			}
		}
	}
}
