package cdp

import (
	"strings"
	"testing"
)

func TestAttrsSayPassword(t *testing.T) {
	cases := []struct {
		name  string
		attrs []string
		want  bool
	}{
		{"password", []string{"name", "p", "type", "password"}, true},
		{"upper case value", []string{"TYPE", "PASSWORD"}, true},
		{"text input", []string{"type", "text", "name", "u"}, false},
		{"no type", []string{"name", "p"}, false},
		{"type value only in a later pair", []string{"name", "password"}, false},
		{"odd length tail is ignored", []string{"type", "password", "x"}, true},
		{"empty", nil, false},
	}
	for _, c := range cases {
		if got := attrsSayPassword(c.attrs); got != c.want {
			t.Errorf("%s: attrsSayPassword(%q) = %v, want %v", c.name, c.attrs, got, c.want)
		}
	}
}

func TestMaskPasswordNodesMasksOnlyPasswordTextboxes(t *testing.T) {
	nodes := []axNode{
		{NodeID: "1", Role: axValue{Value: "textbox"}, Value: axValue{Value: "user@example.com"}, BackendDOMNodeID: 10},
		{NodeID: "2", Role: axValue{Value: "textbox"}, Value: axValue{Value: "••••••"}, BackendDOMNodeID: 11, ChildIDs: []string{"3"}},
		{NodeID: "3", Role: axValue{Value: "StaticText"}, Name: axValue{Value: "••••••"}, BackendDOMNodeID: 12},
		{NodeID: "4", Role: axValue{Value: "textbox"}, Value: axValue{Value: ""}, BackendDOMNodeID: 13},
		{NodeID: "5", Role: axValue{Value: "button"}, Value: axValue{Value: "x"}, BackendDOMNodeID: 14},
		{NodeID: "6", Role: axValue{Value: "textbox"}, Value: axValue{Value: "unchecked"}},
	}
	asked := map[int64]bool{}
	maskPasswordNodes(nodes, func(id int64) bool {
		asked[id] = true
		return id == 11
	})

	if got := axString(nodes[0].Value); got != "user@example.com" {
		t.Errorf("plain textbox value = %q, want it unchanged", got)
	}
	if got := axString(nodes[1].Value); got != passwordMask {
		t.Errorf("password textbox value = %q, want %q", got, passwordMask)
	}
	if len(nodes[1].ChildIDs) != 0 {
		t.Errorf("password textbox kept children %v; its bullets would still leak the length", nodes[1].ChildIDs)
	}
	if got := axString(nodes[3].Value); got != "" {
		t.Errorf("empty textbox value = %q, want it unchanged", got)
	}
	if got := axString(nodes[4].Value); got != "x" {
		t.Errorf("button value = %q, want it unchanged", got)
	}
	if !asked[10] || asked[13] {
		t.Errorf("predicate asked for %v; want it asked for a non-empty textbox only", asked)
	}
	if got := axString(nodes[5].Value); got != passwordMask {
		t.Errorf("textbox without a backend node = %q, want the mask (unknown is treated as a password)", got)
	}
}

func TestPasswordMaskConstantsAgree(t *testing.T) {
	if passwordMaskJS != `"`+passwordMask+`"` {
		t.Fatalf("passwordMaskJS = %s, want the JSON string of %q", passwordMaskJS, passwordMask)
	}
	for name, src := range map[string]string{
		"dom shim": shimWithMask(domMaskShimSrc),
		"kit shim": shimWithMask(formKitMaskShimSrc),
	} {
		if strings.Contains(src, "__MASK__") {
			t.Errorf("%s still has the __MASK__ placeholder", name)
		}
		if !strings.Contains(src, passwordMaskJS) {
			t.Errorf("%s does not carry the mask literal", name)
		}
	}
}

func TestPageBundlesInstallTheMaskShims(t *testing.T) {
	dom := domBundle.install()
	if !strings.HasPrefix(dom, domBundleSrc) || !strings.Contains(dom, "__ocodeMasked") {
		t.Fatalf("DOM bundle install does not append the mask shim after the vendored bundle")
	}
	kit := formKit.install()
	if !strings.HasPrefix(kit, "window.__htrcliFormKit = (") || !strings.Contains(kit, "\n);\n") || !strings.Contains(kit, "passwordState") {
		t.Fatalf("form kit install does not append the passwordState shim after the kit assignment")
	}
}

func TestMaskPasswordAXFailsClosedOnDescribeError(t *testing.T) {
	// maskPasswordAX answers true when DOM.describeNode fails, so an unknown
	// node is masked. The mask must hold even when the predicate says "password"
	// for a node the walker cannot place.
	nodes := []axNode{{NodeID: "1", Role: axValue{Value: "textbox"}, Value: axValue{Value: "s3cret"}, BackendDOMNodeID: 3}}
	maskPasswordNodes(nodes, func(int64) bool { return true })
	if axString(nodes[0].Value) != passwordMask {
		t.Fatalf("value = %q, want the mask when the node cannot be checked", axString(nodes[0].Value))
	}
}
