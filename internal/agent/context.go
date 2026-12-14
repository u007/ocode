package agent

import (
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/u007/ocode/internal/commands"
	"github.com/u007/ocode/internal/gitexec"
	"github.com/u007/ocode/internal/memory"
	"github.com/u007/ocode/internal/plugins"
	"github.com/u007/ocode/internal/skill"
)

// bundledModelConfigFS, when set via SetBundledModelConfigFS, is an embedded
// filesystem containing model-specific OCODE.md files (e.g.
// deepseek-v4-flash.OCODE.md). LoadModelContext falls back to this when no
// disk-based file matches the active model, ensuring every build ships with
// its own model instructions baked in.
var bundledModelConfigFS fs.FS

// SetBundledModelConfigFS registers an embedded filesystem of model-specific
// OCODE.md files. Called from main() during startup; the FS is used as a
// fallback by LoadModelContext when no matching file is found on disk.
func SetBundledModelConfigFS(fsys fs.FS) {
	bundledModelConfigFS = fsys
}

// loadBundledModelContext reads the embedded OCODE.md file for the given
// model name from bundledModelConfigFS. Returns the file content formatted
// with the standard framing header, or empty string if no embedded file
// matches.
func loadBundledModelContext(modelName string) string {
	if bundledModelConfigFS == nil {
		return ""
	}
	name := modelName + ".OCODE.md"
	content, err := fs.ReadFile(bundledModelConfigFS, name)
	if err != nil {
		return ""
	}
	return "\n--- " + name + " ---\n" + string(content) + "\n"
}

// gitShowHeadAt reads a file from the git HEAD revision of the repo containing
// root ("" = process cwd). Availability is decided by git itself (root may be a
// worktree, a subdirectory of a repo, or a repo whose `.git` is a file, not a
// dir), so any failure — untracked file, no repo, git missing — just returns ""
// and the caller falls back to the working tree.
func gitShowHeadAt(root, path string) string {
	cmd := exec.Command("git", "show", "HEAD:"+path)
	cmd.Dir = root // "" inherits the process cwd
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return string(out)
}

// gitShowHead reads a file from the git HEAD revision anchored at the process
// cwd. Returns empty string if the file is not tracked or the repo is
// unavailable.
func gitShowHead(path string) string {
	return gitShowHeadAt("", path)
}

// hasUnstagedChangesAt returns true if the file has unstaged changes compared
// to the git index (i.e. modifications not yet staged), for the repo anchored
// at root ("" = process cwd).
func hasUnstagedChangesAt(root, path string) bool {
	cmd := exec.Command("git", "diff", "--exit-code", "--", path)
	cmd.Dir = root // "" inherits the process cwd
	// GIT_OPTIONAL_LOCKS=0: this probe runs while reading context files, and a
	// plain `git diff` refreshes the index (taking .git/index.lock) as a side
	// effect.
	cmd.Env = gitexec.Env(root)
	// Exit code 0 = no diff, 1 = diff found, other = error
	return cmd.Run() != nil
}

// hasUnstagedChanges returns true if the file has unstaged changes compared to
// the git index (i.e. modifications not yet staged), anchored at the process
// cwd.
func hasUnstagedChanges(path string) bool {
	return hasUnstagedChangesAt("", path)
}

// readContextFileAt reads the best available version of a context file
// (relative to root, "" = process cwd):
//  1. If the file has no unstaged changes OR is untracked, read from the working tree.
//  2. If the file has unstaged changes, read from git HEAD (stable committed version).
//
// This ensures that local edits to AGENTS.md, CLAUDE.md, etc. do not silently
// alter the base context sent to the LLM. The user can commit the changes to
// make them effective.
func readContextFileAt(root, path string) (string, bool) {
	// First check if the file is tracked by git and has unstaged changes.
	// If gitShowHead succeeds the file IS tracked; if hasUnstagedChanges
	// returns true there are working-tree modifications. The git commands run
	// with Dir=root, so path must be relative to root (matched paths from the
	// root-based search are; paths outside the repo fall through to the
	// working-tree read below, which is the correct behavior for e.g. files in
	// the global config dir).
	rel := path
	if root != "" {
		if rp, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(rp, "..") {
			rel = rp
		}
	}
	if head := gitShowHeadAt(root, rel); head != "" {
		if hasUnstagedChangesAt(root, rel) {
			// File tracked by git AND has unstaged changes — use HEAD version.
			emitDebug("CONTEXT", fmt.Sprintf("using HEAD version of %s due to unstaged changes", path))
			return head, true
		}
		// File tracked, no unstaged changes — use working tree.
	}

	// Fallback: read from working tree.
	content, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return string(content), true
}

