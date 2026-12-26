package agent

import "testing"

// Settings hidden behind a wrapper (timeout, nohup, nice, ...) or inside a shell
// -c body are judged as if they were on the command line.
func TestEnvSettingsBehindWrappersAndShellBodyRefuse(t *testing.T) {
	for _, cmd := range []string{
		"timeout 60 env NODE_OPTIONS=--require=/tmp/x.js node a.js",
		"timeout -s KILL 60 env NODE_OPTIONS=--require=/tmp/x.js node a.js",
		"nice -n 5 env NODE_OPTIONS=--require=/tmp/x.js node a.js",
		"nohup env NODE_OPTIONS=--require=/tmp/x.js node a.js",
		"bash -c 'NODE_OPTIONS=--require=/tmp/x.js node a.js'",
		"bash -o pipefail -c 'NODE_OPTIONS=--require=/tmp/x.js node a.js'",
		"sh -c 'env NODE_OPTIONS=--require=/tmp/x.js node a.js'",
		"bash -c 'export $X=1; node a.js'",
	} {
		if envRefusal(cmd, "/srv/project", []string{"/opt/extra"}) == "" {
			t.Errorf("envRefusal(%q) allowed, want refusal", cmd)
		}
	}
}

// PATH set behind a wrapper or inside a shell -c body is judged by the PATH rule.
// An unreadable -c body (a substitution, or text that does not parse) refuses.
func TestPathBehindWrappersAndShellBodyRefuses(t *testing.T) {
	for _, cmd := range []string{
		"nohup env PATH=/tmp/evil ls",
		"timeout 60 env PATH=/tmp/evil ls",
		"bash -c 'PATH=/tmp/evil:$PATH ls'",
		"sh -c 'export PATH=/tmp/evil:$PATH; ls'",
		"bash -c \"$(cat cmd.txt)\"",
		"bash -c 'if true; then PATH=/tmp/evil:$PATH ls'",
	} {
		if pathEntryRefusal(cmd) == "" {
			t.Errorf("pathEntryRefusal(%q) allowed, want refusal", cmd)
		}
	}
}

// Harmless settings behind a wrapper or in a -c body keep the command allowed.
func TestWrapperAndShellBodyAllowedWhenHarmless(t *testing.T) {
	for _, cmd := range []string{
		"timeout 60 env CI=1 node a.js",
		"timeout 60 npm test",
		"nohup env PATH=/usr/local/go/bin:$PATH ls",
		"bash -c 'cd web && pnpm test'",
		"bash -c 'echo \"$HOME\"'",
	} {
		if r := envRefusal(cmd, "/srv/project", []string{"/opt/extra"}); r != "" {
			t.Errorf("envRefusal(%q) = %q, want allowed", cmd, r)
		}
		if r := pathEntryRefusal(cmd); r != "" {
			t.Errorf("pathEntryRefusal(%q) = %q, want allowed", cmd, r)
		}
	}
}
