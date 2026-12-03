package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/u007/ocode/internal/debuglog"
	"github.com/u007/ocode/internal/remote"
)

// remoteTestWork is a remoteWork for host pointing at root. Searches go through
// the fake ssh shim (installFakeSSH), which runs the command on this machine.
func remoteTestWork(t *testing.T, host, root string) remoteWork {
	t.Helper()
	target, err := remote.ParseTarget(host)
	if err != nil {
		t.Fatalf("parse target: %v", err)
	}
	return remoteWork{Target: target, Path: root}
}

// requireRipgrep skips a test that runs the real rg binary when none is on PATH.
func requireRipgrep(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("rg"); err != nil {
		t.Skip("ripgrep (rg) not installed; the remote search needs it on the host")
	}
}

// runRemoteSearchCommand executes the generated remote shell command locally
// through a real POSIX shell. stdin is held open for the command's life, as the
// ssh session does, so a search only stops on its own terminal condition.
func runRemoteSearchCommand(t *testing.T, command string) (string, int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("remote search script is POSIX shell")
	}
	cmd := exec.Command(posixShell(t), "-c", command)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	var stdout strings.Builder
	cmd.Stdout = &stdout
	if err := cmd.Start(); err != nil {
		t.Fatalf("start command: %v", err)
	}
	err = cmd.Wait()
	if err == nil {
		return stdout.String(), 0
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("run command: %v", err)
	}
	return stdout.String(), exitErr.ExitCode()
}

