package cdp

// TEMPORARY PROBE (retest). Delete after use. Gated on BLOOD_CDP_URL.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"testing"
	"time"
)

type bpEvalResult struct {
	Result struct {
		Type  string          `json:"type"`
		Value json.RawMessage `json:"value"`
	} `json:"result"`
	ExceptionDetails *struct {
		Text      string `json:"text"`
		Exception *struct {
			Description string `json:"description"`
		} `json:"exception"`
	} `json:"exceptionDetails"`
}

type bpState struct {
	Href  string `json:"href"`
	Rs    string `json:"rs"`
	Title string `json:"title"`
}

const bpStateExpr = `JSON.stringify({href: location.href, rs: document.readyState, title: document.title})`

func TestBloodRetest(t *testing.T) {
	url := os.Getenv("BLOOD_CDP_URL")
	if url == "" {
		t.Skip("BLOOD_CDP_URL not set")
	}
	logger := log.New(io.Discard, "", 0)
	m := NewAttachManager(ManagerOptions{Log: logger}, func(ctx context.Context) (*Conn, error) {
		return DialWebSocket(ctx, url)
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = m.Close(ctx)
	})

	run := func(name string, fn func(ctx context.Context) (string, error)) {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		start := time.Now()
		var out string
		var err error
		func() {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("PANIC: %v", r)
				}
			}()
			out, err = fn(ctx)
		}()
		el := time.Since(start).Round(time.Millisecond)
		if err != nil {
			t.Logf("PROBE %-44s FAIL (%v): %v", name, el, err)
			return
		}
		t.Logf("PROBE %-44s OK (%v) %s", name, el, out)
	}

	// fresh opens a brand-new tab for fn and closes it afterwards.
	fresh := func(ctx context.Context, fn func(tgt *Target) (string, error)) (string, error) {
		tgt, key, err := m.OpenHeadless(ctx)
		if err != nil {
			return "", fmt.Errorf("open tab: %w", err)
		}
		defer func() {
			cctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			_ = m.CloseTarget(cctx, key)
		}()
		return fn(tgt)
	}

	rawEval := func(ctx context.Context, tgt *Target, expr string) (string, error) {
		var r bpEvalResult
		if err := tgt.conn.Call(ctx, tgt.sessionID, "Runtime.evaluate", map[string]any{
			"expression": expr, "returnByValue": true, "awaitPromise": true,
		}, &r); err != nil {
			return "", err
		}
		if r.ExceptionDetails != nil {
			d := r.ExceptionDetails.Text
			if r.ExceptionDetails.Exception != nil {
				d = r.ExceptionDetails.Exception.Description
			}
			return "", fmt.Errorf("exception: %s", d)
		}
		var s string
		if json.Unmarshal(r.Result.Value, &s) == nil {
			return s, nil
		}
		return string(r.Result.Value), nil
	}

	stateOf := func(ctx context.Context, tgt *Target) (bpState, error) {
		s, err := rawEval(ctx, tgt, bpStateExpr)
		if err != nil {
			return bpState{}, err
		}
		var st bpState
		if err := json.Unmarshal([]byte(s), &st); err != nil {
			return st, fmt.Errorf("decode state %q: %w", s, err)
		}
		return st, nil
	}

	waitState := func(ctx context.Context, tgt *Target, done func(bpState) bool) (bpState, error) {
		var last bpState
		var lastErr error
		for {
			st, err := stateOf(ctx, tgt)
			if err == nil {
				last = st
				if done(st) {
					return st, nil
				}
			} else {
				lastErr = err
			}
			select {
			case <-ctx.Done():
				return last, fmt.Errorf("wait timed out (last=%+v lastErr=%v): %w", last, lastErr, ctx.Err())
			case <-time.After(250 * time.Millisecond):
			}
		}
	}

	rawNav := func(ctx context.Context, tgt *Target, u string) error {
		var res map[string]any
		return tgt.conn.Call(ctx, tgt.sessionID, "Page.navigate", map[string]any{"url": u}, &res)
	}
	loaded := func(substr string) func(bpState) bool {
		return func(st bpState) bool { return st.Rs == "complete" && strings.Contains(st.Href, substr) }
	}
	leftPage := func(prev string) func(bpState) bool {
		return func(st bpState) bool { return st.Rs == "complete" && st.Href != prev && st.Href != "" }
	}

	// ---- (1) ocode path: Navigate + Snapshot + ClickElement, twice, fresh tab each.
	for i := 1; i <= 2; i++ {
		run(fmt.Sprintf("1.%d ocode Navigate+ClickElement", i), func(ctx context.Context) (string, error) {
			return fresh(ctx, func(tgt *Target) (string, error) {
				if err := tgt.Navigate(ctx, "https://example.com/"); err != nil {
					return "", fmt.Errorf("Navigate: %w", err)
				}
				settled, serr := tgt.Settle(ctx)
				refs := &RefTable{}
				_, els, err := tgt.Snapshot(ctx, "", refs)
				if err != nil {
					return "", fmt.Errorf("Snapshot (settled=%v settleErr=%v): %w", settled, serr, err)
				}
				var ref string
				for _, e := range els {
					if e.Role == "link" && ref == "" {
						ref = e.Ref
					}
				}
				if ref == "" {
					return "", fmt.Errorf("no link ref among %d elements", len(els))
				}
				msg, err := tgt.ClickElement(ctx, "", ref, refs)
				if err != nil {
					return "", fmt.Errorf("ClickElement %s: %w", ref, err)
				}
				_, _ = tgt.Settle(ctx)
				st, err := stateOf(ctx, tgt)
				return fmt.Sprintf("msg=%q href=%s", msg, st.Href), err
			})
		})
	}

	// ---- (2a) raw CDP click, no ocode bundle.
	run("2a raw CDP DOM+Input click", func(ctx context.Context) (string, error) {
		return fresh(ctx, func(tgt *Target) (string, error) {
			if err := rawNav(ctx, tgt, "https://example.com/"); err != nil {
				return "", fmt.Errorf("Page.navigate: %w", err)
			}
			if _, err := waitState(ctx, tgt, loaded("example.com")); err != nil {
				return "", err
			}
			if err := tgt.conn.Call(ctx, tgt.sessionID, "DOM.enable", map[string]any{}, &map[string]any{}); err != nil {
				return "", fmt.Errorf("DOM.enable: %w", err)
			}
			var doc struct {
				Root struct {
					NodeID int64 `json:"nodeId"`
				} `json:"root"`
			}
			if err := tgt.conn.Call(ctx, tgt.sessionID, "DOM.getDocument", map[string]any{"depth": 0}, &doc); err != nil {
				return "", fmt.Errorf("DOM.getDocument: %w", err)
			}
			var q struct {
				NodeID int64 `json:"nodeId"`
			}
			if err := tgt.conn.Call(ctx, tgt.sessionID, "DOM.querySelector", map[string]any{"nodeId": doc.Root.NodeID, "selector": "a"}, &q); err != nil {
				return "", fmt.Errorf("DOM.querySelector: %w", err)
			}
			if q.NodeID == 0 {
				return "", fmt.Errorf("querySelector a returned nodeId 0")
			}
			var bm struct {
				Model struct {
					Content []float64 `json:"content"`
				} `json:"model"`
			}
			if err := tgt.conn.Call(ctx, tgt.sessionID, "DOM.getBoxModel", map[string]any{"nodeId": q.NodeID}, &bm); err != nil {
				return "", fmt.Errorf("DOM.getBoxModel: %w", err)
			}
			c := bm.Model.Content
			if len(c) < 8 {
				return "", fmt.Errorf("content quad has %d values", len(c))
			}
			x := (c[0] + c[2] + c[4] + c[6]) / 4
			y := (c[1] + c[3] + c[5] + c[7]) / 4
			for _, typ := range []string{"mousePressed", "mouseReleased"} {
				if err := tgt.conn.Call(ctx, tgt.sessionID, "Input.dispatchMouseEvent", map[string]any{
					"type": typ, "x": x, "y": y, "button": "left", "clickCount": 1,
				}, &map[string]any{}); err != nil {
					return "", fmt.Errorf("Input.dispatchMouseEvent %s: %w", typ, err)
				}
			}
			st, err := waitState(ctx, tgt, leftPage("https://example.com/"))
			if err != nil {
				return fmt.Sprintf("click at %.0f,%.0f, no navigation", x, y), err
			}
			return fmt.Sprintf("click at %.0f,%.0f href=%s", x, y, st.Href), nil
		})
	})

	// ---- (2b) Runtime.evaluate a.click(), no ocode bundle.
	run("2b raw Runtime.evaluate a.click()", func(ctx context.Context) (string, error) {
		return fresh(ctx, func(tgt *Target) (string, error) {
			if err := rawNav(ctx, tgt, "https://example.com/"); err != nil {
				return "", fmt.Errorf("Page.navigate: %w", err)
			}
			if _, err := waitState(ctx, tgt, loaded("example.com")); err != nil {
				return "", err
			}
			if _, err := rawEval(ctx, tgt, `document.querySelector('a').click(), 'clicked'`); err != nil {
				return "", fmt.Errorf("click: %w", err)
			}
			st, err := waitState(ctx, tgt, leftPage("https://example.com/"))
			if err != nil {
				return "", err
			}
			return "href=" + st.Href, nil
		})
	})

	// ---- (3) httpbin form, raw navigate first, then ocode Navigate in its own tab.
	run("3a raw Page.navigate httpbin form", func(ctx context.Context) (string, error) {
		return fresh(ctx, func(tgt *Target) (string, error) {
			if err := rawNav(ctx, tgt, "https://httpbin.org/forms/post"); err != nil {
				return "", fmt.Errorf("Page.navigate: %w", err)
			}
			st, err := waitState(ctx, tgt, loaded("httpbin.org/forms/post"))
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("href=%s title=%q", st.Href, st.Title), nil
		})
	})
	run("3b raw fill+readback custname", func(ctx context.Context) (string, error) {
		return fresh(ctx, func(tgt *Target) (string, error) {
			if err := rawNav(ctx, tgt, "https://httpbin.org/forms/post"); err != nil {
				return "", fmt.Errorf("Page.navigate: %w", err)
			}
			if _, err := waitState(ctx, tgt, loaded("httpbin.org/forms/post")); err != nil {
				return "", err
			}
			set, err := rawEval(ctx, tgt, `(() => { const el = document.querySelector('input[name="custname"]'); if (!el) return 'NO_INPUT'; el.value = 'probe-fill'; return el.value; })()`)
			if err != nil {
				return "", fmt.Errorf("fill: %w", err)
			}
			back, err := rawEval(ctx, tgt, `document.querySelector('input[name="custname"]') ? document.querySelector('input[name="custname"]').value : 'NO_INPUT'`)
			if err != nil {
				return "", fmt.Errorf("readback: %w", err)
			}
			return fmt.Sprintf("set=%q readback=%q", set, back), nil
		})
	})
	run("3c ocode Navigate httpbin (split errors)", func(ctx context.Context) (string, error) {
		return fresh(ctx, func(tgt *Target) (string, error) {
			if err := tgt.Navigate(ctx, "https://httpbin.org/forms/post"); err != nil {
				return "", fmt.Errorf("Navigate: %w", err)
			}
			settled, err := tgt.Settle(ctx)
			st, serr := stateOf(ctx, tgt)
			return fmt.Sprintf("Navigate ok; settled=%v settleErr=%v href=%s", settled, err, st.Href), serr
		})
	})

	// ---- (4) bundle install, on blank and example.com pages.
	domSrc := domBundleWithMask()
	kitSrc := formKitWithMask()
	shimOnly := shimWithMask(domMaskShimSrc)
	t.Logf("PROBE sizes: domBundleWithMask=%d bytes (htrcli-dom.js src=%d, dom mask shim=%d); formKitWithMask=%d bytes",
		len(domSrc), len(domBundleSrc), len(shimOnly), len(kitSrc))

	type installCase struct {
		name, page, expr string
	}
	cases := []installCase{
		{"4a install DOM bundle (blank)", "about:blank", domSrc},
		{"4b install DOM bundle (example.com)", "https://example.com/", domSrc},
		{"4c install form kit (blank)", "about:blank", kitSrc},
		{"4d install DOM src only, no shim (blank)", "about:blank", domBundleSrc},
		{"4e install mask shim only (blank)", "about:blank", shimOnly},
		{"4f inert filler, same size as DOM bundle", "about:blank", "/*" + strings.Repeat("a", len(domBundleSrc)) + "*/ 1"},
		{"4g inert eval of DOM bundle as string", "about:blank", "(" + jsonString(domBundleSrc) + ").length"},
	}
	for _, c := range cases {
		c := c
		run(c.name, func(ctx context.Context) (string, error) {
			return fresh(ctx, func(tgt *Target) (string, error) {
				if c.page != "about:blank" {
					if err := rawNav(ctx, tgt, c.page); err != nil {
						return "", fmt.Errorf("Page.navigate: %w", err)
					}
					if _, err := waitState(ctx, tgt, loaded("example.com")); err != nil {
						return "", err
					}
				}
				out, err := rawEval(ctx, tgt, c.expr)
				if err != nil {
					after, aerr := rawEval(ctx, tgt, "1+1")
					return fmt.Sprintf("eval failed; follow-up 1+1 -> %q (err=%v)", after, aerr), err
				}
				if len(out) > 80 {
					out = out[:80] + "..."
				}
				return "result=" + out, nil
			})
		})
	}
}

// jsonString returns s as a double-quoted JavaScript string literal.
func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
