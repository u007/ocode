package cdp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
)

// Settle and Controls are the page reads the browser_run step loop makes after
// each action. Controls is a structured sibling of Snapshot: the same
// accessibility read and refusal, but JSON-shaped controls instead of text.

// ErrClientExtensionOutdated reports that the browser client's snapshot lacks a
// field Controls needs, so the client extension predates it and must be updated.
// A retry reads the same snapshot and fails the same way.
var ErrClientExtensionOutdated = errors.New("browser client extension is outdated")

// settleExpr resolves {settled} once readyState has left "loading" and quiet
// milliseconds have passed with no DOM mutation, or resolves settled=false once
// budget milliseconds have passed. Every path disconnects the observer, clears
// both timers and removes the readystatechange listener.
const settleExpr = `new Promise((resolve) => {
	const budget = %d, quiet = %d;
	let timer = null, observer = null, begun = false, finished = false;
	const onState = () => { if (document.readyState !== "loading") begin(); };
	const finish = (settled) => {
		if (finished) return;
		finished = true;
		clearTimeout(timer);
		clearTimeout(cap);
		document.removeEventListener("readystatechange", onState);
		if (observer) observer.disconnect();
		resolve({settled: settled});
	};
	const armQuiet = () => { clearTimeout(timer); timer = setTimeout(() => finish(true), quiet); };
	const begin = () => {
		if (begun || finished) return;
		begun = true;
		observer = new MutationObserver(armQuiet);
		observer.observe(document, {subtree: true, childList: true, attributes: true, characterData: true});
		armQuiet();
	};
	const cap = setTimeout(() => finish(false), budget);
	document.addEventListener("readystatechange", onState);
	onState();
})`

// navigatedAwayMessages are the CDP errors an evaluation returns when the
// document it targets is replaced while it is pending or about to start.
var navigatedAwayMessages = []string{
	"Execution context was destroyed",
	"Cannot find default execution context",
}

// controlOperations maps an accessibility role to the operations a control with
// that role offers. Each list is sorted, and a disabled control offers none.
var controlOperations = map[string][]string{
	"button":           {"click", "dblclick", "drag_refs", "hover", "scroll_to_ref"},
	"checkbox":         {"check", "scroll_to_ref", "uncheck"},
	"combobox":         {"click", "fill", "scroll_to_ref", "select_option"},
	"link":             {"click", "dblclick", "drag_refs", "hover", "scroll_to_ref"},
	"listbox":          {"click", "scroll_to_ref", "select_option"},
	"menuitem":         {"click", "drag_refs", "scroll_to_ref"},
	"menuitemcheckbox": {"click", "scroll_to_ref"},
	"menuitemradio":    {"click", "scroll_to_ref"},
	"option":           {"click", "drag_refs", "scroll_to_ref"},
	"radio":            {"check", "scroll_to_ref", "uncheck"},
	"searchbox":        {"click", "fill", "scroll_to_ref"},
	"spinbutton":       {"click", "fill", "scroll_to_ref"},
	"switch":           {"check", "scroll_to_ref", "uncheck"},
	"tab":              {"click", "drag_refs", "scroll_to_ref"},
	"textbox":          {"click", "fill", "scroll_to_ref"},
	"treeitem":         {"click", "drag_refs", "scroll_to_ref"},
}

// controlContextRoles are the roles whose named ancestors give a control its
// Context.
var controlContextRoles = map[string]bool{
	"dialog":     true,
	"form":       true,
	"group":      true,
	"heading":    true,
	"list":       true,
	"navigation": true,
	"region":     true,
	"table":      true,
}

// Control is one interactive element of the top document, as the browser_run
// decision loop reads it. Ref is valid for every element action. Box is the
// element's rectangle in CSS pixels of the viewport, nil when the element has no
// rendered box. InViewport reports whether that rectangle overlaps the viewport.
type Control struct {
	Ref        string      `json:"ref"`
	Role       string      `json:"role"`
	Label      string      `json:"label"`
	Value      string      `json:"value,omitempty"`
	States     []string    `json:"states"`
	Context    string      `json:"context,omitempty"`
	Operations []string    `json:"operations"`
	Box        *ControlBox `json:"box"`
	InViewport bool        `json:"in_viewport"`
}

