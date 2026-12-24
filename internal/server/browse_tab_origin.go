package server

import (
	"net/http"
	"net/url"
	"path/filepath"

	"github.com/u007/ocode/internal/projects"
)

// browseProxyBindHost is the host the browse listeners bind: the hostname of the
// SPA origin, so a page on that host is same-site with them. 127.0.0.1 when the
// origin does not parse.
func browseProxyBindHost(spaOrigin string) string {
	if u, err := url.Parse(spaOrigin); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return "127.0.0.1"
}

// mintBrowseGrant issues the one-time grant for stateKey, bound to the SPA page
// that asked for it.
func (s *Server) mintBrowseGrant(r *http.Request, stateKey string) string {
	return s.browse.MintGrant(stateKey, requestOrigin(r))
}

// browsePartitionForProject derives the shared-login pool key for a LOCAL
// project path the SPA named. The path is trusted only when it exactly
// matches an allowedProjectRoots() entry (after ~ expansion and Clean);
// anything else — a forged path, a remote record's path, an unknown
// project — returns "" and the grant keeps today's per-surface pool. The
// pool key is "local:<canonical root>": it never collides with a remote
// pool key, and the local server never pools a remote project's login.
func (s *Server) browsePartitionForProject(projectPath string) string {
	if projectPath == "" || s.handler == nil {
		return ""
	}
	expanded, err := projects.ExpandHome(projectPath)
	if err != nil {
		return ""
	}
	cleaned := filepath.Clean(expanded)
	for _, root := range s.handler.allowedProjectRoots() {
		if filepath.Clean(root) == cleaned {
			return "local:" + cleaned
		}
	}
	return ""
}

// mintBrowseGrantForProject is mintBrowseGrant with the project pool
// recorded when projectPath validates. A forged or unknown path silently
// degrades to the legacy per-surface grant — it NEVER pools, so a client
// cannot join another project's login by naming it.
func (s *Server) mintBrowseGrantForProject(r *http.Request, stateKey, projectPath string) string {
	if p := s.browsePartitionForProject(projectPath); p != "" {
		return s.browse.MintGrantPartition(stateKey, p, requestOrigin(r))
	}
	return s.mintBrowseGrant(r, stateKey)
}
