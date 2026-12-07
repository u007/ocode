package discovery

// Installed chat models: GGUF files downloaded from Hugging Face (see
// internal/localhub) that become runnable chat models. The index lives at
// <InstalledModelsDir()>/index.json. Every mutation holds a cross-process
// flock (filelock.WithFileLock) for the whole read-modify-write; reads take no
// lock because the index is always replaced atomically (temp file + rename).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/filelock"
	"github.com/u007/ocode/internal/paths"
)

// modelFilePathRe is a repo-relative GGUF path: one or more [A-Za-z0-9._-]
// segments separated by "/".
var modelFilePathRe = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$`)

// ValidModelFilePath reports whether repoFile is a repo-relative path that is
// safe to place on a launch command line. Every segment must match
// [A-Za-z0-9._-], must not start with "." or "-", and "..": the path must not
// climb out of the repo. Spaces, quotes, shell metacharacters, braces,
// backslashes and the empty string are all refused.
func ValidModelFilePath(repoFile string) bool {
	if !modelFilePathRe.MatchString(repoFile) {
		return false
	}
	for _, seg := range strings.Split(repoFile, "/") {
		if seg == ".." || strings.HasPrefix(seg, ".") || strings.HasPrefix(seg, "-") {
			return false
		}
	}
	return true
}

// checkInstalledPath refuses a path that is not absolute or that holds a byte
// the launch line cannot carry literally: a brace (the {port}/{parallel}/{ctx}
// placeholder syntax), a newline or a NUL byte.
func checkInstalledPath(field, p string) error {
	if !filepath.IsAbs(p) {
		return fmt.Errorf("installed model: %s %q must be an absolute path", field, p)
	}
	if strings.ContainsAny(p, "{}\n\x00") {
		return fmt.Errorf("installed model: %s %q contains a brace, newline or NUL byte", field, p)
	}
	return nil
}

// InstalledModel is one downloaded GGUF registered as a local chat model.
type InstalledModel struct {
	ID          string    `json:"id"`                    // "local/<slug>"
	Repo        string    `json:"repo"`                  // "owner/name" on Hugging Face
	File        string    `json:"file"`                  // path inside the repo
	Path        string    `json:"path"`                  // absolute path of the GGUF on disk
	MMProjPath  string    `json:"mmproj_path,omitempty"` // absolute path of the vision projector, if any
	Size        int64     `json:"size"`
	SHA256      string    `json:"sha256"`
	InstalledAt time.Time `json:"installed_at"`
}

const (
	installedIndexName = "index.json"
	installedLockName  = ".index.lock"
)

// InstalledModelsDir is the directory holding installed GGUFs and the index.
// It returns "" when the ocode data directory cannot be resolved; every
// function here treats "" as an error, never as the current directory.
func InstalledModelsDir() string {
	base, err := paths.GlobalDataDir()
	if err != nil || base == "" {
		return ""
	}
	return filepath.Join(base, "models")
}

// InstalledModelID derives the stable id for a repo file:
// "local/<owner>--<name>--<file stem>", lower-cased, with the .gguf suffix
// dropped, directory separators turned into "--", and every character outside
// [a-z0-9._-] replaced by "-".
func InstalledModelID(repo, file string) string {
	stem := strings.TrimSuffix(strings.ToLower(file), ".gguf")
	return "local/" + installedSlugPart(repo) + "--" + installedSlugPart(stem)
}

func installedSlugPart(s string) string {
	s = strings.ReplaceAll(strings.ToLower(s), "\\", "/")
	s = strings.ReplaceAll(s, "/", "--")
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	return b.String()
}

// ListInstalledModels returns the installed models sorted by ID. A missing
// index is an empty list, not an error; a corrupt index is an error.
func ListInstalledModels() ([]InstalledModel, error) {
	dir := InstalledModelsDir()
	if dir == "" {
		return nil, errors.New("installed models: cannot resolve the ocode data directory")
	}
	models, err := readInstalledIndex(dir)
	if err != nil {
		return nil, err
	}
	sortInstalled(models)
	return models, nil
}

// AddInstalledModel registers m. It fails when the ID is already installed or
// collides with a built-in manifest ModelID.
func AddInstalledModel(m InstalledModel) error {
	if m.ID == "" {
		return errors.New("installed model: empty id")
	}
	for _, b := range localManifests {
		if b.ModelID == m.ID {
			return fmt.Errorf("installed model id %q collides with a built-in model", m.ID)
		}
	}
	if !ValidModelFilePath(m.File) {
		return fmt.Errorf("installed model %q: file %q is not a plain repo-relative GGUF path", m.ID, m.File)
	}
	if err := checkInstalledPath("path", m.Path); err != nil {
		return err
	}
	if m.MMProjPath != "" {
		if err := checkInstalledPath("mmproj path", m.MMProjPath); err != nil {
			return err
		}
	}
	return withInstalledIndex(func(dir string) error {
		models, err := readInstalledIndex(dir)
		if err != nil {
			return err
		}
		for _, e := range models {
			if e.ID == m.ID {
				return fmt.Errorf("installed model %q is already installed", m.ID)
			}
		}
		return writeInstalledIndex(dir, append(models, m))
	})
}

// installClaims holds the destination files of downloads in progress. A
// download claims its files (ClaimInstallPaths) before it writes them, and
// releases them once it has registered the model or given up. The table is
// guarded by installClaimsMu. installClaimsReleased is closed and replaced
// whenever a claim is released, which wakes every waiting claimer.
var (
	installClaimsMu       sync.Mutex
	installClaimsHeld     = map[string]bool{}
	installClaimsReleased chan struct{}
)

// ClaimInstallPaths holds every path in paths for one download. It waits until
// none of them is held by another claim, and gives up with ok=false when ctx
// ends first. On success it returns the release function. Calling it again
// does nothing. RemoveInstalledModel keeps every claimed file.
func ClaimInstallPaths(ctx context.Context, paths []string) (release func(), ok bool) {
	clean := make([]string, len(paths))
	for i, p := range paths {
		clean[i] = filepath.Clean(p)
	}
	for {
		installClaimsMu.Lock()
		free := true
		for _, p := range clean {
			if installClaimsHeld[p] {
				free = false
				break
			}
		}
		if free {
			for _, p := range clean {
				installClaimsHeld[p] = true
			}
			installClaimsMu.Unlock()
			var once sync.Once
			return func() { once.Do(func() { releaseInstallPaths(clean) }) }, true
		}
		if installClaimsReleased == nil {
			installClaimsReleased = make(chan struct{})
		}
		wait := installClaimsReleased
		installClaimsMu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return nil, false
		}
	}
}

func releaseInstallPaths(paths []string) {
	installClaimsMu.Lock()
	defer installClaimsMu.Unlock()
	for _, p := range paths {
		delete(installClaimsHeld, p)
	}
	if installClaimsReleased != nil {
		close(installClaimsReleased)
		installClaimsReleased = nil
	}
}

// RemoveInstalledModel deletes the index entry for id and its files. Every
// file path is validated to lie inside InstalledModelsDir() before anything is
// deleted, so a bad entry fails the whole call. Files that are already gone
// are tolerated, so a retry after a partial failure completes the removal. A
// file another remaining entry still references (a shared projector) is kept,
// and so is a file an active download has claimed (ClaimInstallPaths): that
// download is about to register it.
func RemoveInstalledModel(id string) error {
	return RemoveInstalledModelKeeping(id, nil)
}

// RemoveInstalledModelKeeping is RemoveInstalledModel, except that every file
// whose cleaned path is in keep stays on disk. The caller holds those files:
// a download has claimed a projector that this entry shares, and it may be
// verifying it before it registers its own entry, so the index alone cannot
// show the reference yet.
func RemoveInstalledModelKeeping(id string, keep map[string]bool) error {
	return withInstalledIndex(func(dir string) error {
		models, err := readInstalledIndex(dir)
		if err != nil {
			return err
		}
		idx := -1
		for i, e := range models {
			if e.ID == id {
				idx = i
				break
			}
		}
		if idx < 0 {
			return fmt.Errorf("installed model %q not found", id)
		}
		files := []string{models[idx].Path}
		if models[idx].MMProjPath != "" {
			files = append(files, models[idx].MMProjPath)
		}
		for _, f := range files {
			if !insideModelsDir(dir, f) {
				return fmt.Errorf("installed model %q: refusing to delete %q, which is outside %s", id, f, dir)
			}
		}
		// Held for the whole deletion. A download that claims one of these files
		// after this check waits until the removal ends, then finds it gone and
		// fetches it again. It never finds it present and registers a file that
		// was just deleted.
		installClaimsMu.Lock()
		defer installClaimsMu.Unlock()
		// A vision projector can be shared by several installed models. Keep any
		// file that a model remaining in the index still references.
		inUse := map[string]bool{}
		for i, e := range models {
			if i == idx {
				continue
			}
			inUse[filepath.Clean(e.Path)] = true
			if e.MMProjPath != "" {
				inUse[filepath.Clean(e.MMProjPath)] = true
			}
		}
		for _, f := range files {
			if inUse[filepath.Clean(f)] || keep[filepath.Clean(f)] {
				continue
			}
			if installClaimsHeld[filepath.Clean(f)] {
				log.Printf("discovery: keeping %s when removing %s: a download is registering it", f, id)
				continue
			}
			if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("installed model %q: remove %s: %w", id, f, err)
			}
			pruneEmptyParents(dir, filepath.Dir(f))
		}
		return writeInstalledIndex(dir, append(models[:idx:idx], models[idx+1:]...))
	})
}

// InstallSupportedOn reports whether a model downloaded on (goos, goarch) can
// be started, which needs the pinned llama-server. Without one the GGUF lands
// on disk but no manifest can serve it, so the download is refused up front.
func InstallSupportedOn(goos, goarch string) bool {
	_, _, ok := pinnedLlamaServer(goos, goarch)
	return ok
}

// installedChatManifestsFor synthesizes one chat manifest per installed model
// for the given platform. Installed models are offered only where the bundled
// llama-server is pinned. An unreadable index is logged and yields none, so
// the caller falls back to the built-in manifests.
func installedChatManifestsFor(goos, goarch string) []ServerManifest {
	llama, argv0, ok := pinnedLlamaServer(goos, goarch)
	if !ok {
		return nil
	}
	dir := InstalledModelsDir()
	models, err := ListInstalledModels()
	if err != nil {
		log.Printf("discovery: could not read installed local models from %s (offering built-in chat models only): %v", dir, err)
		return nil
	}
	out := make([]ServerManifest, 0, len(models))
	for _, m := range models {
		out = append(out, synthesizeChatManifest(m, goos, goarch, llama, argv0))
	}
	return out
}

// synthesizeChatManifest mirrors the built-in qwen manifests, with the GGUF
// (and optional mmproj) taken from the installed model's absolute paths. The
// GGUF is not an Artifact: it is already on disk.
func synthesizeChatManifest(m InstalledModel, goos, goarch string, llama Artifact, argv0 string) ServerManifest {
	// --alias makes llama-server report the model id (without the "local/"
	// prefix) instead of the absolute GGUF path, which would leak the home dir
	// through the gateway's model field.
	alias := strings.TrimPrefix(m.ID, "local/")
	argv := []string{argv0, "-m", m.Path, "--alias", alias}
	if m.MMProjPath != "" {
		argv = append(argv, "--mmproj", m.MMProjPath)
	}
	argv = append(argv,
		"--port", "{port}",
		"--parallel", "{parallel}",
		"--ctx-size", "{ctx}",
		"--host", "127.0.0.1")
	return ServerManifest{
		OS: goos, Arch: goarch,
		ModelID: m.ID, Kind: "chat", Backend: BackendLlamaCpp,
		Artifacts:      []Artifact{llama},
		LaunchArgv:     argv,
		HealthPath:     "/v1/models",
		CompletionPath: "/v1/chat/completions",
		ModelPath:      m.Path,
		MMProjPath:     m.MMProjPath,
		ServeAlias:     alias,
	}
}

// checkInstalledModelFiles fails before any spawn when an installed model's
// GGUF or vision projector has been deleted from disk, naming the file.
// Built-in manifests carry no ModelPath/MMProjPath, so they pass untouched.
func checkInstalledModelFiles(man ServerManifest) error {
	for _, p := range []string{man.ModelPath, man.MMProjPath} {
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("installed model %q cannot start: file %s is missing or unreadable: %w", man.ModelID, p, err)
		}
	}
	return nil
}

// withInstalledIndex runs fn under the cross-process index lock, with the
// models directory created (0700) first.
func withInstalledIndex(fn func(dir string) error) error {
	dir := InstalledModelsDir()
	if dir == "" {
		return errors.New("installed models: cannot resolve the ocode data directory")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("installed models: create %s: %w", dir, err)
	}
	return filelock.WithFileLock(filepath.Join(dir, installedLockName), func() error {
		return fn(dir)
	})
}

// readInstalledIndex returns the entries in dir's index. A missing index is an
// empty list; an unreadable or unparseable one is an error, never a reset.
func readInstalledIndex(dir string) ([]InstalledModel, error) {
	path := filepath.Join(dir, installedIndexName)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return []InstalledModel{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read installed-model index %s: %w", path, err)
	}
	var models []InstalledModel
	if err := json.Unmarshal(data, &models); err != nil {
		return nil, fmt.Errorf("installed-model index %s is corrupt: %w", path, err)
	}
	if models == nil {
		models = []InstalledModel{}
	}
	return models, nil
}

// writeInstalledIndex replaces dir's index atomically: write a temp file in
// the same directory, fsync, then rename over the index.
func writeInstalledIndex(dir string, models []InstalledModel) error {
	if models == nil {
		models = []InstalledModel{}
	}
	sortInstalled(models)
	data, err := json.MarshalIndent(models, "", "  ")
	if err != nil {
		return fmt.Errorf("encode installed-model index: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "index-*.tmp")
	if err != nil {
		return fmt.Errorf("create installed-model index temp file: %w", err)
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write installed-model index: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync installed-model index: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close installed-model index: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		return fmt.Errorf("chmod installed-model index: %w", err)
	}
	if err := os.Rename(tmpPath, filepath.Join(dir, installedIndexName)); err != nil {
		return fmt.Errorf("replace installed-model index: %w", err)
	}
	committed = true
	return nil
}

// insideModelsDir reports whether p is an absolute path strictly inside dir.
// The check is lexical on cleaned paths: dir itself, a sibling sharing its
// prefix ("models-evil/x"), and relative paths are all refused.
func insideModelsDir(dir, p string) bool {
	if dir == "" || p == "" || !filepath.IsAbs(p) {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(p))
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// pruneEmptyParents removes d and its ancestors while they are strictly inside
// dir and empty. os.Remove (not RemoveAll) only succeeds on an empty directory,
// so anything still holding files stops the walk.
func pruneEmptyParents(dir, d string) {
	for insideModelsDir(dir, d) {
		if err := os.Remove(d); err != nil {
			return
		}
		d = filepath.Dir(d)
	}
}

func sortInstalled(models []InstalledModel) {
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
}
