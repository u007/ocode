package usage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// withTempUsageDir points the package's records file at a temp dir for the
// duration of the test, mirroring TestRecordAndQuery's isolation.
func withTempUsageDir(t *testing.T) {
	t.Helper()
	tmpDir := t.TempDir()
	origDir := dataDirFn
	dataDirFn = func() (string, error) {
		return filepath.Join(tmpDir, "usage"), nil
	}
	t.Cleanup(func() { dataDirFn = origDir })
}

// TestRecordSessionIDRoundTrip pins the ledger's session attribution: a record
// written with a session id reads back with it, and a legacy row without `sid`
// decodes as empty rather than erroring.
func TestRecordSessionIDRoundTrip(t *testing.T) {
	withTempUsageDir(t)
	now := time.Date(2026, 9, 19, 10, 0, 0, 0, time.UTC)

	if err := RecordUsageForSession(now, "ses_a", "m1", "p1", 100, 50, 10, 150, 0.001); err != nil {
		t.Fatalf("RecordUsageForSession: %v", err)
	}
	// Unattributed row (process-global), written through the legacy signature.
	if err := RecordUsage(now.Add(time.Minute), "m2", "p2", 10, 5, 0, 15, 0.0002); err != nil {
		t.Fatalf("RecordUsage: %v", err)
	}

	recs, err := Query(time.Time{}, now.Add(time.Hour))
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("got %d records, want 2", len(recs))
	}
	if recs[0].SessionID != "ses_a" {
		t.Errorf("recs[0].SessionID = %q, want ses_a", recs[0].SessionID)
	}
	if recs[1].SessionID != "" {
		t.Errorf("recs[1].SessionID = %q, want empty (unattributed)", recs[1].SessionID)
	}

	// A legacy row (no `sid` key at all) must decode without error.
	path, err := recordsPath()
	if err != nil {
		t.Fatalf("recordsPath: %v", err)
	}
	legacy := `{"t":"2026-09-19T09:00:00Z","m":"legacy","pt":1,"ct":2,"tt":3,"sp":0.5}` + "\n"
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		t.Fatalf("open records: %v", err)
	}
	if _, err := f.WriteString(legacy); err != nil {
		t.Fatalf("write legacy: %v", err)
	}
	f.Close()

	recs, err = Query(time.Time{}, now.Add(time.Hour))
	if err != nil {
		t.Fatalf("Query after legacy: %v", err)
	}
	var found bool
	for _, r := range recs {
		if r.Model == "legacy" {
			found = true
			if r.SessionID != "" {
				t.Errorf("legacy SessionID = %q, want empty", r.SessionID)
			}
			if r.Spend != 0.5 {
				t.Errorf("legacy Spend = %v, want 0.5", r.Spend)
			}
		}
	}
	if !found {
		t.Fatal("legacy record not returned by Query")
	}
}

// TestSessionSpendSumsOnlyThatSession pins the per-session ledger fallback: the
// sum includes only rows tagged with the requested session.
func TestSessionSpendSumsOnlyThatSession(t *testing.T) {
	withTempUsageDir(t)
	now := time.Now()

	_ = RecordUsageForSession(now, "ses_a", "m", "p", 1, 1, 0, 2, 0.25)
	_ = RecordUsageForSession(now, "ses_a", "m", "p", 1, 1, 0, 2, 0.10)
	_ = RecordUsageForSession(now, "ses_b", "m", "p", 1, 1, 0, 2, 9.99)
	_ = RecordUsage(now, "m", "p", 1, 1, 0, 2, 5.00) // unattributed

	got, err := SessionSpend("ses_a")
	if err != nil {
		t.Fatalf("SessionSpend: %v", err)
	}
	if got < 0.3499 || got > 0.3501 {
		t.Fatalf("SessionSpend(ses_a) = %v, want 0.35", got)
	}
	if got, _ := SessionSpend(""); got != 0 {
		t.Fatalf("SessionSpend(\"\") = %v, want 0", got)
	}
}

// TestSessionSpendMissingFileIsZero covers a fresh install with no ledger yet.
func TestSessionSpendMissingFileIsZero(t *testing.T) {
	withTempUsageDir(t)
	got, err := SessionSpend("ses_none")
	if err != nil {
		t.Fatalf("SessionSpend: %v", err)
	}
	if got != 0 {
		t.Fatalf("SessionSpend = %v, want 0", got)
	}
}

