package tool

import (
	"context"
	"os"
)

// workDirKey carries the agent's resolved working directory (the session's
// project root) through the tool-execution context so path-confining helpers
// (confinedPath) resolve relative paths and check containment against the
// project root rather than the process working directory.
//
// The process cwd is whatever directory ocode was launched from and is
// frequently NOT the project root: ocode may be launched from a parent
// directory, from a multi-project/desktop session, or the TUI may have been
// started elsewhere and then pointed at a project via /cd. Using the process
// cwd as the confinement root wrongly rejects writes to absolute paths that
// live inside the project but outside the process cwd. That made file edits
// performed with a full path silently fail, so they never reached the
// changes tab. See confinedPath for the consumer.
type workDirKey struct{}

// WithWorkDir returns a context carrying wd as the project root for path
// confinement. An empty wd is meaningful and intentional: confinedPath then
// falls back to os.Getwd(), preserving the behavior used by non-agent callers
// (ocodeconfig, standalone helper invocations, and most unit tests).
func WithWorkDir(ctx context.Context, wd string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, workDirKey{}, wd)
}

// execDirFromContext returns the active cwd (subfolder) when set, else the
// project root. Use for relative-path resolution and search roots.
func execDirFromContext(ctx context.Context) string {
	if v := activeCwdFromContext(ctx); v != "" {
		return v
	}
	return workDirFromContext(ctx)
}

// workDirFromContext returns the project root stored by WithWorkDir, or "".
func workDirFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	wd, _ := ctx.Value(workDirKey{}).(string)
	return wd
}

// extraAllowedRootsKey carries one agent's per-project extra allowed roots
// through the tool-execution context. A multi-project server runs agents for
// several projects in one process, so the roots cannot live in one global
// allowlist.
type extraAllowedRootsKey struct{}

// WithExtraAllowedRoots returns a context carrying the agent's extra allowed
// roots. A non-nil present list (even empty) replaces the global persistent
// list for this call; temporary leases still apply.
func WithExtraAllowedRoots(ctx context.Context, roots []string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, extraAllowedRootsKey{}, append([]string(nil), roots...))
}

func extraAllowedRootsFromContext(ctx context.Context) ([]string, bool) {
	if ctx == nil {
		return nil, false
	}
	roots, ok := ctx.Value(extraAllowedRootsKey{}).([]string)
	return roots, ok
}

// execDirOrCwd returns the directory relative output paths land in: the active
// cwd when set, else the project root, else os.Getwd(). Containment still uses
// the project root (confinedPath).
func execDirOrCwd(ctx context.Context) (string, error) {
	if d := execDirFromContext(ctx); d != "" {
		return d, nil
	}
	return os.Getwd()
}

// activeWorkDirKey carries the agent's mutable active cwd (a subfolder of the
// project root) through the tool-execution context. Relative paths resolve
// against it, and bash starts there, but path confinement (confinedPath) still
// checks against the project root carried by workDirKey, so writes outside
// the subfolder but inside the project remain allowed.
type activeWorkDirKey struct{}

// WithActiveCwd returns a context carrying acd as the active cwd for relative
// path resolution and bash. An empty value means "use the project root".
func WithActiveCwd(ctx context.Context, acd string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, activeWorkDirKey{}, acd)
}

// activeCwdFromContext returns the active cwd stored by WithActiveCwd, or "".
func activeCwdFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(activeWorkDirKey{}).(string)
	return v
}
