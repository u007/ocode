package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func printStartMessage(t *testing.T, req printStartRequest) string {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	return msgPrintDocumentStart + testSaveNonce + ":" + string(body)
}

func printChunkMessage(t *testing.T, req printChunkRequest) string {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	return msgPrintDocumentChunk + testSaveNonce + ":" + string(body)
}

func printEndMessage(t *testing.T, req printEndRequest) string {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	return msgPrintDocumentEnd + testSaveNonce + ":" + string(body)
}

func resetPrintSessions(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		pendingPrintsMu.Lock()
		for id := range pendingPrints {
			delete(pendingPrints, id)
		}
		pendingPrintsMu.Unlock()
	})
}

func TestStartPendingPrint(t *testing.T) {
	resetPrintSessions(t)
	page := testSaveOrigin()

	cases := []struct {
		name    string
		message string
		origin  *application.OriginInfo
		wantOK  bool
	}{
		{"valid", printStartMessage(t, printStartRequest{ID: "p1"}), page, true},
		{"bad session id refused", printStartMessage(t, printStartRequest{ID: "has/slash"}), page, false},
		{"empty session id refused", printStartMessage(t, printStartRequest{ID: ""}), page, false},
		{"not json refused", msgPrintDocumentStart + testSaveNonce + ":{nope", page, false},
		{"wrong nonce refused", msgPrintDocumentStart + "0000" + testSaveNonce[4:] + `:{"id":"p2"}`, page, false},
		{"nonce prefix refused", msgPrintDocumentStart + testSaveNonce[:16] + `:{"id":"p2"}`, page, false},
		{"empty nonce refused", msgPrintDocumentStart + `:{"id":"p2"}`, page, false},
		{"missing nonce separator refused", msgPrintDocumentStart + `{"id":"p2"}`, page, false},
		{"no origin refused", printStartMessage(t, printStartRequest{ID: "p3"}), nil, false},
		{"external frame refused", printStartMessage(t, printStartRequest{ID: "p4"}), &application.OriginInfo{Origin: "https://evil.example/"}, false},
		{"other local port refused", printStartMessage(t, printStartRequest{ID: "p5"}), &application.OriginInfo{Origin: "http://127.0.0.1:5173/"}, false},
		{"empty body refused", msgPrintDocumentStart + testSaveNonce + ":", page, false},
		{"old single-message print form refused", "ocode:print-document:" + testSaveNonce + ":`<p>x</p>`", page, false},
		{"other message refused", msgClipboardWrite + testSaveNonce + ":x", page, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id, ok := startPendingPrint(tc.message, tc.origin, testSaveHost, testSaveNonce)
			if ok != tc.wantOK {
				t.Fatalf("startPendingPrint(%q) ok = %v, want %v", tc.message, ok, tc.wantOK)
			}
			if ok && id == "" {
				t.Fatalf("startPendingPrint(%q) returned no session id", tc.message)
			}
		})
	}
	if _, ok := startPendingPrint(printStartMessage(t, printStartRequest{ID: "p6"}), page, "", testSaveNonce); ok {
		t.Fatal("startPendingPrint accepted a print request before the window host was known")
	}
	if _, ok := startPendingPrint(printStartMessage(t, printStartRequest{ID: "p7"}), page, testSaveHost, ""); ok {
		t.Fatal("startPendingPrint accepted a print request from a window that has no nonce")
	}
}

func TestStartPendingPrintRefusesDuplicateAndTooManySessions(t *testing.T) {
	resetPrintSessions(t)
	page := testSaveOrigin()
	if _, ok := startPendingPrint(printStartMessage(t, printStartRequest{ID: "dup"}), page, testSaveHost, testSaveNonce); !ok {
		t.Fatal("start refused the first session")
	}
	if _, ok := startPendingPrint(printStartMessage(t, printStartRequest{ID: "dup"}), page, testSaveHost, testSaveNonce); ok {
		t.Fatal("start accepted a duplicate session id")
	}
	for i := 1; i < maxPendingPrints; i++ {
		if _, ok := startPendingPrint(printStartMessage(t, printStartRequest{ID: "more" + string(rune('a'+i))}), page, testSaveHost, testSaveNonce); !ok {
			t.Fatalf("start refused session %d of %d", i+1, maxPendingPrints)
		}
	}
	if _, ok := startPendingPrint(printStartMessage(t, printStartRequest{ID: "overflow"}), page, testSaveHost, testSaveNonce); ok {
		t.Fatalf("start accepted a session past the %d-session cap", maxPendingPrints)
	}
}

