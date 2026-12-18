package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/velowatch"
)

type veloHistoryCall struct {
	root, rel   string
	skip, limit int
}

type veloDiffCall struct {
	root, rel, snapshot, against string
}

type veloRestoreCall struct {
	root, rel, snapshot, currentHash string
}

type veloRestoreChunkCall struct {
	root, rel, snapshot, currentHash string
	hunk                             VeloChunkRange
}

func (f *fakeVeloService) FileHistory(_ context.Context, root, rel string, skip, limit int) (VeloFileHistory, error) {
	f.historyCall = &veloHistoryCall{root: root, rel: rel, skip: skip, limit: limit}
	return f.historyRes, f.historyErr
}

func (f *fakeVeloService) FileDiff(_ context.Context, root, rel, snapshot, against string) (VeloFileDiff, error) {
	f.diffCall = &veloDiffCall{root: root, rel: rel, snapshot: snapshot, against: against}
	return f.diffRes, f.diffErr
}

func (f *fakeVeloService) RestoreFile(_ context.Context, root, rel, snapshot, currentHash string) error {
	f.restoreCall = &veloRestoreCall{root: root, rel: rel, snapshot: snapshot, currentHash: currentHash}
	return f.restoreFileErr
}

func (f *fakeVeloService) RestoreChunk(_ context.Context, root, rel, snapshot, currentHash string, hunk VeloChunkRange) error {
	f.restoreChunkCall = &veloRestoreChunkCall{root: root, rel: rel, snapshot: snapshot, currentHash: currentHash, hunk: hunk}
	return f.restoreChunkErr
}

func veloHistoryGET(h *Handler, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	rec := httptest.NewRecorder()
	switch {
	case strings.HasPrefix(target, "/api/velo/file-history"):
		h.HandleVeloFileHistory(rec, req)
	case strings.HasPrefix(target, "/api/velo/file-diff"):
		h.HandleVeloFileDiff(rec, req)
	default:
		panic("unknown GET target " + target)
	}
	return rec
}

func veloHistoryPOST(h *Handler, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	rec := httptest.NewRecorder()
	switch target {
	case "/api/velo/restore":
		h.HandleVeloRestore(rec, req)
	case "/api/velo/restore-chunk":
		h.HandleVeloRestoreChunk(rec, req)
	default:
		panic("unknown POST target " + target)
	}
	return rec
}

func TestHandleVeloFileHistory_ValidatesAndReturnsVersions(t *testing.T) {
	h, root := veloTestHandler(t)
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	fake := &fakeVeloService{historyRes: VeloFileHistory{
		Enabled:  true,
		Versions: []VeloFileVersion{{Snapshot: "20261217T155112.177Z", Date: "2026-12-17 23:51:12 +0800", Status: "M", Tags: []string{"v1"}}},
		HasMore:  true,
	}}
	h.SetVeloService(fake)

	q := url.Values{"project": {root}, "path": {"sub/a.txt"}, "skip": {"5"}, "limit": {"10"}}
	rec := veloHistoryGET(h, "/api/velo/file-history?"+q.Encode())
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if fake.historyCall == nil || fake.historyCall.root != root || fake.historyCall.rel != "sub/a.txt" ||
		fake.historyCall.skip != 5 || fake.historyCall.limit != 10 {
		t.Fatalf("history call = %+v", fake.historyCall)
	}
	var got VeloFileHistory
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || !got.HasMore || len(got.Versions) != 1 || got.Versions[0].Snapshot != "20261217T155112.177Z" ||
		got.Versions[0].Status != "M" || len(got.Versions[0].Tags) != 1 {
		t.Fatalf("response = %+v", got)
	}
}