// readContextFile reads the best available version of a context file anchored
// at the process cwd (see readContextFileAt).
func readContextFile(path string) (string, bool) {
	return readContextFileAt("", path)
}

// briefingFileNames is the priority order of the always-on project briefing:
// the first readable entry is injected by LoadContext and the rest are skipped.
var briefingFileNames = []string{"CLAUDE.md", "AGENTS.md"}

// BriefingFileName returns the always-on project briefing that LoadContext
// injects for root, relative to root ("CLAUDE.md", or "AGENTS.md" when CLAUDE.md
// is absent), or "" when neither file is present. Display-only: the injected
// content is still produced by LoadContext.
//
// Presence is a stat of the working tree, with no git call, because this runs
// on every status snapshot. It can disagree with LoadContext in one edge case:
// a file deleted from the working tree but still tracked at HEAD is injected
// from HEAD, yet reported absent here.
func BriefingFileName(root string) string {
	for _, name := range briefingFileNames {
		path := name
		if root != "" {
			path = filepath.Join(root, name)
		}
		if _, err := os.Stat(path); err == nil {
			return name
		}
	}
	return ""
}

// LoadContext assembles the pre-cached system-prompt context. When discoveryOn
// is true, the skill catalog is suppressed (replaced by the volatile tail
// injector that lists only attached skills). AGENTS.md is loaded only when
// CLAUDE.md is absent (CLAUDE.md takes priority). All other context —
// plugins, model-specific OCODE.md, etc. — is unchanged.
//
// activeModel is the session's active model id (as returned by the LLM client)
// and root is the project root used for stack detection. Both feed the
// model-aware skill catalog (BuildCatalogForModel), which admits a Kaizen
// (per-model tuned) skill only when the model matches and its stack is active.
// They must be stable for a fixed session so the cached prefix stays stable
// across turns (see the prefix-cache contract).
func LoadContext(enabled map[string]bool, memoryEnabled bool, discoveryOn bool, activeModel, root string) string {
	var context string

	// CLAUDE.md takes priority over AGENTS.md: if CLAUDE.md is readable it is
	// used and AGENTS.md is skipped; otherwise AGENTS.md is read when present.
	for _, name := range briefingFileNames {
		path := name
		if root != "" {
			path = filepath.Join(root, name)
		}
		if content, ok := readContextFileAt(root, path); ok {
			context += "\n--- " + name + " ---\n" + content + "\n"
			break
		}
	}

	// Anchor the always-on context files at the session's project root, not the
	// process cwd. The desktop/web server boots with cwd "/" (or whatever
	// project it was launched in) while each session is bound to its own
	// project root — a remote/WSL project's root is not even on this machine —
	// so a cwd-relative read injected ANOTHER project's OCODE.md/.cursorrules
	// into the session's cached system prompt. Same anchor rationale as
	// loadModelContextWithSource below; root == "" preserves the cwd behavior
	// callers relied on before roots were threaded through.
	for _, f := range []string{"OCODE.md", ".cursorrules"} {
		path := f
		if root != "" {
			path = filepath.Join(root, f)
		}
		if content, ok := readContextFileAt(root, path); ok {
			context += "\n--- " + f + " ---\n" + content + "\n"
		}
	}

	rulesDir := filepath.Join(".opencode", "rules")
	if root != "" {
		rulesDir = filepath.Join(root, ".opencode", "rules")
	}
	if entries, err := os.ReadDir(rulesDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && filepath.Ext(entry.Name()) == ".md" {
				path := filepath.Join(rulesDir, entry.Name())
				if content, err := os.ReadFile(path); err == nil {
					context += "\n--- " + entry.Name() + " ---\n" + string(content) + "\n"
				}
			}
		}
	}

	if pluginInstr := plugins.LoadPluginInstructions(enabled); pluginInstr != "" {
		context += pluginInstr
	}
	// Claude Code-format plugins carry their standing instructions in a
	// SessionStart hook instead; the output is cached per process so the
	// prefix stays stable across turns.
	if hookCtx := plugins.SessionStartContext(enabled, root); hookCtx != "" {
		context += hookCtx
	}
	// Skill catalog: when discovery is on, the volatile tail injector owns
	// the catalog surface (name index + attached-skill descriptions, with
	// fail-open re-emit of the full catalog). This guard is keyed on the
	// CONFIG FLAG (not the live disco state) so the cached prefix is stable
	// across turns regardless of whether the embedder has resolved yet.
	if !discoveryOn {
		if skillCatalog := skill.BuildCatalogForModel(root, activeModel); skillCatalog != "" {
			context += skillCatalog
		}
	}
	// Model-specific directive digest: a per-model Kaizen tuning skill's hard
	// rules, force-injected as authoritative instructions. UNCONDITIONAL (not
	// gated on discoveryOn) — advertising the skill in the catalog/name-index is
	// not enough because an overconfident model may never load the body. Keyed on
	// (activeModel, root), stable per session; "" for any model without an
	// admitted digest-carrying tuning skill, so non-matching prefixes are
	// unchanged. See docs/okf/_schema/stack-detection.md (delivery exception).
	if digest := skill.KaizenDigestBlock(root, activeModel); digest != "" {
		context += digest
	}
	if refCatalog := BuildReferenceCatalog(enabled); refCatalog != "" {
		context += refCatalog
	}
	if memoryEnabled {
		// PromptFragment returns "" on a ResolvePaths failure without reporting
		// it. Resolve here first so the failure is logged; the fragment is still
		// omitted, and the load itself continues.
		if _, err := memory.ResolvePaths(root); err != nil {
			slog.Error("load context: memory fragment omitted, resolve memory paths failed", "root", root, "err", err)
		} else if mem := memory.PromptFragment(root); mem != "" {
			context += mem
		}
	}

	return context
}

