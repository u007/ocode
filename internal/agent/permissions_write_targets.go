package agent

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/u007/ocode/internal/paths"
)

// shortTargetRE matches a short option cluster that carries -t. The letters
// before the t must not be S, m, o or g: those take their own value, so a t
// after them is part of that value (-mt is -m with the value "t"). Group 1 is
// the text after the t: a directory attached to the option, or empty when the
// next argument is the directory (-t, -rt, -Dt, -rt/DIR, -rtfoo).
var shortTargetRE = regexp.MustCompile(`^-[^-Smogt]*t(.*)$`)

// shortNoTargetRE matches a short option cluster that carries -T (no target
// directory: the last operand is the destination). As for shortTargetRE, the
// letters before the T must not be S, m, o or g, which take their own value.
var shortNoTargetRE = regexp.MustCompile(`^-[^-Smog]*T`)

// noTargetOption reports whether a is -T or --no-target-directory, including an
// abbreviation of the long name of at least "--no-t".
func noTargetOption(a string) bool {
	if strings.HasPrefix(a, "--") {
		name, _, _ := strings.Cut(a, "=")
		return len(name) >= len("--no-t") && strings.HasPrefix("--no-target-directory", name)
	}
	return shortNoTargetRE.MatchString(a)
}

// operandsOf returns a command's operands: its non-option words in order. A word
// after "--" is an operand even when it starts with a dash.
func operandsOf(args []string) []string {
	var out []string
	for i, a := range args {
		if a == "--" {
			return append(out, args[i+1:]...)
		}
		if isOperandArg(a) {
			out = append(out, a)
		}
	}
	return out
}

// targetOption reports whether a is a copy-like command's target-directory
// option, as GNU getopt reads it. A long option may be abbreviated to any prefix
// of --target-directory of at least 3 characters (--target, --target-dir), with
// its value after "=" or in the next argument. A short option is matched by
// shortTargetRE. value is the attached directory, and attached is true when the
// value is in the same argument; otherwise the directory is the next argument.
func targetOption(a string) (value string, attached, ok bool) {
	if strings.HasPrefix(a, "--") {
		name, val, hasEq := strings.Cut(a, "=")
		if len(name) >= 3 && strings.HasPrefix("--target-directory", name) {
			return val, hasEq && val != "", true
		}
		return "", false, false
	}
	if m := shortTargetRE.FindStringSubmatch(a); m != nil {
		return m[1], m[1] != "", true
	}
	return "", false, false
}

