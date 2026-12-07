package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/u007/ocode/internal/crashguard"
)

// setHomeTree points every data/config root at one temp home. discovery had
// no helper for this, so it mirrors internal/config's setHomeTree: HOME, the
// XDG variables and the Windows equivalents all resolve under home, so
// paths.GlobalDataDir() lands in the same place on every platform.
func setHomeTree(t *testing.T, home string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
}

// isolatedModelsDir redirects the data dir to a fresh temp home and returns
// the models directory the test should write GGUFs into.
func isolatedModelsDir(t *testing.T) string {
	t.Helper()
	setHomeTree(t, t.TempDir())
	dir := InstalledModelsDir()
	if dir == "" {
		t.Fatal("InstalledModelsDir is empty under an isolated home")
	}
	return dir
}

// writeTestFile creates a file (and its parents) with some bytes and returns
// its absolute path.
func writeTestFile(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("gguf"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// writeRawIndex writes an index.json verbatim, for tests that need entries
// (or a corrupt file) that the public API would refuse to create.
func writeRawIndex(t *testing.T, dir string, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, installedIndexName), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestInstalledModelID(t *testing.T) {
	cases := []struct {
		repo, file, want string
	}{
		{"Qwen/Qwen3-0.6B-GGUF", "Qwen3-0.6B-Q8_0.gguf", "local/qwen--qwen3-0.6b-gguf--qwen3-0.6b-q8_0"},
		// A nested file path: directory separators become "--".
		{"Org/Model", "sub/dir/Model.GGUF", "local/org--model--sub--dir--model"},
		// Odd characters: spaces, '+', parentheses, brackets, '&' each become
		// one "-"; "." "_" "-" survive.
		{"a b/c+d", "x (y)[z]&.gguf", "local/a-b--c-d--x--y--z--"},
	}
	for _, c := range cases {
		if got := InstalledModelID(c.repo, c.file); got != c.want {
			t.Errorf("InstalledModelID(%q, %q) = %q, want %q", c.repo, c.file, got, c.want)
		}
	}
}

func TestInstalledAddListRemoveRoundTrip(t *testing.T) {
	dir := isolatedModelsDir(t)

	gguf := writeTestFile(t, filepath.Join(dir, "qwen", "Qwen3-0.6B-Q8_0.gguf"))
	mm := writeTestFile(t, filepath.Join(dir, "qwen", "mmproj-f16.gguf"))
	m := InstalledModel{
		ID:          InstalledModelID("Qwen/Qwen3-0.6B-GGUF", "Qwen3-0.6B-Q8_0.gguf"),
		Repo:        "Qwen/Qwen3-0.6B-GGUF",
		File:        "Qwen3-0.6B-Q8_0.gguf",
		Path:        gguf,
		MMProjPath:  mm,
		Size:        4,
		SHA256:      "abc",
		InstalledAt: time.Now().UTC().Truncate(time.Second),
	}
	if err := AddInstalledModel(m); err != nil {
		t.Fatalf("AddInstalledModel: %v", err)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(filepath.Join(dir, installedIndexName)); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("index.json mode = %v (err %v), want 0600", fi.Mode().Perm(), err)
		}
		if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
			t.Errorf("models dir mode = %v (err %v), want 0700", fi.Mode().Perm(), err)
		}
	}

	got, err := ListInstalledModels()
	if err != nil {
		t.Fatalf("ListInstalledModels: %v", err)
	}
	if len(got) != 1 || got[0].ID != m.ID || got[0].Path != gguf || got[0].MMProjPath != mm || got[0].SHA256 != "abc" {
		t.Fatalf("ListInstalledModels = %+v, want the added model", got)
	}

	if err := RemoveInstalledModel(m.ID); err != nil {
		t.Fatalf("RemoveInstalledModel: %v", err)
	}
	for _, f := range []string{gguf, mm} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s still exists after remove (err=%v)", f, err)
		}
	}
	// The now-empty subdirectory is pruned; the models dir itself is kept.
	if _, err := os.Stat(filepath.Join(dir, "qwen")); !os.IsNotExist(err) {
		t.Errorf("empty parent dir qwen/ not pruned (err=%v)", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("models dir must survive removal: %v", err)
	}
	if got, err := ListInstalledModels(); err != nil || len(got) != 0 {
		t.Fatalf("after remove: list = %+v err=%v, want empty", got, err)
	}
}

