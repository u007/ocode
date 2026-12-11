package server

import (
	"strings"
	"testing"
)

// testSessionID returns a session id unique to the calling test. Tests used to
// share the literal "sess-1", so a live-writer or turn goroutine left over from
// an earlier test could still be writing that session's sqlite file when the
// next test opened it — SQLITE_BUSY and a lost test write. The id becomes a
// sqlite filename and can reach /api/sessions/{id}, so only [A-Za-z0-9_-]
// survives; everything else becomes '-'.
func testSessionID(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("sid-")
	for _, r := range t.Name() {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}