// writeSearchFile creates a file (and its parent directories) under root.
func writeSearchFile(t *testing.T, root, rel, body string) {
	t.Helper()
	full := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// searchPaths runs a remote content search through the fake ssh shim and returns
// the matched "path:line" pairs, sorted (rg runs files in parallel, so arrival
// order is not part of the contract).
func searchPaths(t *testing.T, root string, p fileSearchParams) []string {
	t.Helper()
	results, capped, err := remoteSearchFiles(context.Background(), remoteTestWork(t, "ci.local", root), p)
	if err != nil {
		t.Fatalf("remote search: %v", err)
	}
	if capped {
		t.Fatal("unexpected capped")
	}
	out := make([]string, 0, len(results))
	for _, r := range results {
		out = append(out, r.Path+":"+strconv.Itoa(r.Line))
	}
	sort.Strings(out)
	return out
}

// searchHTTP serves one GET against the search handlers and returns the status
// and body.
func searchHTTP(t *testing.T, h *Handler, url string) (int, string) {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", url, nil)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/files/search", h.HandleFileSearch)
	mux.HandleFunc("GET /api/files/search/stream", h.HandleFileSearchStream)
	mux.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestRemoteSearchCommandFindsMatchesAndSkipsHiddenDirs is the regression pin
// for the root-prune bug: the old command searched "." with
// --exclude-dir='.*', which grep matches against the search root too, so it
// pruned the whole tree and returned zero matches for every query.
func TestRemoteSearchCommandFindsMatchesAndSkipsHiddenDirs(t *testing.T) {
	requireRipgrep(t)
	installFakeSSH(t)
	root := t.TempDir()
	writeSearchFile(t, root, "src/a.go", "first line\nneeds these Controls here\n")
	writeSearchFile(t, root, "src/nested/b.go", "controls nested\n")
	writeSearchFile(t, root, ".hidden/secret.go", "controls must not be found\n")
	writeSearchFile(t, root, "src/skip.ts", "controls wrong extension\n")

	got := searchPaths(t, root, fileSearchParams{keywords: []string{"controls"}, exts: []string{"go"}})
	want := []string{"src/a.go:2", "src/nested/b.go:1"}
	if !equalStrings(got, want) {
		t.Fatalf("results = %v, want %v", got, want)
	}
}

// TestRemoteSearchCommandReportsMissingRoot pins that a stale project path is
// an error (exit 3), not a silent empty result.
func TestRemoteSearchCommandReportsMissingRoot(t *testing.T) {
	command, _, err := remoteSearchCommand(
		remoteWork{Path: filepath.Join(t.TempDir(), "does-not-exist")},
		fileSearchParams{keywords: []string{"x"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	_, code := runRemoteSearchCommand(t, command)
	if code != 3 {
		t.Fatalf("command exited %d, want 3", code)
	}
}

// TestRemoteSearchCommandExitsWhenCdFails pins that a failed cd to the parent
// exits 3 right away, so rg never runs in the ssh login directory.
func TestRemoteSearchCommandExitsWhenCdFails(t *testing.T) {
	command, _, err := remoteSearchCommand(
		remoteWork{Path: "~/www/aimsai2"},
		fileSearchParams{keywords: []string{"x"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(command, `cd "$HOME/www" || exit 3; `) {
		t.Fatalf("command does not exit 3 right after the cd: %q", command)
	}
}

// TestRemoteSearchCommandRejectsDegenerateRoot pins the guard for a "." root,
// which cannot be searched by name without re-introducing the prune bug.
func TestRemoteSearchCommandRejectsDegenerateRoot(t *testing.T) {
	if _, _, err := remoteSearchCommand(
		remoteWork{Path: "."},
		fileSearchParams{keywords: []string{"x"}},
	); err == nil {
		t.Fatal("expected an error for a '.' search root")
	}
	if _, _, err := remoteSearchCommand(
		remoteWork{Path: "/"},
		fileSearchParams{keywords: []string{"x"}},
	); err == nil {
		t.Fatal("expected an error for a filesystem-root search root")
	}
}

// TestRemoteSearchCommandKeepsTildeRoot pins that a tilde-rooted remote path is
// still expanded by the generated command (remote.ShellQuotePath), while the
// searched directory is named rather than ".".
func TestRemoteSearchCommandKeepsTildeRoot(t *testing.T) {
	command, base, err := remoteSearchCommand(
		remoteWork{Path: "~/www/aimsai2"},
		fileSearchParams{keywords: []string{"x"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if base != "aimsai2" {
		t.Fatalf("base = %q, want aimsai2", base)
	}
	if !strings.Contains(command, `cd "$HOME/www"`) {
		t.Fatalf("command does not cd to the expanded parent: %q", command)
	}
	if strings.Contains(command, " -- '.' ") {
		t.Fatalf("command still searches '.': %q", command)
	}
	if !strings.Contains(command, " -- 'aimsai2' </dev/null") {
		t.Fatalf("command does not search the quoted basename: %q", command)
	}
}

// TestRemoteSearchCommandSelectsExtensionsByType pins that extensions select
// through a ripgrep type (not a -g include glob, which would override
// .gitignore), and that the exclusion globs still follow.
func TestRemoteSearchCommandSelectsExtensionsByType(t *testing.T) {
	command, _, err := remoteSearchCommand(
		remoteWork{Path: "/home/u/proj"},
		fileSearchParams{
			keywords:       []string{"x"},
			exts:           []string{"go", "ts"},
			ignorePatterns: []string{"*.log"},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"--type-add 'ocsearch:*.go'",
		"--type-add 'ocsearch:*.ts'",
		" -t ocsearch",
	} {
		if !strings.Contains(command, want) {
			t.Fatalf("command missing %q: %q", want, command)
		}
	}
	if strings.Contains(command, "-g '*.") {
		t.Fatalf("an extension include glob would override .gitignore: %q", command)
	}
	typeAt := strings.Index(command, " -t ocsearch")
	excludeAt := strings.Index(command, "-g '!*.log'")
	if typeAt < 0 || excludeAt < 0 || excludeAt < typeAt {
		t.Fatalf("the ignore exclusion must follow the type selection: %q", command)
	}
	if !strings.Contains(command, "rg --no-config ") {
		t.Fatalf("command does not disable the host rg config: %q", command)
	}
}

// TestRemoteSearchGitignoredFileStaysHiddenWithExtFilter pins that an extension
// filter does not bring back a gitignored file. A file-level .ignore entry
// (gen.go) stays hidden with exts=go, and so does a dot-file.
func TestRemoteSearchGitignoredFileStaysHiddenWithExtFilter(t *testing.T) {
	requireRipgrep(t)
	installFakeSSH(t)
	root := t.TempDir()
	writeSearchFile(t, root, ".ignore", "gen.go\n")
	writeSearchFile(t, root, "gen.go", "needle generated\n")
	writeSearchFile(t, root, ".x.go", "needle hidden\n")
	writeSearchFile(t, root, "src/a.go", "needle kept\n")

	got := searchPaths(t, root, fileSearchParams{keywords: []string{"needle"}, exts: []string{"go"}})
	if want := []string{"src/a.go:1"}; !equalStrings(got, want) {
		t.Fatalf("results = %v, want %v", got, want)
	}
}

// TestRemoteSearchIgnoresHostRipgrepConfig pins that a host RIPGREP_CONFIG_PATH
// cannot change the output format the parser depends on (--no-config).
func TestRemoteSearchIgnoresHostRipgrepConfig(t *testing.T) {
	requireRipgrep(t)
	installFakeSSH(t)
	root := t.TempDir()
	cfg := filepath.Join(t.TempDir(), "rgrc")
	if err := os.WriteFile(cfg, []byte("--column\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RIPGREP_CONFIG_PATH", cfg)
	writeSearchFile(t, root, "a.txt", "needle\n")

	results, _, err := remoteSearchFiles(context.Background(), remoteTestWork(t, "ci.local", root),
		fileSearchParams{keywords: []string{"needle"}})
	if err != nil {
		t.Fatalf("remote search: %v", err)
	}
	// A host --column config would put "1:" in front of the text, and the
	// parse would keep it; the matched text must come back exactly.
	if len(results) != 1 || results[0].Path != "a.txt" || results[0].Line != 1 || results[0].Text != "needle" {
		t.Fatalf("results = %+v, want a.txt:1 with text %q", results, "needle")
	}
}

// TestRemoteSearchLiteralMetacharacters pins that the default mode is literal
// (-F): regex metacharacters in a query match only themselves.
func TestRemoteSearchLiteralMetacharacters(t *testing.T) {
	requireRipgrep(t)
	installFakeSSH(t)
	root := t.TempDir()
	writeSearchFile(t, root, "a.txt", "price a.b*c here\n")
	writeSearchFile(t, root, "b.txt", "axbbbc here\n")

	got := searchPaths(t, root, fileSearchParams{keywords: []string{"a.b*c"}})
	if want := []string{"a.txt:1"}; !equalStrings(got, want) {
		t.Fatalf("literal results = %v, want %v", got, want)
	}
}

// TestRemoteSearchRegexMode pins that the regex toggle passes the whole query
// as one pattern.
func TestRemoteSearchRegexMode(t *testing.T) {
	requireRipgrep(t)
	installFakeSSH(t)
	root := t.TempDir()
	writeSearchFile(t, root, "a.txt", "value 42\n")
	writeSearchFile(t, root, "b.txt", "value none\n")

	got := searchPaths(t, root, fileSearchParams{keywords: []string{`value \d+`}, regex: true})
	if want := []string{"a.txt:1"}; !equalStrings(got, want) {
		t.Fatalf("regex results = %v, want %v", got, want)
	}
}

// TestRemoteSearchAndKeywordMatchesLineTextNotPath pins the AND semantics: rg
// gets the first keyword and the rest are checked against the line text only,
// so a keyword that appears only in the file path does not count.
func TestRemoteSearchAndKeywordMatchesLineTextNotPath(t *testing.T) {
	requireRipgrep(t)
	installFakeSSH(t)
	root := t.TempDir()
	writeSearchFile(t, root, "src/controls/x.go", "needle only\n")
	writeSearchFile(t, root, "src/y.go", "controls and needle\n")
	writeSearchFile(t, root, "src/z.go", "controls alone\n")

	got := searchPaths(t, root, fileSearchParams{keywords: []string{"controls", "needle"}})
	if want := []string{"src/y.go:1"}; !equalStrings(got, want) {
		t.Fatalf("AND results = %v, want %v", got, want)
	}
}

// TestRemoteSearchSkipsGitignoredDirUnlessIncluded pins that rg's ignore rules
// apply by default and that includeIgnored walks them (as the local walk does).
// A .ignore file stands in for .gitignore so no git repo is needed.
func TestRemoteSearchSkipsGitignoredDirUnlessIncluded(t *testing.T) {
	requireRipgrep(t)
	installFakeSSH(t)
	root := t.TempDir()
	writeSearchFile(t, root, ".ignore", "ignored/\n")
	writeSearchFile(t, root, "ignored/x.go", "needle hidden away\n")
	writeSearchFile(t, root, "src/y.go", "needle visible\n")

	p := fileSearchParams{keywords: []string{"needle"}, exts: []string{"go"}}
	if got, want := searchPaths(t, root, p), []string{"src/y.go:1"}; !equalStrings(got, want) {
		t.Fatalf("default results = %v, want %v", got, want)
	}
	p.includeIgnored = true
	if got, want := searchPaths(t, root, p), []string{"ignored/x.go:1", "src/y.go:1"}; !equalStrings(got, want) {
		t.Fatalf("includeIgnored results = %v, want %v", got, want)
	}
}

// TestRemoteSearchExtFilterKeepsHiddenFilesOut pins that an extension include
// glob does not pull in dot-files: the -g '*.go' include would match .x.go, so
// the hidden-file exclusion has to come after it.
func TestRemoteSearchExtFilterKeepsHiddenFilesOut(t *testing.T) {
	requireRipgrep(t)
	installFakeSSH(t)
	root := t.TempDir()
	writeSearchFile(t, root, ".top.go", "needle\n")
	writeSearchFile(t, root, "src/.x.go", "needle\n")
	writeSearchFile(t, root, "src/ok.go", "needle\n")

	got := searchPaths(t, root, fileSearchParams{keywords: []string{"needle"}, exts: []string{"go"}})
	if want := []string{"src/ok.go:1"}; !equalStrings(got, want) {
		t.Fatalf("results = %v, want %v", got, want)
	}
}

// TestRemoteSearchIgnorePatternAnchoredToProject pins that an ignore glob with a
// slash is matched against the project-relative path. rg anchors -g globs to its
// working directory (the parent), so the base name must be prefixed.
func TestRemoteSearchIgnorePatternAnchoredToProject(t *testing.T) {
	requireRipgrep(t)
	installFakeSSH(t)
	root := t.TempDir()
	writeSearchFile(t, root, "src/gen/x.go", "needle generated\n")
	writeSearchFile(t, root, "src/keep.go", "needle kept\n")

	got := searchPaths(t, root, fileSearchParams{
		keywords:       []string{"needle"},
		ignorePatterns: []string{"src/gen/**"},
	})
	if want := []string{"src/keep.go:1"}; !equalStrings(got, want) {
		t.Fatalf("results = %v, want %v", got, want)
	}
}

// TestRemoteSearchSkipsBinaryFiles pins that a file with a NUL byte produces no
// matches and that its "binary file matches" notice is not parsed as a result.
func TestRemoteSearchSkipsBinaryFiles(t *testing.T) {
	requireRipgrep(t)
	installFakeSSH(t)
	root := t.TempDir()
	writeSearchFile(t, root, "bin.dat", "needle\x00binary\n")
	writeSearchFile(t, root, "text.txt", "needle text\n")

	got := searchPaths(t, root, fileSearchParams{keywords: []string{"needle"}})
	if want := []string{"text.txt:1"}; !equalStrings(got, want) {
		t.Fatalf("results = %v, want %v", got, want)
	}
}

// TestRemoteSearchKeepsMatchesWhenSomeFileIsUnreadable pins that rg's exit 2
// (an unreadable file) does not discard the matches it did find: the search
// succeeds with those results, and the stderr goes to the Logs tab.
func TestRemoteSearchKeepsMatchesWhenSomeFileIsUnreadable(t *testing.T) {
	requireRipgrep(t)
	installFakeSSH(t)
	root := t.TempDir()
	writeSearchFile(t, root, "ok.txt", "needle\n")
	locked := filepath.Join(root, "locked.txt")
	writeSearchFile(t, root, "locked.txt", "needle\n")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o644) })

	got, _, err := remoteSearchFiles(context.Background(), remoteTestWork(t, "ci.local", root),
		fileSearchParams{keywords: []string{"needle"}})
	if err != nil {
		t.Fatalf("an unreadable file must not fail the search: %v", err)
	}
	found := false
	for _, r := range got {
		if r.Path == "ok.txt" && r.Line == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("results = %+v, want ok.txt:1 kept", got)
	}
}

// TestRemoteSearchStreamStopsAtCap pins that the result cap stops the search and
// reports capped, through the same stream the SSE endpoint uses.
func TestRemoteSearchStreamStopsAtCap(t *testing.T) {
	requireRipgrep(t)
	installFakeSSH(t)
	root := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt", "d.txt", "e.txt"} {
		writeSearchFile(t, root, name, "needle\n")
	}
	emitted := 0
	total, capped, err := remoteSearchStream(context.Background(), remoteTestWork(t, "ci.local", root),
		fileSearchParams{keywords: []string{"needle"}}, 2, func(FileSearchResult) error {
			emitted++
			return nil
		})
	if err != nil {
		t.Fatalf("remote search: %v", err)
	}
	if !capped || total != 2 || emitted != 2 {
		t.Fatalf("total=%d capped=%v emitted=%d, want total=2 capped=true emitted=2", total, capped, emitted)
	}
}

// TestRemoteSearchCancelKillsRipgrepOnHost pins that cancelling the request
// stops rg on the host, not just the local ssh: the fake rg records its pid and
// sleeps, and the process must be gone once the search returns.
func TestRemoteSearchCancelKillsRipgrepOnHost(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake rg is a POSIX shell script")
	}
	installFakeSSH(t)
	root := t.TempDir()
	rgDir := t.TempDir()
	pidFile := filepath.Join(rgDir, "rg.pid")
	fakeRg := "#!/bin/sh\necho $$ > " + pidFile + "\nexec sleep 300\n"
	if err := os.WriteFile(filepath.Join(rgDir, "rg"), []byte(fakeRg), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", rgDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, _, err := remoteSearchStream(ctx, remoteTestWork(t, "ci.local", root),
			fileSearchParams{keywords: []string{"needle"}}, maxSearchResults, func(FileSearchResult) error { return nil })
		done <- err
	}()

	var pid int
	deadline := time.Now().Add(10 * time.Second)
	for pid == 0 {
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("fake rg never started")
		}
		if data, err := os.ReadFile(pidFile); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
				pid = n
			}
		}
		time.Sleep(20 * time.Millisecond)
	}

	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("cancelled search did not return")
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("fake rg pid %d still alive after cancel (kill 0 = %v)", pid, err)
	}
}

// TestRemoteSearchCommandMissingRipgrepExitsFour pins the rg-missing exit code.
// The generated PATH extension would find a real rg in Homebrew or /usr/local,
// so the test blanks it to make rg genuinely absent.
func TestRemoteSearchCommandMissingRipgrepExitsFour(t *testing.T) {
	orig := remoteRipgrepPathSuffix
	remoteRipgrepPathSuffix = ""
	t.Cleanup(func() { remoteRipgrepPathSuffix = orig })
	t.Setenv("PATH", t.TempDir())

	root := t.TempDir()
	command, _, err := remoteSearchCommand(remoteWork{Path: root}, fileSearchParams{keywords: []string{"x"}})
	if err != nil {
		t.Fatal(err)
	}
	_, code := runRemoteSearchCommand(t, command)
	if code != 4 {
		t.Fatalf("command exited %d, want 4", code)
	}
}

// TestRemoteSearchScriptFinishesWithStdinHeldOpen pins that the monitor does not
// hold the script open: with the ssh stdin still open (as during a normal
// search), the script ends as soon as rg does.
func TestRemoteSearchScriptFinishesWithStdinHeldOpen(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake rg is a POSIX shell script")
	}
	rgDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rgDir, "rg"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", rgDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	command, _, err := remoteSearchCommand(remoteWork{Path: t.TempDir()}, fileSearchParams{keywords: []string{"x"}})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(posixShell(t), "-c", command)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("script exited with error: %v", err)
		}
	case <-time.After(10 * time.Second):
		_ = stdin.Close()
		t.Fatal("script did not finish while stdin was held open")
	}
	_ = stdin.Close()
}