func TestPrintTransferAssemblesChunksInOrder(t *testing.T) {
	resetPrintSessions(t)
	page := testSaveOrigin()
	if _, ok := startPendingPrint(printStartMessage(t, printStartRequest{ID: "doc"}), page, testSaveHost, testSaveNonce); !ok {
		t.Fatal("start refused")
	}
	first := base64.StdEncoding.EncodeToString([]byte("<p>hello "))
	second := base64.StdEncoding.EncodeToString([]byte("world — 世界</p>"))
	if !appendPrintChunk(printChunkMessage(t, printChunkRequest{ID: "doc", Seq: 0, Data: first}), page, testSaveHost, testSaveNonce) {
		t.Fatal("chunk 0 refused")
	}
	if !appendPrintChunk(printChunkMessage(t, printChunkRequest{ID: "doc", Seq: 1, Data: second}), page, testSaveHost, testSaveNonce) {
		t.Fatal("chunk 1 refused")
	}
	html, ok := finishPendingPrint(printEndMessage(t, printEndRequest{ID: "doc", Size: int64(len("<p>hello world — 世界</p>")), Chunks: 2}), page, testSaveHost, testSaveNonce)
	if !ok {
		t.Fatal("end refused a complete transfer")
	}
	if html != "<p>hello world — 世界</p>" {
		t.Fatalf("assembled document = %q", html)
	}
	pendingPrintsMu.Lock()
	_, still := pendingPrints["doc"]
	pendingPrintsMu.Unlock()
	if still {
		t.Fatal("finished session still pending after end")
	}
}

func TestAppendPrintChunkRefusals(t *testing.T) {
	resetPrintSessions(t)
	page := testSaveOrigin()
	newSession := func(t *testing.T, id string) {
		t.Helper()
		if _, ok := startPendingPrint(printStartMessage(t, printStartRequest{ID: id}), page, testSaveHost, testSaveNonce); !ok {
			t.Fatalf("start %q refused", id)
		}
	}
	data := base64.StdEncoding.EncodeToString([]byte("abc"))

	cases := []struct {
		name     string
		message  string
		origin   *application.OriginInfo
		host     string
		nonce    string
		wantOK   bool
		abortsID string
	}{
		{"valid", printChunkMessage(t, printChunkRequest{ID: "a", Seq: 0, Data: data}), page, testSaveHost, testSaveNonce, true, ""},
		{"external frame refused", printChunkMessage(t, printChunkRequest{ID: "a", Seq: 1, Data: data}), &application.OriginInfo{Origin: "https://evil.example/"}, testSaveHost, testSaveNonce, false, ""},
		{"no origin refused", printChunkMessage(t, printChunkRequest{ID: "a", Seq: 1, Data: data}), nil, testSaveHost, testSaveNonce, false, ""},
		{"wrong nonce refused", msgPrintDocumentChunk + "0000" + testSaveNonce[4:] + `:{"id":"a","seq":1,"data":"YQ=="}`, page, testSaveHost, testSaveNonce, false, ""},
		{"unknown session refused", printChunkMessage(t, printChunkRequest{ID: "nope", Seq: 0, Data: data}), page, testSaveHost, testSaveNonce, false, ""},
		{"bad session id refused", printChunkMessage(t, printChunkRequest{ID: "has/slash", Seq: 0, Data: data}), page, testSaveHost, testSaveNonce, false, ""},
		{"not json refused", msgPrintDocumentChunk + testSaveNonce + ":{nope", page, testSaveHost, testSaveNonce, false, ""},
		{"not base64 aborts session", printChunkMessage(t, printChunkRequest{ID: "bad", Seq: 0, Data: "!!!not base64!!!"}), page, testSaveHost, testSaveNonce, false, "bad"},
		{"out-of-order aborts session", printChunkMessage(t, printChunkRequest{ID: "b", Seq: 1, Data: data}), page, testSaveHost, testSaveNonce, false, "b"},
	}
	newSession(t, "a")
	newSession(t, "bad")
	newSession(t, "b")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ok := appendPrintChunk(tc.message, tc.origin, tc.host, tc.nonce)
			if ok != tc.wantOK {
				t.Fatalf("appendPrintChunk(%q) = %v, want %v", tc.message, ok, tc.wantOK)
			}
			if tc.abortsID != "" {
				pendingPrintsMu.Lock()
				_, exists := pendingPrints[tc.abortsID]
				pendingPrintsMu.Unlock()
				if exists {
					t.Fatalf("session %q still pending after refused chunk", tc.abortsID)
				}
			}
		})
	}
	// The first valid chunk moved session "a" to seq 1; the refused messages
	// above did not consume it, so a later seq 1 is still accepted.
	if !appendPrintChunk(printChunkMessage(t, printChunkRequest{ID: "a", Seq: 1, Data: data}), page, testSaveHost, testSaveNonce) {
		t.Fatal("valid seq 1 refused after earlier refusals")
	}
}

