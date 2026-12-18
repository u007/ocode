package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// UIHookDefaultTimeoutSeconds and UIHookMaxTimeoutSeconds bound a ui answer
// hook's run time. A hook that declares no timeout gets the default; none may
// declare more than the cap.
const (
	UIHookDefaultTimeoutSeconds = 30
	UIHookMaxTimeoutSeconds     = 60
)

// UIHookConfig is one answer hook under "ui.hooks.<name>" in the user's
// ocodeconfig.json. Command runs through the shell with the submitted answers
// on stdin as JSON; Cwd, when set, must be an absolute path.
type UIHookConfig struct {
	Command        string `json:"command"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
	Cwd            string `json:"cwd,omitempty"`
}

// ValidUIHookName reports whether name may key an entry under ui.hooks. It is
// the same rule the tool package applies to the hook a model names, so a name
// the model can ask for is always a name the config can define.
func ValidUIHookName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// ValidateUIHooks checks every ui.hooks entry. It returns the first problem
// found, in name order, so the message is stable across loads.
func ValidateUIHooks(hooks map[string]UIHookConfig) error {
	names := make([]string, 0, len(hooks))
	for name := range hooks {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		hook := hooks[name]
		if !ValidUIHookName(name) {
			return fmt.Errorf("ui.hooks.%q: name must be 1-64 characters of a-z, 0-9, '-' or '_'", name)
		}
		if strings.TrimSpace(hook.Command) == "" {
			return fmt.Errorf("ui.hooks.%s: command is required", name)
		}
		if hook.TimeoutSeconds < 0 || hook.TimeoutSeconds > UIHookMaxTimeoutSeconds {
			return fmt.Errorf("ui.hooks.%s: timeout_seconds must be between 1 and %d (or omitted)", name, UIHookMaxTimeoutSeconds)
		}
		if hook.Cwd != "" && !filepath.IsAbs(hook.Cwd) {
			return fmt.Errorf("ui.hooks.%s: cwd must be an absolute path", name)
		}
	}
	return nil
}

// LoadUIHooks reads ui.hooks from the USER's global ocodeconfig.json, fresh on
// every call so an edit takes effect on the next answer. Project files never
// contribute hooks: the project settings file carries no ui section, and this
// loader does not read one, so a cloned repository cannot define a command that
// runs when its ask is answered. A missing config file means no hooks.
func LoadUIHooks() (map[string]UIHookConfig, error) {
	path, err := getGlobalOcodeConfigPath()
	if err != nil {
		return nil, fmt.Errorf("locate global ocodeconfig: %w", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read global ocodeconfig: %w", err)
	}
	var file struct {
		UI struct {
			Hooks map[string]UIHookConfig `json:"hooks"`
		} `json:"ui"`
	}
	if err := json.Unmarshal(stripJSONCComments(data), &file); err != nil {
		return nil, fmt.Errorf("parse ocodeconfig %s: %w", path, err)
	}
	if err := ValidateUIHooks(file.UI.Hooks); err != nil {
		return nil, err
	}
	return file.UI.Hooks, nil
}
