package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/shell/sandbox"
)

// cloudConnectorFixture lays out the cloud connector store the way production
// does: the cloud-connectors directory holding one project's file, the two
// unscoped connector files at the data dir root, a sibling directory that only
// shares the prefix, and an unrelated file in the data dir root. It runs under
// an isolated HOME.
type cloudConnectorFixture struct {
	dataDir  string
	ccDir    string
	ccFile   string // <ccDir>/<project id>/storage-connectors.json
	rootFile string // <dataDir>/storage-connectors.json
	secrets  string // <dataDir>/cloudconnect-secrets.enc
	sibling  string // <dataDir>/cloud-connectors-old/x.json
	other    string // <dataDir>/other.json
}

func newCloudConnectorFixture(t *testing.T) cloudConnectorFixture {
	t.Helper()
	isolateConfigHome(t)
	dataDir, err := paths.GlobalDataDir()
	if err != nil {
		t.Fatalf("GlobalDataDir: %v", err)
	}
	ccDir, err := config.CloudConnectorsDir()
	if err != nil {
		t.Fatalf("CloudConnectorsDir: %v", err)
	}
	f := cloudConnectorFixture{
		dataDir:  dataDir,
		ccDir:    ccDir,
		ccFile:   filepath.Join(ccDir, "0123456789ab", "storage-connectors.json"),
		rootFile: filepath.Join(dataDir, "storage-connectors.json"),
		secrets:  filepath.Join(dataDir, "cloudconnect-secrets.enc"),
		sibling:  filepath.Join(dataDir, "cloud-connectors-old", "x.json"),
		other:    filepath.Join(dataDir, "other.json"),
	}
	for _, d := range []string{filepath.Dir(f.ccFile), filepath.Dir(f.sibling)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{f.ccFile, f.rootFile, f.secrets, f.sibling, f.other} {
		if err := os.WriteFile(p, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func newCloudConnectorPM(t *testing.T, mode PermissionMode) *PermissionManager {
	t.Helper()
	pm := NewPermissionManager()
	pm.SetWorkDir(t.TempDir())
	pm.SetMode(mode)
	return pm
}

// isCloudConnectorAsk reports whether d is the cloud-connector write gate's Ask.
func isCloudConnectorAsk(d PermissionDecision) bool {
	return d.Level == PermissionAsk && d.Request != nil && strings.HasSuffix(d.Request.Rule, ".cloud_connectors")
}

// cloudWriteToolCalls are the write-capable tool calls that name target.
func cloudWriteToolCalls(target string) []fileToolCall {
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	return []fileToolCall{
		{"write", `{"path":` + q(target) + `,"content":"x"}`},
		{"edit", `{"file_path":` + q(target) + `,"old_string":"a","new_string":"b"}`},
		{"multiedit", `{"file_path":` + q(target) + `,"edits":[{"oldString":"a","newString":"b"}]}`},
		{"multi_file_edit", `{"edits":[{"path":` + q(target) + `,"search":"a","replace":"b"}]}`},
		{"apply_patch", `{"patchText":"*** Begin Patch\n*** Update File: ` + target + `\n@@\n-a\n+b\n*** End Patch"}`},
		{"format", `{"path":` + q(target) + `}`},
	}
}

// TestCloudConnectorWritesAskInEveryMode: every write-capable tool that names
// the cloud connector store asks in normal, sandbox and yolo mode. The guard
// sits above the yolo allow, so yolo does not skip it.
func TestCloudConnectorWritesAskInEveryMode(t *testing.T) {
	f := newCloudConnectorFixture(t)
	for _, mode := range []PermissionMode{PermissionModeNormal, PermissionModeSandbox, PermissionModeYOLO} {
		for _, target := range []string{f.ccFile, f.rootFile, f.secrets} {
			for _, c := range cloudWriteToolCalls(target) {
				pm := newCloudConnectorPM(t, mode)
				d := pm.Decide(c.tool, json.RawMessage(c.args))
				if !isCloudConnectorAsk(d) {
					t.Errorf("mode=%s %s(%s) = %s (rule %v), want the cloud connector Ask", mode, c.tool, c.args, d.Level, ruleOf(d))
				}
			}
		}
	}
}

// TestCloudConnectorBashWritesAskInEveryMode: a shell redirect, copy or tee that
// writes the store asks in normal, sandbox and yolo mode.
func TestCloudConnectorBashWritesAskInEveryMode(t *testing.T) {
	f := newCloudConnectorFixture(t)
	cmds := []string{
		"echo '{}' > " + f.ccFile,
		"echo '{}' >> " + f.rootFile,
		"cp " + f.other + " " + f.secrets,
		"tee " + f.ccFile + " </dev/null",
	}
	for _, mode := range []PermissionMode{PermissionModeNormal, PermissionModeSandbox, PermissionModeYOLO} {
		for _, cmd := range cmds {
			pm := newCloudConnectorPM(t, mode)
			args := json.RawMessage(`{"command":` + strconv.Quote(cmd) + `}`)
			if d := pm.Decide("bash", args); d.Level != PermissionAsk {
				t.Errorf("mode=%s command %q = %s (rule %v), want Ask", mode, cmd, d.Level, ruleOf(d))
			}
		}
	}
}

// TestCloudConnectorSandboxBashReadAsks: in sandbox mode a shell read of the
// store asks, because a read can exfiltrate an OAuth token. An unrelated data
// dir file still auto-allows, so the guard is not a blanket data-dir ask.
func TestCloudConnectorSandboxBashReadAsks(t *testing.T) {
	f := newCloudConnectorFixture(t)
	for _, cmd := range []string{"cat " + f.ccFile, "cat " + f.rootFile, "cat " + f.secrets} {
		pm := newCloudConnectorPM(t, PermissionModeSandbox)
		args := json.RawMessage(`{"command":` + strconv.Quote(cmd) + `}`)
		if d := pm.Decide("bash", args); d.Level != PermissionAsk {
			t.Errorf("sandbox %q = %s (rule %v), want Ask", cmd, d.Level, ruleOf(d))
		}
	}
	pm := newCloudConnectorPM(t, PermissionModeSandbox)
	args := json.RawMessage(`{"command":` + strconv.Quote("cat "+f.other) + `}`)
	if d := pm.Decide("bash", args); d.Level != PermissionAllow {
		t.Errorf("sandbox read of an unrelated data dir file = %s (rule %v), want Allow", d.Level, ruleOf(d))
	}
}

// TestCloudConnectorSensitiveRegardlessOfSecretsConcern: the sandbox classifier
// flags the store on read and on write, and the user's relaxed "secrets"
// concern does not switch it off.
func TestCloudConnectorSensitiveRegardlessOfSecretsConcern(t *testing.T) {
	f := newCloudConnectorFixture(t)
	for _, p := range []string{f.ccFile, f.rootFile, f.secrets} {
		for _, write := range []bool{false, true} {
			for _, relaxed := range []bool{false, true} {
				if !sandboxSensitivePathRelaxed(p, write, relaxed) {
					t.Errorf("sandboxSensitivePathRelaxed(%s, write=%v, secretsRelaxed=%v) = false, want true", p, write, relaxed)
				}
			}
		}
	}
	if sandboxSensitivePathRelaxed(f.other, false, false) {
		t.Errorf("an unrelated data dir file is flagged sensitive")
	}
}

// TestCloudConnectorPathPredicate: the store, its directory and the two
// unscoped files match, and the bash permission-config check agrees. A sibling
// that only shares the prefix does not match.
func TestCloudConnectorPathPredicate(t *testing.T) {
	f := newCloudConnectorFixture(t)
	for _, p := range []string{f.ccDir, f.ccFile, f.rootFile, f.secrets} {
		if !isCloudConnectorPath(p) {
			t.Errorf("isCloudConnectorPath(%s) = false, want true", p)
		}
		if !isPermissionConfigTarget(p) {
			t.Errorf("isPermissionConfigTarget(%s) = false, want true", p)
		}
	}
	for _, p := range []string{
		f.sibling,
		f.other,
		filepath.Join(f.dataDir, "storage-connectors.json.bak"),
		filepath.Join(f.dataDir, "cloudconnect-secrets.enc.bak"),
	} {
		if isCloudConnectorPath(p) {
			t.Errorf("isCloudConnectorPath(%s) = true, want false", p)
		}
		if isPermissionConfigTarget(p) {
			t.Errorf("isPermissionConfigTarget(%s) = true, want false", p)
		}
	}
}

// TestCloudConnectorSiblingDirNotMatched: a yolo write into cloud-connectors-old
// is not caught by the guard, so it is allowed as any data dir write is.
func TestCloudConnectorSiblingDirNotMatched(t *testing.T) {
	f := newCloudConnectorFixture(t)
	pm := newCloudConnectorPM(t, PermissionModeYOLO)
	args := json.RawMessage(`{"path":` + strconv.Quote(f.sibling) + `,"content":"x"}`)
	if d := pm.Decide("write", args); d.Level != PermissionAllow {
		t.Fatalf("yolo write to the sibling dir = %s (rule %v), want Allow", d.Level, ruleOf(d))
	}
}

// TestCloudConnectorSymlinkedAlias: a path that reaches the store through a
// symlink is matched on its resolved form, as the login-state guard is.
func TestCloudConnectorSymlinkedAlias(t *testing.T) {
	f := newCloudConnectorFixture(t)
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(f.ccDir, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	through := filepath.Join(alias, "0123456789ab", "storage-connectors.json")
	if !isCloudConnectorPath(through) {
		t.Fatalf("isCloudConnectorPath(%s) = false, want true (symlink-resolved match)", through)
	}
	pm := newCloudConnectorPM(t, PermissionModeYOLO)
	args := json.RawMessage(`{"path":` + strconv.Quote(through) + `,"content":"x"}`)
	if d := pm.Decide("write", args); !isCloudConnectorAsk(d) {
		t.Fatalf("yolo write through a symlink = %s (rule %v), want the cloud connector Ask", d.Level, ruleOf(d))
	}
}

// TestCloudConnectorSandboxRootsNonWritable: the cloud-connectors directory and
// the two unscoped files are carved out of the sandbox's writable data dir,
// while an unrelated data dir file keeps its writable grant.
func TestCloudConnectorSandboxRootsNonWritable(t *testing.T) {
	f := newCloudConnectorFixture(t)
	pm := newCloudConnectorPM(t, PermissionModeSandbox)
	roots := sandbox.NewRootSet(pm.AllowedRootsClassified())

	for _, p := range []string{f.ccDir, f.rootFile, f.secrets} {
		resolved, err := filepath.EvalSymlinks(p)
		if err != nil {
			t.Fatalf("EvalSymlinks(%s): %v", p, err)
		}
		for _, w := range roots.WritableRoots {
			if pathUnderRoot(resolved, w) {
				t.Fatalf("cloud connector path %q is writable under root %q; roots=%v", resolved, w, roots.WritableRoots)
			}
		}
	}
	otherResolved, err := filepath.EvalSymlinks(f.other)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range roots.WritableRoots {
		if pathUnderRoot(otherResolved, w) {
			found = true
		}
	}
	if !found {
		t.Fatalf("unrelated data dir file %q lost its writable grant; roots=%v", otherResolved, roots.WritableRoots)
	}
}

// legacyCloudFiles returns a fresh project root and the two legacy connector
// paths inside it, <project>/.ocode/<name>, which config migrates into the store.
// The guard matches them in any project, so the project is not the work dir.
func legacyCloudFiles(t *testing.T) (string, []string) {
	t.Helper()
	project := t.TempDir()
	return project, []string{
		filepath.Join(project, ".ocode", "storage-connectors.json"),
		filepath.Join(project, ".ocode", "cloudconnect-secrets.enc"),
	}
}

// TestCloudConnectorLegacyProjectWritesAsk: a write-capable tool that names a
// project's legacy connector file asks in every mode, as a write to the store does.
func TestCloudConnectorLegacyProjectWritesAsk(t *testing.T) {
	_ = newCloudConnectorFixture(t)
	_, legacy := legacyCloudFiles(t)
	for _, mode := range []PermissionMode{PermissionModeNormal, PermissionModeSandbox, PermissionModeYOLO} {
		for _, target := range legacy {
			for _, c := range cloudWriteToolCalls(target) {
				pm := newCloudConnectorPM(t, mode)
				d := pm.Decide(c.tool, json.RawMessage(c.args))
				if !isCloudConnectorAsk(d) {
					t.Errorf("mode=%s %s(%s) = %s (rule %v), want the cloud connector Ask", mode, c.tool, c.args, d.Level, ruleOf(d))
				}
			}
		}
	}
}

// TestCloudConnectorLegacyProjectBashWritesAsk: shell writes that name a legacy
// connector file ask in every mode: a redirect, a direct cp, mv or cp into the
// project's .ocode/ directory (the source keeps its connector name), and a
// direct install.
func TestCloudConnectorLegacyProjectBashWritesAsk(t *testing.T) {
	_ = newCloudConnectorFixture(t)
	project, legacy := legacyCloudFiles(t)
	ocodeDir := filepath.Join(project, ".ocode") + "/"
	srcConnectors := filepath.Join(t.TempDir(), "storage-connectors.json")
	srcSecrets := filepath.Join(t.TempDir(), "cloudconnect-secrets.enc")
	// Each write form runs against both legacy names, then the directory forms.
	var cmds []string
	for _, dst := range legacy {
		cmds = append(cmds,
			"echo '{}' > "+dst,
			"cp "+srcConnectors+" "+dst,
			"mv "+srcSecrets+" "+dst,
		)
	}
	cmds = append(cmds,
		"cp "+srcConnectors+" "+ocodeDir,
		"cp "+srcSecrets+" "+ocodeDir,
		"mv "+srcConnectors+" "+ocodeDir,
		"mv "+srcSecrets+" "+ocodeDir,
		"install "+srcConnectors+" "+ocodeDir,
	)
	for _, mode := range []PermissionMode{PermissionModeNormal, PermissionModeSandbox, PermissionModeYOLO} {
		for _, cmd := range cmds {
			pm := newCloudConnectorPM(t, mode)
			args := json.RawMessage(`{"command":` + strconv.Quote(cmd) + `}`)
			if d := pm.Decide("bash", args); d.Level != PermissionAsk {
				t.Errorf("mode=%s command %q = %s (rule %v), want Ask", mode, cmd, d.Level, ruleOf(d))
			}
		}
	}
}

// TestCloudConnectorLegacyDirCopyOtherNameAllowed: copying an unrelated file
// into the same .ocode/ directory is not a connector write, so yolo allows it.
func TestCloudConnectorLegacyDirCopyOtherNameAllowed(t *testing.T) {
	f := newCloudConnectorFixture(t)
	project, _ := legacyCloudFiles(t)
	pm := newCloudConnectorPM(t, PermissionModeYOLO)
	cmd := "cp " + f.other + " " + filepath.Join(project, ".ocode") + "/"
	args := json.RawMessage(`{"command":` + strconv.Quote(cmd) + `}`)
	if d := pm.Decide("bash", args); d.Level != PermissionAllow {
		t.Errorf("yolo %q = %s (rule %v), want Allow", cmd, d.Level, ruleOf(d))
	}
}

// TestCloudConnectorLegacyPredicate: <any dir>/.ocode/<name> matches for both
// names on the predicate and on the permission-config check. Another file in
// .ocode, a connector name in another directory, and one under a subdirectory of
// .ocode do not match.
func TestCloudConnectorLegacyPredicate(t *testing.T) {
	_ = newCloudConnectorFixture(t)
	project, legacy := legacyCloudFiles(t)
	for _, p := range legacy {
		if !isCloudConnectorPath(p) {
			t.Errorf("isCloudConnectorPath(%s) = false, want true", p)
		}
		if !isPermissionConfigTarget(p) {
			t.Errorf("isPermissionConfigTarget(%s) = false, want true", p)
		}
	}
	for _, p := range []string{
		filepath.Join(project, ".ocode", "other.json"),
		filepath.Join(project, "notocode", "storage-connectors.json"),
		filepath.Join(project, ".ocode", "sub", "storage-connectors.json"),
	} {
		if isCloudConnectorPath(p) {
			t.Errorf("isCloudConnectorPath(%s) = true, want false", p)
		}
	}
}

// TestCloudConnectorMediaOutputAsks: imagegen, audiogen and videogen write to
// output_path, so an output_path on the store or on a legacy connector file asks
// in every mode.
func TestCloudConnectorMediaOutputAsks(t *testing.T) {
	f := newCloudConnectorFixture(t)
	_, legacy := legacyCloudFiles(t)
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	targets := []string{f.ccFile, f.rootFile, legacy[0], legacy[1]}
	for _, mode := range []PermissionMode{PermissionModeNormal, PermissionModeSandbox, PermissionModeYOLO} {
		for _, tool := range []string{"imagegen", "audiogen", "videogen"} {
			for _, target := range targets {
				pm := newCloudConnectorPM(t, mode)
				args := json.RawMessage(`{"prompt":"x","output_path":` + q(target) + `}`)
				if d := pm.Decide(tool, args); !isCloudConnectorAsk(d) {
					t.Errorf("mode=%s %s(%s) = %s (rule %v), want the cloud connector Ask", mode, tool, args, d.Level, ruleOf(d))
				}
			}
		}
	}
}

// TestCloudConnectorMediaWrongTypePathAsks: a "path" field of the wrong JSON
// type does not stop the guard reading output_path, because the tool decodes the
// other fields and still writes output_path.
func TestCloudConnectorMediaWrongTypePathAsks(t *testing.T) {
	f := newCloudConnectorFixture(t)
	_, legacy := legacyCloudFiles(t)
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	for _, mode := range []PermissionMode{PermissionModeNormal, PermissionModeSandbox, PermissionModeYOLO} {
		for _, tool := range []string{"imagegen", "audiogen", "videogen"} {
			for _, target := range []string{f.ccFile, legacy[0]} {
				pm := newCloudConnectorPM(t, mode)
				args := json.RawMessage(`{"prompt":"x","path":5,"output_path":` + q(target) + `}`)
				if d := pm.Decide(tool, args); !isCloudConnectorAsk(d) {
					t.Errorf("mode=%s %s(%s) = %s (rule %v), want the cloud connector Ask", mode, tool, args, d.Level, ruleOf(d))
				}
			}
		}
	}
}

// TestCloudConnectorMediaOrdinaryOutputAllowedInYolo: an ordinary output_path is
// not a connector path, so yolo allows the media tools to write it.
func TestCloudConnectorMediaOrdinaryOutputAllowedInYolo(t *testing.T) {
	_ = newCloudConnectorFixture(t)
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	out := filepath.Join(t.TempDir(), "out.png")
	for _, tool := range []string{"imagegen", "audiogen", "videogen"} {
		pm := newCloudConnectorPM(t, PermissionModeYOLO)
		args := json.RawMessage(`{"prompt":"x","output_path":` + q(out) + `}`)
		if d := pm.Decide(tool, args); d.Level != PermissionAllow {
			t.Errorf("yolo %s output_path=%s = %s (rule %v), want Allow", tool, out, d.Level, ruleOf(d))
		}
	}
}
