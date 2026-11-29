package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/u007/ocode/internal/browse/cdp"
)

// browserTypedRequest is the transport-neutral shape of one typed input action.
// It is deliberately smaller than browserArgs: the surface needs only what the
// input primitive acts on, never the tool's other argument fields.
type browserTypedRequest struct {
	Action string
	Target string
	Frame  string
	Key    string
	Attr   string
	Text   string
	X, Y   *int
	DestX  *int
	DestY  *int
	// DestTarget is options.to: the destination ref or selector for drag_refs.
	DestTarget string
	Max        int
	Options    json.RawMessage
}

// hasMouseCoords reports whether the call carries both coordinates, either as
// top-level x/y or inside options. checkShape and typedRequest must agree on
// this, or a call that passes one path is refused by the other.
func (p browserArgs) hasMouseCoords() bool {
	if p.X != nil && p.Y != nil {
		return true
	}
	if len(p.Options) == 0 {
		return false
	}
	var opts struct {
		X *int `json:"x"`
		Y *int `json:"y"`
	}
	return json.Unmarshal(p.Options, &opts) == nil && opts.X != nil && opts.Y != nil
}

// browserTyper is the optional capability for the typed input actions that
// aren't on the base surface. A surface that lacks it gets an explicit error.
type browserTyper interface {
	TypedAction(ctx context.Context, req browserTypedRequest, refs *cdp.RefTable) (string, error)
}

// typedRequest builds the request from a checked browserArgs. Coordinates may
// come from x/y or from options; the destination of a drag always comes from
// options (x2/y2), so a drag has an explicit source and target.
func (p browserArgs) typedRequest() (browserTypedRequest, error) {
	req := browserTypedRequest{
		Action:  p.Action,
		Target:  p.Target,
		Frame:   p.Frame,
		Key:     p.Key,
		Attr:    p.Attr,
		Text:    p.Text,
		X:       p.X,
		Y:       p.Y,
		Max:     browserListDefault,
		Options: p.Options,
	}
	if p.Max != nil {
		req.Max = *p.Max
		if req.Max > browserListMax {
			req.Max = browserListMax
		}
		if req.Max < 1 {
			req.Max = 1
		}
	}
	if len(p.Options) == 0 {
		return req, nil
	}
	var opts struct {
		X          *int   `json:"x"`
		Y          *int   `json:"y"`
		DestX      *int   `json:"x2"`
		DestY      *int   `json:"y2"`
		DestTarget string `json:"to"`
	}
	if err := json.Unmarshal(p.Options, &opts); err != nil {
		return req, fmt.Errorf("browser: options: %w", err)
	}
	if req.X == nil {
		req.X = opts.X
	}
	if req.Y == nil {
		req.Y = opts.Y
	}
	req.DestX, req.DestY = opts.DestX, opts.DestY
	req.DestTarget = opts.DestTarget
	return req, nil
}

// typedAction resolves the capability and runs one typed input action.
func (b *browserTool) typedAction(ctx context.Context, tabID string, surf browserSurface, p browserArgs) (string, error) {
	typer, ok := surf.(browserTyper)
	if !ok {
		return "", fmt.Errorf("browser: action=%s is not supported by this surface", p.Action)
	}
	req, err := p.typedRequest()
	if err != nil {
		return "", err
	}
	b.dropShot()
	out, err := typer.TypedAction(ctx, req, b.refsFor(p.Backend, tabID))
	if err != nil {
		return "", fmt.Errorf("browser: %s on tab %s: %w", p.Action, tabID, err)
	}
	return fmt.Sprintf("%s on tab %s: %s", p.Action, tabID, out), nil
}

// typedParam marshals one CDP param object. RawCDP validates the JSON, so an
// encode failure here is the only way to hand it malformed params.
func typedParam(params map[string]any) (json.RawMessage, error) {
	return json.Marshal(params)
}

var errDragDestination = errors.New("drag needs options with x2 and y2: the destination coordinates")

// errDragRefsDestination is the ref-based counterpart: a drag_refs destination
// travels in options.to as an @eN ref or selector, not coordinates.
var errDragRefsDestination = errors.New("drag_refs needs options.to: the destination @eN ref or selector")

// jsLiteral JSON-encodes a Go string into a JavaScript string literal, so a
// selector or attribute name cannot break out of the expression.
func jsLiteral(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// browserReadExpression builds the main-world expression for a read action on
// the local surface. Read results are untrusted page content and are scanned by
// the inbound guard before they reach the model.
func browserReadExpression(req browserTypedRequest) (string, error) {
	sel := jsLiteral(req.Target)
	switch req.Action {
	case "value":
		return `(() => { const e = document.querySelector(` + sel + `); return e ? (e.value ?? '') : null; })()`, nil
	case "attr":
		return `(() => { const e = document.querySelector(` + sel + `); return e ? e.getAttribute(` + jsLiteral(req.Attr) + `) : null; })()`, nil
	case "html":
		return `(() => { const e = document.querySelector(` + sel + `); return e ? e.innerHTML : null; })()`, nil
	case "find_all", "collect":
		limit := req.Max
		if limit < 1 {
			limit = browserListMax
		}
		return `Array.from(document.querySelectorAll(` + sel + `)).slice(0,` + strconv.Itoa(limit) + `).map(e => ({tag:e.tagName,text:(e.innerText||'').slice(0,200),value:e.value||''}))`, nil
	case "extract":
		var opts struct {
			Fields []string `json:"fields"`
		}
		if len(req.Options) > 0 {
			if err := json.Unmarshal(req.Options, &opts); err != nil {
				return "", fmt.Errorf("browser: extract options: %w", err)
			}
		}
		if len(opts.Fields) == 0 {
			return "", errors.New("browser: extract needs options.fields: the selectors to read from each match")
		}
		fields, err := json.Marshal(opts.Fields)
		if err != nil {
			return "", err
		}
		return `Array.from(document.querySelectorAll(` + sel + `)).map(e => Object.fromEntries(` + string(fields) + `.map(f => [f, ((e.querySelector(f) || e).textContent || '').trim().slice(0,200)])))`, nil
	case "page":
		return `({url:location.href,title:document.title,readyState:document.readyState,width:innerWidth,height:innerHeight})`, nil
	}
	return "", fmt.Errorf("browser: read action %s is not known", req.Action)
}
