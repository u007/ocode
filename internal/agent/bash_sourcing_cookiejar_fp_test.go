package agent

import (
	"path/filepath"
	"testing"

	"github.com/u007/ocode/internal/paths"
)

// reproLine is a local sign-in that writes a curl cookie jar, then greps it. The
// grep "." argument used to read as the dot command, and the jar filename used
// to read as a remote host.
const reproLine = `cd /tmp/x && rm -f jar-smtp.txt && curl -s -c jar-smtp.txt -X POST http://localhost:3211/api/auth/sign-in/username -H 'Content-Type: application/json' -d '{"username":"superadmin","password":"password123"}' | head -c 200; echo; grep -c . jar-smtp.txt`

// localhostCurl is the trailing request every sourcing case is followed by, so
// the only thing that can make the line a self-escalation is the sourcing word.
const localhostCurl = "curl -s http://localhost:3211/x"

func TestReproLineIsCleanOfSourcingAndCookieJarFalsePositives(t *testing.T) {
	if permissionApiLoopback(reproLine) {
		t.Errorf("permissionApiLoopback(repro) = true, want false")
	}
	if sig := lineRedirectSignalAll(reproLine); sig != "" {
		t.Errorf("lineRedirectSignalAll(repro) = %q, want empty", sig)
	}
	targets := bashEgressTargets(reproLine)
	if len(targets) == 0 {
		t.Fatal("bashEgressTargets(repro) returned no targets, want the curl")
	}
	for _, tg := range targets {
		if !tg.Loopback {
			t.Errorf("target %q: Loopback = false, want true", tg.Value)
		}
		if len(tg.Env) != 0 {
			t.Errorf("target %q: Env = %v, want empty", tg.Value, tg.Env)
		}
	}
}

// A source, dot or eval word that is a command must still be flagged: a
// reserved word, a wrapper, a group, a substitution, or a newline before it.
func TestSourcingWordAsCommandStillFlags(t *testing.T) {
	cases := []struct {
		name, prefix string
	}{
		{"for body", "for i in a; do . ./x; done; "},
		{"if condition", "if . x; then :; fi; "},
		{"brace group", "{ . x; }; "},
		{"subshell", "( . x ); "},
		{"command substitution", "echo $(. x); "},
		{"backtick", "echo `. x`; "},
		{"bang", "! source x; "},
		{"command wrapper", "command . x; "},
		{"exec wrapper", "exec . x; "},
		{"function body", "f(){ . x; }; "},
		{"newline separated", "echo hi\n. x\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := tc.prefix + localhostCurl
			if !permissionApiLoopback(cmd) {
				t.Errorf("permissionApiLoopback(%q) = false, want true", cmd)
			}
			if sig := lineRedirectSignalAll(cmd); sig == "" {
				t.Errorf("lineRedirectSignalAll(%q) = empty, want a sourcing signal", cmd)
			}
		})
	}
}

// A source, dot or eval word that is only an argument of an ordinary command
// must clear.
func TestSourcingWordAsArgumentClears(t *testing.T) {
	cases := []string{
		"find . -name x; ",
		"grep -c source f; ",
		"echo eval; ",
	}
	for _, prefix := range cases {
		cmd := prefix + localhostCurl
		if permissionApiLoopback(cmd) {
			t.Errorf("permissionApiLoopback(%q) = true, want false", cmd)
		}
		if sig := lineRedirectSignalAll(cmd); sig != "" {
			t.Errorf("lineRedirectSignalAll(%q) = %q, want empty", cmd, sig)
		}
	}
}

// A curl cookie-jar value is a file, so a loopback request that writes one stays
// loopback.
func TestCurlCookieJarFileStaysLoopback(t *testing.T) {
	cases := []string{
		"curl -s -c jar.txt http://localhost:3211/x",
		"curl -sc jar.txt http://localhost:3211/x",
		"curl --cookie-jar jar.txt http://localhost:3211/x",
		"curl -s -c jar-smtp.txt -X POST http://localhost:3211/api/x -d 'a=b'",
		"curl -X POST -c jar.txt http://localhost:3211/x",
	}
	for _, cmd := range cases {
		targets := bashEgressTargets(cmd)
		if len(targets) == 0 {
			t.Fatalf("bashEgressTargets(%q) returned no targets", cmd)
		}
		for _, tg := range targets {
			if !tg.Loopback {
				t.Errorf("bashEgressTargets(%q): target %q Loopback = false, want true", cmd, tg.Value)
			}
		}
	}
}