func TestAppendPrintChunkOversizedChunkAborts(t *testing.T) {
	resetPrintSessions(t)
	page := testSaveOrigin()
	if _, ok := startPendingPrint(printStartMessage(t, printStartRequest{ID: "big"}), page, testSaveHost, testSaveNonce); !ok {
		t.Fatal("start refused")
	}
	encoded := base64.StdEncoding.EncodedLen(maxPrintChunkBytes) + 1
	data := strings.Repeat("A", encoded)
	if appendPrintChunk(printChunkMessage(t, printChunkRequest{ID: "big", Seq: 0, Data: data}), page, testSaveHost, testSaveNonce) {
		t.Fatal("chunk over maxPrintChunkBytes accepted")
	}
	pendingPrintsMu.Lock()
	_, exists := pendingPrints["big"]
	pendingPrintsMu.Unlock()
	if exists {
		t.Fatal("session still pending after oversized chunk")
	}
}

func TestAppendPrintChunkDocumentCapBoundary(t *testing.T) {
	resetPrintSessions(t)
	page := testSaveOrigin()
	// Seed a session that is one byte under the document cap so the limit is
	// exercised without transferring 512 MiB.
	pendingPrintsMu.Lock()
	pendingPrints["cap"] = &pendingPrint{id: "cap", received: printMaxDocumentBytes - 1, lastActivity: time.Now()}
	pendingPrintsMu.Unlock()
	two := base64.StdEncoding.EncodeToString([]byte("ab"))
	if appendPrintChunk(printChunkMessage(t, printChunkRequest{ID: "cap", Seq: 0, Data: two}), page, testSaveHost, testSaveNonce) {
		t.Fatal("chunk crossing printMaxDocumentBytes accepted")
	}
	pendingPrintsMu.Lock()
	_, exists := pendingPrints["cap"]
	pendingPrintsMu.Unlock()
	if exists {
		t.Fatal("session still pending after crossing the document cap")
	}

	pendingPrintsMu.Lock()
	pendingPrints["exact"] = &pendingPrint{id: "exact", received: printMaxDocumentBytes - 2, lastActivity: time.Now()}
	pendingPrintsMu.Unlock()
	if !appendPrintChunk(printChunkMessage(t, printChunkRequest{ID: "exact", Seq: 0, Data: two}), page, testSaveHost, testSaveNonce) {
		t.Fatal("chunk ending exactly at printMaxDocumentBytes refused")
	}
}

