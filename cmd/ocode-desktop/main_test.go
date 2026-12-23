package main

import (
	"bytes"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	providerplugin "github.com/u007/ocode/internal/plugin/provider"
	"github.com/u007/ocode/internal/version"
)

func TestDesktopCodexPluginRegistered(t *testing.T) {
	plugin, ok := providerplugin.Get("openai")
	if !ok {
		t.Fatal("openai provider plugin not registered; desktop main.go is missing the blank import of internal/plugin/codex")
	}
	if !plugin.ModelAllowed("gpt-5.6-luna") {
		t.Error(`ModelAllowed("gpt-5.6-luna") = false; Codex routing would be skipped for this model`)
	}
}

func TestSessionIDFromArgs(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"none", []string{"ocode-desktop"}, ""},
		{"short", []string{"ocode-desktop", "-session", "abc"}, "abc"},
		{"long", []string{"ocode-desktop", "--session", "xyz"}, "xyz"},
		{"missing value", []string{"ocode-desktop", "--session"}, ""},
		{"empty value", []string{"ocode-desktop", "--session", ""}, ""},
		{"later flag wins", []string{"ocode-desktop", "-session", "a", "-session", "b"}, "b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sessionIDFromArgs(tc.args); got != tc.want {
				t.Fatalf("sessionIDFromArgs(%q) = %q, want %q", tc.args, got, tc.want)
			}
		})
	}
}

