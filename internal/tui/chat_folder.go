package tui

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/session"
)

// A chat's working folder is stored in sessionBaseMetadata under
// session.ActiveCwdMetadataKey, the record the web server also writes. The
// agent holds only a copy. applyChatFolder pushes that copy to the live agent,
// and every path that installs or resets an agent calls it, because SetWorkDir
// clears the agent's folder and a fresh agent starts without one.

// settleChatFolder checks the stored folder against the project root. A folder
// that is gone, is not a directory, or lies outside the project is dropped from
// the carry-forward metadata, and the user gets one line. A dropped folder also
// drops a stored Claude Code session id and arms the rewind marker, because the
// CLI conversation was started in that folder and --resume from elsewhere
// fails. Any other stat error keeps the folder, as the server does.
func (m *model) settleChatFolder(hadClaudeID bool) {
	cwd, _ := m.sessionBaseMetadata[session.ActiveCwdMetadataKey].(string)
	if cwd == "" {
		delete(m.sessionBaseMetadata, session.ActiveCwdMetadataKey)
		return
	}
	reason := chatFolderProblem(m.workDir, cwd)
	if reason == "" {
		return
	}
	delete(m.sessionBaseMetadata, session.ActiveCwdMetadataKey)
	text := fmt.Sprintf("Working folder %s %s; this chat is back in the project root.", cwd, reason)
	if hadClaudeID {
		m.chatFolderRewind = true
		text += " Its Claude Code conversation starts fresh."
	}
	m.messages = append(m.messages, message{role: roleAssistant, text: text})
}

// applyChatFolder settles the stored folder, then gives the live agent that
// folder and, when a drop armed it, the Claude Code rewind marker. a may be nil:
// the settle still runs, so a folder that vanished before any agent existed is
// dropped at the first install instead of being applied later.
func (m *model) applyChatFolder(a *agent.Agent) {
	m.settleChatFolder(m.claudeSessionStored(a))
	if a == nil {
		return
	}
	cwd, _ := m.sessionBaseMetadata[session.ActiveCwdMetadataKey].(string)
	a.SetActiveCwd(cwd)
	if m.chatFolderRewind {
		a.SetClaudeCodeSessionID("")
		a.SetClaudeCodeRewindPending(true)
		m.chatFolderRewind = false
	}
}

// claudeSessionStored reports whether this chat has a Claude Code conversation:
// the live agent's, or the one the chat was loaded with before any agent existed.
func (m *model) claudeSessionStored(a *agent.Agent) bool {
	return m.restoredClaudeID != "" || (a != nil && a.ClaudeCodeSessionID() != "")
}

// chatFolderProblem says why a stored folder cannot be used, or returns "" when
// it can. root "" skips the containment check.
func chatFolderProblem(root, cwd string) string {
	info, err := os.Stat(cwd)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "is gone"
		}
		return ""
	}
	if !info.IsDir() {
		return "is not a folder"
	}
	if root != "" && !folderWithin(root, cwd) {
		return "is outside this project"
	}
	return ""
}

// folderWithin reports whether dir is root or lies below it, comparing resolved
// paths so a symlinked project root still matches.
func folderWithin(root, dir string) bool {
	rel, err := filepath.Rel(resolvedPath(root), resolvedPath(dir))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// resolvedPath cleans p and resolves symlinks when the path exists.
func resolvedPath(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}
