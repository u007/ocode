package telegram

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/u007/ocode/internal/rc"
)

// sentRequest is one Bot API call the test server received.
type sentRequest struct {
	path string
	body string
}

// newRecordingBot returns a Bot whose Telegram client talks to a local server that
// records every call and answers each with a message id.
func newRecordingBot(t *testing.T) (*Bot, func() []sentRequest) {
	t.Helper()
	var mu sync.Mutex
	var calls []sentRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		calls = append(calls, sentRequest{path: r.URL.Path, body: string(raw)})
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":7}}`))
	}))
	t.Cleanup(srv.Close)
	b := NewBot("tok", nil, t.TempDir())
	b.client = &Client{token: "tok", apiURL: srv.URL + "/bottok", http: srv.Client()}
	return b, func() []sentRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]sentRequest(nil), calls...)
	}
}

// TestSendQuestionPromptRefusesUIForm: a form gets one plain message pointing to
// the web app. It posts no keyboard, registers no pending answer, and so cannot
// produce a list answer.
func TestSendQuestionPromptRefusesUIForm(t *testing.T) {
	b, calls := newRecordingBot(t)
	var ev questionEvent
	if err := json.Unmarshal([]byte(`{"request_id":"call_ui","questions":[{"kind":"ui","header":"Deploy form"}]}`), &ev); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	b.sendQuestionPrompt(42, rc.Entry{}, ev)

	got := calls()
	if len(got) != 1 {
		t.Fatalf("sent %d Bot API calls for a form, want exactly 1 plain message", len(got))
	}
	if !strings.HasSuffix(got[0].path, "/sendMessage") {
		t.Fatalf("call path = %q, want sendMessage", got[0].path)
	}
	if !strings.Contains(got[0].body, "web app") {
		t.Fatalf("message does not point to the web app: %s", got[0].body)
	}
	if strings.Contains(got[0].body, "reply_markup") {
		t.Fatalf("a form was sent with a keyboard: %s", got[0].body)
	}
	if n := len(b.pendingQuestions); n != 0 {
		t.Fatalf("a form registered %d pending question(s); a list answer could follow", n)
	}
}

// TestSendQuestionPromptStillOffersAQuestion is the control: an ordinary question
// still gets a keyboard and a pending entry.
func TestSendQuestionPromptStillOffersAQuestion(t *testing.T) {
	b, calls := newRecordingBot(t)
	var ev questionEvent
	if err := json.Unmarshal([]byte(`{"request_id":"call_q","questions":[{"header":"Pick","question":"Which?","options":[{"label":"A"}]}]}`), &ev); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	b.sendQuestionPrompt(42, rc.Entry{}, ev)
	got := calls()
	if len(got) != 1 || !strings.Contains(got[0].body, "reply_markup") {
		t.Fatalf("question was not sent with a keyboard: %+v", got)
	}
	if n := len(b.pendingQuestions); n != 1 {
		t.Fatalf("pending questions = %d, want 1", n)
	}
}