func TestFinishPendingPrintRefusals(t *testing.T) {
	resetPrintSessions(t)
	page := testSaveOrigin()
	data := base64.StdEncoding.EncodeToString([]byte("abc"))
	if _, ok := startPendingPrint(printStartMessage(t, printStartRequest{ID: "s"}), page, testSaveHost, testSaveNonce); !ok {
		t.Fatal("start refused")
	}
	if !appendPrintChunk(printChunkMessage(t, printChunkRequest{ID: "s", Seq: 0, Data: data}), page, testSaveHost, testSaveNonce) {
		t.Fatal("chunk refused")
	}
	cases := []struct {
		name    string
		message string
		origin  *application.OriginInfo
		nonce   string
	}{
		{"wrong size", printEndMessage(t, printEndRequest{ID: "s", Size: 4, Chunks: 1}), page, testSaveNonce},
		{"wrong chunk count", printEndMessage(t, printEndRequest{ID: "s", Size: 3, Chunks: 2}), page, testSaveNonce},
		{"wrong nonce", msgPrintDocumentEnd + "0000" + testSaveNonce[4:] + `:{"id":"s","size":3,"chunks":1}`, page, testSaveNonce},
		{"external frame", printEndMessage(t, printEndRequest{ID: "s", Size: 3, Chunks: 1}), &application.OriginInfo{Origin: "https://evil.example/"}, testSaveNonce},
		{"bad session id", printEndMessage(t, printEndRequest{ID: "has/slash", Size: 3, Chunks: 1}), page, testSaveNonce},
		{"not json", msgPrintDocumentEnd + testSaveNonce + ":{nope", page, testSaveNonce},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := finishPendingPrint(tc.message, tc.origin, testSaveHost, tc.nonce); ok {
				t.Fatalf("finishPendingPrint accepted %s", tc.name)
			}
		})
	}
	pendingPrintsMu.Lock()
	_, exists := pendingPrints["s"]
	pendingPrintsMu.Unlock()
	if exists {
		t.Fatal("session still pending after mismatched end")
	}

	if _, ok := startPendingPrint(printStartMessage(t, printStartRequest{ID: "empty"}), page, testSaveHost, testSaveNonce); !ok {
		t.Fatal("start refused")
	}
	if _, ok := finishPendingPrint(printEndMessage(t, printEndRequest{ID: "empty", Size: 0, Chunks: 0}), page, testSaveHost, testSaveNonce); ok {
		t.Fatal("finish accepted an empty document")
	}
	if _, ok := finishPendingPrint(printEndMessage(t, printEndRequest{ID: "unknown", Size: 1, Chunks: 1}), page, testSaveHost, testSaveNonce); ok {
		t.Fatal("finish accepted an unknown session")
	}
}

func TestPrintTransferInterleavedSessions(t *testing.T) {
	resetPrintSessions(t)
	page := testSaveOrigin()
	for _, id := range []string{"a", "b"} {
		if _, ok := startPendingPrint(printStartMessage(t, printStartRequest{ID: id}), page, testSaveHost, testSaveNonce); !ok {
			t.Fatalf("start %q refused", id)
		}
	}
	chunk := func(id string, seq int64, text string) {
		t.Helper()
		data := base64.StdEncoding.EncodeToString([]byte(text))
		if !appendPrintChunk(printChunkMessage(t, printChunkRequest{ID: id, Seq: seq, Data: data}), page, testSaveHost, testSaveNonce) {
			t.Fatalf("chunk %s[%d] refused", id, seq)
		}
	}
	chunk("a", 0, "left ")
	chunk("b", 0, "one ")
	chunk("a", 1, "right")
	chunk("b", 1, "two")
	htmlA, okA := finishPendingPrint(printEndMessage(t, printEndRequest{ID: "a", Size: int64(len("left right")), Chunks: 2}), page, testSaveHost, testSaveNonce)
	htmlB, okB := finishPendingPrint(printEndMessage(t, printEndRequest{ID: "b", Size: int64(len("one two")), Chunks: 2}), page, testSaveHost, testSaveNonce)
	if !okA || !okB {
		t.Fatalf("finish interleaved sessions: a=%v b=%v", okA, okB)
	}
	if htmlA != "left right" || htmlB != "one two" {
		t.Fatalf("assembled a=%q b=%q, want %q %q", htmlA, htmlB, "left right", "one two")
	}
}