// ControlBox is a rectangle in CSS pixels of the viewport.
type ControlBox struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// ControlsPage is the result of Controls. Controls holds at most
// controlsMaxElements entries in document order; Omitted counts the rest.
// ViewportText is the page's visible text, cut to viewportTextMaxChars UTF-16
// units, and ViewportTruncated says whether it was cut. ViewportWidth and
// ViewportHeight are the viewport's size in CSS pixels, the space every Box is
// in. Settled reports whether the page went quiet before the settle bound ran out.
type ControlsPage struct {
	URL               string `json:"url"`
	Title             string `json:"title"`
	Fingerprint       string `json:"fingerprint"`
	ViewportText      string `json:"viewport_text"`
	ViewportTruncated bool   `json:"viewport_truncated"`
	ViewportWidth     int    `json:"viewport_width"`
	ViewportHeight    int    `json:"viewport_height"`
	// ScrollX and ScrollY are the document's scroll offset in CSS pixels. A scroll
	// moves the boxes without changing the listing, so the offset is what shows it.
	ScrollX  float64   `json:"scroll_x"`
	ScrollY  float64   `json:"scroll_y"`
	Settled  bool      `json:"settled"`
	Controls []Control `json:"controls"`
	Omitted  int       `json:"omitted"`
}

// Settle waits for the top document to go quiet after an action: readyState is
// no longer "loading", then settleQuietWindow passes with no DOM mutation. The
// wait is bounded by settleMaxWait. When the bound runs out first, Settle
// returns settled=false and no error, and the caller reads the page as it
// stands. A navigation that replaces the document mid-wait is logged, and the
// wait resumes on the new document within the same bound. Any other CDP error
// is returned.
func (t *Target) Settle(ctx context.Context) (bool, error) {
	deadline := time.Now().Add(settleMaxWait)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return false, nil
		}
		expr := fmt.Sprintf(settleExpr, remaining.Milliseconds(), settleQuietWindow.Milliseconds())
		reply, err := t.evaluateIn(ctx, 0, expr, true)
		if err == nil {
			var out struct {
				Settled *bool `json:"settled"`
			}
			if err := json.Unmarshal(reply.Result.Value, &out); err != nil {
				return false, fmt.Errorf("settle: decoding the settle result: %w", err)
			}
			if out.Settled == nil {
				return false, errors.New("settle: the settle result has no settled flag")
			}
			return *out.Settled, nil
		}
		if !isNavigatedAway(err) {
			return false, fmt.Errorf("settle: %w", err)
		}
		log.Printf("browse cdp: settle: the page navigated during the wait, waiting on the new document: %v", err)
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(waitPollInterval):
		}
	}
}

// isNavigatedAway reports whether err is a CDP error saying the evaluated
// document was replaced.
func isNavigatedAway(err error) bool {
	var cdpErr *CDPError
	if !errors.As(err, &cdpErr) {
		return false
	}
	for _, msg := range navigatedAwayMessages {
		if strings.Contains(cdpErr.Message, msg) {
			return true
		}
	}
	return false
}

// DocumentID identifies the top document. performance.timeOrigin is fixed for one
// document, so it changes when a navigation replaces the document.
func (t *Target) DocumentID(ctx context.Context) (string, error) {
	var id string
	if err := t.topValue(ctx, `String(performance.timeOrigin)`, &id); err != nil {
		return "", fmt.Errorf("document id: %w", err)
	}
	return id, nil
}

// LoadState is what AwaitLoad could establish about a page load.
type LoadState int

const (
	// LoadPending: a new document was seen, but it did not go quiet within the
	// wait. It is the zero value, so a state that was never set reads as not
	// finished rather than as loaded.
	LoadPending LoadState = iota
	// LoadSettled: a new document was seen and it went quiet.
	LoadSettled
	// LoadNoNewDocument: no new document was seen within the wait.
	LoadNoNewDocument
	// LoadUnconfirmed: the page reads as loaded, but the surface cannot tell which
	// document it is.
	LoadUnconfirmed
)

