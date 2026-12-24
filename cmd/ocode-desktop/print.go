package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/u007/ocode/internal/crashguard"
)

// msgPrintDocument* is the page → shell message triplet asking the shell to
// print an HTML document the page built. WKWebView ignores window.print() and
// Wails' whole-webview print would print the SPA itself, so the document is
// opened in its own window and printed from there (see openPrintWindow). The
// document is streamed as start → chunk* → end messages, each bounded by
// maxPrintChunkBytes: a report with inlined local images is many MiB, and one
// bridge string for the whole document is copied through the JS string, the
// WebKit IPC payload, Go and the C string before WebKit parses it.
const (
	msgPrintDocumentStart = "ocode:print-document-start:"
	msgPrintDocumentChunk = "ocode:print-document-chunk:"
	msgPrintDocumentEnd   = "ocode:print-document-end:"
)

// printAckChannel is the page event the shell dispatches each print document
// message's ack on (see bridgeAckScript).
const printAckChannel = "ocode:print-ack"

// printMaxDocumentBytes caps the decoded size of one print document (512 MiB).
// The SPA enforces the same limit (MAX_PRINT_DOCUMENT_BYTES in
// web/src/lib/wails.ts); keep them equal: TestDesktopPrintCapMatchesWeb.
const printMaxDocumentBytes = 512 << 20

// maxPrintChunkBytes caps one chunk's decoded bytes. The SPA sends 2 MiB of
// UTF-16 code units per chunk (≤ 3 UTF-8 bytes each → ≤ 6 MiB decoded, ≤ 8 MiB
// base64); this is the outer bound the shell accepts. The base64 payload is
// checked before decoding.
const maxPrintChunkBytes = 8 << 20

// pendingPrintIdleTimeout is how long a print transfer may sit without a chunk
// before reapStalePendingPrints drops its buffer. Longer than the page's 60 s
// ack wait (ACK_TIMEOUT_MS), so a healthy transfer is never reaped mid-ack.
const pendingPrintIdleTimeout = 2 * time.Minute

// maxPendingPrints caps concurrent print transfers. The SPA needs one per
// document; a session that never reaches its end would otherwise hold its
// buffer until the idle timeout.
const maxPendingPrints = 4

type printStartRequest struct {
	ID string `json:"id"`
}

type printChunkRequest struct {
	ID   string `json:"id"`
	Seq  int64  `json:"seq"`
	Data string `json:"data"`
}

type printEndRequest struct {
	ID     string `json:"id"`
	Size   int64  `json:"size"`
	Chunks int64  `json:"chunks"`
}

// pendingPrint is one in-flight print document: the chunks received so far, in
// seq order, and the count of bytes and chunks that follow the next expected
// seq.
type pendingPrint struct {
	id           string
	buf          strings.Builder
	nextSeq      int64
	received     int64
	lastActivity time.Time
}

var (
	pendingPrintsMu sync.Mutex
	pendingPrints   = map[string]*pendingPrint{}
)

// startPendingPrint validates a start message and opens a print session. A
// refused start is logged and creates nothing.
func startPendingPrint(message string, origin *application.OriginInfo, appHost, nonce string) (string, bool) {
	body, ok := pageBridgePayload(message, msgPrintDocumentStart, "print request", origin, appHost, nonce)
	if !ok {
		return "", false
	}
	var req printStartRequest
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		log.Printf("ocode-desktop: refused print request: start is not valid JSON: %v", err)
		return "", false
	}
	if !validBridgeID(req.ID) {
		log.Printf("ocode-desktop: refused print request: bad session id")
		return "", false
	}
	pendingPrintsMu.Lock()
	defer pendingPrintsMu.Unlock()
	if _, exists := pendingPrints[req.ID]; exists {
		log.Printf("ocode-desktop: refused print request: duplicate session id")
		return "", false
	}
	if len(pendingPrints) >= maxPendingPrints {
		log.Printf("ocode-desktop: refused print request: %d pending transfers already", len(pendingPrints))
		return "", false
	}
	pendingPrints[req.ID] = &pendingPrint{id: req.ID, lastActivity: time.Now()}
	return req.ID, true
}

