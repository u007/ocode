package server

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/u007/ocode/internal/commands"
	"github.com/u007/ocode/internal/github"
	"github.com/u007/ocode/internal/skill"
)

// HandleListSkills serves the slash-command / autocomplete skill list.
//
// The list is project-scoped when the caller identifies a project (?session_id=
// or ?path=, resolved exactly like the sidebar's /api/skills/manage), and then
// honours that project's full effective disabled set — a skill disabled for the
// project stops being offered in its slash menu. Without a project it is the
// shared, project-agnostic list: the GLOBAL disable layer only, listing only
// user-global and bundled skills. It must not borrow the server's default
// project or the process cwd (a desktop app boots with cwd "/"), or one
// project's local skills and disables would leak into every other project.
func (h *Handler) HandleListSkills(w http.ResponseWriter, r *http.Request) {
	root, err := h.scopedSkillRoot(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// root == "" means "no project layer": DisabledForRoot returns the global
	// lists only, the same scope SaveSkillEnabled writes for a blank root.
	disabled := skill.DisabledForRoot(root)

	statuses, err := skill.GetSkillStatus()
	if err != nil {
		// Fallback: raw discovery (the installer index was unreadable), filtered
		// by the same disabled set. Unscoped, it lists global skills only so the
		// cwd's project layer cannot leak into the shared list.
		var basic []skill.Skill
		if root != "" {
			basic = skill.LoadSkillsForRoot(root)
		} else {
			basic = skill.LoadGlobalSkills()
		}
		type entry struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		out := make([]entry, 0, len(basic))
		for _, s := range basic {
			if s.TunedFor != "" || disabled[s.Name] {
				continue
			}
			out = append(out, entry{Name: s.Name, Description: s.Description})
		}
		writeJSON(w, http.StatusOK, out)
		return
	}

	type entry struct {
		Name   string `json:"name"`
		Status string `json:"status"`
		Source string `json:"source,omitempty"`
	}
	out := make([]entry, 0, len(statuses))
	for _, s := range statuses {
		if disabled[s.Name] {
			continue
		}
		out = append(out, entry{Name: s.Name, Status: s.Status.String(), Source: s.Source})
	}
	// Enabled plugins' skills, named "<plugin>:<skill>" as Claude Code names them.
	for _, s := range skill.LoadPluginSkillsForRoot(root) {
		if disabled[s.Name] {
			continue
		}
		out = append(out, entry{Name: s.Name, Source: s.Source})
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) HandleListCommands(w http.ResponseWriter, r *http.Request) {
	cmds := commands.LoadCommands(nil)
	type entry struct {
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
	}
	out := make([]entry, len(cmds))
	for i, c := range cmds {
		out[i] = entry{Name: c.Name, Description: c.Description}
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) HandleGitHubPR(w http.ResponseWriter, r *http.Request, owner, repo string, prNumber int) {
	pr, err := github.GetPR(owner, repo, prNumber)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	diff, _ := github.GetPRDiff(owner, repo, prNumber)
	writeJSON(w, http.StatusOK, map[string]any{"pr": pr, "diff": diff})
}

func (h *Handler) HandleGitHubIssues(w http.ResponseWriter, r *http.Request, owner, repo string) {
	state := r.URL.Query().Get("state")
	if state == "" {
		state = "open"
	}
	issues, err := github.ListIssues(owner, repo, state)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, issues)
}

func (h *Handler) HandleInit(w http.ResponseWriter, r *http.Request) {
	// Resolve against h.workDir, not a raw os.Getwd(): a Finder/Dock-launched
	// desktop .app starts with process cwd "/", which would make this stat
	// "/AGENTS.md" and attempt to write there instead of into the actual
	// project directory (see resolveWithinWorkdir in handler_open.go for the
	// same fallback hazard). h.workDir is set explicitly by the desktop boot
	// path via SetWorkDir before serving.
	wd := h.workDir
	// A multi-project web/desktop client sends the tab's own project root so
	// /init seeds THAT repo rather than the server's default workdir. The root
	// must be one of the server's allowed projects (same trust boundary as
	// session resolution and /api/files/*).
	var body struct {
		Project string `json:"project"`
	}
	if err := readBodyJSON(r, &body); err == nil && body.Project != "" {
		// Same trust boundary as session resolution and /api/files/*: only a
		// root this server serves may be seeded.
		allowed := false
		for _, root := range h.allowedProjectRoots() {
			if root == body.Project {
				allowed = true
				break
			}
		}
		if !allowed {
			writeError(w, http.StatusForbidden, "project is not registered with this server")
			return
		}
		wd = body.Project
	}
	if wd == "" {
		var err error
		wd, err = os.Getwd()
		if err != nil {
			log.Printf("HandleInit: os.Getwd failed: %v", err)
		}
	}
	// A CLAUDE.md-only repo already has its briefing; a stub AGENTS.md beside
	// it would never be loaded (LoadContext prefers CLAUDE.md) and only
	// duplicates it.
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		existing := filepath.Join(wd, name)
		if _, err := os.Stat(existing); err == nil {
			writeJSON(w, http.StatusOK, map[string]string{"path": existing, "status": "already exists"})
			return
		}
	}
	agentsFile := filepath.Join(wd, "AGENTS.md")

	content := fmt.Sprintf("# Project\n\n> Auto-generated by ocode. Edit this file to describe your project.\n\n## Working Directory\n\n%s\n", wd)
	if err := os.WriteFile(agentsFile, []byte(content), 0644); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"path": agentsFile, "status": "created"})
}

// parseGitHubPRRoute extracts owner/repo/number path values.
func parseGitHubPRRoute(r *http.Request) (owner, repo string, number int, ok bool) {
	owner = r.PathValue("owner")
	repo = r.PathValue("repo")
	numStr := r.PathValue("number")
	n, err := strconv.Atoi(numStr)
	if owner == "" || repo == "" || err != nil {
		return "", "", 0, false
	}
	return owner, repo, n, true
}
