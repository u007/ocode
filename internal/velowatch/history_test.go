package velowatch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/config"
)

func TestParseLogOutputKeepsExactPathOnly(t *testing.T) {
	out := `snapshot 20261217T155129.437Z
Date:   2026-12-17 23:51:29 +0800
Tags:   release, v1

    M  src/a.txt
    M  src/a.txt.bak

snapshot 20261217T155112.177Z
Date:   2026-12-17 23:51:12 +0800

    A  src/a.txt
    A  other.txt

snapshot 20261217T155000.000Z
Date:   2026-12-17 23:50:00 +0800

    M  other.txt
`
	got := ParseLogOutput(out, "src/a.txt")
	if len(got) != 2 {
		t.Fatalf("versions = %+v, want 2", got)
	}
	if got[0].Snapshot != "20261217T155129.437Z" || got[0].Status != "M" || got[0].Date != "2026-12-17 23:51:29 +0800" {
		t.Fatalf("first version = %+v", got[0])
	}
	if len(got[0].Tags) != 2 || got[0].Tags[0] != "release" || got[0].Tags[1] != "v1" {
		t.Fatalf("first tags = %v", got[0].Tags)
	}
	if got[1].Snapshot != "20261217T155112.177Z" || got[1].Status != "A" || len(got[1].Tags) != 0 {
		t.Fatalf("second version = %+v", got[1])
	}
}

func TestParseLogOutputDeletedAndRenamedPaths(t *testing.T) {
	out := `snapshot 20261217T160000.000Z
Date:   2026-12-17 23:51:29 +0800

    R  old/name.txt -> new/name.txt

snapshot 20261217T150000.000Z
Date:   2026-12-17 23:50:00 +0800

    D  new/name.txt
`
	if got := ParseLogOutput(out, "new/name.txt"); len(got) != 2 || got[0].Status != "R" || got[1].Status != "D" {
		t.Fatalf("new path versions = %+v", got)
	}
	if got := ParseLogOutput(out, "old/name.txt"); len(got) != 1 || got[0].Status != "R" {
		t.Fatalf("old path versions = %+v", got)
	}
}