// AwaitLoad waits for the top document to be replaced after a navigation the
// caller started, then for the new document to settle. before is the DocumentID
// read before the action. A document that is still before when the wait ends is
// LoadNoNewDocument, and the old page is never settled as if it were the new one.
// mustReplace says the action always replaces the document (reload), so it waits
// up to settleMaxWait for the replacement. Other actions wait 1 s, so a navigation
// or history step that commits later is reported as LoadNoNewDocument.
func (t *Target) AwaitLoad(ctx context.Context, before string, mustReplace bool) (LoadState, error) {
	bound := settleMaxWait
	if !mustReplace {
		bound = time.Second
	}
	deadline := time.Now().Add(bound)
	changed := false
	for {
		id, err := t.DocumentID(ctx)
		if err != nil && !isNavigatedAway(err) {
			return LoadPending, err
		}
		if err == nil && id != before {
			changed = true
		}
		if changed || !time.Now().Before(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return LoadPending, ctx.Err()
		case <-time.After(waitPollInterval):
		}
	}
	if !changed {
		return LoadNoNewDocument, nil
	}
	settled, err := t.Settle(ctx)
	if err != nil {
		return LoadPending, err
	}
	if settled {
		return LoadSettled, nil
	}
	return LoadPending, nil
}

// Controls settles the top document, then reads its interactive controls from
// the accessibility tree. The tree read and its refusal are the same as
// Snapshot's. Each control gets a ref from refs, and only the kept controls mint
// one. The result also carries the URL, the title (the root node's name), the
// viewport text and a fingerprint of the URL and the controls listing.
func (t *Target) Controls(ctx context.Context, refs *RefTable) (ControlsPage, error) {
	if refs == nil {
		return ControlsPage{}, errors.New("controls: nil RefTable; pass the agent's ref table")
	}
	settled, err := t.Settle(ctx)
	if err != nil {
		return ControlsPage{}, fmt.Errorf("controls: settling the page: %w", err)
	}
	nodes, err := t.axNodesFor(ctx, "controls", "")
	if err != nil {
		return ControlsPage{}, err
	}
	w := &controlsWalker{byID: axIndex(nodes), refs: refs, controls: []Control{}}
	w.walk(&nodes[0], false)

	var where struct {
		Href   string `json:"href"`
		Width  int    `json:"vw"`
		Height int    `json:"vh"`
	}
	if err := t.topValue(ctx, controlsWhereExpr, &where); err != nil {
		return ControlsPage{}, fmt.Errorf("controls: reading the page URL and viewport: %w", err)
	}
	url := where.Href
	layout, err := t.controlLayout(ctx)
	if err != nil {
		return ControlsPage{}, err
	}
	placeControls(w.controls, w.nodes, layout.rects, where.Width, where.Height)
	var text struct {
		Text  string `json:"text"`
		Total int    `json:"total"`
	}
	if err := t.topValue(ctx, fmt.Sprintf(pageTextExpr, viewportTextMaxChars), &text); err != nil {
		return ControlsPage{}, fmt.Errorf("controls: reading the page text: %w", err)
	}
	fingerprint, err := controlsFingerprint(url, text.Text, w.controls, w.omitted)
	if err != nil {
		return ControlsPage{}, fmt.Errorf("controls: %w", err)
	}
	return ControlsPage{
		URL:               url,
		Title:             axString(nodes[0].Name),
		Fingerprint:       fingerprint,
		ViewportText:      text.Text,
		ViewportTruncated: text.Total > viewportTextMaxChars,
		ViewportWidth:     where.Width,
		ViewportHeight:    where.Height,
		ScrollX:           layout.scrollX,
		ScrollY:           layout.scrollY,
		Settled:           settled,
		Controls:          w.controls,
		Omitted:           w.omitted,
	}, nil
}

// controlsWhereExpr reads the URL and the viewport size in CSS pixels in one
// evaluate. innerWidth and innerHeight include any scrollbar, the same space the
// layout rects and the screenshot use.
const controlsWhereExpr = `({href: location.href, vw: window.innerWidth, vh: window.innerHeight})`