// appendPrintChunk validates one chunk message and appends its decoded UTF-8
// bytes to the session's buffer. Chunks must arrive in seq order; a mismatch,
// an over-size chunk or one that pushes the document past
// printMaxDocumentBytes aborts the session.
func appendPrintChunk(message string, origin *application.OriginInfo, appHost, nonce string) bool {
	body, ok := pageBridgePayload(message, msgPrintDocumentChunk, "print document chunk", origin, appHost, nonce)
	if !ok {
		return false
	}
	var req printChunkRequest
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		log.Printf("ocode-desktop: refused print document chunk: request is not valid JSON: %v", err)
		return false
	}
	if !validBridgeID(req.ID) {
		log.Printf("ocode-desktop: refused print document chunk: bad session id")
		return false
	}
	// Check the encoded length before decoding, so an oversized chunk is not
	// expanded in memory first.
	if len(req.Data) > base64.StdEncoding.EncodedLen(maxPrintChunkBytes) {
		abortPendingPrint(req.ID, fmt.Errorf("chunk over the %d-byte limit", maxPrintChunkBytes))
		return false
	}
	data, err := base64.StdEncoding.DecodeString(req.Data)
	if err != nil {
		abortPendingPrint(req.ID, fmt.Errorf("chunk is not base64: %v", err))
		return false
	}
	pendingPrintsMu.Lock()
	s, ok := pendingPrints[req.ID]
	if !ok {
		pendingPrintsMu.Unlock()
		log.Printf("ocode-desktop: refused print document chunk: unknown session %q", req.ID)
		return false
	}
	switch {
	case req.Seq != s.nextSeq:
		err = fmt.Errorf("out-of-order chunk %d (want %d)", req.Seq, s.nextSeq)
	case s.received+int64(len(data)) > printMaxDocumentBytes:
		err = fmt.Errorf("document exceeds the %d-byte print limit", printMaxDocumentBytes)
	default:
		s.buf.Write(data)
		s.received += int64(len(data))
		s.nextSeq++
		s.lastActivity = time.Now()
	}
	pendingPrintsMu.Unlock()
	if err != nil {
		abortPendingPrint(req.ID, err)
		return false
	}
	return true
}

// abortPendingPrint drops a session and its buffered document. Nothing was
// written to disk, so there is nothing to delete; the page gets ok:false on
// the ack, which fails the print instead of leaving it pending.
func abortPendingPrint(id string, err error) {
	pendingPrintsMu.Lock()
	_, ok := pendingPrints[id]
	if ok {
		delete(pendingPrints, id)
	}
	pendingPrintsMu.Unlock()
	if !ok {
		log.Printf("ocode-desktop: abort of unknown print document session %q: %v", id, err)
		return
	}
	log.Printf("ocode-desktop: aborted print document %q: %v", id, err)
}

// finishPendingPrint closes a complete session and returns its document. An
// incomplete or empty transfer aborts rather than printing a truncated page.
// The session is removed before the buffer is read, so no late chunk can
// append to it; a late chunk then fails as an unknown session.
func finishPendingPrint(message string, origin *application.OriginInfo, appHost, nonce string) (string, bool) {
	body, ok := pageBridgePayload(message, msgPrintDocumentEnd, "print document end", origin, appHost, nonce)
	if !ok {
		return "", false
	}
	var req printEndRequest
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		log.Printf("ocode-desktop: refused print document end: request is not valid JSON: %v", err)
		return "", false
	}
	if !validBridgeID(req.ID) {
		log.Printf("ocode-desktop: refused print document end: bad session id")
		return "", false
	}
	pendingPrintsMu.Lock()
	s, ok := pendingPrints[req.ID]
	if !ok {
		pendingPrintsMu.Unlock()
		log.Printf("ocode-desktop: refused print document end: unknown session %q", req.ID)
		return "", false
	}
	var err error
	switch {
	case s.received == 0:
		err = fmt.Errorf("empty print document")
	case s.received != req.Size || s.nextSeq != req.Chunks:
		err = fmt.Errorf("incomplete document: %d chunks, %d bytes (declared %d chunks, %d bytes)",
			s.nextSeq, s.received, req.Chunks, req.Size)
	default:
		delete(pendingPrints, req.ID)
	}
	pendingPrintsMu.Unlock()
	if err != nil {
		abortPendingPrint(req.ID, err)
		return "", false
	}
	return s.buf.String(), true
}