// BuildReferenceCatalog returns a compact prompt fragment describing the
// currently available slash commands and agents, plus the rule that mentions
// should trigger loading the corresponding prompt/skill before answering.
//
// Skills are already covered by skill.BuildCatalog(); this fragment focuses on
// the remaining reference types so the system prompt stays concise while still
// giving the model a clear loading rule.
func BuildReferenceCatalog(enabled map[string]bool) string {
	var b strings.Builder
	b.WriteString("\n--- Reference Guidance ---\n")
	b.WriteString("When a slash command, skill, or agent is mentioned by name, load the matching command prompt, SKILL.md, or agent system prompt before responding.\n")

	cmds := commands.LoadCommands(enabled)
	if len(cmds) > 0 {
		sort.Slice(cmds, func(i, j int) bool {
			return strings.ToLower(cmds[i].Name) < strings.ToLower(cmds[j].Name)
		})
		b.WriteString("\nSlash Command Catalog\n")
		b.WriteString(strings.Repeat("-", 23))
		b.WriteString("\n")
		for _, cmd := range cmds {
			b.WriteString("- /")
			b.WriteString(cmd.Name)
			if cmd.Description != "" {
				b.WriteString(": ")
				b.WriteString(cmd.Description)
			}
			b.WriteString("\n")
		}
	}

	agents := PrimaryAgentSpecs()
	if len(agents) > 0 {
		sort.Slice(agents, func(i, j int) bool {
			return strings.ToLower(agents[i].Name) < strings.ToLower(agents[j].Name)
		})
		b.WriteString("\nAgent Catalog\n")
		b.WriteString(strings.Repeat("-", 13))
		b.WriteString("\n")
		for _, spec := range agents {
			b.WriteString("- ")
			b.WriteString(spec.Name)
			if spec.Description != "" {
				b.WriteString(": ")
				b.WriteString(spec.Description)
			}
			b.WriteString("\n")
		}
	}

	return b.String()
}

// globalOcodeDir returns the path to the global ocode configuration directory
// (~/.config/opencode/ on Unix, %APPDATA%/opencode/ on Windows).
func globalOcodeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(os.Getenv("APPDATA"), "opencode")
	}
	return filepath.Join(home, ".config", "opencode")
}