func TestValidateRelPathRejectsEscapes(t *testing.T) {
	good := map[string]string{
		"a.txt":         "a.txt",
		"./sub/a.txt":   "sub/a.txt",
		"sub//a.txt":    "sub/a.txt",
		"sub/sp ace.md": "sub/sp ace.md",
	}
	for in, want := range good {
		got, err := ValidateRelPath(in)
		if err != nil || got != want {
			t.Errorf("ValidateRelPath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "/abs/a.txt", "../a.txt", "sub/../../a.txt", "sub/../a.txt", "a\x00b", "."} {
		if _, err := ValidateRelPath(in); err == nil {
			t.Errorf("ValidateRelPath(%q) accepted, want error", in)
		}
	}
}

func TestValidSnapshotID(t *testing.T) {
	for _, ok := range []string{"20261217T155112.177Z", "v1", "release-1_2"} {
		if !ValidSnapshotID(ok) {
			t.Errorf("ValidSnapshotID(%q) = false, want true", ok)
		}
	}
	for _, bad := range []string{"", "-flag", "--root", "a/b", "snap:path", "a b", strings.Repeat("a", 129)} {
		if ValidSnapshotID(bad) {
			t.Errorf("ValidSnapshotID(%q) = true, want false", bad)
		}
	}
}

func TestBuildHunksRestoresOldText(t *testing.T) {
	oldText := "line1\nline2\nline3\n"
	newText := "line1\nline2 changed\nline3\nline4\n"
	hunks, err := buildHunks(oldText, newText)
	if err != nil {
		t.Fatal(err)
	}
	if len(hunks) != 1 {
		t.Fatalf("hunks = %d, want 1", len(hunks))
	}
	h := hunks[0]
	// The merged hunk's ranges cover the internal unchanged line3 on both
	// sides (old[1,3) = line2+line3, new[1,4) = changed+line3+line4), so
	// replacing the new range with the old range restores the snapshot exactly.
	if h.OldStart != 1 || h.OldEnd != 3 || h.NewStart != 1 || h.NewEnd != 4 {
		t.Fatalf("change ranges = old[%d,%d) new[%d,%d), want old[1,3) new[1,4)", h.OldStart, h.OldEnd, h.NewStart, h.NewEnd)
	}
	// Display includes the trailing context and both change kinds.
	var kinds []string
	for _, l := range h.Lines {
		kinds = append(kinds, l.Kind+":"+l.Text)
	}
	joined := strings.Join(kinds, "|")
	for _, want := range []string{"context:line1", "delete:line2", "insert:line2 changed", "context:line3", "insert:line4"} {
		if !strings.Contains(joined, want) {
			t.Errorf("lines %q missing %q", joined, want)
		}
	}
	out, err := applyAllHunks(newText, oldText, hunks)
	if err != nil {
		t.Fatal(err)
	}
	if out != oldText {
		t.Fatalf("apply all hunks = %q, want %q", out, oldText)
	}
}

func TestBuildHunksPreservesCRLFAndMissingFinalNewline(t *testing.T) {
	oldText := "a\r\nb\r\nc"
	newText := "a\r\nB\r\nc"
	hunks, err := buildHunks(oldText, newText)
	if err != nil {
		t.Fatal(err)
	}
	out, err := applyAllHunks(newText, oldText, hunks)
	if err != nil {
		t.Fatal(err)
	}
	if out != oldText {
		t.Fatalf("CRLF restore = %q, want %q", out, oldText)
	}

	old2 := "x\ny"
	new2 := "x\ny\n"
	hunks2, err := buildHunks(old2, new2)
	if err != nil {
		t.Fatal(err)
	}
	out2, err := applyAllHunks(new2, old2, hunks2)
	if err != nil {
		t.Fatal(err)
	}
	if out2 != old2 {
		t.Fatalf("missing-final-newline restore = %q, want %q", out2, old2)
	}
}

func TestBuildHunksSeparatesDistantChangesAndRestoresAll(t *testing.T) {
	var oldLines, newLines []string
	for i := 1; i <= 30; i++ {
		line := fmt.Sprintf("line %02d\n", i)
		oldLines = append(oldLines, line)
		switch i {
		case 2:
			newLines = append(newLines, "line 02 changed\n")
		case 18:
			newLines = append(newLines, "line 18 changed\n", "line 18 extra\n")
		default:
			newLines = append(newLines, line)
		}
	}
	oldText := strings.Join(oldLines, "")
	newText := strings.Join(newLines, "")
	hunks, err := buildHunks(oldText, newText)
	if err != nil {
		t.Fatal(err)
	}
	if len(hunks) != 2 {
		t.Fatalf("hunks = %d, want 2 (separate far-apart changes)", len(hunks))
	}
	out, err := applyAllHunks(newText, oldText, hunks)
	if err != nil {
		t.Fatal(err)
	}
	if out != oldText {
		t.Fatalf("restore all hunks mismatch")
	}
}

func TestApplyChunkInsertionAndDeletion(t *testing.T) {
	// Snapshot has an extra line at the top; restoring the hunk removes it.
	oldText := "added in snapshot\nkeep\n"
	newText := "keep\n"
	hunks, err := buildHunks(oldText, newText)
	if err != nil {
		t.Fatal(err)
	}
	oldTokens := splitLineTokens(oldText)
	newTokens := splitLineTokens(newText)
	for _, h := range hunks {
		got, err := applyChunk(newTokens, oldTokens, ChunkRange{OldStart: h.OldStart, OldEnd: h.OldEnd, NewStart: h.NewStart, NewEnd: h.NewEnd})
		if err != nil {
			t.Fatal(err)
		}
		newTokens = got
	}
	if strings.Join(newTokens, "") != oldText {
		t.Fatalf("delete hunk restore = %q, want %q", strings.Join(newTokens, ""), oldText)
	}

	// Snapshot deleted a line; restoring the hunk re-inserts it.
	oldText2 := "keep\n"
	newText2 := "keep\nrestored\n"
	hunks2, err := buildHunks(oldText2, newText2)
	if err != nil {
		t.Fatal(err)
	}
	oldTokens2 := splitLineTokens(oldText2)
	newTokens2 := splitLineTokens(newText2)
	for _, h := range hunks2 {
		got, err := applyChunk(newTokens2, oldTokens2, ChunkRange{OldStart: h.OldStart, OldEnd: h.OldEnd, NewStart: h.NewStart, NewEnd: h.NewEnd})
		if err != nil {
			t.Fatal(err)
		}
		newTokens2 = got
	}
	if strings.Join(newTokens2, "") != oldText2 {
		t.Fatalf("insert hunk restore = %q, want %q", strings.Join(newTokens2, ""), oldText2)
	}
	// Out-of-bounds ranges are rejected.
	if _, err := applyChunk(newTokens2, oldTokens2, ChunkRange{OldStart: 0, OldEnd: 99}); err == nil {
		t.Fatal("applyChunk accepted an out-of-bounds range")
	}
}

func applyAllHunks(newText, oldText string, hunks []DiffHunk) (string, error) {
	oldTokens := splitLineTokens(oldText)
	newTokens := splitLineTokens(newText)
	for i := len(hunks) - 1; i >= 0; i-- {
		h := hunks[i]
		var err error
		newTokens, err = applyChunk(newTokens, oldTokens, ChunkRange{
			OldStart: h.OldStart, OldEnd: h.OldEnd, NewStart: h.NewStart, NewEnd: h.NewEnd,
		})
		if err != nil {
			return "", err
		}
	}
	return strings.Join(newTokens, ""), nil
}

func TestResolveContainedPathRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	okFile := filepath.Join(root, "sub", "ok.txt")
	if err := os.WriteFile(okFile, []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveContainedPath(root, okFile); err != nil || !strings.HasSuffix(got, filepath.Join("sub", "ok.txt")) {
		t.Fatalf("resolveContainedPath(ok) = %q, %v", got, err)
	}
	// A missing file inside the root resolves through its existing ancestor.
	if got, err := resolveContainedPath(root, filepath.Join(root, "sub", "missing.txt")); err != nil || !strings.HasSuffix(got, "missing.txt") {
		t.Fatalf("resolveContainedPath(missing) = %q, %v", got, err)
	}
	linkDir := filepath.Join(root, "linkdir")
	if err := os.Symlink(outside, linkDir); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if _, err := resolveContainedPath(root, filepath.Join(linkDir, "secret.txt")); err == nil {
		t.Fatal("resolveContainedPath followed a symlinked directory outside the root")
	}
	if _, err := resolveWriteTarget(root, filepath.Join(linkDir, "new.txt")); err == nil {
		t.Fatal("resolveWriteTarget allowed a symlinked directory outside the root")
	}
	// A symlink final component is rejected even when it points inside the root.
	insideLink := filepath.Join(root, "inside-link")
	if err := os.Symlink(okFile, insideLink); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveWriteTarget(root, insideLink); err == nil {
		t.Fatal("resolveWriteTarget allowed a symlinked final component")
	}
}

// TestRestoreChunkRefusesWhenFileChangesDuringSafetySnapshot simulates an edit
// landing while `velo once` runs: the restore must not overwrite that edit.
func TestRestoreChunkRefusesWhenFileChangesDuringSafetySnapshot(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stub := writeShellStub(t, `
if [ "$1" = "show" ]; then
  if [ -f "$3/.marker" ]; then printf 'new\n'; else printf 'old\n'; fi
  exit 0
fi
if [ "$1" = "list" ]; then
  printf '%s\n' "20260101T000000.000Z"
  exit 0
fi
if [ "$1" = "once" ]; then
  printf 'edited\n' > "$3/a.txt"
  : > "$3/.marker"
  exit 0
fi
exit 0
`)
	if err := config.SetVeloProject(root, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	diff, err := ProjectFileDiff(ctx, root, "a.txt", "20260101T000000.000Z", "current")
	if err != nil {
		t.Fatalf("ProjectFileDiff: %v", err)
	}
	if diff.Status != "diff" || len(diff.Hunks) != 1 {
		t.Fatalf("diff = %+v", diff)
	}
	h := diff.Hunks[0]
	// A wrong hash is refused before the safety snapshot runs.
	if err := ProjectRestoreChunk(ctx, root, "a.txt", "20260101T000000.000Z",
		ChunkRange{OldStart: h.OldStart, OldEnd: h.OldEnd, NewStart: h.NewStart, NewEnd: h.NewEnd}, "wrong-hash"); !errors.Is(err, ErrFileChanged) {
		t.Fatalf("ProjectRestoreChunk wrong hash err = %v, want ErrFileChanged", err)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(got) != "new\n" {
		t.Fatalf("working file changed after wrong-hash refusal: %q", got)
	}
	err = ProjectRestoreChunk(ctx, root, "a.txt", "20260101T000000.000Z",
		ChunkRange{OldStart: h.OldStart, OldEnd: h.OldEnd, NewStart: h.NewStart, NewEnd: h.NewEnd}, diff.CurrentHash)
	if !errors.Is(err, ErrFileChanged) {
		t.Fatalf("ProjectRestoreChunk err = %v, want ErrFileChanged", err)
	}
	got, _ := os.ReadFile(filepath.Join(root, "a.txt"))
	if string(got) != "edited\n" {
		t.Fatalf("working file = %q, want the concurrent edit preserved", got)
	}
}

// TestRestoreChunkRefusesWhenSafetySnapshotMissesFile covers a file velo skips
// (e.g. ignored or binary): the pre-restore snapshot cannot capture it, so the
// restore must refuse rather than silently discard the current content.
func TestRestoreChunkRefusesWhenSafetySnapshotMissesFile(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stub := writeShellStub(t, `
if [ "$1" = "show" ]; then
  printf 'old\n'
  exit 0
fi
if [ "$1" = "list" ]; then
  printf '%s\n' "20260101T000000.000Z"
  exit 0
fi
exit 0
`)
	if err := config.SetVeloProject(root, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	diff, err := ProjectFileDiff(ctx, root, "a.txt", "20260101T000000.000Z", "current")
	if err != nil {
		t.Fatalf("ProjectFileDiff: %v", err)
	}
	// Whole-file restore refuses a stale hash before touching anything.
	if err := ProjectRestoreFile(ctx, root, "a.txt", "20260101T000000.000Z", "wrong-hash"); !errors.Is(err, ErrFileChanged) {
		t.Fatalf("ProjectRestoreFile wrong hash err = %v, want ErrFileChanged", err)
	}
	h := diff.Hunks[0]
	err = ProjectRestoreChunk(ctx, root, "a.txt", "20260101T000000.000Z",
		ChunkRange{OldStart: h.OldStart, OldEnd: h.OldEnd, NewStart: h.NewStart, NewEnd: h.NewEnd}, diff.CurrentHash)
	if err == nil || !strings.Contains(err.Error(), "refusing to overwrite") {
		t.Fatalf("ProjectRestoreChunk err = %v, want refusing-to-overwrite error", err)
	}
	got, _ := os.ReadFile(filepath.Join(root, "a.txt"))
	if string(got) != "new\n" {
		t.Fatalf("working file = %q, want unchanged", got)
	}
}

func TestFileHistoryAndRestoreIntegration(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test runs the velo CLI")
	}
	veloBin, err := exec.LookPath("velo")
	if err != nil {
		t.Skip("velo binary not installed")
	}
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	rel := "sub/a.txt"
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	runVeloCLI := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(context.Background(), veloBin, args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("velo %v: %v: %s", args, err, out)
		}
	}
	abs := filepath.Join(root, "sub", "a.txt")
	v1 := "line1\nline2\nline3\n"
	v2 := "line1\nline2 changed\nline3\nline4\n"
	if err := os.WriteFile(filepath.Join(root, "other.txt"), []byte("other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runVeloCLI("once", "--root", root)
	preSnap, err := latestSnapshotID(context.Background(), veloBin, root)
	if err != nil {
		t.Fatalf("latestSnapshotID: %v", err)
	}
	time.Sleep(5 * time.Millisecond)
	// A sibling whose name starts with the same string (a.txt vs a.txt.bak)
	// must not be touched when restoring a.txt: velo's path matching is
	// segment-based, not plain string prefix, and the restore relies on that.
	bakPath := filepath.Join(root, "sub", "a.txt.bak")
	if err := os.WriteFile(bakPath, []byte("bak snapshot v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(v1), 0o644); err != nil {
		t.Fatal(err)
	}
	runVeloCLI("once", "--root", root)
	time.Sleep(5 * time.Millisecond)
	if err := os.WriteFile(abs, []byte(v2), 0o644); err != nil {
		t.Fatal(err)
	}
	runVeloCLI("once", "--root", root)

	if err := config.SetVeloProject(root, config.VeloProject{Enabled: true, Binary: veloBin}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	page, err := ProjectFileHistory(ctx, root, rel, 0, 50)
	if err != nil {
		t.Fatalf("ProjectFileHistory: %v", err)
	}
	if !page.Enabled || len(page.Versions) != 2 || page.HasMore {
		t.Fatalf("history = %+v", page)
	}
	if page.Versions[0].Status != "M" || page.Versions[1].Status != "A" {
		t.Fatalf("statuses = %+v", page.Versions)
	}
	v1Snap, v2Snap := page.Versions[1].Snapshot, page.Versions[0].Snapshot

	// Disabled project returns Enabled=false without error.
	if err := config.SetVeloProject(root, config.VeloProject{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	disabledPage, err := ProjectFileHistory(ctx, root, rel, 0, 50)
	if err != nil || disabledPage.Enabled || len(disabledPage.Versions) != 0 {
		t.Fatalf("disabled history = %+v, err=%v", disabledPage, err)
	}
	if _, err := ProjectFileDiff(ctx, root, rel, v1Snap, "current"); !errors.Is(err, ErrVeloDisabled) {
		t.Fatalf("disabled diff err = %v, want ErrVeloDisabled", err)
	}
	if err := config.SetVeloProject(root, config.VeloProject{Enabled: true, Binary: veloBin}); err != nil {
		t.Fatal(err)
	}

	diff, err := ProjectFileDiff(ctx, root, rel, v1Snap, "current")
	if err != nil {
		t.Fatalf("ProjectFileDiff: %v", err)
	}
	if diff.Against != "current" || diff.Status != "diff" || !diff.SnapshotExists || !diff.AgainstExists || len(diff.Hunks) == 0 || diff.CurrentHash == "" {
		t.Fatalf("diff = %+v", diff)
	}
	h := diff.Hunks[0]
	cr := ChunkRange{OldStart: h.OldStart, OldEnd: h.OldEnd, NewStart: h.NewStart, NewEnd: h.NewEnd}

	// Comparing a version against its predecessor is read-only and uses the
	// same diff code: old side = against snapshot, new side = selected snapshot.
	prevDiff, err := ProjectFileDiff(ctx, root, rel, v2Snap, v1Snap)
	if err != nil {
		t.Fatalf("ProjectFileDiff previous: %v", err)
	}
	if prevDiff.Against != v1Snap || prevDiff.Status != "diff" || !prevDiff.SnapshotExists || !prevDiff.AgainstExists ||
		prevDiff.CurrentHash != "" || len(prevDiff.Hunks) == 0 {
		t.Fatalf("previous diff = %+v", prevDiff)
	}
	if restored, err := applyAllHunks(v2, v1, prevDiff.Hunks); err != nil || restored != v1 {
		t.Fatalf("previous hunks restoring v1 = %q err=%v, want %q", restored, err, v1)
	}

	// A base snapshot without the file: selected v1 is an addition.
	addDiff, err := ProjectFileDiff(ctx, root, rel, v1Snap, preSnap)
	if err != nil {
		t.Fatalf("ProjectFileDiff missing base: %v", err)
	}
	if addDiff.Against != preSnap || addDiff.Status != "diff" || !addDiff.SnapshotExists || addDiff.AgainstExists || len(addDiff.Hunks) == 0 {
		t.Fatalf("added diff = %+v", addDiff)
	}
	for _, hh := range addDiff.Hunks {
		for _, l := range hh.Lines {
			if l.Kind == "delete" {
				t.Fatalf("added diff unexpectedly deletes a line: %+v", l)
			}
		}
	}
	// Reversed direction: the selected snapshot lacks the file.
	delDiff, err := ProjectFileDiff(ctx, root, rel, preSnap, v1Snap)
	if err != nil {
		t.Fatalf("ProjectFileDiff missing selected: %v", err)
	}
	if delDiff.SnapshotExists || !delDiff.AgainstExists || delDiff.Status != "diff" || len(delDiff.Hunks) == 0 {
		t.Fatalf("deleted-side diff = %+v", delDiff)
	}
	if _, err := ProjectFileDiff(ctx, root, rel, v1Snap, "bad/id"); err == nil {
		t.Fatal("ProjectFileDiff accepted an invalid against snapshot id")
	}

	// A stale current hash is refused.
	if err := ProjectRestoreChunk(ctx, root, rel, v1Snap, cr, "stale-hash"); !errors.Is(err, ErrFileChanged) {
		t.Fatalf("stale chunk restore err = %v, want ErrFileChanged", err)
	}
	if err := ProjectRestoreChunk(ctx, root, rel, v1Snap, cr, diff.CurrentHash); err != nil {
		t.Fatalf("ProjectRestoreChunk: %v", err)
	}
	got, _ := os.ReadFile(abs)
	if string(got) != v1 {
		t.Fatalf("after chunk restore file = %q, want %q", got, v1)
	}
	afterChunk, err := ProjectFileDiff(ctx, root, rel, v1Snap, "current")
	if err != nil {
		t.Fatalf("ProjectFileDiff after chunk restore: %v", err)
	}
	if afterChunk.Status != "identical" {
		t.Fatalf("after chunk restore diff status = %q, want identical", afterChunk.Status)
	}

	// Whole-file restore from the v2 snapshot, with a safety snapshot created
	// first because the working tree has uncommitted v3 content.
	v3 := "v3 uncommitted edit\n"
	if err := os.WriteFile(abs, []byte(v3), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bakPath, []byte("bak current\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	diff3, err := ProjectFileDiff(ctx, root, rel, v2Snap, "current")
	if err != nil {
		t.Fatalf("ProjectFileDiff v3: %v", err)
	}
	if err := ProjectRestoreFile(ctx, root, rel, v2Snap, "stale-hash"); !errors.Is(err, ErrFileChanged) {
		t.Fatalf("stale file restore err = %v, want ErrFileChanged", err)
	}
	if err := ProjectRestoreFile(ctx, root, rel, v2Snap, diff3.CurrentHash); err != nil {
		t.Fatalf("ProjectRestoreFile: %v", err)
	}
	got, _ = os.ReadFile(abs)
	if string(got) != v2 {
		t.Fatalf("after file restore file = %q, want %q", got, v2)
	}
	// The sibling a.txt.bak must be untouched by restoring a.txt.
	if gotBak, err := os.ReadFile(bakPath); err != nil || string(gotBak) != "bak current\n" {
		t.Fatalf("restoring a.txt touched sibling a.txt.bak: got %q err=%v", gotBak, err)
	}
	// The v3 content was snapshotted before being overwritten.
	pageAfter, err := ProjectFileHistory(ctx, root, rel, 0, 50)
	if err != nil {
		t.Fatalf("ProjectFileHistory after restore: %v", err)
	}
	if len(pageAfter.Versions) < 3 {
		t.Fatalf("history after restore has %d versions, want the pre-restore snapshot recorded", len(pageAfter.Versions))
	}

	// Deletion snapshot: the file is absent from it, so whole-file restore is refused.
	if err := os.Remove(abs); err != nil {
		t.Fatal(err)
	}
	runVeloCLI("once", "--root", root)
	pageDel, err := ProjectFileHistory(ctx, root, rel, 0, 50)
	if err != nil {
		t.Fatalf("ProjectFileHistory deletion: %v", err)
	}
	if len(pageDel.Versions) == 0 || pageDel.Versions[0].Status != "D" {
		t.Fatalf("deletion history = %+v", pageDel.Versions)
	}
	delSnap := pageDel.Versions[0].Snapshot
	if err := ProjectRestoreFile(ctx, root, rel, delSnap, historyCurrentMissing); !errors.Is(err, ErrFileNotInSnapshot) {
		t.Fatalf("restore from deletion snapshot err = %v, want ErrFileNotInSnapshot", err)
	}

	// Restoring a deleted file from an older snapshot works with the missing hash.
	diffDeleted, err := ProjectFileDiff(ctx, root, rel, v2Snap, "current")
	if err != nil {
		t.Fatalf("ProjectFileDiff deleted: %v", err)
	}
	if diffDeleted.AgainstExists || !diffDeleted.SnapshotExists || diffDeleted.CurrentHash != historyCurrentMissing {
		t.Fatalf("deleted diff = %+v", diffDeleted)
	}
	if err := ProjectRestoreFile(ctx, root, rel, v2Snap, diffDeleted.CurrentHash); err != nil {
		t.Fatalf("ProjectRestoreFile deleted: %v", err)
	}
	got, _ = os.ReadFile(abs)
	if string(got) != v2 {
		t.Fatalf("after restoring deleted file = %q, want %q", got, v2)
	}
}
