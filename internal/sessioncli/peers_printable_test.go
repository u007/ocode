package sessioncli

import (
	"strings"
	"testing"

	"github.com/u007/ocode/internal/peerctl"
)

// TestFormatRemoteSessionLineStripsTerminalControls: every field of a remote
// session comes from another machine, so an escape sequence in any of them must
// not reach the terminal.
func TestFormatRemoteSessionLineStripsTerminalControls(t *testing.T) {
	esc := "\x1b[2J\x1b]0;pwned\x07"
	line := formatRemoteSessionLine(peerctl.RemoteSession{
		Host:        "dev@box" + esc,
		ID:          "rs-1" + esc,
		Status:      "idle" + esc,
		PendingAsk:  "approve" + esc,
		ProjectPath: "/srv/app" + esc,
	})
	if strings.ContainsAny(line, "\x1b\x07") {
		t.Fatalf("control bytes reached the terminal line: %q", line)
	}
}

// TestFormatRemoteNoteStripsTerminalControls: a note's reason and host are
// remote text too.
func TestFormatRemoteNoteStripsTerminalControls(t *testing.T) {
	esc := "\x1b[31mred\x1b[0m"
	for _, n := range []peerctl.RemoteNote{
		{Host: "", Reason: esc},
		{Host: "dev@box", Reason: esc, Partial: true},
		{Host: "dev@box", Reason: esc},
	} {
		if line := formatRemoteNote(n); strings.Contains(line, "\x1b") {
			t.Fatalf("note reached the terminal with an escape: %q", line)
		}
	}
}

// TestPrintableCapsLongFields: a remote field cannot flood one line.
func TestPrintableCapsLongFields(t *testing.T) {
	got := printable(strings.Repeat("a", printableMax+50))
	if n := len([]rune(got)); n != printableMax+1 {
		t.Fatalf("len = %d runes, want %d (cap plus ellipsis)", n, printableMax+1)
	}
}
