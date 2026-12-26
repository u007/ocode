package peerctl

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxBrowserResultBytes caps the text one browser action returns to a peer.
const MaxBrowserResultBytes = 32 << 10

// BrowserCall is one browser action a peer asked for, already checked against
// the allowlist. Action is the browser tool's own action name, never the
// peer-facing one; Params are the tool's JSON parameters for it.
type BrowserCall struct {
	Peer   string
	Action string
	Tab    string
	Params map[string]any
}

// browserPeerActions is the peer allowlist: peer-facing name to the browser
// tool's action. It is explicit on purpose. An action that is not a key here
// is refused, including every action the tool has (eval, cdp, navigate, ...).
var browserPeerActions = map[string]string{
	"list":       "tabs",
	"read":       "text",
	"snapshot":   "snapshot",
	"screenshot": "screenshot",
	"find":       "find",
	"controls":   "controls",
	"click":      "click",
	"fill":       "fill",
	"type":       "type",
	"press":      "key",
	"select":     "select",
	"check":      "check",
	"scroll_to":  "scroll_to",
	"wait":       "wait",
}

// browserPeerIntArgs and browserPeerStringArgs are the only argument keys a
// peer may send. tab is not one of them: the tab comes from Request.Tab only.
// frames and then_text are not either, because they make screenshot bursts.
var (
	browserPeerIntArgs    = map[string]bool{"x": true, "y": true, "max": true, "timeout": true}
	browserPeerStringArgs = map[string]bool{"target": true, "value": true, "text": true, "key": true, "frame": true}
)

// BrowserActionNames lists the peer-facing action names, sorted.
func BrowserActionNames() []string {
	out := make([]string, 0, len(browserPeerActions))
	for name := range browserPeerActions {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// BrowserCallFor validates an OpBrowser request and builds its call. It is the
// only place a peer's action and arguments become tool parameters.
func BrowserCallFor(req Request) (BrowserCall, error) {
	action, ok := browserPeerActions[req.Action]
	if !ok {
		return BrowserCall{}, fmt.Errorf("browser_refused: action %q is not on the peer allowlist (one of: %s)",
			req.Action, strings.Join(BrowserActionNames(), ", "))
	}
	tab := strings.TrimSpace(req.Tab)
	if tab == "" {
		return BrowserCall{}, errors.New("tab is required: the tab id from ocode session info")
	}
	keys := make([]string, 0, len(req.Args))
	for k := range req.Args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	params := make(map[string]any, len(keys))
	for _, k := range keys {
		v := req.Args[k]
		switch {
		case browserPeerIntArgs[k]:
			n, err := strconv.Atoi(v)
			if err != nil {
				return BrowserCall{}, fmt.Errorf("browser arg %s must be an integer, got %q", k, v)
			}
			params[k] = n
		case browserPeerStringArgs[k]:
			params[k] = v
		default:
			return BrowserCall{}, fmt.Errorf("browser_refused: arg %q is not allowed for a peer call", k)
		}
	}
	return BrowserCall{Peer: req.From, Action: action, Tab: tab, Params: params}, nil
}

// CheckBrowserTarget refuses a browser call before it reaches the target. The
// order is the order a human would care about: no approver, then a pending ask
// (peers never answer asks), then a running turn, then the tab itself.
func CheckBrowserTarget(s SessionInfo, tab string) error {
	if !s.CanApprove {
		return fmt.Errorf("needs_approval: %s has no interactive approver", s.ID)
	}
	if s.PendingAsk != "" {
		return fmt.Errorf("session %s has a pending %s; only its human answers that, so the browser action is refused", s.ID, s.PendingAsk)
	}
	if s.TurnActive {
		return fmt.Errorf("session %s is busy: a turn is running; retry when it is idle (ocode session wait)", s.ID)
	}
	if len(s.Browser) == 0 {
		if s.BrowserNote != "" {
			return errors.New(s.BrowserNote)
		}
		return fmt.Errorf("tab %s is not on session %s's browser strip: the strip has no tabs", tab, s.ID)
	}
	ids := make([]string, 0, len(s.Browser))
	for _, t := range s.Browser {
		if t.ID == tab {
			return nil
		}
		ids = append(ids, t.ID)
	}
	return fmt.Errorf("tab %s is not on session %s's browser strip (tabs: %s)", tab, s.ID, strings.Join(ids, ", "))
}

// CapBrowserResult cuts text to MaxBrowserResultBytes on a rune boundary and says
// so, so a peer never mistakes a cut result for the whole page.
func CapBrowserResult(text string) string {
	return capResult(text, MaxBrowserResultBytes)
}

// capResult cuts text to max bytes on a rune boundary, with the visible marker.
func capResult(text string, max int) string {
	if len(text) <= max {
		return text
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + fmt.Sprintf("\n[truncated: showing the first %d of %d bytes]", cut, len(text))
}
