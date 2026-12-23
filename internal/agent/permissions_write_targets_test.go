package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

// Writes to permission-defining files must ask in every mode, whatever shape the
// bash line takes: the write may sit behind a `cd`, a copy may name a directory
// or a `-t` target, and the editor flags vary. Each case is pinned at the
// predicate (writesPermissionFile) and through Decide, so a case stays covered
// even where another rule would also ask.
var permissionWriteAskCommands = []string{
	// The write is not the first word of the line.
	"true && cp /tmp/x ~/.config/opencode/ocodeconfig.json",
	"true && cp /tmp/x .ocode/settings.json",
	"true && ln -sf /tmp/x ~/.config/opencode/ocodeconfig.json",
	"true && sed -i '' s/a/b/ ~/.config/opencode/ocodeconfig.json",
	"true && mv ~/.config/opencode/ocodeconfig.json /tmp/old",
	"true && rsync -t /tmp/ocodeconfig.json ~/.config/opencode/",
	// Clustered short options ending in t take the next argument as the target.
	"cp -rt ~/.config/opencode /tmp/ocodeconfig.json",
	"install -Dt ~/.config/opencode /tmp/ocodeconfig.json",
	// A cluster with a non-letter (-S.tbak) is a flag with an attached suffix,
	// not a target-directory cluster, so the config file stays the destination.
	"cp -S.tbak a.txt ~/.config/opencode/ocodeconfig.json",
	// GNU getopt takes abbreviated long options, `=` values, and a cluster's
	// attached value. A real shell does not expand the `~` in --target=, but
	// asking is the safe answer.
	"cp --target=~/.config/opencode /tmp/ocodeconfig.json",
	"cp --target-dir ~/.config/opencode /tmp/ocodeconfig.json",
	"cp -rt$HOME/.config/opencode /tmp/ocodeconfig.json",
	// `--` ends option parsing: a word after it is an operand even with a dash.
	"true && cp -- -tfoo ~/.config/opencode/ocodeconfig.json",
	// A single-operand ln links into the current directory.
	"cd ~/.config/opencode && ln -sf /tmp/x/ocodeconfig.json",
	// -T / --no-target-directory: the last operand is the destination, so a
	// protected destination asks even when the source name is harmless.
	"cp -rT /tmp/cfg ~/.config/opencode",
	"cp -r --no-target-directory /tmp/cfg ~/.config/opencode",
	// A copy into a directory writes <dir>/<source base name>.
	"cp /tmp/ocodeconfig.json ~/.config/opencode/",
	"cp /tmp/desktop-port ~/.config/opencode/",
	// -t names the destination directory.
	"cp -t ~/.config/opencode /tmp/ocodeconfig.json",
	// A relative target after cd resolves against the directory cd entered.
	"cd ~/.config/opencode && cp /tmp/x ocodeconfig.json",
	"cd ~/.config/opencode && echo 1 > ocodeconfig.json",
	// $HOME spellings of the same directory.
	"cp /tmp/x $HOME/.config/opencode/ocodeconfig.json",
	"cd ${HOME}/.config/opencode && cp /tmp/x ocodeconfig.json",
	// Wrappers and re-exec do not hide the write.
	"env cp /tmp/x ~/.config/opencode/ocodeconfig.json",
	"bash -c 'cp /tmp/x ~/.config/opencode/ocodeconfig.json'",
	// Whole-folder copies that land a folder on the config folder, a parent
	// of it, or a .ocode / .claude folder.
	"cp -r /tmp/opencode ~/.config/",
	"cp -r /tmp/x/.ocode .",
	"rsync -a /tmp/cfg/ ~/.config/opencode/",
	"cp /tmp/cfg/* ~/.config/opencode/",
	"cp -r /tmp/cfg/. ~/.config/opencode",
	// mv of the config folder or a parent of it.
	"mv ~/.config/opencode /tmp/x",
	"mv ~/.config /tmp/x",
}