func TestRunDesktopLocalSubcommand(t *testing.T) {
	// The mcp case prepends user bin dirs to PATH; restore it afterwards.
	t.Setenv("PATH", os.Getenv("PATH"))
	cases := []struct {
		name        string
		args        []string
		mcpErr      error
		wantHandled bool
		wantCode    int
		wantMCPArgs []string
		wantOut     string
		wantErr     string
	}{
		{name: "no args launches GUI", args: []string{"ocode"}},
		{name: "session flag launches GUI", args: []string{"ocode", "-session", "abc"}},
		{name: "long session flag launches GUI", args: []string{"ocode", "--session", "abc"}},
		{name: "macOS process serial flag launches GUI", args: []string{"ocode", "-psn_0_12345"}},
		{name: "mcp serve runs stdio server", args: []string{"ocode", "mcp", "serve"}, wantHandled: true, wantMCPArgs: []string{"serve"}},
		{name: "mcp error exits 1", args: []string{"ocode", "mcp", "serve"}, mcpErr: errors.New("mcp failed"), wantHandled: true, wantCode: 1, wantMCPArgs: []string{"serve"}, wantErr: "mcp failed"},
		{name: "version prints version", args: []string{"ocode", "version"}, wantHandled: true, wantOut: version.Version + "\n"},
		{name: "--version prints version", args: []string{"ocode", "--version"}, wantHandled: true, wantOut: version.Version + "\n"},
		{name: "-version prints version", args: []string{"ocode", "-version"}, wantHandled: true, wantOut: version.Version + "\n"},
		{name: "short help prints usage", args: []string{"ocode", "-h"}, wantHandled: true, wantOut: desktopUsage},
		{name: "long help prints usage", args: []string{"ocode", "--help"}, wantHandled: true, wantOut: desktopUsage},
		{name: "unknown word is refused", args: []string{"ocode", "session", "ls"}, wantHandled: true, wantCode: 2, wantErr: `unknown subcommand "session"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			orig := mcpRun
			var gotMCPArgs []string
			mcpRun = func(args []string) error {
				gotMCPArgs = append([]string(nil), args...)
				return tc.mcpErr
			}
			t.Cleanup(func() { mcpRun = orig })

			var out, errOut bytes.Buffer
			handled, code := runDesktopLocalSubcommand(tc.args, &out, &errOut)
			if handled != tc.wantHandled || code != tc.wantCode {
				t.Fatalf("handled=%v code=%d, want handled=%v code=%d", handled, code, tc.wantHandled, tc.wantCode)
			}
			if !slices.Equal(gotMCPArgs, tc.wantMCPArgs) {
				t.Fatalf("mcpRun args = %q, want %q", gotMCPArgs, tc.wantMCPArgs)
			}
			if out.String() != tc.wantOut {
				t.Fatalf("stdout = %q, want %q", out.String(), tc.wantOut)
			}
			if tc.wantErr == "" {
				if errOut.Len() != 0 {
					t.Fatalf("stderr = %q, want empty", errOut.String())
				}
			} else if !strings.Contains(errOut.String(), tc.wantErr) {
				t.Fatalf("stderr = %q, want it to contain %q", errOut.String(), tc.wantErr)
			}
		})
	}
}

func TestIsAllowedExternalURL(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{"https with path query and fragment", "https://example.com/a?b=c#d", true},
		{"http localhost with port", "http://127.0.0.1:8080/x", true},
		{"uppercase scheme", "HTTPS://example.com", true},
		{"file scheme", "file:///etc/passwd", false},
		{"javascript scheme", "javascript:alert(1)", false},
		{"custom scheme (editor links)", "ocode-file://open?d=x", false},
		{"scheme with no host", "https://", false},
		{"relative path", "/session/abc", false},
		{"bare word", "example.com", false},
		{"empty", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isAllowedExternalURL(tc.raw); got != tc.want {
				t.Fatalf("isAllowedExternalURL(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestMsgOpenExternalPrefixIsNotWailsReserved(t *testing.T) {
	// The bridge only reaches RawMessageHandler for messages that do NOT start
	// with "wails:" (framework messages are consumed before it).
	if len(msgOpenExternal) >= 6 && msgOpenExternal[:6] == "wails:" {
		t.Fatalf("msgOpenExternal %q must not start with the reserved %q prefix", msgOpenExternal, "wails:")
	}
}

func TestPageClipboardText(t *testing.T) {
	const host = "127.0.0.1:52100"
	const nonce = "9f2c4e1a7b3d5f60a1b2c3d4e5f60718"
	page := &application.OriginInfo{Origin: "https://127.0.0.1:52100/session/abc?token=t"}
	cases := []struct {
		name    string
		message string
		origin  *application.OriginInfo
		want    string
		wantOK  bool
	}{
		{"ocode page", msgClipboardWrite + nonce + ":hello\nworld", page, "hello\nworld", true},
		// IsMainFrame is only filled in on darwin; Windows/Linux leave it false.
		{"page without IsMainFrame", msgClipboardWrite + nonce + ":hi", &application.OriginInfo{Origin: "https://127.0.0.1:52100/"}, "hi", true},
		{"pre-https migration page", msgClipboardWrite + nonce + ":hi", &application.OriginInfo{Origin: "http://127.0.0.1:52100/?migrateTo=x"}, "hi", true},
		{"external iframe refused", msgClipboardWrite + nonce + ":hello", &application.OriginInfo{Origin: "https://evil.example/"}, "", false},
		{"other local port refused", msgClipboardWrite + nonce + ":hello", &application.OriginInfo{Origin: "http://127.0.0.1:5173/"}, "", false},
		{"empty origin refused", msgClipboardWrite + nonce + ":hello", &application.OriginInfo{}, "", false},
		{"no origin refused", msgClipboardWrite + nonce + ":hello", nil, "", false},
		{"wrong nonce refused", msgClipboardWrite + "0000" + nonce[4:] + ":hello", page, "", false},
		{"nonce prefix refused", msgClipboardWrite + nonce[:16] + ":hello", page, "", false},
		{"empty nonce refused", msgClipboardWrite + ":hello", page, "", false},
		{"missing nonce separator refused", msgClipboardWrite + "hello", page, "", false},
		{"empty text", msgClipboardWrite + nonce + ":", page, "", false},
		{"other message", msgFocusWindow, page, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := pageClipboardText(tc.message, tc.origin, host, nonce)
			if got != tc.want || ok != tc.wantOK {
				t.Fatalf("pageClipboardText(%q) = %q, %v; want %q, %v", tc.message, got, ok, tc.want, tc.wantOK)
			}
		})
	}
	if _, ok := pageClipboardText(msgClipboardWrite+nonce+":x", page, "", nonce); ok {
		t.Fatal("pageClipboardText accepted a write before the window host was known")
	}
	if _, ok := pageClipboardText(msgClipboardWrite+":x", page, host, ""); ok {
		t.Fatal("pageClipboardText accepted a write from a window that has no nonce")
	}
}

func TestPageOpenExternalURL(t *testing.T) {
	const host = "127.0.0.1:52100"
	const nonce = "9f2c4e1a7b3d5f60a1b2c3d4e5f60718"
	page := &application.OriginInfo{Origin: "https://127.0.0.1:52100/session/abc?token=t"}
	cases := []struct {
		name    string
		message string
		origin  *application.OriginInfo
		want    string
		wantOK  bool
	}{
		{"ocode page", msgOpenExternal + nonce + ":https://example.com/a?b=c#d", page, "https://example.com/a?b=c#d", true},
		// IsMainFrame is only filled in on darwin; Windows/Linux leave it false.
		{"page without IsMainFrame", msgOpenExternal + nonce + ":https://example.com/", &application.OriginInfo{Origin: "https://127.0.0.1:52100/"}, "https://example.com/", true},
		{"pre-https migration page", msgOpenExternal + nonce + ":https://example.com", &application.OriginInfo{Origin: "http://127.0.0.1:52100/?migrateTo=x"}, "https://example.com", true},
		// The URL itself contains colons; only the first one separates nonce.
		{"url with colons", msgOpenExternal + nonce + ":http://127.0.0.1:8080/x", page, "http://127.0.0.1:8080/x", true},
		{"external iframe refused", msgOpenExternal + nonce + ":https://example.com", &application.OriginInfo{Origin: "https://evil.example/"}, "", false},
		{"other local port refused", msgOpenExternal + nonce + ":https://example.com", &application.OriginInfo{Origin: "http://127.0.0.1:5173/"}, "", false},
		{"empty origin refused", msgOpenExternal + nonce + ":https://example.com", &application.OriginInfo{}, "", false},
		{"no origin refused", msgOpenExternal + nonce + ":https://example.com", nil, "", false},
		// A nonce from a previous launch must not work: the shell regenerates it
		// on every start, so a page holding the old value is stale.
		{"stale nonce refused", msgOpenExternal + "0123456789abcdef0123456789abcdef" + ":https://example.com", page, "", false},
		{"nonce prefix refused", msgOpenExternal + nonce[:16] + ":https://example.com", page, "", false},
		{"empty nonce refused", msgOpenExternal + ":https://example.com", page, "", false},
		{"missing nonce separator refused", msgOpenExternal + "https://example.com", page, "", false},
		{"empty url", msgOpenExternal + nonce + ":", page, "", false},
		{"other message", msgFocusWindow, page, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := pageOpenExternalURL(tc.message, tc.origin, host, nonce)
			if got != tc.want || ok != tc.wantOK {
				t.Fatalf("pageOpenExternalURL(%q) = %q, %v; want %q, %v", tc.message, got, ok, tc.want, tc.wantOK)
			}
		})
	}
	if _, ok := pageOpenExternalURL(msgOpenExternal+nonce+":https://example.com", page, "", nonce); ok {
		t.Fatal("pageOpenExternalURL accepted an open before the window host was known")
	}
	if _, ok := pageOpenExternalURL(msgOpenExternal+":https://example.com", page, host, ""); ok {
		t.Fatal("pageOpenExternalURL accepted an open from a window that has no nonce")
	}
}

func TestMsgClipboardWritePrefixIsNotWailsReserved(t *testing.T) {
	if strings.HasPrefix(msgClipboardWrite, "wails:") {
		t.Fatalf("msgClipboardWrite %q must not start with the reserved %q prefix", msgClipboardWrite, "wails:")
	}
}

func TestAppBundleFromExecutable(t *testing.T) {
	cases := []struct {
		name    string
		exe     string
		want    string
		wantErr bool
	}{
		{"packaged app", "/Applications/ocode.app/Contents/MacOS/ocode-desktop", "/Applications/ocode.app", false},
		{"go run or dev binary", "/Users/me/www/ocode/bin/ocode-desktop", "", true},
		{"bundle-less directory named MacOS", "/tmp/MacOS/Contents/ocode-desktop", "", true},
		{"not a .app bundle", "/Applications/ocode/Contents/MacOS/ocode-desktop", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := appBundleFromExecutable(tc.exe)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("appBundleFromExecutable(%q) = %q, want error", tc.exe, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("appBundleFromExecutable(%q) error: %v", tc.exe, err)
			}
			if got != tc.want {
				t.Fatalf("appBundleFromExecutable(%q) = %q, want %q", tc.exe, got, tc.want)
			}
		})
	}
}