// writesPermissionFile reports whether a parsed bash line writes to a
// permission-defining file. It is the directory-aware companion of the
// positional checks in escalationWriteTarget and only ever adds asks:
//
//   - cd and pushd targets are collected in order. Every write target is then
//     resolved against ALL collected directories. That is flow-insensitive on
//     purpose: a write checked against a directory a later cd enters still asks,
//     so the check over-asks rather than under-asks.
//   - Redirections of every command are write targets.
//   - cp, install, ln and mv take the destination from -t / --target-directory
//     when given, with every operand a source. Otherwise the destination is the
//     last operand. rsync has no -t target (its -t is --times), so its destination
//     is always the last operand. The destination and <destination>/<source base
//     name> for each source are checked. Sources alone never ask, so reading or
//     backing up a permission file stays allowed. mv also checks its operands
//     directly, since moving a permission file away changes it.
//   - tee, touch, vim, vi, nano and ed check every non-flag operand. sed does so
//     only when it edits in place.
//
// effectiveCommandWords peels env, sudo and similar wrappers and reparses bash -c
// bodies, so those forms are covered.
func writesPermissionFile(parsed []parsedShellCommand, workDir string) bool {
	var fragments [][]string
	var redirections []string
	for _, cmd := range parsed {
		redirections = append(redirections, cmd.redirections...)
		fragments = append(fragments, effectiveCommandWords(cmd.cmdWords)...)
	}

	dirs := []string{workDir}
	for _, words := range fragments {
		if len(words) == 0 || (words[0] != "cd" && words[0] != "pushd") {
			continue
		}
		if target, ok := changeDirTarget(words[1:]); ok {
			dirs = append(dirs, writeTargetPath(target, dirs[len(dirs)-1]))
		}
	}

	// hits reports whether arg names a permission file under any collected dir.
	hits := func(arg string) bool {
		for _, dir := range dirs {
			if isPermissionConfigTarget(writeTargetPath(arg, dir)) {
				return true
			}
		}
		return false
	}
	// intoDir reports whether copying src into dst writes a permission file, or
	// lands a folder that is the config folder, a parent of it, or .ocode/.claude.
	intoDir := func(dst, src string) bool {
		for _, dir := range dirs {
			joined := filepath.Join(writeTargetPath(dst, dir), filepath.Base(src))
			if isPermissionConfigTarget(joined) || isProtectedFolder(joined) {
				return true
			}
		}
		return false
	}
	// contentsIntoProtected reports whether copying src into dst drops a folder's
	// contents, or a glob's matches, into a protected folder (rule b).
	contentsIntoProtected := func(dst, src string) bool {
		trailing := strings.HasSuffix(src, "/") || strings.HasSuffix(src, "/.") || filepath.Base(src) == "."
		glob := strings.ContainsAny(src, "*?[")
		if !trailing && !glob {
			return false
		}
		for _, dir := range dirs {
			d := filepath.Clean(writeTargetPath(dst, dir))
			if !isProtectedFolder(d) {
				continue
			}
			// A trailing copy always asks. A glob asks when it lands directly in a
			// protected folder, or when it can match the next element on the path
			// from d toward the config folder.
			if trailing || isProtectedLeaf(d) || globMayReachProtected(d, filepath.Base(src)) {
				return true
			}
		}
		return false
	}
	// protectedDestination reports whether dst, under any candidate dir, is the
	// config folder, a parent of it, or a .ocode / .claude folder (the -T form).
	protectedDestination := func(dst string) bool {
		for _, dir := range dirs {
			if isProtectedFolder(writeTargetPath(dst, dir)) {
				return true
			}
		}
		return false
	}
	// configOrParent reports whether arg names the config folder or a parent of it
	// (rule c: moving either away).
	configOrParent := func(arg string) bool {
		for _, dir := range dirs {
			if isConfigOrParent(writeTargetPath(arg, dir)) {
				return true
			}
		}
		return false
	}

	// copyWrites reports whether copying sources into dst writes a permission file.
	copyWrites := func(dst string, sources []string) bool {
		if hits(dst) {
			return true
		}
		for _, src := range sources {
			if intoDir(dst, src) || contentsIntoProtected(dst, src) {
				return true
			}
		}
		return false
	}

	for _, r := range redirections {
		if !isAllowedDevicePath(r) && hits(r) {
			return true
		}
	}

	for _, words := range fragments {
		if len(words) == 0 {
			continue
		}
		args := words[1:]
		switch words[0] {
		case "cp", "install", "ln", "rsync", "mv":
			// rsync's -t is --times, not a target directory.
			targetDir, hasTarget, noTarget, operands := copyOperands(args, words[0] != "rsync")
			if noTarget && len(operands) > 0 && protectedDestination(operands[len(operands)-1]) {
				return true
			}
			if hasTarget {
				if copyWrites(targetDir, operands) {
					return true
				}
			} else if words[0] == "ln" && len(operands) == 1 {
				// A single-operand ln links into the current directory, named after
				// the source's base name.
				if copyWrites(".", operands) {
					return true
				}
			} else if len(operands) > 0 {
				if copyWrites(operands[len(operands)-1], operands[:len(operands)-1]) {
					return true
				}
			}
			if words[0] == "mv" {
				for _, op := range operands {
					if hits(op) {
						return true
					}
				}
				// Moving the config folder or a parent of it away (rule c). The
				// destination is not a source, so it is left out.
				sources := operands
				if !hasTarget && len(operands) > 0 {
					sources = operands[:len(operands)-1]
				}
				for _, src := range sources {
					if configOrParent(src) {
						return true
					}
				}
			}
		case "tee", "touch", "vim", "vi", "nano", "ed":
			for _, a := range operandsOf(args) {
				if hits(a) {
					return true
				}
			}
		case "sed":
			if !sedEditsInPlace(args) {
				continue
			}
			for _, a := range operandsOf(args) {
				if hits(a) {
					return true
				}
			}
		}
	}
	return false
}

// changeDirTarget returns the directory a cd or pushd argument names. With no
// operand that is $HOME. `-` names the previous directory, which is already one
// of the collected directories, so it is skipped. Options are skipped too.
func changeDirTarget(args []string) (string, bool) {
	for _, a := range args {
		if a == "-" {
			return "", false
		}
		if a == "--" || strings.HasPrefix(a, "-") {
			continue
		}
		return a, true
	}
	return "~", true
}

