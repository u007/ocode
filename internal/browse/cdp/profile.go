package cdp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// prepareProfileDir resolves the --user-data-dir for a Chrome launch.
//
// profileDir == "" keeps the historical behavior: a fresh temp dir that the
// returned cleanup removes, so nothing persists across launches.
//
// Otherwise profileDir is created (if needed) and reused across launches so
// cookies, localStorage and logins survive an ocode restart. cleanup is then
// a no-op for the directory itself (Chrome's files stay on disk).
//
// Chrome's posix ProcessSingleton leaves SingletonLock (a symlink whose
// target is "<host>-<pid>"), SingletonSocket and SingletonCookie in the
// profile. After a crash / SIGKILL they linger and a fresh Chrome would
// refuse the profile ("Opening in existing browser session") and exit.
// When the recorded pid is dead the stale files are removed. When it is
// alive (another ocode instance owns the profile) we fall back to a temp
// profile for this launch and log it, rather than failing the browser.
func prepareProfileDir(profileDir string, lg *log.Logger) (string, func(), error) {
	if profileDir == "" {
		return tempProfileDir()
	}
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		return "", nil, fmt.Errorf("profile dir: %w", err)
	}
	owner, live := singletonOwner(profileDir)
	if live {
		if lg != nil {
			lg.Printf("browse: chrome profile %s is locked by live pid %d; using a temporary profile for this launch (cookies will not persist)", profileDir, owner)
		}
		return tempProfileDir()
	}
	for _, n := range []string{"SingletonLock", "SingletonSocket", "SingletonCookie"} {
		p := filepath.Join(profileDir, n)
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", nil, fmt.Errorf("profile dir: remove stale %s: %w", n, err)
		}
	}
	return profileDir, func() {}, nil
}

// syncProfileNativeHostManifest copies ocode's namespaced native-host
// manifest into the persistent profile's own NativeMessagingHosts folder
// when Chrome launched with an extension preload would read it from there.
//
// Chromium resolves native hosts from the system locations first (see
// nativeMessagingDir), but a stale profile-local copy — written by an older
// ocode build or by Chromium itself — shadows the refreshed system manifest:
// connectNative then refuses with "forbidden" (origin mismatch) instead of
// falling through. Verified live 2026-12-22: a Dec 9 profile manifest
// pointing at the 0.9.58 binary silently broke every managed tab's relay
// while the system manifest was already correct. Syncing at launch keeps
// the profile copy identical to the system one, so either location wins.
//
// No-op unless all of: a persistent profile (profileDir != ""), an extension
// preload (extDir valid), and a native host name. Failures are logged and
// tolerated — a stale profile manifest degrades HTR automation, not browsing.
func syncProfileNativeHostManifest(profileDir, extDir, nativeHostName, browserPath string, lg *log.Logger) {
	if profileDir == "" || !hasExtensionDir(extDir) {
		return
	}
	name := nativeHostName
	if name == "" {
		name = DefaultHTRNativeHostName
	}
	if err := validateHTRNativeHostName(name); err != nil {
		if lg != nil {
			lg.Printf("browse: profile native-host manifest sync skipped: %v", err)
		}
		return
	}
	// The system manifest is the source of truth: copy its exact bytes so
	// the profile copy can never drift in format from what EnsureHTRServe
	// wrote. Fall back to generating content when the system file is absent
	// (adoption never ran, e.g. a test launch): resolve the relay binary the
	// same way the spawn path does.
	systemPath := ""
	if dir, err := nativeMessagingDir(browserPath); err == nil {
		systemPath = filepath.Join(dir, name+".json")
	}
	var content []byte
	if systemPath != "" {
		if data, err := os.ReadFile(systemPath); err == nil {
			content = data
		}
	}
	if content == nil {
		bin, err := ResolveHTRCliBinary("")
		if err != nil {
			if lg != nil {
				lg.Printf("browse: profile native-host manifest sync skipped: resolve htrcli: %v", err)
			}
			return
		}
		origins, err := nativeHostAllowedOrigins(extDir)
		if err != nil {
			if lg != nil {
				lg.Printf("browse: profile native-host manifest sync skipped: %v", err)
			}
			return
		}
		data, err := json.MarshalIndent(nativeHostManifest{
			Name:           name,
			Description:    "ocode-managed HTR NControl native messaging host",
			Path:           bin,
			Type:           "stdio",
			AllowedOrigins: origins,
		}, "", "  ")
		if err != nil {
			if lg != nil {
				lg.Printf("browse: profile native-host manifest sync skipped: %v", err)
			}
			return
		}
		content = append(data, '\n')
	}
	dst := filepath.Join(profileDir, "NativeMessagingHosts", name+".json")
	if existing, err := os.ReadFile(dst); err == nil && bytes.Equal(existing, content) {
		return
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		if lg != nil {
			lg.Printf("browse: profile native-host manifest sync: %v", err)
		}
		return
	}
	if err := os.WriteFile(dst, content, 0o600); err != nil {
		if lg != nil {
			lg.Printf("browse: profile native-host manifest sync: %v", err)
		}
		return
	}
	if lg != nil {
		lg.Printf("browse: synced native-host manifest into profile (%s)", dst)
	}
}

func tempProfileDir() (string, func(), error) {
	tmpDir, err := os.MkdirTemp("", "ocode-browse-*")
	if err != nil {
		return "", nil, fmt.Errorf("launch failed: %w", err)
	}
	return tmpDir, func() { _ = os.RemoveAll(tmpDir) }, nil
}

// singletonOwner reads Chrome's SingletonLock symlink and reports the pid it
// names and whether that process is still alive. Missing or unparsable lock
// means no live owner.
func singletonOwner(profileDir string) (int, bool) {
	target, err := os.Readlink(filepath.Join(profileDir, "SingletonLock"))
	if err != nil {
		return 0, false
	}
	i := strings.LastIndexByte(target, '-')
	if i < 0 {
		return 0, false
	}
	pid, err := strconv.Atoi(target[i+1:])
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, pidAlive(pid)
}
