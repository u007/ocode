package remote

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/u007/ocode/internal/paths"
)

// syncFingerprint returns a sha256 hex digest over the stat metadata of every
// source BuildSyncPayload reads: the auth profile store, the global auth files,
// the global config files, and everything collectHomeSyncFiles would carry (via
// the shared walkHomeSync). Each source contributes its path, size, mode, mtime,
// ctime and inode, so an unchanged tree costs only stat calls and no file is
// read. Missing sources contribute a stable "absent" line, so a file appearing
// or vanishing changes the digest. A resolver that cannot name a directory
// contributes a fixed "unresolved" line, matching BuildSyncPayload, which skips
// those sources.
//
// It is a change gate, not a content hash: an edit that changes no stat field
// (a same-size edit with the mtime restored and the ctime unavailable) is not
// seen on platforms without ctime, see sync_fingerprint_stat_other.go.
func syncFingerprint() (string, error) {
	var lines []string
	stamp := func(tag, label string, info fs.FileInfo) error {
		ctime, ino, err := statCtimeIno(info)
		if err != nil {
			return err
		}
		lines = append(lines, fmt.Sprintf("%s %q size=%d mode=%v mtime=%d ctime=%d ino=%d",
			tag, label, info.Size(), info.Mode(), info.ModTime().UnixNano(), ctime, ino))
		return nil
	}
	// statFollow stats p through symlinks, as os.ReadFile does for the payload.
	statFollow := func(tag, p string) error {
		info, err := os.Stat(p)
		if os.IsNotExist(err) {
			lines = append(lines, fmt.Sprintf("%s %q absent", tag, p))
			return nil
		}
		if err != nil {
			return fmt.Errorf("stat %s: %w", p, err)
		}
		return stamp(tag, p, info)
	}

	if authPath, err := ocodeAuthProfilesPath(); err != nil {
		lines = append(lines, "ocode-data unresolved")
	} else if err := statFollow("ocode-data", authPath); err != nil {
		return "", err
	}

	if dataDir, err := paths.GlobalDataDir(); err != nil {
		lines = append(lines, "opencode-data unresolved")
	} else {
		for _, name := range []string{"auth.json", "mcp-auth.json"} {
			if err := statFollow("opencode-data", filepath.Join(dataDir, name)); err != nil {
				return "", err
			}
		}
	}

	if cfgDir, err := globalConfigDirFn(); err != nil {
		lines = append(lines, "config unresolved")
	} else {
		for _, name := range []string{"opencode.json", "ocodeconfig.json"} {
			if err := statFollow("config", filepath.Join(cfgDir, name)); err != nil {
				return "", err
			}
		}
	}

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		lines = append(lines, "home unresolved")
	} else {
		w, err := walkHomeSync(home)
		if err != nil {
			return "", err
		}
		for _, d := range w.Visited {
			info, err := os.Stat(d)
			if err != nil {
				return "", fmt.Errorf("stat %s: %w", d, err)
			}
			if err := stamp("home-dir", d, info); err != nil {
				return "", err
			}
		}
		for _, e := range w.Entries {
			label := fmt.Sprintf("%s -> %s", e.Rel, e.Real)
			if e.Real == "" {
				lines = append(lines, fmt.Sprintf("home-entry %q absent", e.Rel))
				continue
			}
			info, err := os.Stat(e.Real)
			if err != nil {
				return "", fmt.Errorf("stat %s: %w", e.Real, err)
			}
			if err := stamp("home-entry", label, info); err != nil {
				return "", err
			}
		}
	}

	// Sorted, so the digest does not depend on walk or map order.
	sort.Strings(lines)
	h := sha256.New()
	for _, l := range lines {
		io.WriteString(h, l)
		io.WriteString(h, "\n")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// syncFingerprints maps a host key to the source fingerprint recorded at its last
// successful push. It lives in memory only: a restart falls back to the
// persisted payload-hash cache, so nothing stale survives a process.
var (
	syncFingerprintsMu sync.Mutex
	syncFingerprints   = map[string]string{}
)

// storedSyncFingerprint returns the fingerprint recorded for hostKey, if any.
func storedSyncFingerprint(hostKey string) (string, bool) {
	syncFingerprintsMu.Lock()
	defer syncFingerprintsMu.Unlock()
	fp, ok := syncFingerprints[hostKey]
	return fp, ok
}

// setSyncFingerprint records fp as the state hostKey last received successfully.
func setSyncFingerprint(hostKey, fp string) {
	syncFingerprintsMu.Lock()
	defer syncFingerprintsMu.Unlock()
	syncFingerprints[hostKey] = fp
}

// clearSyncFingerprint forgets hostKey's fingerprint, so its next sync runs the
// full path. A failed push calls it: the host may hold a partial write.
func clearSyncFingerprint(hostKey string) {
	syncFingerprintsMu.Lock()
	defer syncFingerprintsMu.Unlock()
	delete(syncFingerprints, hostKey)
}
