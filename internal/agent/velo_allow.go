package agent

import "github.com/u007/ocode/internal/velowatch"

// isVeloReadOnlyCommand reports whether a bash command is a read-only velo
// inspection the permission layer may auto-allow for this agent's project.
//
// The isWritable predicate uses the package's own scope model: a binary inside
// the project, the temp dirs, an extra allowed root, or any sandbox-writable
// root is treated as writable, so velowatch refuses to trust it. That is the
// boundary that stops "install a binary, then have it auto-run".
//
// While a chat folder (active cwd) differs from the project root this asks: the
// velo check resolves relative arguments from the project root, so a subfolder
// chat's `velo show snap sub/file` would be scoped against the wrong directory.
func isVeloReadOnlyCommand(pm *PermissionManager, command string) bool {
	if pm == nil || pm.workDir == "" || command == "" {
		return false
	}
	if cwd := pm.activeCwdValue(); cwd != "" && cwd != pm.workDir {
		return false
	}
	isWritable := func(p string) bool {
		return isWithinAllowedScope(pm, p) || isUnderTempDir(p) || isSandboxWritable(pm, p)
	}
	return velowatch.ReadOnlyAllowed(pm.workDir, command, isWritable)
}