// copyOperands splits the operands of a copy-like command. When honorTarget is
// set, targetDir is the -t / --target-directory value (attached forms included)
// and hasTarget reports it. operands are the non-flag arguments in order, with
// that value removed.
func copyOperands(args []string, honorTarget bool) (targetDir string, hasTarget, noTarget bool, operands []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			// Everything after -- is an operand, even a word that starts with a dash.
			return targetDir, hasTarget, noTarget, append(operands, args[i+1:]...)
		}
		if honorTarget && noTargetOption(a) {
			noTarget = true
			continue
		}
		if honorTarget {
			if value, attached, ok := targetOption(a); ok {
				if attached {
					targetDir, hasTarget = value, true
				} else if i+1 < len(args) {
					targetDir, hasTarget = args[i+1], true
					i++
				}
				continue
			}
		}
		if isOperandArg(a) {
			operands = append(operands, a)
		}
	}
	return targetDir, hasTarget, noTarget, operands
}

// sedEditsInPlace reports whether a sed argument list edits files in place:
// -i, -i<suffix>, a short cluster containing i, or --in-place[=<suffix>].
func sedEditsInPlace(args []string) bool {
	for _, a := range args {
		if strings.HasPrefix(a, "--in-place") {
			return true
		}
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "i") {
			return true
		}
	}
	return false
}

// isOperandArg reports whether a word is a positional operand rather than an
// option. A lone "-" is an operand (stdin/stdout).
func isOperandArg(a string) bool {
	return a == "-" || !strings.HasPrefix(a, "-")
}

// writeTargetPath resolves a path operand against base. resolvePath expands only
// a leading ~/, so the $HOME and ${HOME} spellings are rewritten to ~ first.
func writeTargetPath(arg, base string) string {
	for _, prefix := range []string{"${HOME}", "$HOME"} {
		if arg == prefix || strings.HasPrefix(arg, prefix+"/") {
			return resolvePath("~"+arg[len(prefix):], base)
		}
	}
	return resolvePath(arg, base)
}

// protectedRoots returns the folders whose contents define permissions: the
// global config folder and the folder holding the desktop port file.
func protectedRoots() []string {
	var roots []string
	if cfg, err := paths.GlobalConfigDir(); err == nil && cfg != "" {
		roots = append(roots, filepath.Clean(cfg))
	}
	if port, err := paths.DesktopPortPath(); err == nil && port != "" {
		roots = append(roots, filepath.Dir(filepath.Clean(port)))
	}
	return roots
}

// isProtectedFolderName reports whether a folder name is one ocode keeps
// permission state in.
func isProtectedFolderName(base string) bool {
	return base == ".ocode" || base == ".claude"
}

// isConfigOrParent reports whether p is a protected root or a parent of one.
func isConfigOrParent(p string) bool {
	p = filepath.Clean(p)
	for _, root := range protectedRoots() {
		if pathWithin(p, root) {
			return true
		}
	}
	return false
}

// isProtectedLeaf reports whether d is a protected root itself, or a .ocode /
// .claude folder.
func isProtectedLeaf(d string) bool {
	d = filepath.Clean(d)
	if isProtectedFolderName(filepath.Base(d)) {
		return true
	}
	for _, root := range protectedRoots() {
		if d == root {
			return true
		}
	}
	return false
}

// isProtectedFolder reports whether p is a protected leaf or a parent of one.
func isProtectedFolder(p string) bool {
	return isProtectedLeaf(p) || isConfigOrParent(p)
}

// globMayReachProtected reports whether a glob with base pattern pattern, copied
// into d, can match the next path element from d toward a protected root below
// d. Only a strict parent of a root can be reached this way.
func globMayReachProtected(d, pattern string) bool {
	for _, root := range protectedRoots() {
		rel, err := filepath.Rel(d, root)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		next := strings.SplitN(rel, string(filepath.Separator), 2)[0]
		if globMatchName(pattern, next) {
			return true
		}
	}
	return false
}

// globMatchName reports whether a shell glob pattern can match name. As in the
// shell, a leading dot is matched only by a pattern that starts with a dot. An
// invalid pattern may match, so it asks.
func globMatchName(pattern, name string) bool {
	if strings.HasPrefix(name, ".") && !strings.HasPrefix(pattern, ".") {
		return false
	}
	ok, err := filepath.Match(pattern, name)
	return err != nil || ok
}

// pathWithin reports whether child is parent or lies under it. Unlike
// pathUnderRoot it also treats the filesystem root as a parent.
func pathWithin(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
