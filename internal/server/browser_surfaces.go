package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/u007/ocode/internal/browse"
	"github.com/u007/ocode/internal/browse/cdp"
)

// browseAgentSurfaces adapts the browse server's agent accessors to the tool's
// browserSurfaces. It is the only place the browser tool reaches the Chrome
// manager.
type browseAgentSurfaces struct {
	bs *browse.Server
}

func (a browseAgentSurfaces) Surface(ctx context.Context, stateKey, url string) (browserSurface, string, error) {
	t, note, err := a.bs.AgentTarget(ctx, stateKey, url)
	if err != nil {
		return nil, "", err
	}
	return cdpAgentSurface{Target: t}, note, nil
}

// cdpAgentSurface is a Chrome target as the tool reads it. The target's console and
// network logs are in memory and cannot fail to read, so both reads return a nil
// error. Every other method is the target's own.
type cdpAgentSurface struct {
	*cdp.Target
}

func (c cdpAgentSurface) ConsoleEntries(max int) ([]cdp.ConsoleEntry, int, error) {
	entries, dropped := c.Target.ConsoleEntries(max)
	return entries, dropped, nil
}

func (c cdpAgentSurface) NetworkEntries(max int) ([]cdp.NetworkEntry, int, error) {
	entries, dropped := c.Target.NetworkEntries(max)
	return entries, dropped, nil
}

// RawCDP is the local surface's escape hatch: one raw DevTools call.
func (c cdpAgentSurface) RawCDP(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	return c.Target.RawCDP(ctx, method, params)
}

// RawCommand is extension-only; there is no fallback to a CDP translation.
func (c cdpAgentSurface) RawCommand(context.Context, json.RawMessage) (json.RawMessage, error) {
	return nil, errors.New("browser: action=command requires the extension transport; use action=cdp here")
}

// Eval runs JavaScript through the existing main-frame evaluator, not a second copy.
func (c cdpAgentSurface) Eval(ctx context.Context, expression string) (json.RawMessage, error) {
	return c.Target.EvaluateValue(ctx, expression)
}

var _ browserEscapeHatcher = cdpAgentSurface{}

// PointerElement runs a trusted hover or double-click on a named element.
func (c cdpAgentSurface) PointerElement(ctx context.Context, frame, target, kind string, refs *cdp.RefTable) (string, error) {
	return c.Target.PointerElement(ctx, frame, target, kind, refs)
}

var _ browserPointer = cdpAgentSurface{}

func (a browseAgentSurfaces) Open(ctx context.Context, url string) (string, error) {
	return a.bs.OpenAgentTab(ctx, url)
}

func (a browseAgentSurfaces) Close(ctx context.Context, stateKey string) error {
	return a.bs.CloseAgentTab(ctx, stateKey)
}

