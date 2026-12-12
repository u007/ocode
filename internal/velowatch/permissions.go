package velowatch

import (
	"path/filepath"
	"strings"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/redact"
)

// readOnlySubcommands is the closed set of velo verbs that only inspect the
// snapshot store. Everything else — watch, once, init, restore, tag, gc,
// prune, migrate, push, pull, gitignore, or an unknown verb — still asks.
var readOnlySubcommands = map[string]bool{
	"status": true,
	"list":   true,
	"log":    true,
	"show":   true,
	"diff":   true,
	"cat":    true,
	"hash":   true,
	"verify": true,
}

// veloBoolFlags are the read-only flags that take no value. Any other flag,
// including velo's mutating --root/--dest/--config/--key/--rclone, is refused.
var veloBoolFlags = map[string]bool{
	"--short":       true,
	"--oneline":     true,
	"--name-status": true,
}

// veloValueFlags are the read-only flags that take one value. --file's value is
// a path and is checked against the project root like a positional.
var veloValueFlags = map[string]bool{
	"--since": true,
	"--limit": true,
	"--skip":  true,
	"--range": true,
	"--hash":  true,
	"--file":  true,
}

// ReadOnlyAllowed reports whether command is a read-only velo inspection on the
// project at root that may skip the permission ask. Every condition must hold:
//
//   - the project's velo entry is enabled and ResolveBinaryPath succeeds;
//   - argv[0] resolves to the resolved velo binary exactly;
//   - isWritable(realBinary) is false, so a binary the agent could have
//     installed (project, temp, extra allowed roots, sandbox writable roots) is
//     never trusted;
//   - the command is a single simple command with no shell metacharacters;
//   - the verb is in readOnlySubcommands and every flag is in the read-only
//     allowlist;
//   - every positional, --file value and the path half of a snap:path ref
//     resolves inside the project root;
//   - none of those paths names sensitive material (veloSensitivePath). A
//     sensitive path falls to the normal ask: velo's store keeps copies of
//     .env, .env.* and deleted files, so `cat <snap>:.env` must not skip the
//     prompt.
//
// A nil isWritable is treated as "writable" (refuse): a caller that cannot say
// where writes are allowed must not get the auto-allow.
func ReadOnlyAllowed(root, command string, isWritable func(realPath string) bool) bool {
	root = strings.TrimSpace(root)
	command = strings.TrimSpace(command)
	if root == "" || command == "" || isWritable == nil {
		return false
	}
	if !isSimpleVeloCommand(command) {
		return false
	}
	// Cheap structural checks first: a bash decision in an enabled project must
	// not spawn `velo version` for every unrelated command. Only a command that
	// already looks like an absolute-path read-only velo invocation pays for
	// binary resolution.
	fields := strings.Fields(command)
	if len(fields) < 2 {
		return false
	}
	if !filepath.IsAbs(fields[0]) {
		return false
	}
	if !readOnlySubcommands[fields[1]] {
		return false
	}
	entry := config.VeloProjectFor(root)
	if !entry.Enabled {
		return false
	}
	realBinary, err := ResolveBinaryPath(root, entry)
	if err != nil || realBinary == "" {
		return false
	}
	if isWritable(realBinary) {
		return false
	}
	argv0, err := filepath.EvalSymlinks(fields[0])
	if err != nil || argv0 != realBinary {
		return false
	}
	rootReal := config.CanonicalVeloRoot(root)
	for i := 2; i < len(fields); i++ {
		tok := fields[i]
		if !strings.HasPrefix(tok, "-") {
			if veloSensitivePath(tok) || !veloPathInsideRoot(rootReal, tok) {
				return false
			}
			continue
		}
		name, value, hasValue := splitVeloFlag(tok)
		if veloBoolFlags[name] {
			if hasValue {
				return false
			}
			continue
		}
		if !veloValueFlags[name] {
			return false
		}
		if !hasValue {
			i++
			if i >= len(fields) {
				return false
			}
			value = fields[i]
		}
		// A value-taking flag must never swallow the NEXT FLAG as its value.
		// Without this, `verify --file --dest=../../x` reads --dest=... as
		// --file's value, so the mutating flag is never parsed and the path
		// check below sees only a lexically-inside string.
		if strings.HasPrefix(value, "-") {
			return false
		}
		if name == "--file" && (veloSensitivePath(value) || !veloPathInsideRoot(rootReal, value)) {
			return false
		}
	}
	return true
}

// isSimpleVeloCommand accepts only tokens built from a conservative character
// set. The shell rewrites or expands more than it prints: quotes, '$', '~',
// backslash escapes, brace/glob expansion ('{..,x}', '*', '?') and command
// separators (';', '&&', '|', newline) can turn a literal token into a path the
// tokenizer never saw (e.g. "snap:\.\./secret" becomes "../secret"). Rejecting
// every rune outside the set (and every whitespace but a single space) makes
// "the token we checked" the token velo actually receives; anything else asks.
func isSimpleVeloCommand(command string) bool {
	for _, r := range command {
		if r == ' ' {
			continue
		}
		if !veloCommandRune(r) {
			return false
		}
	}
	return true
}

// veloCommandRune is the allowlist for a read-only velo invocation: letters,
// digits, and the punctuation that appears in a path, a flag or a snap ref.
func veloCommandRune(r rune) bool {
	if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
		return true
	}
	switch r {
	case '.', '_', '/', ':', '@', '=', '+', ',', '-':
		return true
	}
	return false
}

// splitVeloFlag splits --name=value into its parts. A flag without '=' has no
// value from the token itself.
func splitVeloFlag(tok string) (name, value string, hasValue bool) {
	if i := strings.IndexByte(tok, '='); i >= 0 {
		return tok[:i], tok[i+1:], true
	}
	return tok, "", false
}

// veloPathInsideRoot reports whether p resolves inside root. A snap:path ref is
// reduced to its path half; a Windows drive path (C:\...) is not a ref. The
// path is symlink-resolved when it exists, else cleaned lexically, so a ".."
// escape and a symlink escape are both refused.
func veloPathInsideRoot(root, p string) bool {
	p = strings.TrimSpace(p)
	if p == "" {
		return true
	}
	if i := strings.IndexByte(p, ':'); i >= 0 && !isWindowsDrivePath(p) {
		if rest := p[i+1:]; rest != "" {
			p = rest
		}
	}
	full := p
	if !filepath.IsAbs(full) {
		full = filepath.Join(root, full)
	}
	resolved := filepath.Clean(full)
	if r, err := filepath.EvalSymlinks(full); err == nil {
		resolved = r
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// veloSensitivePath reports whether tok, a positional or --file value, names
// sensitive material. It reuses redact.IsSensitiveFile, the same predicate the
// read-tool masking path uses; a second list here would drift from it. The
// check covers the whole token and the text after every ':', so the path half
// of a snap:path ref is caught whatever the snapshot part is, and a bare path
// with no colon is checked as itself.
func veloSensitivePath(tok string) bool {
	if redact.IsSensitiveFile(tok) {
		return true
	}
	for i := 0; i < len(tok); i++ {
		if tok[i] == ':' && redact.IsSensitiveFile(tok[i+1:]) {
			return true
		}
	}
	return false
}

// isWindowsDrivePath reports whether p starts with a drive letter and colon, so
// the colon-splitting of a snap:path ref leaves it alone.
func isWindowsDrivePath(p string) bool {
	if len(p) < 2 || p[1] != ':' {
		return false
	}
	c := p[0]
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}