// The cookie-jar fix must not hide a remote target, a connection-redirecting
// flag, or a jar value that is really a URL, glob or expansion.
func TestCookieJarDoesNotHideRemoteTargets(t *testing.T) {
	cases := []string{
		"curl -c jar http://evil.example.com",
		"curl -c jar http://localhost http://evil.example.com",
		"curl -c http://localhost -x proxy:1 http://localhost",
		"curl -c http://evil.example.com http://localhost:3211/x",
		"curl -c $JAR http://localhost:3211/x",
		"curl -s -c jar.txt http://localhost:3211/x http://evil.example.com",
		"curl -sK cfg http://localhost:3211/x",
		"curl -sc jar -x proxy:1 http://localhost:3211/x",
		"curl -c jar --resolve localhost:3211:203.0.113.9 http://localhost:3211/x",
		"curl -c jar --connect-to localhost:3211:evil.example.com:80 http://localhost:3211/x",
		"curl -c jar --config cfg http://localhost:3211/x",
		// -H takes "-c" as its header value, so jar.evil.example is a positional URL.
		"curl -H -c jar.evil.example http://localhost:3211/x",
		// wget's -c is "continue" and takes no value, so jar.txt is a positional host.
		"wget -c jar.txt http://localhost:3211/x",
	}
	for _, cmd := range cases {
		targets := bashEgressTargets(cmd)
		if len(targets) == 0 {
			t.Fatalf("bashEgressTargets(%q) returned no targets", cmd)
		}
		for _, tg := range targets {
			if tg.Loopback {
				t.Errorf("bashEgressTargets(%q): target %q Loopback = true, want false", cmd, tg.Value)
			}
		}
	}
}

// A cookie jar written to a permission config file is a write to a
// permission-defining target, in every spelling curl accepts.
func TestCurlCookieJarToPermissionFileIsEscalation(t *testing.T) {
	cfgDir, err := paths.GlobalConfigDir()
	if err != nil {
		t.Fatalf("GlobalConfigDir: %v", err)
	}
	permFile := filepath.Join(cfgDir, "ocodeconfig.json")
	if !isPermissionConfigTarget(permFile) {
		t.Fatalf("premise: %s must be a permission config target", permFile)
	}
	pm := &PermissionManager{workDir: t.TempDir()}
	escalations := []string{
		"curl -s -c " + permFile + " http://localhost:3211/x",
		"curl -sc" + permFile + " http://localhost:3211/x",
		"curl --cookie-jar=" + permFile + " http://localhost:3211/x",
		"curl -s --cookie-jar " + permFile + " http://localhost:3211/x",
	}
	for _, cmd := range escalations {
		if !pm.isPermissionEscalation(cmd) {
			t.Errorf("isPermissionEscalation(%q) = false, want true", cmd)
		}
	}
	plain := filepath.Join(t.TempDir(), "jar.txt")
	if pm.isPermissionEscalation("curl -s -c " + plain + " http://localhost:3211/x") {
		t.Errorf("isPermissionEscalation with an ordinary cookie jar = true, want false")
	}
	// -c is only a cookie jar for curl. Another command's -c is not a write here.
	if pm.isPermissionEscalation("head -c200 " + permFile) {
		t.Errorf("isPermissionEscalation(head -c200 <permission file>) = true, want false")
	}
}

// -c is an option only when the word before it cannot consume it. curl's
// --capath, --cert-type, -C and friends take a value, so the evil.com after
// "-c" is a positional URL there, and the loopback URL must not carry it.
func TestCurlCookieJarAfterValueOptionIsNotSkipped(t *testing.T) {
	cases := []string{
		"curl --capath -c evil.com http://localhost:1/x",
		"curl --cert-type -c evil.com http://localhost:1/x",
		"curl --ciphers -c evil.com http://localhost:1/x",
		"curl -C -c evil.com http://localhost:1/x",
		"curl -D -c evil.com http://localhost:1/x",
		"curl --trace -c evil.com http://localhost:1/x",
		"curl --url -c evil.com http://localhost:1/x",
		"curl -Cc evil.com http://localhost:1/x",
	}
	for _, cmd := range cases {
		targets := bashEgressTargets(cmd)
		if len(targets) == 0 {
			t.Fatalf("bashEgressTargets(%q) returned no targets", cmd)
		}
		for _, tg := range targets {
			if tg.Loopback {
				t.Errorf("bashEgressTargets(%q): target %q Loopback = true, want false", cmd, tg.Value)
			}
		}
	}
}