// domSnapshot is the part of a DOMSnapshot.captureSnapshot reply that the control
// boxes need. Layout node i is the DOM node Nodes.BackendNodeID[NodeIndex[i]], and
// Bounds[i] is that node's rectangle in CSS pixels of the document. The rect
// Chrome reports as clientRects is not viewport-relative, so bounds is the one
// read; the scroll offset then gives the viewport position.
type domSnapshot struct {
	Documents []struct {
		Nodes struct {
			BackendNodeID []int64 `json:"backendNodeId"`
		} `json:"nodes"`
		Layout struct {
			NodeIndex []int       `json:"nodeIndex"`
			Bounds    [][]float64 `json:"bounds"`
		} `json:"layout"`
		ScrollOffsetX float64 `json:"scrollOffsetX"`
		ScrollOffsetY float64 `json:"scrollOffsetY"`
	} `json:"documents"`
}

// controlLayout is the layout of the top document at one read: the rectangle of
// every DOM node that has one, in CSS pixels of the viewport and keyed by backend
// node id, and the document's scroll offset.
type controlLayout struct {
	rects   map[int64][]float64
	scrollX float64
	scrollY float64
}

// controlLayout reads the layout of the top document. One DOMSnapshot call covers
// the whole document, so the boxes of every control cost one round trip, not one
// per control, and the scroll offset comes from the same reply.
func (t *Target) controlLayout(ctx context.Context) (controlLayout, error) {
	var snap domSnapshot
	if err := t.conn.Call(ctx, t.sessionID, "DOMSnapshot.captureSnapshot", map[string]any{
		"computedStyles":  []string{},
		"includeDOMRects": true,
	}, &snap); err != nil {
		return controlLayout{}, fmt.Errorf("controls: reading the element layout: %w", err)
	}
	if len(snap.Documents) == 0 {
		return controlLayout{}, errors.New("controls: the element layout has no document")
	}
	doc := snap.Documents[0]
	if len(doc.Layout.Bounds) != len(doc.Layout.NodeIndex) {
		return controlLayout{}, fmt.Errorf("controls: the element layout has %d bounds for %d layout nodes", len(doc.Layout.Bounds), len(doc.Layout.NodeIndex))
	}
	rects := make(map[int64][]float64, len(doc.Layout.NodeIndex))
	for i, idx := range doc.Layout.NodeIndex {
		if idx < 0 || idx >= len(doc.Nodes.BackendNodeID) {
			return controlLayout{}, fmt.Errorf("controls: layout node %d names node %d of %d", i, idx, len(doc.Nodes.BackendNodeID))
		}
		b := doc.Layout.Bounds[i]
		if len(b) != 4 {
			continue
		}
		rects[doc.Nodes.BackendNodeID[idx]] = []float64{b[0] - doc.ScrollOffsetX, b[1] - doc.ScrollOffsetY, b[2], b[3]}
	}
	return controlLayout{rects: rects, scrollX: doc.ScrollOffsetX, scrollY: doc.ScrollOffsetY}, nil
}

// placeControls sets each control's Box from the rect of the DOM node it was
// minted from, and InViewport when that box overlaps the viewport. nodes[i] is the
// backend node id of controls[i]. A control with no rect keeps a nil Box. A zero
// viewport puts nothing in view.
func placeControls(controls []Control, nodes []int64, rects map[int64][]float64, vw, vh int) {
	for i := range controls {
		rect, ok := rects[nodes[i]]
		if !ok {
			continue
		}
		box := ControlBox{X: rect[0], Y: rect[1], W: rect[2], H: rect[3]}
		controls[i].Box = &box
		controls[i].InViewport = ControlBoxInViewport(box, vw, vh)
	}
}

// topValue evaluates expr in the top document and decodes its by-value result
// into out.
func (t *Target) topValue(ctx context.Context, expr string, out any) error {
	reply, err := t.evaluateIn(ctx, 0, expr, true)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(reply.Result.Value, out); err != nil {
		return fmt.Errorf("decoding the evaluated value: %w", err)
	}
	return nil
}

// controlsWalker collects the controls of one accessibility tree in document
// order. contexts holds the names of the named context ancestors of the node
// being walked, outermost first.
type controlsWalker struct {
	byID     map[string]*axNode
	refs     *RefTable
	contexts []string
	controls []Control
	// nodes[i] is the backend DOM node id controls[i] was minted from.
	nodes   []int64
	omitted int
}