func TestHandleVeloFileHistory_DisabledReturnsEmptyArray(t *testing.T) {
	h, root := veloTestHandler(t)
	fake := &fakeVeloService{} // zero VeloFileHistory: enabled false, nil versions
	h.SetVeloService(fake)
	q := url.Values{"project": {root}, "path": {"a.txt"}}
	rec := veloHistoryGET(h, "/api/velo/file-history?"+q.Encode())
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"versions":[]`) {
		t.Fatalf("body = %s, want empty versions array", rec.Body.String())
	}
}

func TestHandleVeloFileHistory_RejectsBadRequests(t *testing.T) {
	h, root := veloTestHandler(t)
	fake := &fakeVeloService{}
	h.SetVeloService(fake)

	cases := []struct {
		name   string
		query  url.Values
		status int
	}{
		{"missing project", url.Values{"path": {"a.txt"}}, http.StatusBadRequest},
		{"unregistered project", url.Values{"project": {"/definitely/not/registered"}, "path": {"a.txt"}}, http.StatusBadRequest},
		{"missing path", url.Values{"project": {root}}, http.StatusBadRequest},
		{"traversal", url.Values{"project": {root}, "path": {"../secret"}}, http.StatusBadRequest},
		{"absolute outside", url.Values{"project": {root}, "path": {filepath.Join(filepath.Dir(root), "secret")}}, http.StatusBadRequest},
		{"bad skip", url.Values{"project": {root}, "path": {"a.txt"}, "skip": {"-1"}}, http.StatusBadRequest},
		{"bad limit", url.Values{"project": {root}, "path": {"a.txt"}, "limit": {"nope"}}, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake.historyCall = nil
			rec := veloHistoryGET(h, "/api/velo/file-history?"+tc.query.Encode())
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tc.status, rec.Body.String())
			}
			if fake.historyCall != nil {
				t.Fatalf("service called on rejected request: %+v", fake.historyCall)
			}
		})
	}
}

func TestHandleVeloFileDiff_ReturnsHunksAndSnapshot(t *testing.T) {
	h, root := veloTestHandler(t)
	fake := &fakeVeloService{diffRes: VeloFileDiff{
		Status:         "diff",
		SnapshotExists: true,
		AgainstExists:  true,
		CurrentHash:    "hash1",
		Hunks: []VeloDiffHunk{{
			OldStart: 1, OldEnd: 2, NewStart: 1, NewEnd: 3,
			Lines: []VeloDiffLine{{Kind: "delete", Text: "old", OldLine: 2}, {Kind: "insert", Text: "new", NewLine: 2}},
		}},
	}}
	h.SetVeloService(fake)
	q := url.Values{"project": {root}, "path": {"a.txt"}, "snapshot": {"20261217T155112.177Z"}}
	rec := veloHistoryGET(h, "/api/velo/file-diff?"+q.Encode())
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if fake.diffCall == nil || fake.diffCall.rel != "a.txt" || fake.diffCall.snapshot != "20261217T155112.177Z" ||
		fake.diffCall.against != "current" {
		t.Fatalf("diff call = %+v", fake.diffCall)
	}
	var got VeloFileDiff
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Snapshot != "20261217T155112.177Z" || got.Against != "current" || got.Status != "diff" ||
		got.CurrentHash != "hash1" || len(got.Hunks) != 1 || got.Hunks[0].NewEnd != 3 || len(got.Hunks[0].Lines) != 2 {
		t.Fatalf("response = %+v", got)
	}
}

func TestHandleVeloFileDiff_PassesPreviousSnapshotAsAgainst(t *testing.T) {
	h, root := veloTestHandler(t)
	fake := &fakeVeloService{diffRes: VeloFileDiff{
		Status:         "diff",
		SnapshotExists: true,
		AgainstExists:  true,
		Hunks:          []VeloDiffHunk{{OldStart: 0, OldEnd: 1, NewStart: 0, NewEnd: 1}},
	}}
	h.SetVeloService(fake)
	q := url.Values{
		"project":  {root},
		"path":     {"a.txt"},
		"snapshot": {"20261217T155129.437Z"},
		"against":  {"20261217T155112.177Z"},
	}
	rec := veloHistoryGET(h, "/api/velo/file-diff?"+q.Encode())
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if fake.diffCall == nil || fake.diffCall.against != "20261217T155112.177Z" ||
		fake.diffCall.snapshot != "20261217T155129.437Z" {
		t.Fatalf("diff call = %+v", fake.diffCall)
	}
	var got VeloFileDiff
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Against != "20261217T155112.177Z" || got.Snapshot != "20261217T155129.437Z" {
		t.Fatalf("response = %+v", got)
	}

	// Invalid against id is rejected before the service is called.
	fake.diffCall = nil
	q.Set("against", "bad/id")
	rec = veloHistoryGET(h, "/api/velo/file-diff?"+q.Encode())
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid against status = %d, want 400", rec.Code)
	}
	if fake.diffCall != nil {
		t.Fatalf("service called with invalid against: %+v", fake.diffCall)
	}
}

func TestHandleVeloFileDiff_RejectsBadSnapshotAndPath(t *testing.T) {
	h, root := veloTestHandler(t)
	fake := &fakeVeloService{}
	h.SetVeloService(fake)
	q := url.Values{"project": {root}, "path": {"a.txt"}}
	rec := veloHistoryGET(h, "/api/velo/file-diff?"+q.Encode())
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing snapshot status = %d", rec.Code)
	}
	q.Set("snapshot", "bad/id")
	rec = veloHistoryGET(h, "/api/velo/file-diff?"+q.Encode())
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid snapshot status = %d", rec.Code)
	}
	if fake.diffCall != nil {
		t.Fatalf("service called on rejected request: %+v", fake.diffCall)
	}
}

func TestHandleVeloRestore_CallsServiceWithRelPath(t *testing.T) {
	h, root := veloTestHandler(t)
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "a.txt"), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fake := &fakeVeloService{}
	h.SetVeloService(fake)
	body := `{"project":` + string(mustJSON(t, root)) + `,"path":"sub/a.txt","snapshot":"20261217T155112.177Z","current_hash":"abc"}`
	rec := veloHistoryPOST(h, "/api/velo/restore", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if fake.restoreCall == nil || fake.restoreCall.root != root || fake.restoreCall.rel != "sub/a.txt" ||
		fake.restoreCall.snapshot != "20261217T155112.177Z" || fake.restoreCall.currentHash != "abc" {
		t.Fatalf("restore call = %+v", fake.restoreCall)
	}
	if !strings.Contains(rec.Body.String(), `"restored":true`) {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestHandleVeloRestore_RejectsBadInputsAndSymlink(t *testing.T) {
	h, root := veloTestHandler(t)
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "target.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "sub", "link.txt")
	if err := os.Symlink(filepath.Join(root, "sub", "target.txt"), link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	// A symlinked parent escaping the root must also be rejected.
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "out.txt"), []byte("o\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(root, "linkdir")
	if err := os.Symlink(outside, linkDir); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	fake := &fakeVeloService{}
	h.SetVeloService(fake)

	cases := []struct {
		name string
		body string
	}{
		{"missing hash", `{"project":` + string(mustJSON(t, root)) + `,"path":"sub/target.txt","snapshot":"20261217T155112.177Z"}`},
		{"traversal", `{"project":` + string(mustJSON(t, root)) + `,"path":"../secret","snapshot":"20261217T155112.177Z","current_hash":"abc"}`},
		{"invalid snapshot", `{"project":` + string(mustJSON(t, root)) + `,"path":"sub/target.txt","snapshot":"bad/id","current_hash":"abc"}`},
		{"symlink target", `{"project":` + string(mustJSON(t, root)) + `,"path":"sub/link.txt","snapshot":"20261217T155112.177Z","current_hash":"abc"}`},
		{"symlink parent", `{"project":` + string(mustJSON(t, root)) + `,"path":"linkdir/out.txt","snapshot":"20261217T155112.177Z","current_hash":"abc"}`},
		{"bad json", `{`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake.restoreCall = nil
			rec := veloHistoryPOST(h, "/api/velo/restore", tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
			}
			if fake.restoreCall != nil {
				t.Fatalf("service called on rejected request: %+v", fake.restoreCall)
			}
		})
	}
}

func TestHandleVeloRestore_ErrorMapping(t *testing.T) {
	h, root := veloTestHandler(t)
	fake := &fakeVeloService{}
	h.SetVeloService(fake)
	body := `{"project":` + string(mustJSON(t, root)) + `,"path":"a.txt","snapshot":"20261217T155112.177Z","current_hash":"abc"}`
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"changed", velowatch.ErrFileChanged, http.StatusConflict},
		{"disabled", velowatch.ErrVeloDisabled, http.StatusConflict},
		{"not in snapshot", velowatch.ErrFileNotInSnapshot, http.StatusNotFound},
		{"snapshot missing", velowatch.ErrSnapshotNotFound, http.StatusNotFound},
		{"other", errors.New("boom"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake.restoreFileErr = tc.err
			rec := veloHistoryPOST(h, "/api/velo/restore", body)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tc.status, rec.Body.String())
			}
		})
	}
}

func TestHandleVeloRestoreChunk_PassesRangesAndValidates(t *testing.T) {
	h, root := veloTestHandler(t)
	fake := &fakeVeloService{}
	h.SetVeloService(fake)
	body := `{"project":` + string(mustJSON(t, root)) + `,"path":"a.txt","snapshot":"20261217T155112.177Z","current_hash":"abc","old_start":1,"old_end":2,"new_start":1,"new_end":4}`
	rec := veloHistoryPOST(h, "/api/velo/restore-chunk", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	want := VeloChunkRange{OldStart: 1, OldEnd: 2, NewStart: 1, NewEnd: 4}
	if fake.restoreChunkCall == nil || fake.restoreChunkCall.rel != "a.txt" || fake.restoreChunkCall.currentHash != "abc" ||
		fake.restoreChunkCall.hunk != want {
		t.Fatalf("chunk call = %+v", fake.restoreChunkCall)
	}

	badRanges := []string{
		`"old_start":-1,"old_end":2,"new_start":1,"new_end":4`,
		`"old_start":3,"old_end":2,"new_start":1,"new_end":4`,
		`"old_start":1,"old_end":2,"new_start":4,"new_end":3`,
	}
	for _, ranges := range badRanges {
		fake.restoreChunkCall = nil
		badBody := `{"project":` + string(mustJSON(t, root)) + `,"path":"a.txt","snapshot":"20261217T155112.177Z","current_hash":"abc",` + ranges + `}`
		rec := veloHistoryPOST(h, "/api/velo/restore-chunk", badBody)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("ranges %s: status = %d, want 400", ranges, rec.Code)
		}
		if fake.restoreChunkCall != nil {
			t.Fatalf("service called on invalid ranges: %+v", fake.restoreChunkCall)
		}
	}

	fake.restoreChunkErr = velowatch.ErrFileChanged
	rec = veloHistoryPOST(h, "/api/velo/restore-chunk", body)
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale hash status = %d, want 409; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleVeloFileHistory_DefaultServiceReturnsDisabled(t *testing.T) {
	h, root := veloTestHandler(t)
	h.SetVeloService(nil)
	q := url.Values{"project": {root}, "path": {"a.txt"}}
	rec := veloHistoryGET(h, "/api/velo/file-history?"+q.Encode())
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var got VeloFileHistory
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Enabled || len(got.Versions) != 0 {
		t.Fatalf("response = %+v", got)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