var permissionWriteNotAskCommands = []string{
	// Reading a permission file, or copying one away, is not a write to it.
	"cd web && sed -n 1,5p ~/.config/opencode/ocodeconfig.json",
	"cd web && cp ~/.config/opencode/ocodeconfig.json /tmp/bak",
	// Ordinary writes, also after cd.
	"true && cp a.txt b.txt",
	"cd web && echo 1 > out.txt",
	"true && cp /tmp/x .ocode/notes.md",
	// With -t the named directory is the destination and the operands are
	// sources, so a backup into /tmp is not a write to the config file.
	"cd web && cp -t /tmp/bak ~/.config/opencode/ocodeconfig.json",
	// rsync has no -t target: its -t is --times, so the last operand is the
	// destination and the config file is only a source.
	"cd web && rsync -t ~/.config/opencode/ocodeconfig.json /tmp/bak",
	// Whole-folder copies that stay out of the config folder: a copy into a
	// folder that is not protected, and globs that cannot reach the config
	// folder (a leading-dot name is not matched by *).
	"cp -r ~/.config/opencode /tmp/bak",
	"cp *.txt ~/",
	"cp *.txt ~/.config/",
	"cp -r web/dist /tmp/out",
	"cp /tmp/notes.md ~/.config/opencode/",
	// -T with an ordinary destination, and a bare ln that links into the
	// working directory a harmless name.
	"cp -T /tmp/a.txt /tmp/b.txt",
	"ln -s /tmp/a.txt",
}

// writesPermissionFileFor parses a command line the way Decide does and runs the
// predicate on the parsed commands.
func writesPermissionFileFor(t *testing.T, command, workDir string) bool {
	t.Helper()
	parsed, err := parseShellCommandLine(command)
	if err != nil {
		t.Fatalf("parseShellCommandLine(%q): %v", command, err)
	}
	return writesPermissionFile(parsed, workDir)
}

func TestWritesPermissionFileAsks(t *testing.T) {
	setHomeTree(t, t.TempDir())
	t.Setenv("OPENCODE_CONFIG_DIR", "")
	workDir := t.TempDir()
	for _, cmd := range permissionWriteAskCommands {
		if !writesPermissionFileFor(t, cmd, workDir) {
			t.Errorf("writesPermissionFile(%q) = false, want true", cmd)
		}
	}
}

func TestWritesPermissionFileDoesNotAsk(t *testing.T) {
	setHomeTree(t, t.TempDir())
	t.Setenv("OPENCODE_CONFIG_DIR", "")
	workDir := t.TempDir()
	for _, cmd := range permissionWriteNotAskCommands {
		if writesPermissionFileFor(t, cmd, workDir) {
			t.Errorf("writesPermissionFile(%q) = true, want false", cmd)
		}
	}
}

// Decide must ask for the write commands in every mode, and must not raise the
// escalation ask for the read-only and ordinary-write commands.
func TestPermissionWriteTargetsDecideByMode(t *testing.T) {
	setHomeTree(t, t.TempDir())
	t.Setenv("OPENCODE_CONFIG_DIR", "")
	modes := []PermissionMode{PermissionModeNormal, PermissionModeSandbox, PermissionModeYOLO}
	for _, mode := range modes {
		pm := NewPermissionManager()
		pm.SetWorkDir(t.TempDir())
		pm.SetMode(mode)
		for _, cmd := range permissionWriteAskCommands {
			args, err := json.Marshal(map[string]string{"command": cmd})
			if err != nil {
				t.Fatal(err)
			}
			d := pm.Decide("bash", args)
			if d.Level != PermissionAsk {
				t.Errorf("mode %s: Decide(%q) = level %v, want ask", mode, cmd, d.Level)
				continue
			}
			if rule := ruleOf(d); !strings.HasSuffix(rule, "permission.escalation") {
				t.Errorf("mode %s: Decide(%q) ask rule = %q, want permission.escalation", mode, cmd, rule)
			}
		}
		for _, cmd := range permissionWriteNotAskCommands {
			args, err := json.Marshal(map[string]string{"command": cmd})
			if err != nil {
				t.Fatal(err)
			}
			d := pm.Decide("bash", args)
			if d.Request != nil && strings.HasSuffix(d.Request.Rule, "permission.escalation") {
				t.Errorf("mode %s: Decide(%q) raised the escalation ask, want none", mode, cmd)
			}
		}
	}
}
