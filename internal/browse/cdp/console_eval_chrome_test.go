package cdp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/u007/ocode/internal/tool"
)

// TestConsoleEvalRealChrome pins the DevConsole prompt's evaluation against a
// real Chrome session: REPL semantics, promise awaiting, plain-object
// serialisation, class descriptions and the caller's deadline. Gated on
// OCODE_CHROME_PATH like the other real-Chrome tests.
func TestConsoleEvalRealChrome(t *testing.T) {
	chromePath := os.Getenv("OCODE_CHROME_PATH")
	if chromePath == "" {
		t.Skip("OCODE_CHROME_PATH not set; skipping real-Chrome console eval test")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html><html><body><p id="out">ready</p></body></html>`))
	}))
	defer srv.Close()
	hostPort := strings.TrimPrefix(srv.URL, "http://")
	sup := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: 2 * time.Second})
	m := NewManager(ManagerOptions{
		ChromePath: chromePath,
		Supervisor: sup,
		Dialer:     newTestGuardedDialer(hostPort),
	})
	defer func() {
		cctx, ccancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer ccancel()
		_ = m.Close(cctx)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	tgt, err := m.Attach(ctx, "tab:console-eval-live", &recordingSink{})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if err := tgt.Navigate(ctx, srv.URL+"/"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if err := tgt.Wait(ctx, "", WaitSpec{Selector: "#out", Timeout: 20 * time.Second}); err != nil {
		t.Fatalf("Wait: %v", err)
	}

	eval := func(expression string, timeout time.Duration) (string, bool, error) {
		t.Helper()
		c, ccancel := context.WithTimeout(context.Background(), timeout)
		defer ccancel()
		return tgt.ConsoleEval(c, expression)
	}
	value := func(expression, want string) {
		t.Helper()
		text, isErr, err := eval(expression, 10*time.Second)
		if err != nil || isErr || text != want {
			t.Errorf("ConsoleEval(%q) = (%q, %v, %v), want (%q, false, nil)", expression, text, isErr, err, want)
		}
	}
	failure := func(expression, substr string) {
		t.Helper()
		text, isErr, err := eval(expression, 10*time.Second)
		if err != nil || !isErr || !strings.Contains(text, substr) {
			t.Errorf("ConsoleEval(%q) = (%q, %v, %v), want error text containing %q", expression, text, isErr, err, substr)
		}
	}

	value("1 + 1", "2")
	value("'hi'", "hi")
	value("undefined", "undefined")
	value("null", "null")
	value("({a: 1, b: [2, 3]})", `{"a":1,"b":[2,3]}`)
	value("(() => { const a = {}; a.self = a; return a; })()", `{"self":"[Circular]"}`)
	value("(() => { const a = {x: 1}; return [a, a]; })()", `[{"x":1},{"x":1}]`)
	value("document.body", "body")
	value("window", "Window")
	value("new Map([['a', 1]])", "Map(1)")
	value("new Set([1])", "Set(1)")
	value("/(x)/", "/(x)/")
	value("typeof (() => 1)", "function")
	value("Promise.resolve(42)", "42")
	value("Promise.resolve({a: 1})", `{"a":1}`)
	value("await Promise.resolve(7)", "7")

	failure("(() => { throw new Error('boom') })()", "Error: boom")
	failure("(() => { throw 'oops' })()", "oops")
	failure("Promise.reject(new Error('nope'))", "nope")

	// REPL mode lets a recalled declaration run again without a SyntaxError.
	value("const k = 1; k", "1")
	value("const k = 1; k", "1")
	value("let y = 2; y", "2")
	value("let y = 2; y", "2")

	// A promise that never settles is abandoned at the caller's deadline.
	start := time.Now()
	text, isErr, err := eval("new Promise(() => {})", 400*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) || !isErr || text != "" {
		t.Errorf("never-settling promise = (%q, %v, %v), want deadline error", text, isErr, err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("never-settling promise took %v, want the caller's deadline", elapsed)
	}

	// Long results keep the console cap and say they were cut.
	text, isErr, err = eval("'x'.repeat(1500)", 10*time.Second)
	if err != nil || isErr || utf8.RuneCountInString(text) != consoleTextRunes || !strings.HasSuffix(text, "…") {
		t.Errorf("truncated result = (%d runes, hasEllipsis=%v, %v, %v), want %d runes with an ellipsis", utf8.RuneCountInString(text), strings.HasSuffix(text, "…"), isErr, err, consoleTextRunes)
	}
}