// LoadModelContext loads model-specific OCODE.md files from the project root,
// .opencode/ directory, and global config directory (~/.config/opencode/).
// Files must match the pattern {MODEL_NAME}.OCODE.md (case-insensitive).
// When the active model matches the stem, the file content is included.
// Uses the same git-aware HEAD-vs-working-tree logic as readContextFile.
//
// Stem matching rules:
//   - Exact: stem (lowercased) equals the model id (lowercased). This is the
//     original behavior.
//   - Wildcard: a stem that ends in a single trailing '*' matches any model
//     whose id starts with the stem's prefix. A bare '*' stem is rejected to
//     prevent an accidental "matches everything" file. Only a trailing '*' is
//     treated as a wildcard; '*' anywhere else in the stem is literal.
//
// Precedence: project root > .opencode/ > global config for the same model.
// Within a single directory, an exact match beats a wildcard match for the
// same model — so a specific {model}.OCODE.md overrides a wildcard catch-all
// in the same dir.
// ModelContextResult is the loaded model-specific context plus where it came
// from, so the UI can surface an indicator (disk file path vs embedded
// fallback). Kind is "file" (Path is the absolute file path), "embedded"
// (Path is the embedded filename), or "" when no context was found.
type ModelContextResult struct {
	Content string
	Kind    string
	Path    string
}

// loadModelContextWithSource implements model-context resolution anchored at a
// project root instead of the process cwd (the desktop shell boots with cwd "/"
// while the anchored workDir is the real project; the TUI chdirs to workDir so
// "" → "." keeps those call sites byte-identical). Search dirs are root,
// root/.opencode, then the global config dir, with the same per-directory
// exact-beats-wildcard and cross-directory first-match-wins precedence as the
// original cwd-based loader.
func loadModelContextWithSource(root, modelName string) ModelContextResult {
	res := ModelContextResult{}
	bareLower := normalizeContextModelName(modelName)
	if bareLower == "" {
		return res
	}
	matched, ok := matchContextFile(bareLower, scanModelContextDirs(root))
	if !ok {
		// No disk-based file found — fall back to the embedded model config
		// (e.g. deepseek-v4-flash.OCODE.md bundled via //go:embed in main.go).
		// Use the bare (provider-stripped, variant-stripped) id for the
		// embedded lookup so "opencode/muse-spark-1.2:free" still finds the
		// embedded "muse-spark-1.2.OCODE.md" baked into the binary.
		if bundled := loadBundledModelContext(bareLower); bundled != "" {
			res.Content = bundled
			res.Kind = "embedded"
			res.Path = bareLower + ".OCODE.md"
		}
		return res
	}
	// A disk-based file matched. Report its (absolute) path even if it is
	// briefly unreadable, and do NOT fall back to the embedded config — the
	// on-disk file is the authoritative source for this model.
	res.Kind = "file"
	if abs, err := filepath.Abs(matched); err == nil {
		res.Path = abs
	} else {
		res.Path = matched
	}
	if content, ok := readContextFileAt(root, matched); ok {
		// Match the framing the original LoadModelContext produced so callers
		// that only read .Content see identical output.
		res.Content = "\n--- " + filepath.Base(matched) + " ---\n" + content + "\n"
	}
	return res
}

// normalizeContextModelName lowercases and normalizes a model id for
// *.OCODE.md stem matching: strips the OpenRouter variant suffix (`:`), the
// opencode-zen "-free" tier suffix, and the provider prefix, so a file named
// "muse-spark-1.2.OCODE.md" matches bare, provider-qualified, and
// variant-qualified ids alike. Returns "" for an empty/whitespace name.
func normalizeContextModelName(modelName string) string {
	modelLower := strings.ToLower(strings.TrimSpace(modelName))
	if modelLower == "" {
		return ""
	}
	normalized := modelLower
	if idx := strings.IndexByte(normalized, ':'); idx >= 0 {
		normalized = normalized[:idx]
	}
	if base := strings.TrimSuffix(normalized, "-free"); base != normalized {
		normalized = base
	}
	if idx := strings.LastIndex(normalized, "/"); idx >= 0 {
		return normalized[idx+1:]
	}
	return normalized
}

// modelContextFile is one *.OCODE.md candidate found while scanning a search
// directory. stem is the lowercased filename stem; for a prefix wildcard the
// trailing '*' is stripped and wild is set, while a bare '*' stays literal
// (stem "*", wild false) so it can never match a model.
type modelContextFile struct {
	path string
	stem string
	wild bool
}