func TestInstalledMissingIndexIsEmpty(t *testing.T) {
	isolatedModelsDir(t)
	got, err := ListInstalledModels()
	if err != nil {
		t.Fatalf("ListInstalledModels with no index: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("ListInstalledModels with no index = %+v, want empty", got)
	}
}

func TestInstalledListSortedByID(t *testing.T) {
	dir := isolatedModelsDir(t)
	for _, id := range []string{"local/zeta", "local/alpha", "local/mid"} {
		if err := AddInstalledModel(InstalledModel{ID: id, File: "m.gguf", Path: writeTestFile(t, filepath.Join(dir, id, "m.gguf"))}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ListInstalledModels()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range got {
		ids = append(ids, m.ID)
	}
	if strings.Join(ids, ",") != "local/alpha,local/mid,local/zeta" {
		t.Fatalf("ids = %v, want sorted", ids)
	}
}

func TestInstalledAddDuplicateRejected(t *testing.T) {
	dir := isolatedModelsDir(t)
	m := InstalledModel{ID: "local/dup", File: "a.gguf", Path: writeTestFile(t, filepath.Join(dir, "d", "a.gguf"))}
	if err := AddInstalledModel(m); err != nil {
		t.Fatal(err)
	}
	if err := AddInstalledModel(m); err == nil {
		t.Fatal("second AddInstalledModel with the same ID succeeded, want an error")
	}
	if got, _ := ListInstalledModels(); len(got) != 1 {
		t.Fatalf("duplicate add changed the index: %+v", got)
	}
}

func TestInstalledAddBuiltinCollisionRejected(t *testing.T) {
	isolatedModelsDir(t)
	for _, id := range []string{"local/bge-m3", "local/qwen3-0.6b-q8"} {
		if err := AddInstalledModel(InstalledModel{ID: id}); err == nil {
			t.Errorf("AddInstalledModel(%q) succeeded; a built-in ModelID must be rejected", id)
		}
	}
	if got, _ := ListInstalledModels(); len(got) != 0 {
		t.Fatalf("rejected collision still wrote an entry: %+v", got)
	}
}

func TestInstalledAddConcurrentKeepsEveryEntry(t *testing.T) {
	dir := isolatedModelsDir(t)
	const n = 8
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		i := i
		crashguard.Go(func() {
			defer wg.Done()
			errs <- AddInstalledModel(InstalledModel{ID: "local/c" + string(rune('a'+i)), File: "c.gguf", Path: filepath.Join(dir, "c.gguf")})
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent AddInstalledModel: %v", err)
		}
	}
	got, err := ListInstalledModels()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != n {
		t.Fatalf("concurrent adds kept %d entries, want %d (lost update)", len(got), n)
	}
}

func TestInstalledCorruptIndexIsError(t *testing.T) {
	dir := isolatedModelsDir(t)
	writeRawIndex(t, dir, "{not json")
	before, _ := os.ReadFile(filepath.Join(dir, installedIndexName))

	if _, err := ListInstalledModels(); err == nil {
		t.Error("ListInstalledModels on a corrupt index: want error, got nil")
	}
	if err := AddInstalledModel(InstalledModel{ID: "local/x", File: "x.gguf", Path: filepath.Join(dir, "x.gguf")}); err == nil {
		t.Error("AddInstalledModel on a corrupt index: want error, got nil")
	}
	if err := RemoveInstalledModel("local/x"); err == nil {
		t.Error("RemoveInstalledModel on a corrupt index: want error, got nil")
	}
	after, _ := os.ReadFile(filepath.Join(dir, installedIndexName))
	if string(before) != string(after) {
		t.Fatal("a corrupt index was overwritten; it must never be reset silently")
	}
}

// TestInstalledRemoveRefusesPathsOutsideModelsDir writes an index entry whose
// files point outside the models dir (including a sibling sharing its prefix,
// and the models dir itself) and checks Remove refuses before deleting
// anything, leaving the index unchanged.
func TestInstalledRemoveRefusesPathsOutsideModelsDir(t *testing.T) {
	dir := isolatedModelsDir(t)
	outside := t.TempDir()
	outsideFile := writeTestFile(t, filepath.Join(outside, "keep.gguf"))
	sibling := writeTestFile(t, dir+"-evil"+string(filepath.Separator)+"keep.gguf")
	t.Cleanup(func() { _ = os.RemoveAll(dir + "-evil") })

	cases := map[string]string{
		"outside":           outsideFile,
		"sibling-prefix":    sibling,
		"models dir itself": dir,
		"relative":          "keep.gguf",
	}
	for name, p := range cases {
		t.Run(name, func(t *testing.T) {
			entry := InstalledModel{ID: "local/evil", Path: p}
			body, _ := json.Marshal([]InstalledModel{entry})
			writeRawIndex(t, dir, string(body))

			if err := RemoveInstalledModel("local/evil"); err == nil {
				t.Fatalf("RemoveInstalledModel with path %q: want error, got nil", p)
			}
			if _, err := os.Stat(outsideFile); err != nil {
				t.Fatalf("outside file was deleted: %v", err)
			}
			if _, err := os.Stat(sibling); err != nil {
				t.Fatalf("sibling file was deleted: %v", err)
			}
			if _, err := os.Stat(dir); err != nil {
				t.Fatalf("models dir was removed: %v", err)
			}
			got, err := ListInstalledModels()
			if err != nil || len(got) != 1 {
				t.Fatalf("index changed after refused remove: %+v err=%v", got, err)
			}
		})
	}
}

func TestInstalledRemoveUnknownIDIsError(t *testing.T) {
	isolatedModelsDir(t)
	if err := RemoveInstalledModel("local/missing"); err == nil {
		t.Fatal("RemoveInstalledModel of an unknown id: want error, got nil")
	}
}

func TestInstalledRemoveToleratesAlreadyDeletedFiles(t *testing.T) {
	dir := isolatedModelsDir(t)
	gone := filepath.Join(dir, "gone", "m.gguf")
	body, _ := json.Marshal([]InstalledModel{{ID: "local/gone", Path: gone}})
	writeRawIndex(t, dir, string(body))
	if err := RemoveInstalledModel("local/gone"); err != nil {
		t.Fatalf("remove with a file already gone: %v", err)
	}
	if got, _ := ListInstalledModels(); len(got) != 0 {
		t.Fatalf("entry not removed: %+v", got)
	}
}

// A mixed entry (inside GGUF, outside projector) must delete nothing: the
// outside path fails validation before any file is touched.
func TestInstalledRemoveMixedPathsDeletesNothing(t *testing.T) {
	dir := isolatedModelsDir(t)
	inside := writeTestFile(t, filepath.Join(dir, "mix", "m.gguf"))
	outside := writeTestFile(t, filepath.Join(t.TempDir(), "mmproj.gguf"))
	body, _ := json.Marshal([]InstalledModel{{ID: "local/mix", Path: inside, MMProjPath: outside}})
	writeRawIndex(t, dir, string(body))

	if err := RemoveInstalledModel("local/mix"); err == nil {
		t.Fatal("RemoveInstalledModel with an outside projector: want error, got nil")
	}
	for _, f := range []string{inside, outside} {
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("%s was deleted by a refused remove: %v", f, err)
		}
	}
	if got, err := ListInstalledModels(); err != nil || len(got) != 1 {
		t.Fatalf("index changed after refused remove: %+v err=%v", got, err)
	}
}

// synthesized argv: built directly so the platform is fixed, not the host.
func TestSynthesizeChatManifestArgv(t *testing.T) {
	llama, argv0, ok := pinnedLlamaServer("darwin", "arm64")
	if !ok {
		t.Fatal("no pinned llama-server for darwin/arm64")
	}
	gguf := filepath.Join(string(filepath.Separator), "data", "models", "q", "m.gguf")
	mm := filepath.Join(string(filepath.Separator), "data", "models", "q", "mmproj.gguf")

	plain := synthesizeChatManifest(InstalledModel{ID: "local/q", Path: gguf}, "darwin", "arm64", llama, argv0)
	if plain.Kind != "chat" || plain.Backend != BackendLlamaCpp || plain.OS != "darwin" || plain.Arch != "arm64" {
		t.Fatalf("synthesized manifest header wrong: %+v", plain)
	}
	if len(plain.Artifacts) != 1 || plain.Artifacts[0] != llama {
		t.Fatalf("synthesized Artifacts = %+v, want only the llama-server artifact", plain.Artifacts)
	}
	wantPlain := []string{argv0, "-m", gguf, "--alias", "q", "--port", "{port}", "--parallel", "{parallel}", "--ctx-size", "{ctx}", "--host", "127.0.0.1"}
	if strings.Join(plain.LaunchArgv, "\x00") != strings.Join(wantPlain, "\x00") {
		t.Fatalf("LaunchArgv = %v, want %v", plain.LaunchArgv, wantPlain)
	}
	if plain.HealthPath != "/v1/models" || plain.CompletionPath != "/v1/chat/completions" {
		t.Fatalf("paths = %q %q", plain.HealthPath, plain.CompletionPath)
	}
	if strings.Contains(strings.Join(plain.LaunchArgv, " "), "--mmproj") {
		t.Fatalf("no MMProjPath, but argv has --mmproj: %v", plain.LaunchArgv)
	}

	withMM := synthesizeChatManifest(InstalledModel{ID: "local/q", Path: gguf, MMProjPath: mm}, "darwin", "arm64", llama, argv0)
	joined := strings.Join(withMM.LaunchArgv, "\x00")
	if !strings.Contains(joined, "--mmproj\x00"+mm) {
		t.Fatalf("LaunchArgv = %v, want --mmproj %s", withMM.LaunchArgv, mm)
	}
	if withMM.MMProjPath != mm || withMM.ModelPath != gguf {
		t.Fatalf("ModelPath/MMProjPath not carried: %+v", withMM)
	}
}

func TestSynthesizedExpectedServeIDIsAlias(t *testing.T) {
	llama, argv0, _ := pinnedLlamaServer("linux", "amd64")
	const id = "local/ggml-org--tiny-llamas--stories260k"
	const want = "ggml-org--tiny-llamas--stories260k"
	m := synthesizeChatManifest(InstalledModel{ID: id, Path: filepath.Join("/x", "stories260K.gguf")}, "linux", "amd64", llama, argv0)
	if m.ServeAlias != want {
		t.Fatalf("ServeAlias = %q, want the id without the local/ prefix %q", m.ServeAlias, want)
	}
	if got := m.ExpectedServeID(); got != want {
		t.Fatalf("ExpectedServeID = %q, want the alias %q", got, want)
	}
	if !regexp.MustCompile(`^[a-z0-9._-]+$`).MatchString(m.ServeAlias) {
		t.Fatalf("ServeAlias %q has a byte outside [a-z0-9._-]", m.ServeAlias)
	}
	if !strings.Contains(strings.Join(m.LaunchArgv, "\x00"), "--alias\x00"+want+"\x00") {
		t.Fatalf("LaunchArgv = %v, want --alias %s", m.LaunchArgv, want)
	}
	// The stray-server reaper must still recognise this server's command line.
	subst := strings.NewReplacer("{port}", "8080", "{parallel}", "1", "{ctx}", "4096")
	args := make([]string, 0, len(m.LaunchArgv))
	for _, a := range m.LaunchArgv {
		args = append(args, subst.Replace(a))
	}
	if !strayServerArgsMatch(args, m.ExpectedServeID(), 8080) {
		t.Fatalf("strayServerArgsMatch rejected the installed server's argv %v", args)
	}
}

func TestInstalledNotOfferedWithoutPinnedLlamaServer(t *testing.T) {
	dir := isolatedModelsDir(t)
	if err := AddInstalledModel(InstalledModel{ID: "local/q", File: "m.gguf", Path: writeTestFile(t, filepath.Join(dir, "q", "m.gguf"))}); err != nil {
		t.Fatal(err)
	}
	if got := installedChatManifestsFor("plan9", "amd64"); len(got) != 0 {
		t.Fatalf("installed models offered on an unpinned platform: %+v", got)
	}
}

// Lookups on the running host: skipped where the host has no pinned
// llama-server, because then installed models are deliberately not offered.
func TestInstalledModelInChatLookups(t *testing.T) {
	if _, _, ok := hostLlamaServer(); !ok {
		t.Skipf("no pinned llama-server for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	dir := isolatedModelsDir(t)
	gguf := writeTestFile(t, filepath.Join(dir, "q", "Qwen3-0.6B-Q8_0.gguf"))
	mm := writeTestFile(t, filepath.Join(dir, "q", "mmproj.gguf"))
	const id = "local/qwen--test--q8"
	if err := AddInstalledModel(InstalledModel{ID: id, File: "Qwen3-0.6B-Q8_0.gguf", Path: gguf, MMProjPath: mm}); err != nil {
		t.Fatal(err)
	}

	builtins := 0
	for _, m := range localManifests {
		if m.Kind == "chat" && m.OS == runtime.GOOS && m.Arch == runtime.GOARCH {
			builtins++
		}
	}
	all := ChatManifestsForHost()
	if len(all) != builtins+1 {
		t.Fatalf("ChatManifestsForHost len = %d, want %d built-in + 1 installed", len(all), builtins)
	}
	if last := all[len(all)-1]; last.ModelID != id || !strings.Contains(strings.Join(last.LaunchArgv, "\x00"), "--mmproj\x00"+mm) {
		t.Fatalf("installed manifest not appended with mmproj: %+v", last)
	}

	man, ok := ChatManifestForHost(id)
	if !ok {
		t.Fatal("ChatManifestForHost did not find the installed model")
	}
	if man.ModelPath != gguf {
		t.Fatalf("ModelPath = %q, want %q", man.ModelPath, gguf)
	}
	if man.ExpectedServeID() != "qwen--test--q8" {
		t.Fatalf("ExpectedServeID = %q, want the alias", man.ExpectedServeID())
	}

	// A built-in id still resolves to the built-in, not an installed copy.
	if builtin, ok := ChatManifestForHost("local/qwen3-0.6b-q8"); !ok || builtin.ModelPath != "" {
		t.Fatalf("built-in lookup changed: %+v ok=%v", builtin, ok)
	}
}

// A corrupt index must not panic or hide the built-ins: the lookups log the
// failure and return built-in manifests only.
func TestChatLookupsFallBackToBuiltinsOnCorruptIndex(t *testing.T) {
	dir := isolatedModelsDir(t)
	writeRawIndex(t, dir, "][")

	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(prev) })

	builtins := 0
	for _, m := range localManifests {
		if m.Kind == "chat" && m.OS == runtime.GOOS && m.Arch == runtime.GOARCH {
			builtins++
		}
	}
	got := ChatManifestsForHost()
	if len(got) != builtins {
		t.Fatalf("ChatManifestsForHost len = %d, want built-in only (%d)", len(got), builtins)
	}
	for _, m := range got {
		if m.ModelPath != "" {
			t.Fatalf("installed manifest leaked through a corrupt index: %+v", m)
		}
	}
	if _, ok := ChatManifestForHost("local/unknown-installed"); ok {
		t.Fatal("unknown id resolved with a corrupt index")
	}
	if !strings.Contains(logBuf.String(), "installed") {
		t.Fatalf("corrupt index was not logged; log output = %q", logBuf.String())
	}
}

// The model file is deleted after install: StartModelInstance must fail with
// an error naming the file, and must never reach spawn.
func TestStartModelInstanceMissingModelFileFailsBeforeSpawn(t *testing.T) {
	if _, _, ok := hostLlamaServer(); !ok {
		t.Skipf("no pinned llama-server for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	dir := isolatedModelsDir(t)
	gone := filepath.Join(dir, "gone", "Gone-Q8_0.gguf")
	const id = "local/gone--test"
	if err := AddInstalledModel(InstalledModel{ID: id, File: "Gone-Q8_0.gguf", Path: gone}); err != nil {
		t.Fatal(err)
	}

	spawn := func(cmdline string) (ChatLiveness, error) {
		t.Fatalf("spawn called for a model whose file is missing: %s", cmdline)
		return nil, nil
	}
	err := StartModelInstance(spawn, id, 1, 1, 1, t.TempDir(), "")
	if err == nil {
		t.Fatal("StartModelInstance with a missing model file: want error, got nil")
	}
	if !strings.Contains(err.Error(), gone) {
		t.Fatalf("error %q does not name the missing file %s", err, gone)
	}
	if OwnsModelInstance(id) {
		t.Fatal("a failed pre-spawn check left an instance owned")
	}
}

// Two installed models can share one vision projector (both index entries name
// the same MMProjPath). Removing one must keep the file the other still needs,
// and removing the last user deletes it.
func TestInstalledRemoveKeepsProjectorStillUsedByAnotherModel(t *testing.T) {
	dir := isolatedModelsDir(t)
	mm := writeTestFile(t, filepath.Join(dir, "shared", "mmproj.gguf"))
	a := writeTestFile(t, filepath.Join(dir, "a", "a.gguf"))
	b := writeTestFile(t, filepath.Join(dir, "b", "b.gguf"))
	if err := AddInstalledModel(InstalledModel{ID: "local/a", File: "a.gguf", Path: a, MMProjPath: mm}); err != nil {
		t.Fatal(err)
	}
	if err := AddInstalledModel(InstalledModel{ID: "local/b", File: "b.gguf", Path: b, MMProjPath: mm}); err != nil {
		t.Fatal(err)
	}

	if err := RemoveInstalledModel("local/a"); err != nil {
		t.Fatalf("remove local/a: %v", err)
	}
	if _, err := os.Stat(mm); err != nil {
		t.Fatalf("projector still used by local/b was deleted: %v", err)
	}
	if _, err := os.Stat(b); err != nil {
		t.Fatalf("local/b's GGUF was deleted: %v", err)
	}

	if err := RemoveInstalledModel("local/b"); err != nil {
		t.Fatalf("remove local/b: %v", err)
	}
	if _, err := os.Stat(mm); !os.IsNotExist(err) {
		t.Fatalf("projector with no remaining user should be deleted, stat err = %v", err)
	}
}

// A projector that an active download has claimed is kept when an installed
// model using it is removed, so the download can still register the model.
// Without the claim the projector is deleted, and the later registration names
// a file that is gone.
func TestInstalledRemoveKeepsProjectorClaimedByActiveDownload(t *testing.T) {
	dir := isolatedModelsDir(t)
	mm := writeTestFile(t, filepath.Join(dir, "shared", "mmproj.gguf"))
	a := writeTestFile(t, filepath.Join(dir, "a", "a.gguf"))
	b := filepath.Join(dir, "b", "b.gguf")
	if err := AddInstalledModel(InstalledModel{ID: "local/a", File: "a.gguf", Path: a, MMProjPath: mm}); err != nil {
		t.Fatal(err)
	}
	// The download of local/b holds its destinations, the projector included,
	// from before it writes anything until it has registered the model.
	release, ok := ClaimInstallPaths(context.Background(), []string{b, mm})
	if !ok {
		t.Fatal("ClaimInstallPaths refused an unclaimed path")
	}
	t.Cleanup(release)

	if err := RemoveInstalledModel("local/a"); err != nil {
		t.Fatalf("remove local/a: %v", err)
	}
	if _, err := os.Stat(mm); err != nil {
		t.Fatalf("projector claimed by an active download was deleted: %v", err)
	}
	writeTestFile(t, b)
	release()
	if err := AddInstalledModel(InstalledModel{ID: "local/b", File: "b.gguf", Path: b, MMProjPath: mm}); err != nil {
		t.Fatalf("register local/b after its download: %v", err)
	}
}

// A claim waits for the holder to release, and a waiter whose context ends
// first gives up without holding anything.
func TestClaimInstallPathsWaitsAndHonoursContext(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.gguf")
	release, ok := ClaimInstallPaths(context.Background(), []string{p})
	if !ok {
		t.Fatal("first claim refused")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, ok := ClaimInstallPaths(ctx, []string{p}); ok {
		t.Fatal("a second claim on a held path succeeded")
	}
	release()
	release2, ok := ClaimInstallPaths(context.Background(), []string{p})
	if !ok {
		t.Fatal("claim refused after the holder released")
	}
	release2()
}

func TestValidModelFilePath(t *testing.T) {
	cases := []struct {
		name string
		ok   bool
	}{
		{"Qwen3-0.6B-Q8_0.gguf", true},
		{"model.v2-Q4_K_M.gguf", true},
		{"sub/model_f16.gguf", true},
		{"a;rm -rf x.gguf", false},
		{"my model.gguf", false},
		{`say "hi".gguf`, false},
		{"$(id).gguf", false},
		{"`id`.gguf", false},
		{"{port}.gguf", false},
		{"-rf.gguf", false},
		{".hidden.gguf", false},
		{"..", false},
		{"../evil.gguf", false},
		{"sub/../evil.gguf", false},
		{`sub\evil.gguf`, false},
		{"", false},
	}
	for _, c := range cases {
		if got := ValidModelFilePath(c.name); got != c.ok {
			t.Errorf("ValidModelFilePath(%q) = %v, want %v", c.name, got, c.ok)
		}
	}
}

func TestInstalledAddRejectsUnsafeEntry(t *testing.T) {
	dir := isolatedModelsDir(t)
	gguf := writeTestFile(t, filepath.Join(dir, "ok", "ok.gguf"))
	cases := map[string]InstalledModel{
		"shell file name":  {ID: "local/bad1", File: "a;rm -rf x.gguf", Path: gguf},
		"placeholder file": {ID: "local/bad2", File: "{port}.gguf", Path: gguf},
		"brace in path":    {ID: "local/bad3", File: "ok.gguf", Path: filepath.Join(dir, "{port}", "ok.gguf")},
		"relative path":    {ID: "local/bad4", File: "ok.gguf", Path: "ok.gguf"},
		"brace in mmproj":  {ID: "local/bad5", File: "ok.gguf", Path: gguf, MMProjPath: filepath.Join(dir, "mm}.gguf")},
		"relative mmproj":  {ID: "local/bad6", File: "ok.gguf", Path: gguf, MMProjPath: "mm.gguf"},
		"newline in path":  {ID: "local/bad7", File: "ok.gguf", Path: filepath.Join(dir, "a\nb.gguf")},
		"NUL in path":      {ID: "local/bad8", File: "ok.gguf", Path: filepath.Join(dir, "a\x00b.gguf")},
	}
	for name, m := range cases {
		if err := AddInstalledModel(m); err == nil {
			t.Errorf("%s: AddInstalledModel(%+v) succeeded, want error", name, m)
		}
	}
	if got, err := ListInstalledModels(); err != nil || len(got) != 0 {
		t.Fatalf("rejected entries reached the index: %+v err=%v", got, err)
	}
}

// A download is offered only where a model can start: that needs the pinned
// llama-server. The predicate is the same lookup the installed-model manifests
// use, so the two cannot disagree.
func TestInstallSupportedOnFollowsPinnedLlamaServer(t *testing.T) {
	for _, p := range [][2]string{{"darwin", "arm64"}, {"darwin", "amd64"}, {"linux", "amd64"}} {
		if !InstallSupportedOn(p[0], p[1]) {
			t.Errorf("InstallSupportedOn(%s, %s) = false, want true (llama-server is pinned)", p[0], p[1])
		}
	}
	for _, p := range [][2]string{{"plan9", "amd64"}, {"linux", "arm64"}, {"windows", "amd64"}} {
		if InstallSupportedOn(p[0], p[1]) {
			t.Errorf("InstallSupportedOn(%s, %s) = true, want false (no pinned llama-server)", p[0], p[1])
		}
	}
}

// A caller that holds a file (a download has claimed it) removes the entry but
// keeps that file on disk; the rest of the entry's files are still deleted.
func TestRemoveInstalledModelKeepingSparesHeldFile(t *testing.T) {
	dir := isolatedModelsDir(t)
	gguf := writeTestFile(t, filepath.Join(dir, "q", "model.gguf"))
	mm := writeTestFile(t, filepath.Join(dir, "q", "mmproj.gguf"))
	const id = "local/q--model--q4"
	if err := AddInstalledModel(InstalledModel{ID: id, File: "model.gguf", Path: gguf, MMProjPath: mm}); err != nil {
		t.Fatal(err)
	}
	if err := RemoveInstalledModelKeeping(id, map[string]bool{filepath.Clean(mm): true}); err != nil {
		t.Fatalf("RemoveInstalledModelKeeping: %v", err)
	}
	if _, err := os.Stat(mm); err != nil {
		t.Fatalf("held projector was deleted: %v", err)
	}
	if _, err := os.Stat(gguf); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("model file not removed: %v", err)
	}
	if left, _ := ListInstalledModels(); len(left) != 0 {
		t.Fatalf("entry still listed: %+v", left)
	}
}