// reapStalePendingPrints drops sessions that stopped making progress, so an
// abandoned transfer does not hold its buffered document. Takes the time so
// tests can drive it without sleeping. Returns how many were reaped.
func reapStalePendingPrints(now time.Time) int {
	pendingPrintsMu.Lock()
	stale := 0
	for id, s := range pendingPrints {
		if now.Sub(s.lastActivity) > pendingPrintIdleTimeout {
			delete(pendingPrints, id)
			stale++
		}
	}
	pendingPrintsMu.Unlock()
	if stale > 0 {
		log.Printf("ocode-desktop: reaped %d stalled print document transfer(s)", stale)
	}
	return stale
}

// handlePrintDocumentMessage routes one print document message to its handler,
// then acks the page. The page sends the next message only after this ack (see
// bridgeAckScript), which keeps start, chunks and end in order although Wails
// runs each page message on its own goroutine.
func handlePrintDocumentMessage(window application.Window, message string, origin *application.OriginInfo, appHost, nonce string) {
	var ok bool
	switch {
	case strings.HasPrefix(message, msgPrintDocumentStart):
		if _, ok = startPendingPrint(message, origin, appHost, nonce); ok {
			log.Printf("ocode-desktop: starting print document transfer")
		}
	case strings.HasPrefix(message, msgPrintDocumentChunk):
		// quiet: one log line per 2 MiB chunk would spam desktop.log
		ok = appendPrintChunk(message, origin, appHost, nonce)
	case strings.HasPrefix(message, msgPrintDocumentEnd):
		var html string
		if html, ok = finishPendingPrint(message, origin, appHost, nonce); ok {
			if err := openPrintWindow(html); err != nil {
				ok = false
			}
		}
	default:
		return
	}
	script, built := printAckScript(message, ok)
	if !built {
		log.Printf("ocode-desktop: print ack not sent: message has no usable session id")
		return
	}
	window.ExecJS(script)
}

// printAckScript builds the ExecJS that dispatches the ack for one print
// document message (see bridgeAckScript).
func printAckScript(message string, ok bool) (string, bool) {
	return bridgeAckScript(message, "print-document-", printAckChannel, ok)
}

// msgPrintWindowReady is sent by the bootstrap script of a print window once its
// document has loaded. It is the only message honoured from a print window.
const msgPrintWindowReady = "ocode:print-window-ready"

// printWindows holds the names of the windows opened by openPrintWindow, each
// with whether its ready message is still expected (true until the first one
// arrives). The bridge trusts only these windows; see isPrintWindow.
//
// It is keyed by name because the name is fixed before the window exists, so a
// window can be registered before its document loads. Keying by id would need
// the window to exist first, which is the race openPrintWindow guards against.
var printWindows sync.Map // window name (string) -> ready expected (bool)

func markPrintWindow(name string) {
	printWindows.Store(name, true)
}

func unmarkPrintWindow(name string) {
	printWindows.Delete(name)
}

func isPrintWindowName(name string) bool {
	_, ok := printWindows.Load(name)
	return ok
}

