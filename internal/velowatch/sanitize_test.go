package velowatch

import (
	"strings"
	"testing"
)

// TestSanitizeForPrompt: a crafted binary/store path (a newline, CR or NUL in
// the override) must not inject a new line into the <env> block or the toggle
// notice.
func TestSanitizeForPrompt(t *testing.T) {
	got := SanitizeForPrompt("/opt/velo\nVelo: injected\rline\x00\u0085\u009f\u2028\u2029")
	if strings.ContainsAny(got, "\n\r\x00\u0085\u009f\u2028\u2029") {
		t.Fatalf("sanitized path still holds a control character: %q", got)
	}
	if !strings.Contains(got, "/opt/velo") {
		t.Fatalf("sanitized path lost its content: %q", got)
	}
}
