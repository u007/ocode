package agent

import (
	"strings"
)

// installedAppRoots are the folders a read-only ls may list without a prompt. They
// are NOT allowed roots: they are never added to allowed roots, the write scope
// (isWithinAllowedScope) or extra_allowed_paths. Writes here still ask.
var installedAppRoots = []string{"/Applications", "/System/Applications"}

// installedAppsListing reports whether command, as a whole, is one read-only ls of
// installed app folders (see installedAppsSegment). A compound command is never one.
func (pm *PermissionManager) installedAppsListing(command string) bool {
	if pm == nil || shellCompound(command) {
		return false
	}
	parsed, err := parseShellCommandLine(command)
	if err != nil || len(parsed) != 1 {
		return false
	}
	return pm.installedAppsSegment(parsed[0])
}

// installedAppsSegment reports whether one parsed command is exactly ls of installed
// app folders. It must have no env assignment, redirection, loop variable, paren or
// expansion assignment, and no substitution word. Its flags are plain short letters,
// and every path operand resolves (symlinks and .. included) under installedAppRoots.
// At least one path operand is required. The env assignments are read from the
// segment itself: Decide rebuilds the command string without them.
func (pm *PermissionManager) installedAppsSegment(seg parsedShellCommand) bool {
	if pm == nil || len(seg.envVars) != 0 || len(seg.redirections) != 0 || len(seg.stdinRedirections) != 0 ||
		len(seg.loopVars) != 0 || seg.parenFollows || seg.expansionAssigns {
		return false
	}
	if len(seg.cmdWords) < 2 || seg.cmdWords[0] != "ls" {
		return false
	}
	paths := 0
	for _, word := range seg.cmdWords[1:] {
		// A shell expansion in an operand (brace, parameter, glob, tilde, escape) is
		// resolved by the shell, not here, so the literal word cannot be checked.
		if strings.ContainsAny(word, "$`{}*?[]~\\") {
			return false
		}
		if isPlainShortFlags(word) {
			continue
		}
		paths++
		resolved, ok := resolveForScopeCheck(resolvePath(word, pm.relBase()))
		if !ok || !underInstalledAppRoot(resolved) {
			return false
		}
	}
	return paths > 0
}

// installedAppsListingAllowed applies the listing rule to one segment of a decision.
// The user's own switches still win: a prefix with auto-allow off or set to never
// is never allowed here. Explicit deny and ban rules are checked before this runs.
func (pm *PermissionManager) installedAppsListingAllowed(seg parsedShellCommand, prefix string) bool {
	if prefix != "ls" || pm == nil {
		return false
	}
	if !pm.bashAutoAllow.load()[prefix] || pm.bashPrefixModes.load()[prefix] == bashPrefixModeNever {
		return false
	}
	return pm.installedAppsSegment(seg)
}

// isPlainShortFlags reports whether word is one ls short-option group, such as -la.
func isPlainShortFlags(word string) bool {
	if len(word) < 2 || word[0] != '-' {
		return false
	}
	for i := 1; i < len(word); i++ {
		c := word[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return true
}

// underInstalledAppRoot reports whether the resolved path is one of the app roots or
// inside one. A sibling that only shares the prefix (/Applications2) is not inside.
func underInstalledAppRoot(resolved string) bool {
	for _, root := range installedAppRoots {
		if resolved == root || strings.HasPrefix(resolved, root+"/") {
			return true
		}
	}
	return false
}