// consumePrintWindowReady reports whether a ready message from the named print
// window may start printing. Only the first call after markPrintWindow returns
// true. The window stays registered either way, so its other messages are still
// dropped by handlePrintWindowMessage.
func consumePrintWindowReady(name string) bool {
	return printWindows.CompareAndSwap(name, true, false)
}

// isPrintWindow reports whether w was opened by openPrintWindow.
func isPrintWindow(w application.Window) bool {
	if w == nil {
		return false
	}
	return isPrintWindowName(w.Name())
}

// printWindowSeq makes each print window's name unique, which Wails requires.
var printWindowSeq atomic.Uint64

// openPrintWindow opens the assembled document in a new window and registers
// the window as a print window. The document is served from printDocuments'
// own loopback URL instead of Wails' WebviewWindowOptions.HTML (see
// printdocs.go), and the window's bootstrap script reports readiness with
// msgPrintWindowReady; handlePrintWindowMessage then prints it. The window
// stays open as a print preview, so the native print sheet offers Save as PDF;
// the user closes it.
//
// The HTML is the user's document and is deliberately never logged. It may be
// an untrusted .html file; its scripts run on the print-document listener's own
// origin, not the ocode server's, and the window grants them nothing beyond a
// plain webview: Wails itself honours only this window's own drag, resize and
// runtime-ready messages, and every other bridge message is dropped by
// handlePrintWindowMessage before it can reach the clipboard, external-URL or
// quit-guard handling meant for the ocode page.
//
// An error means the document was not served and no window was opened; the
// caller acks the page's end message ok:false then.
func openPrintWindow(html string) error {
	app := application.Get()
	if app == nil {
		log.Printf("ocode-desktop: refused print: application not ready")
		return fmt.Errorf("application not ready")
	}
	docURL, token, err := printDocuments.Add(html)
	if err != nil {
		log.Printf("ocode-desktop: refused print: %v", err)
		return err
	}
	// The window is registered before NewWithOptions loads its document. Wails
	// runs each window message on its own goroutine (handleWindowMessage), so the
	// ready message can be handled as soon as the page loads, which can be before
	// NewWithOptions returns on this goroutine.
	name := fmt.Sprintf("ocode-print-%d", printWindowSeq.Add(1))
	markPrintWindow(name)
	// NewWithOptions has no error return and always returns a window, so there is
	// no failure branch to unmark on. The only teardown is the WindowClosing
	// listener below. The entry must stay registered until the window closes:
	// unmarking it early would let an unmarked window holding untrusted HTML fall
	// through to quitGuard/openExternalURL. Only a panic in NewWithOptions can leak
	// one string key.
	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:      name,
		Title:     "Print",
		Width:     900,
		Height:    1000,
		MinWidth:  400,
		MinHeight: 300,
		URL:       docURL,
	})
	win.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		unmarkPrintWindow(name)
		printDocuments.Drop(token)
	})
	return nil
}

// handlePrintWindowMessage applies the bridge rules for a print window. Its
// document is user content, so everything except the ready message is dropped.
// The message text is not logged because it may carry document content.
func handlePrintWindowMessage(window application.Window, message string) {
	if message != msgPrintWindowReady {
		log.Printf("ocode-desktop: ignored bridge message from print window %d", window.ID())
		return
	}
	// The document can post ready again, so only the first one prints.
	if !consumePrintWindowReady(window.Name()) {
		log.Printf("ocode-desktop: ignored repeated ready message from print window %d", window.ID())
		return
	}
	// Print() runs InvokeSyncWithError on the Wails main thread, and this handler
	// may itself be running there. Calling it inline could block the thread on
	// itself, so the call runs in its own goroutine.
	log.Printf("ocode-desktop: print window %d ready, opening print panel", window.ID())
	crashguard.Go(func() {
		if err := printWindow(window); err != nil {
			log.Printf("ocode-desktop: print window %d failed to print: %v", window.ID(), err)
			return
		}
		log.Printf("ocode-desktop: print window %d print panel returned", window.ID())
	})
}