// TestRecordMarshalOmitsEmptySessionID guards the wire shape: an unattributed
// record must not emit a `sid` field.
func TestRecordMarshalOmitsEmptySessionID(t *testing.T) {
	b, err := json.Marshal(Record{Model: "m"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if containsKey(b, "sid") {
		t.Fatalf("unattributed record marshaled %s, want no sid key", b)
	}
	b, err = json.Marshal(Record{Model: "m", SessionID: "ses_a"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !containsKey(b, "sid") {
		t.Fatalf("attributed record marshaled %s, want sid key", b)
	}
}

func containsKey(b []byte, key string) bool {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return false
	}
	_, ok := m[key]
	return ok
}

// BenchmarkSessionSpend measures SessionSpend over a ledger of a few thousand
// records spread across many sessions, the shape a long-running server sees
// when it totals one session's spend on every status poll.
func BenchmarkSessionSpend(b *testing.B) {
	tmpDir := b.TempDir()
	origDir := dataDirFn
	dataDirFn = func() (string, error) {
		return filepath.Join(tmpDir, "usage"), nil
	}
	b.Cleanup(func() { dataDirFn = origDir })

	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	const records = 3000
	const sessions = 60
	for i := 0; i < records; i++ {
		sid := fmt.Sprintf("ses_%02d", i%sessions)
		if err := RecordUsageForSession(now.Add(time.Duration(i)*time.Second), sid, "model-x", "prov", 100, 50, 0, 150, 0.0001*float64(i%7+1)); err != nil {
			b.Fatalf("seed record %d: %v", i, err)
		}
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := SessionSpend("ses_07")
		if err != nil {
			b.Fatalf("SessionSpend: %v", err)
		}
		if got <= 0 {
			b.Fatalf("SessionSpend = %v, want > 0", got)
		}
	}
}

// TestSessionSpendIndexIncremental pins the shared ledger index that serves
// SessionSpend and LastModelForSession: spend must follow appends without
// double-counting, ignore a torn tail until its newline lands, rebuild after
// the ledger shrinks, and count a record whose model is empty (the model is
// then not attributed, but the spend still is).
func TestSessionSpendIndexIncremental(t *testing.T) {
	withTempUsageDir(t)
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	const eps = 1e-9

	spend := func(sid string) float64 {
		t.Helper()
		got, err := SessionSpend(sid)
		if err != nil {
			t.Fatalf("SessionSpend(%s): %v", sid, err)
		}
		return got
	}
	wantSpend := func(sid string, want float64) {
		t.Helper()
		if got := spend(sid); got < want-eps || got > want+eps {
			t.Fatalf("SessionSpend(%s) = %v, want %v", sid, got, want)
		}
	}

	// 1. Empty-model record: spend counts, no model is attributed.
	if err := RecordUsageForSession(now, "ses_x", "", "", 1, 1, 0, 2, 0.25); err != nil {
		t.Fatalf("record empty-model: %v", err)
	}
	wantSpend("ses_x", 0.25)
	if got, _ := LastModelForSession("ses_x"); got != "" {
		t.Fatalf("empty-model row attributed model %q, want none", got)
	}

	// 2. Append a row with a model; the same index answers both questions.
	if err := RecordUsageForSession(now.Add(time.Minute), "ses_x", "m", "p", 1, 1, 0, 2, 0.5); err != nil {
		t.Fatalf("record x2: %v", err)
	}
	wantSpend("ses_x", 0.75)
	if got, _ := LastModelForSession("ses_x"); got != "p/m" {
		t.Fatalf("LastModelForSession(ses_x) = %q, want p/m", got)
	}
	// Repeated queries with no new rows must not re-add the same lines.
	wantSpend("ses_x", 0.75)
	wantSpend("ses_x", 0.75)

	// 3. A second session is tallied separately.
	if err := RecordUsageForSession(now.Add(2*time.Minute), "ses_y", "m", "p", 1, 1, 0, 2, 1.0); err != nil {
		t.Fatalf("record y: %v", err)
	}
	wantSpend("ses_y", 1.0)
	wantSpend("ses_x", 0.75)

	// 4. Append again after a query; only the new row is added.
	if err := RecordUsageForSession(now.Add(3*time.Minute), "ses_x", "m", "p", 1, 1, 0, 2, 0.1); err != nil {
		t.Fatalf("record x3: %v", err)
	}
	wantSpend("ses_x", 0.85)

	// 5. A torn tail (no newline yet) is not consumed; completing it counts it once.
	path, err := recordsPath()
	if err != nil {
		t.Fatalf("recordsPath: %v", err)
	}
	torn := `{"t":"2026-12-02T10:05:00Z","m":"m","p":"p","sid":"ses_x","sp":0.2}`
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open ledger: %v", err)
	}
	if _, err := f.WriteString(torn); err != nil {
		f.Close()
		t.Fatalf("write torn row: %v", err)
	}
	f.Close()
	wantSpend("ses_x", 0.85)
	f, err = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("reopen ledger: %v", err)
	}
	if _, err := f.WriteString("\n"); err != nil {
		f.Close()
		t.Fatalf("complete torn row: %v", err)
	}
	f.Close()
	wantSpend("ses_x", 1.05)

	// 6. Shrink: a replaced, smaller ledger must rebuild the index from scratch.
	replacement := `{"t":"2026-12-02T11:00:00Z","m":"n","p":"q","sid":"ses_x","sp":0.01}` + "\n"
	if err := os.WriteFile(path, []byte(replacement), 0o644); err != nil {
		t.Fatalf("replace ledger: %v", err)
	}
	wantSpend("ses_x", 0.01)
	wantSpend("ses_y", 0)
	if got, _ := LastModelForSession("ses_x"); got != "q/n" {
		t.Fatalf("LastModelForSession after shrink = %q, want q/n", got)
	}
}
