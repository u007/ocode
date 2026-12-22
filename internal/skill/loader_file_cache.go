package skill

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

// Per-file parse cache for loadSkillsFromPaths.
//
// A SKILL.md's parsed fields (parseSkillMetadata) and its Content are a pure
// function of its bytes. They are cached per file and revalidated with one stat
// on every scan, so a rescan that finds nothing changed costs stats, not reads
// and parses. An entry is keyed by the resolved path and records the mtime and
// size it was read at; a change to either forces a re-read.
//
// Fields that depend on the search path are NOT cached. Source, the
// directory-name Name fallback, Plugin, PluginDir and the "<plugin>:" name prefix
// are set on the copy the caller receives. The strings are shared: every root
// that loads a file gets the same Content bytes, so each file is held once per
// process rather than once per root.

type skillFileEntry struct {
	mtime int64 // UnixNano
	size  int64
	skill Skill
}

var (
	skillFileMu    sync.Mutex
	skillFileCache = map[string]skillFileEntry{}

	// skillFileParses counts actual read+parse operations. Tests use it to tell
	// a cache hit from a re-parse.
	skillFileParses atomic.Int64
)

// loadSkillFile returns the parsed SKILL.md at key. ok is false when the file
// cannot be stat'd or read. The returned Name may be empty and Source is unset;
// the caller applies both (see loadSkillsFromPaths).
func loadSkillFile(key string) (Skill, bool) {
	// Stat before reading. If the file changes between the two calls, the entry
	// records the older stamp and the next scan sees a mismatch and re-reads.
	// Reading first could pin old bytes under a new stamp.
	info, err := os.Stat(key)
	if err != nil {
		forgetSkillFile(key)
		return Skill{}, false
	}
	mtime, size := info.ModTime().UnixNano(), info.Size()

	skillFileMu.Lock()
	e, ok := skillFileCache[key]
	skillFileMu.Unlock()
	if ok && e.mtime == mtime && e.size == size {
		return e.skill, true
	}

	content, err := os.ReadFile(key)
	if err != nil {
		forgetSkillFile(key)
		return Skill{}, false
	}
	skillFileParses.Add(1)
	// One string conversion. Content and Digest (a substring of it) share its
	// bytes; the parser's other fields are built fresh and do not pin it.
	text := string(content)
	skill := parseSkillMetadata(text)
	skill.Content = text

	skillFileMu.Lock()
	skillFileCache[key] = skillFileEntry{mtime: mtime, size: size, skill: skill}
	skillFileMu.Unlock()
	return skill, true
}

// forgetSkillFile drops the entry for a file that is gone or unreadable, so a
// deleted skill does not keep its content in memory.
func forgetSkillFile(key string) {
	skillFileMu.Lock()
	delete(skillFileCache, key)
	skillFileMu.Unlock()
}

// resolvedPathOrSelf returns p with symlinks resolved, or p unchanged when it
// cannot be resolved. It is only used to build cache keys, never for Source.
func resolvedPathOrSelf(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}