// TestRemoteSearchMissingRipgrepReportsAndLogs pins the user-visible contract
// for a host without rg: the search fails with the ripgrep-missing code (the
// error frame carries it, and no done frame follows), the paginated endpoint
// answers 502 with the same message, and the failure reaches the Logs tab.
func TestRemoteSearchMissingRipgrepReportsAndLogs(t *testing.T) {
	orig := remoteRipgrepPathSuffix
	remoteRipgrepPathSuffix = ""
	t.Cleanup(func() { remoteRipgrepPathSuffix = orig })
	sshDir := installFakeSSH(t)
	t.Setenv("PATH", sshDir)
	root := t.TempDir()
	writeSearchFile(t, root, "a.txt", "needle\n")

	h := newTestHandlerWithRemote(t, "ci.local", root)
	// The search params are validated against the local workdir, so the project
	// root has to sit inside it, as a real project does.
	h.SetWorkDir(root)
	cursor := debuglog.Log.Cursor()

	_, _, err := remoteSearchFiles(context.Background(), remoteTestWork(t, "ci.local", root),
		fileSearchParams{keywords: []string{"needle"}})
	if err == nil {
		t.Fatal("expected a ripgrep-missing error")
	}
	frame := searchFailureFrame(err)
	if frame.Code != ripgrepMissingCode {
		t.Fatalf("frame code = %q, want %q", frame.Code, ripgrepMissingCode)
	}
	if !strings.Contains(frame.Error, "requires ripgrep (rg) on ci.local") {
		t.Fatalf("frame error = %q, want it to name rg and the host", frame.Error)
	}

	logged := false
	fresh, _ := debuglog.Log.SnapshotSince(cursor)
	for _, e := range fresh {
		if e.Kind == debuglog.KindError && strings.Contains(e.Message, "host=ci.local") && strings.Contains(e.Message, "root="+root) {
			logged = true
		}
	}
	if !logged {
		t.Fatal("missing-ripgrep failure was not written to the Logs tab")
	}

	// Paginated endpoint: 502 with the same message, never a 200 empty page.
	code, body := searchHTTP(t, h, "/api/files/search?host=ci.local&path="+root+"&q=needle")
	if code != 502 || !strings.Contains(body, "requires ripgrep (rg) on ci.local") {
		t.Fatalf("paginated search: code=%d body=%q, want 502 with the rg message", code, body)
	}

	// Stream endpoint: an error frame with the code, and no done frame.
	code, body = searchHTTP(t, h, "/api/files/search/stream?host=ci.local&path="+root+"&query=needle")
	if code != 200 {
		t.Fatalf("stream status = %d, want 200", code)
	}
	if !strings.Contains(body, "event: error") || !strings.Contains(body, `"code":"ripgrep-missing"`) {
		t.Fatalf("stream body %q has no ripgrep-missing error frame", body)
	}
	if strings.Contains(body, "event: done") {
		t.Fatalf("stream body %q has a done frame after a failed search", body)
	}
}
