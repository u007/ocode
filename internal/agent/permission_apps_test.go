package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// decideAppsCmd runs the permission decision for one bash command.
func decideAppsCmd(t *testing.T, a *Agent, cmd string) PermissionLevel {
	t.Helper()
	args, err := json.Marshal(map[string]string{"command": cmd})
	if err != nil {
		t.Fatal(err)
	}
	return a.permissions.Decide("bash", args).Level
}

// Read-only ls of installed app folders is allowed without a prompt. A path with
// .. that stays inside the app folder is allowed too.
func TestInstalledAppsListingIsAllowed(t *testing.T) {
	a, _ := newConsultAgent(t)
	for _, cmd := range []string{
		"ls /Applications",
		"ls -la /Applications",
		"ls /System/Applications",
		"ls '/Applications/Google Chrome.app'",
		"ls /Applications/Nope.app/Contents/../Resources",
	} {
		if got := decideAppsCmd(t, a, cmd); got != PermissionAllow {
			t.Errorf("Decide(%q) = %v, want allow", cmd, got)
		}
	}
}

// Every case here must still ask (or deny): the listing rule is one narrow
// predicate, and nothing else under /Applications is read-only by default.
func TestInstalledAppsListingStillAsksWhenNarrow(t *testing.T) {
	a, _ := newConsultAgent(t)
	for _, cmd := range []string{
		"ls /Applications ~/.ssh",
		"ls /Applications > /Applications/x",
		"touch /Applications/x",
		"rm /Applications/x",
		"cp /tmp/a /Applications/x",
		"DYLD_INSERT_LIBRARIES=x ls /Applications",
		"ls /Applications/../etc",
		"ls /Applications/Safari.app/../../../etc",
		"ls /Applications2",
		"ls /Applications/{,../etc}",
		"ls /Applications/${X:-../etc}",
		"ls /Applications/*/../../etc",
		"ls /Applications/~/../etc",
	} {
		if got := decideAppsCmd(t, a, cmd); got == PermissionAllow {
			t.Errorf("Decide(%q) = allow, want it to still ask", cmd)
		}
	}
}

// A symlink inside an app folder that points outside every root must not be
// listed. The app roots are swapped for a temp folder so no real /Applications is
// touched.
func TestInstalledAppsListingRefusesSymlinkEscape(t *testing.T) {
	a, root := newConsultAgent(t)
	apps := filepath.Join(root, "apps")
	if err := os.MkdirAll(filepath.Join(apps, "Safari.app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc", filepath.Join(apps, "escape")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	saved := installedAppRoots
	installedAppRoots = []string{apps}
	t.Cleanup(func() { installedAppRoots = saved })

	if got := decideAppsCmd(t, a, "ls "+filepath.Join(apps, "Safari.app")); got != PermissionAllow {
		t.Errorf("listing a folder under the swapped app root = %v, want allow", got)
	}
	for _, cmd := range []string{
		"ls " + filepath.Join(apps, "escape"),
		"ls " + apps + "/Safari.app" + strings.Repeat("/..", strings.Count(apps, "/")+2) + "/etc",
	} {
		if got := decideAppsCmd(t, a, cmd); got == PermissionAllow {
			t.Errorf("Decide(%q) = allow, want it to still ask", cmd)
		}
	}
}

// An explicit ban on ls still wins over the listing rule.
func TestInstalledAppsListingYieldsToExplicitBan(t *testing.T) {
	a, _ := newConsultAgent(t)
	a.permissions.SetBashPrefixRule("ls", PermissionDeny)
	if got := decideAppsCmd(t, a, "ls /Applications"); got != PermissionDeny {
		t.Errorf("explicit ls ban did not win over the listing rule: got %v", got)
	}
}

// The out-of-scope veto (judge-eligible asks) must not veto the one listing, and
// must still veto every write or mixed command.
func TestInstalledAppsListingVeto(t *testing.T) {
	a, _ := newConsultAgent(t)
	if reason := a.permissions.outOfScopeVetoReason("ls /Applications"); reason != "" {
		t.Errorf("listing vetoed: %q", reason)
	}
	for _, cmd := range []string{"touch /Applications/x", "ls /Applications ~/.ssh", "ls /Applications > /Applications/x"} {
		if reason := a.permissions.outOfScopeVetoReason(cmd); reason == "" {
			t.Errorf("outOfScopeVetoReason(%q) = no veto, want one", cmd)
		}
	}
}