// TypedAction implements the typed input primitives on the local CDP surface.
// It uses raw CDP mouse/key events for the low-level gestures and the existing
// FillElement for clear, so no second element-resolution path is introduced.
func (c cdpAgentSurface) TypedAction(ctx context.Context, req browserTypedRequest, refs *cdp.RefTable) (string, error) {
	switch req.Action {
	case "clear":
		return c.FillElement(ctx, req.Frame, req.Target, "", refs)
	case "keydown", "keyup":
		typ := "keyDown"
		if req.Action == "keyup" {
			typ = "keyUp"
		}
		params := map[string]any{"type": typ, "key": req.Key, "code": req.Key}
		if len(req.Key) == 1 {
			params["text"] = req.Key
		}
		raw, err := typedParam(params)
		if err != nil {
			return "", err
		}
		if _, err := c.Target.RawCDP(ctx, "Input.dispatchKeyEvent", raw); err != nil {
			return "", err
		}
		return req.Action + " " + req.Key, nil
	case "mousedown", "mouseup", "mousemove":
		typ := map[string]string{"mousedown": "mousePressed", "mouseup": "mouseReleased", "mousemove": "mouseMoved"}[req.Action]
		buttons := 0
		if req.Action == "mousedown" {
			buttons = 1
		}
		params := map[string]any{
			"type": typ, "x": *req.X, "y": *req.Y,
			"button": "left", "buttons": buttons, "clickCount": 1,
		}
		raw, err := typedParam(params)
		if err != nil {
			return "", err
		}
		if _, err := c.Target.RawCDP(ctx, "Input.dispatchMouseEvent", raw); err != nil {
			return "", err
		}
		return fmt.Sprintf("%s at %d,%d", req.Action, *req.X, *req.Y), nil
	case "drag":
		if req.DestX == nil || req.DestY == nil {
			return "", errDragDestination
		}
		steps := []map[string]any{
			{"type": "mousePressed", "x": *req.X, "y": *req.Y, "button": "left", "buttons": 1, "clickCount": 1},
			{"type": "mouseMoved", "x": *req.DestX, "y": *req.DestY, "button": "left", "buttons": 1},
			{"type": "mouseReleased", "x": *req.DestX, "y": *req.DestY, "button": "left", "buttons": 0, "clickCount": 1},
		}
		for _, step := range steps {
			raw, err := typedParam(step)
			if err != nil {
				return "", err
			}
			if _, err := c.Target.RawCDP(ctx, "Input.dispatchMouseEvent", raw); err != nil {
				return "", err
			}
		}
		return fmt.Sprintf("drag from %d,%d to %d,%d", *req.X, *req.Y, *req.DestX, *req.DestY), nil
	case "scroll_to":
		if _, _, err := c.Target.ScrollIntoView(ctx, req.Frame, req.Target, refs); err != nil {
			return "", err
		}
		return "scrolled " + req.Target + " into view", nil
	case "drag_refs":
		if req.DestTarget == "" {
			return "", errDragRefsDestination
		}
		sx, sy, err := c.Target.ScrollIntoView(ctx, req.Frame, req.Target, refs)
		if err != nil {
			return "", err
		}
		dx, dy, err := c.Target.ScrollIntoView(ctx, req.Frame, req.DestTarget, refs)
		if err != nil {
			return "", err
		}
		steps := []map[string]any{
			{"type": "mousePressed", "x": sx, "y": sy, "button": "left", "buttons": 1, "clickCount": 1},
			{"type": "mouseMoved", "x": dx, "y": dy, "button": "left", "buttons": 1},
			{"type": "mouseReleased", "x": dx, "y": dy, "button": "left", "buttons": 0, "clickCount": 1},
		}
		for _, step := range steps {
			raw, err := typedParam(step)
			if err != nil {
				return "", err
			}
			if _, err := c.Target.RawCDP(ctx, "Input.dispatchMouseEvent", raw); err != nil {
				return "", err
			}
		}
		return fmt.Sprintf("drag_refs %s to %s", req.Target, req.DestTarget), nil
	case "attr", "html", "value", "page", "find_all", "collect", "extract":
		expr, err := browserReadExpression(req)
		if err != nil {
			return "", err
		}
		// The read runs through the password mask (cdp.MaskedReadExpression), so a
		// value, attribute or markup read cannot return a password field's value.
		out, err := c.Target.EvaluateValue(ctx, cdp.MaskedReadExpression(expr))
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s: %s", req.Action, out), nil
	case "dialog":
		params := map[string]any{"accept": true}
		if len(req.Options) > 0 {
			var opts struct {
				Accept *bool  `json:"accept"`
				Text   string `json:"text"`
			}
			if err := json.Unmarshal(req.Options, &opts); err != nil {
				return "", fmt.Errorf("browser: dialog options: %w", err)
			}
			if opts.Accept != nil {
				params["accept"] = *opts.Accept
			}
			if opts.Text != "" {
				params["promptText"] = opts.Text
			}
		}
		raw, err := typedParam(params)
		if err != nil {
			return "", err
		}
		if _, err := c.Target.RawCDP(ctx, "Page.handleJavaScriptDialog", raw); err != nil {
			return "", err
		}
		return "dialog handled", nil
	case "mock", "block", "unmock", "recordings", "context", "trace":
		return "", fmt.Errorf("browser: %s requires the extension transport; use action=command on that surface", req.Action)
	}
	return "", fmt.Errorf("browser: typed action %s is not supported by the local surface", req.Action)
}

var _ browserTyper = cdpAgentSurface{}