// A full SPA chunk: 2 MiB UTF-16 code units of 3-byte characters encode to
// 6,291,456 UTF-8 bytes and exactly 8,388,608 base64 chars. The shell accepts
// that chunk and assembles it byte-exactly.
func TestAppendPrintChunkFullSizeChunkAccepted(t *testing.T) {
	resetPrintSessions(t)
	page := testSaveOrigin()
	if _, ok := startPendingPrint(printStartMessage(t, printStartRequest{ID: "full"}), page, testSaveHost, testSaveNonce); !ok {
		t.Fatal("start refused")
	}
	raw := bytes.Repeat([]byte("世"), 2*1024*1024)
	encoded := base64.StdEncoding.EncodeToString(raw)
	if len(encoded) != 8_388_608 {
		t.Fatalf("base64 length = %d, want 8388608", len(encoded))
	}
	if !appendPrintChunk(printChunkMessage(t, printChunkRequest{ID: "full", Seq: 0, Data: encoded}), page, testSaveHost, testSaveNonce) {
		t.Fatal("full-size chunk refused")
	}
	html, ok := finishPendingPrint(printEndMessage(t, printEndRequest{ID: "full", Size: int64(len(raw)), Chunks: 1}), page, testSaveHost, testSaveNonce)
	if !ok {
		t.Fatal("finish refused a complete full-size transfer")
	}
	if !bytes.Equal([]byte(html), raw) {
		t.Fatalf("assembled %d bytes, want %d", len(html), len(raw))
	}
}

func TestReapStalePendingPrints(t *testing.T) {
	resetPrintSessions(t)
	page := testSaveOrigin()
	if _, ok := startPendingPrint(printStartMessage(t, printStartRequest{ID: "stale"}), page, testSaveHost, testSaveNonce); !ok {
		t.Fatal("start refused stale session")
	}
	if _, ok := startPendingPrint(printStartMessage(t, printStartRequest{ID: "fresh"}), page, testSaveHost, testSaveNonce); !ok {
		t.Fatal("start refused fresh session")
	}
	if got := reapStalePendingPrints(time.Now()); got != 0 {
		t.Fatalf("reapStalePendingPrints(now) = %d, want 0", got)
	}
	pendingPrintsMu.Lock()
	pendingPrints["stale"].lastActivity = time.Now().Add(-pendingPrintIdleTimeout - time.Minute)
	pendingPrintsMu.Unlock()
	if got := reapStalePendingPrints(time.Now()); got != 1 {
		t.Fatalf("reapStalePendingPrints() = %d, want 1", got)
	}
	pendingPrintsMu.Lock()
	_, staleExists := pendingPrints["stale"]
	_, freshExists := pendingPrints["fresh"]
	pendingPrintsMu.Unlock()
	if staleExists || !freshExists {
		t.Fatalf("after reap: stale=%v fresh=%v, want false/true", staleExists, freshExists)
	}
}

func TestPrintAckScriptDispatchesIDStepSeqAndOK(t *testing.T) {
	msg := msgPrintDocumentChunk + testSaveNonce + `:{"id":"sid-1","seq":3,"data":"AAE="}`
	script, ok := printAckScript(msg, true)
	if !ok {
		t.Fatalf("printAckScript refused a well-formed chunk message")
	}
	want := `window.dispatchEvent(new CustomEvent("ocode:print-ack",{detail:{"id":"sid-1","step":"chunk","seq":3,"ok":true}}))`
	if script != want {
		t.Fatalf("script = %s\nwant    %s", script, want)
	}
	for _, tc := range []struct {
		msg  string
		step string
	}{
		{msgPrintDocumentStart + testSaveNonce + `:{"id":"sid-1"}`, "start"},
		{msgPrintDocumentEnd + testSaveNonce + `:{"id":"sid-1","size":3,"chunks":1}`, "end"},
	} {
		script, ok := printAckScript(tc.msg, false)
		if !ok || !strings.Contains(script, `"step":"`+tc.step+`"`) || !strings.Contains(script, `"ok":false`) {
			t.Fatalf("%s refusal ack = %q (ok=%v)", tc.step, script, ok)
		}
	}
	for _, msg := range []string{
		msgPrintDocumentStart + testSaveNonce + `:{"seq":0}`,
		msgPrintDocumentEnd + testSaveNonce + ":not json",
		msgPrintDocumentEnd + testSaveNonce + "-no-body",
		"ocode:print-document:" + testSaveNonce + `:{"id":"old"}`,
		msgSaveFileChunk + testSaveNonce + `:{"id":"sid-1","seq":0}`,
	} {
		if script, ok := printAckScript(msg, true); ok {
			t.Fatalf("printAckScript(%q) built %q, want no ack", msg, script)
		}
	}
}