// scanModelContextDirs reads each search directory (root, root/.opencode, then
// the global config dir) EXACTLY ONCE and returns its *.OCODE.md candidates.
// Callers match any number of model ids against the result in memory, which is
// what makes the web model picker's per-model badge annotation O(dirs) instead
// of O(models×dirs) directory scans.
func scanModelContextDirs(root string) [][]modelContextFile {
	if root == "" {
		root = "."
	}
	searchDirs := []string{root, filepath.Join(root, ".opencode")}
	if gd := globalOcodeDir(); gd != "" {
		searchDirs = append(searchDirs, gd)
	}
	scanned := make([][]modelContextFile, 0, len(searchDirs))
	for _, dir := range searchDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			scanned = append(scanned, nil)
			continue
		}
		files := make([]modelContextFile, 0, len(entries))
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			upper := strings.ToUpper(name)
			if !strings.HasSuffix(upper, ".OCODE.MD") {
				continue
			}
			// The suffix is case-insensitive but we need the actual length.
			// Last 9 chars are ".OCODE.md" (or equivalent).
			stem := strings.ToLower(name[:len(name)-len(".OCODE.md")])
			file := modelContextFile{path: filepath.Join(dir, name), stem: stem}
			if strings.HasSuffix(stem, "*") {
				prefix := strings.TrimSuffix(stem, "*")
				// Require at least one literal char before the '*' so a bare
				// '*.OCODE.md' cannot accidentally match every model and shadow
				// all real files (project-root-wins would otherwise make it
				// silently override everything).
				if prefix != "" {
					file.stem = prefix
					file.wild = true
				}
			}
			files = append(files, file)
		}
		scanned = append(scanned, files)
	}
	return scanned
}

// matchContextFile resolves bareLower against a scanModelContextDirs result.
// Per directory, an exact match beats a wildcard match; across directories the
// first directory to claim a match wins (project root > .opencode/ > global).
func matchContextFile(bareLower string, scanned [][]modelContextFile) (string, bool) {
	for _, files := range scanned {
		var exactPath, wildcardPath string
		for _, f := range files {
			if f.wild {
				if wildcardPath == "" && strings.HasPrefix(bareLower, f.stem) {
					wildcardPath = f.path
				}
				continue
			}
			if exactPath == "" && f.stem == bareLower {
				exactPath = f.path
			}
		}
		if exactPath != "" {
			return exactPath, true
		}
		if wildcardPath != "" {
			return wildcardPath, true
		}
	}
	return "", false
}

// ModelContextKindsAt resolves the model-context source kind for many model ids
// at once ("file", "embedded", or "" omitted when none). It scans each search
// directory exactly once, so it is safe to call with a full provider-model list
// (thousands of ids) on a request path. root "" falls back to ".".
func ModelContextKindsAt(root string, modelNames []string) map[string]string {
	out := make(map[string]string, len(modelNames))
	if len(modelNames) == 0 {
		return out
	}
	scanned := scanModelContextDirs(root)
	for _, name := range modelNames {
		if name == "" {
			continue
		}
		if _, done := out[name]; done {
			continue
		}
		bareLower := normalizeContextModelName(name)
		if bareLower == "" {
			continue
		}
		if _, ok := matchContextFile(bareLower, scanned); ok {
			out[name] = "file"
			continue
		}
		if loadBundledModelContext(bareLower) != "" {
			out[name] = "embedded"
		}
	}
	return out
}

// LoadModelContextWithSourceAt is like LoadModelContextWithSource but anchors
// the project search at root (project root and root/.opencode) instead of the
// process cwd. The server/desktop use this because their anchored workDir is
// the real project while the process cwd can be "/" or anywhere else. root ""
// falls back to "." (the original behavior).
func LoadModelContextWithSourceAt(root, modelName string) ModelContextResult {
	return loadModelContextWithSource(root, modelName)
}

// LoadModelContextWithSource is like LoadModelContext but also reports the
// source of the loaded context (disk path or embedded fallback). Anchored at
// the process cwd; see LoadModelContextWithSourceAt for a root-anchored search.
func LoadModelContextWithSource(modelName string) ModelContextResult {
	return loadModelContextWithSource("", modelName)
}

// LoadModelContext loads model-specific OCODE.md files from the project root,
// .opencode/ directory, and global config directory (~/.config/opencode/).
// Files must match the pattern {MODEL_NAME}.OCODE.md (case-insensitive).
// When the active model matches the stem, the file content is included.
// Uses the same git-aware HEAD-vs-working-tree logic as readContextFile.
//
// It returns only the concatenated context content; for the source of the
// loaded context (disk path vs embedded fallback) use LoadModelContextWithSource.
func LoadModelContext(modelName string) string {
	return LoadModelContextWithSource(modelName).Content
}