// walk visits n and its subtree. suppressText has the same meaning as in
// snapshotWriter.walk, so a transparent node is passed through the same way.
func (w *controlsWalker) walk(n *axNode, suppressText bool) {
	role := axString(n.Role)
	if axTransparent(n, role, suppressText) {
		for _, c := range w.children(n) {
			w.walk(c, suppressText)
		}
		return
	}
	name := axString(n.Name)
	pushed := controlContextRoles[role] && name != ""
	if pushed {
		w.contexts = append(w.contexts, name)
	}
	// A control without a backendDOMNodeId has nothing to act on, so it is left
	// out of the listing and is not counted in Omitted.
	if ops, ok := controlOperations[role]; ok && n.BackendDOMNodeID != 0 {
		w.add(n, role, name, ops)
	}
	for _, c := range w.children(n) {
		w.walk(c, name != "")
	}
	if pushed {
		w.contexts = w.contexts[:len(w.contexts)-1]
	}
}

// children returns the nodes of n's ChildIDs that are present in the tree, in
// ChildIDs order.
func (w *controlsWalker) children(n *axNode) []*axNode {
	out := make([]*axNode, 0, len(n.ChildIDs))
	for _, id := range n.ChildIDs {
		if c := w.byID[id]; c != nil {
			out = append(out, c)
		}
	}
	return out
}

// add keeps a control while the listing is under controlsMaxElements and counts
// the rest in Omitted. Only a kept control mints a ref, so an omitted control
// leaves the ref table alone.
func (w *controlsWalker) add(n *axNode, role, name string, ops []string) {
	if len(w.controls) >= controlsMaxElements {
		w.omitted++
		return
	}
	states := axStates(n.Properties)
	c := Control{
		Ref:        w.refs.Mint(n.BackendDOMNodeID),
		Role:       role,
		Label:      clipText(name, controlLabelMax),
		Value:      clipText(axString(n.Value), controlValueMax),
		States:     append([]string{}, states...),
		Operations: []string{},
	}
	if len(w.contexts) > 0 {
		c.Context = clipText(w.contexts[len(w.contexts)-1], controlLabelMax)
	}
	if !slices.Contains(states, "disabled") {
		c.Operations = append(c.Operations, ops...)
	}
	w.controls = append(w.controls, c)
	w.nodes = append(w.nodes, n.BackendDOMNodeID)
}

// controlFingerprintKey is what a fingerprint covers for one control: what the
// decision loop reads, without the ref. A ref changes when the page re-renders
// its nodes, and a re-render that leaves the page the same should not change
// the fingerprint.
type controlFingerprintKey struct {
	Role       string   `json:"role"`
	Label      string   `json:"label"`
	Value      string   `json:"value"`
	States     []string `json:"states"`
	Context    string   `json:"context"`
	Operations []string `json:"operations"`
}

// controlsFingerprint is the SHA-256 of the URL, the visible page text and the
// controls listing, cut to fingerprintHexLen hex digits. The text is included
// because a page can answer an action by changing only text (a validation error
// appearing, a cart total updating, a toast), and a fingerprint blind to that
// would make a real response look like a stall. A changed label, value, state,
// operation or visible text changes it.
func controlsFingerprint(url, text string, controls []Control, omitted int) (string, error) {
	keys := make([]controlFingerprintKey, 0, len(controls))
	for _, c := range controls {
		keys = append(keys, controlFingerprintKey{
			Role:       c.Role,
			Label:      c.Label,
			Value:      c.Value,
			States:     c.States,
			Context:    c.Context,
			Operations: c.Operations,
		})
	}
	raw, err := json.Marshal(struct {
		URL      string                  `json:"url"`
		Text     string                  `json:"text"`
		Omitted  int                     `json:"omitted"`
		Controls []controlFingerprintKey `json:"controls"`
	}{URL: url, Text: text, Omitted: omitted, Controls: keys})
	if err != nil {
		return "", fmt.Errorf("encoding the controls fingerprint: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])[:fingerprintHexLen], nil
}
