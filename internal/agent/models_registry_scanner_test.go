package agent

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// appendHistory must not truncate the JSONL sidecar when scanning it fails.
// A line longer than bufio.Scanner's token limit stops Scan with ErrTooLong;
// the old code fell through to Truncate and silently discarded every line.
func TestAppendHistoryDoesNotTruncateOnScannerError(t *testing.T) {
	withSandboxedModelsCache(t)
	path, err := historyPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	longLine := append([]byte(`{"ts":"long","source":"auto"}`), bytes.Repeat([]byte("x"), 70*1024)...)
	content := append(longLine, '\n')
	content = append(content, []byte(`{"ts":"tail","source":"auto"}`+"\n")...)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	appendHistory(HistoryEntry{TS: "new", Source: "auto"})

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("history file changed despite scanner error: before %d bytes, after %d bytes", len(before), len(after))
	}
}