// The print cap lives in Go (printMaxDocumentBytes) and again in the SPA
// (MAX_PRINT_DOCUMENT_BYTES in web/src/lib/wails.ts). Parse the TS constant so a
// one-sided edit fails here instead of after a whole transfer.
func TestDesktopPrintCapMatchesWeb(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "lib", "wails.ts"))
	if err != nil {
		t.Fatalf("read wails.ts: %v", err)
	}
	m := regexp.MustCompile(`(?m)^export const MAX_PRINT_DOCUMENT_BYTES\s*=\s*([^;]+);`).FindStringSubmatch(string(src))
	if m == nil {
		t.Fatal("MAX_PRINT_DOCUMENT_BYTES not found in web/src/lib/wails.ts")
	}
	got, err := intProduct(m[1])
	if err != nil {
		t.Fatalf("MAX_PRINT_DOCUMENT_BYTES = %q: %v", m[1], err)
	}
	if got != printMaxDocumentBytes {
		t.Fatalf("MAX_PRINT_DOCUMENT_BYTES = %d, printMaxDocumentBytes = %d; keep them equal", got, printMaxDocumentBytes)
	}
}

func TestMsgPrintPrefixesAreNotWailsReserved(t *testing.T) {
	for _, msg := range []string{msgPrintDocumentStart, msgPrintDocumentChunk, msgPrintDocumentEnd, msgPrintWindowReady} {
		if strings.HasPrefix(msg, "wails:") {
			t.Fatalf("message %q must not start with the reserved %q prefix", msg, "wails:")
		}
	}
}

func TestPrintWindowRegistry(t *testing.T) {
	const name = "ocode-print-registry-test"
	if isPrintWindowName(name) {
		t.Fatalf("window %q registered as a print window before it was marked", name)
	}
	markPrintWindow(name)
	t.Cleanup(func() { unmarkPrintWindow(name) })
	if !isPrintWindowName(name) {
		t.Fatalf("window %q not registered as a print window after markPrintWindow", name)
	}
	unmarkPrintWindow(name)
	if isPrintWindowName(name) {
		t.Fatalf("window %q still registered as a print window after unmarkPrintWindow", name)
	}
	if isPrintWindowName("ocode-main") {
		t.Fatal("unknown window name registered as a print window")
	}
}

func TestPrintWindowReadyIsOneShot(t *testing.T) {
	const name = "ocode-print-oneshot-test"
	markPrintWindow(name)
	t.Cleanup(func() { unmarkPrintWindow(name) })
	if !consumePrintWindowReady(name) {
		t.Fatal("first ready message from a registered print window was refused")
	}
	for i := range 3 {
		if consumePrintWindowReady(name) {
			t.Fatalf("ready message %d from the same print window started a second print", i+2)
		}
	}
	// A consumed window stays registered, so its other messages still take the
	// print-window path and are dropped there rather than reaching the ocode page.
	if !isPrintWindowName(name) {
		t.Fatal("print window lost its registration after its ready message was consumed")
	}
}

func TestPrintWindowReadyRefusedWhenUnregistered(t *testing.T) {
	const name = "ocode-print-unregistered-test"
	if consumePrintWindowReady(name) {
		t.Fatal("ready message from an unregistered window started a print")
	}
	markPrintWindow(name)
	unmarkPrintWindow(name)
	if consumePrintWindowReady(name) {
		t.Fatal("ready message from a closed print window started a print")
	}
}
