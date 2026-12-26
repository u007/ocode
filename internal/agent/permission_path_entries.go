package agent

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// pathUnparsedReason refuses a command the tokenizer rejects, since its PATH cannot be read.
const pathUnparsedReason = "the command cannot be parsed, so the PATH it sets cannot be checked"

// shellVarRE matches only exact $NAME and ${NAME}. A parameter operation such as
// ${HOME%/x} does not match, so its leftover $ refuses the entry.
var shellVarRE = regexp.MustCompile(`\$(\{[A-Za-z_][A-Za-z0-9_]*\}|[A-Za-z_][A-Za-z0-9_]*)`)

// pathIdentRE and homeIdentRE find PATH or HOME as a whole name inside a word.
var (
	pathIdentRE = regexp.MustCompile(`(^|[^A-Za-z0-9_])PATH([^A-Za-z0-9_]|$)`)
	homeIdentRE = regexp.MustCompile(`(^|[^A-Za-z0-9_])HOME([^A-Za-z0-9_]|$)`)
)

// pathEntryVetoReason is verifyAutoGrant's guard on the PATH entries a bash command sets.
func (a *Agent) pathEntryVetoReason(command string) string {
	home, _ := os.UserHomeDir()
	return pathEntryReason(command, a.effectiveWorkDir(), home, a.Permissions().AllowedRoots())
}

// pathEntryReason refuses a command that sets PATH (export, declare, a prefix, env
// or a standalone assignment) with an entry that is not a fixed directory outside
// the project and the temp dirs. A bare $PATH, $HOME, ~ and fixed absolute
// directories pass. The directories are parameters so tests can pin them.
func pathEntryReason(command, workDir, home string, roots []string) string {
	scan, err := scanEnvSettings(command, workDir, roots)
	if err != nil {
		// Only a command that names PATH can set it; an unparsed commit message does not.
		if strings.Contains(command, "PATH") {
			return pathUnparsedReason
		}
		return ""
	}
	for _, sub := range scan.substs {
		if r := pathEntryReason(sub, workDir, home, roots); r != "" {
			return r
		}
	}
	if scan.dynamic {
		return "eval or source can set PATH, which cannot be read"
	}
	for _, w := range scan.opaque {
		if pathIdentRE.MatchString(w) {
			return "PATH is written in a form that is not a plain assignment: " + w
		}
	}
	// HOME is unresolvable once the command sets it anywhere, in any form.
	homeKnown := home != "" && !setsHome(scan)
	for _, s := range scan.settings {
		if s.name != "PATH" || s.bare {
			continue
		}
		if s.subst {
			return "PATH is set from a command substitution, which cannot be checked"
		}
		for _, entry := range strings.Split(s.value, ":") {
			if r := pathEntryProblem(entry, workDir, home, homeKnown, roots, scan.cd); r != "" {
				return r
			}
		}
	}
	return ""
}

// setsHome reports whether the command sets HOME in any form, including a write
// builtin's argument.
func setsHome(scan envScan) bool {
	for _, s := range scan.settings {
		if s.name == "HOME" {
			return true
		}
	}
	for _, w := range scan.opaque {
		if homeIdentRE.MatchString(w) {
			return true
		}
	}
	return false
}

// pathEntryProblem returns why one PATH entry is refused, or "" when it is allowed.
func pathEntryProblem(entry, workDir, home string, homeKnown bool, roots []string, cd bool) string {
	if entry == "$PATH" || entry == "${PATH}" {
		return ""
	}
	if entry == "" {
		return "PATH has an empty entry, which means the current directory"
	}
	unresolved := "PATH entry " + entry + " cannot be resolved"
	if entry == "~" || strings.HasPrefix(entry, "~/") {
		if !homeKnown {
			return unresolved
		}
		entry = home + entry[1:]
	}
	problem := ""
	expanded := shellVarRE.ReplaceAllStringFunc(entry, func(m string) string {
		name := strings.Trim(m[1:], "{}")
		switch {
		case name == "HOME" && homeKnown:
			return home
		case name == "PWD" && !cd && workDir != "":
			return workDir
		}
		problem = "PATH entry " + entry + " uses $" + name + ", which cannot be resolved"
		return m
	})
	if problem != "" {
		return problem
	}
	if strings.ContainsAny(expanded, "$`") {
		return unresolved
	}
	if !filepath.IsAbs(expanded) {
		return "PATH entry " + entry + " is relative, so it depends on the working directory"
	}
	resolved, ok := resolveForScopeCheck(expanded)
	if !ok {
		return unresolved
	}
	if isTempDir(resolved) {
		return "PATH entry " + resolved + " is in a temp dir"
	}
	if workDir != "" && pathUnderRoot(resolved, workDir) {
		return "PATH entry " + resolved + " is in the project work dir"
	}
	for _, root := range roots {
		if root != "" && pathUnderRoot(resolved, root) {
			return "PATH entry " + resolved + " is in an extra writable root"
		}
	}
	return ""
}
