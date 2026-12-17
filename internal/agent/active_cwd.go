package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// chatFolderEnvLine is the <env> line that tells the model the chat works in a
// subfolder of the project. It is emitted only when the chat folder differs
// from the project dir, so a chat without one keeps the env block unchanged.
const chatFolderEnvLine = "  Chat folder: this chat works in the working directory above, a subfolder of the project. Shell commands start there and relative paths resolve from there. The rest of the project is accessible; use absolute paths for it."

// cwdChangeMarker opens the user-role note that tells the model the chat's
// working directory moved. It is a synthetic "[ocode:" message, so
// isHumanPromptMessage treats it as non-human.
const cwdChangeMarker = "[ocode:cwd]"

// normalizeActiveCwd cleans a chat-folder path. The empty string stays empty.
func normalizeActiveCwd(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	return filepath.Clean(dir)
}

// effectiveCwdLocked returns the directory relative paths and bash resolve
// from: the active cwd, else the project root, else the process cwd. The caller
// holds projectCtxMu.
func (a *Agent) effectiveCwdLocked() string {
	if a.activeCwd != "" {
		return a.activeCwd
	}
	if a.workDir != "" {
		return a.workDir
	}
	wd, _ := os.Getwd()
	return wd
}

// rawActiveCwd returns the chat folder as stored: "" when none is set (an
// active cwd equal to the project root is stored as ""). Tool contexts take
// this value, so an unset chat folder keeps the legacy resolution exactly.
func (a *Agent) rawActiveCwd() string {
	a.projectCtxMu.Lock()
	defer a.projectCtxMu.Unlock()
	return a.activeCwd
}

// injectCwdChangeTail appends the latest working-directory change as a
// user-role tail block, once the agent's effective directory has moved after
// its env prompt was rendered. It is never system-role (a system-role block
// would bust the cached system prefix) and never persisted: base is not
// mutated. It is a no-op when nothing has changed.
func (a *Agent) injectCwdChangeTail(base []Message) []Message {
	a.projectCtxMu.Lock()
	changed, from, to := a.cwdChanged, a.cwdChangeFrom, a.cwdChangeTo
	a.projectCtxMu.Unlock()
	if !changed {
		return base
	}
	content := fmt.Sprintf("%s Working directory changed from %s to %s. Shell commands and relative paths now use %s. Earlier relative paths in this conversation refer to %s.",
		cwdChangeMarker, from, to, to, from)
	out := make([]Message, 0, len(base)+1)
	out = append(out, base...)
	out = append(out, Message{Role: "user", Content: content})
	return out
}
