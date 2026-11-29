// Package envfile reads dotenv files (.env, .env.local) into a key/value map.
//
// ocode uses it to resolve environment-variable references in database
// connection templates, so a connection can be configured by a project file
// instead of a hard-coded URL.
//
// The format is the common dotenv subset: KEY=VALUE lines, an optional
// "export " prefix, "#" comments, blank lines, and single- or double-quoted
// values. There are no multi-line values, no variable interpolation inside a
// file, and no command substitution.
package envfile

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// File names read by Load, in the order they are applied. A later file
// overrides an earlier one.
const (
	FileName      = ".env"
	LocalFileName = ".env.local"
)

// Parse reads dotenv content and returns its key/value pairs.
//
// A line that is blank, a comment, or has no "=" is skipped. A line whose quoted
// value is unterminated is an error, as is a key that appears twice in the same
// file with two DIFFERENT values (the file is ambiguous, so nothing from it is
// trusted). A key repeated with the SAME value is accepted: the file is not
// ambiguous, and real .env files acquire such repeats by appending — rejecting
// the whole file over one would void every other key. A value may be
// wrapped in matching single or double quotes, which are stripped; inside
// double quotes, "\n", "\t", "\r" and "\\" are unescaped. A quoted value may
// contain "="; the first "=" outside a quoted value separates key from value.
//
// Keys are trimmed of surrounding whitespace. Values are trimmed of
// surrounding whitespace unless they are quoted, in which case the quotes
// define the exact value.
func Parse(r io.Reader) (map[string]string, error) {
	out := make(map[string]string)
	sc := bufio.NewScanner(r)
	// A .env line is short in practice, but a pasted value can be long.
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := sc.Text()
		key, value, ok, err := parseLine(line)
		if err != nil {
			// The error names the line and the defect, never the value.
			return nil, fmt.Errorf("line %d: %w", lineNo, err)
		}
		if !ok {
			continue
		}
		if prev, dup := out[key]; dup {
			if prev != value {
				return nil, fmt.Errorf("line %d: duplicate key %q with a different value", lineNo, key)
			}
			// The same assignment twice says nothing new, so it is not the
			// ambiguity a differing duplicate is. Keep the value.
			continue
		}
		out[key] = value
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read env file: %w", err)
	}
	return out, nil
}

// parseLine splits one dotenv line into a key and a value. ok is false for a
// line that carries no assignment (blank, comment, or keyless). err is non-nil
// for a line whose quoted value is malformed: such a line is never skipped, so
// a connection cannot silently lose a secret.
func parseLine(line string) (key, value string, ok bool, err error) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return "", "", false, nil
	}
	// "export KEY=VALUE" is accepted; the prefix is dropped.
	if rest, found := strings.CutPrefix(trimmed, "export "); found {
		trimmed = strings.TrimSpace(rest)
	} else if rest, found := strings.CutPrefix(trimmed, "export\t"); found {
		trimmed = strings.TrimSpace(rest)
	}
	eq := indexUnquoted(trimmed, '=')
	if eq < 0 {
		return "", "", false, nil
	}
	key = strings.TrimSpace(trimmed[:eq])
	if key == "" {
		return "", "", false, nil
	}
	value, err = unquote(strings.TrimSpace(trimmed[eq+1:]))
	if err != nil {
		return "", "", false, fmt.Errorf("key %q: %w", key, err)
	}
	return key, value, true, nil
}

// indexUnquoted returns the index of the first "=" that is not inside a quoted
// section, or -1.
func indexUnquoted(s string, target byte) int {
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == target:
			return i
		}
	}
	return -1
}

// unquote strips matching surrounding quotes and unescapes the escapes that
// matter inside a double-quoted value. An unquoted value is returned as-is
// (already trimmed by the caller).
func unquote(v string) (string, error) {
	if v == "" {
		return v, nil
	}
	switch v[0] {
	case '\'':
		// A lone quote (len 1) is unterminated too, not a literal value.
		if len(v) < 2 || v[len(v)-1] != '\'' {
			return "", fmt.Errorf("unterminated single quote")
		}
		// Single quotes are literal: no escape processing.
		return v[1 : len(v)-1], nil
	case '"':
		if len(v) < 2 || v[len(v)-1] != '"' {
			return "", fmt.Errorf("unterminated double quote")
		}
		return unescapeDouble(v[1 : len(v)-1]), nil
	}
	return v, nil
}

// unescapeDouble expands the escapes that are meaningful inside a
// double-quoted dotenv value. An unknown escape keeps its backslash.
func unescapeDouble(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '\\':
			b.WriteByte('\\')
		default:
			b.WriteByte('\\')
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// NormalizeName turns a user-supplied env-file name into a basename of the form
// .env or .env.<suffix>. ".staging" and "staging" both become ".env.staging".
// An empty input means no file was selected. The suffix is one or more
// dot-separated segments (".env.production.local"); every segment must be
// non-empty and use only [A-Za-z0-9_-]. Paths, spaces, and empty segments are
// rejected: a connection must never be able to read a file outside the project
// root.
func NormalizeName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	name := s
	switch {
	case name == ".env":
		return name, nil
	case strings.HasPrefix(name, ".env."):
	case strings.HasPrefix(name, "."):
		name = ".env" + name
	default:
		name = ".env." + name
	}
	suffix := strings.TrimPrefix(name, ".env.")
	if suffix == "" || !validDottedSuffix(suffix) {
		return "", fmt.Errorf("invalid env file name %q: use .env or .env.<name>", s)
	}
	return name, nil
}

// validDottedSuffix accepts dot-separated segments, each one a valid suffix
// segment. An empty segment (".env..x", ".env.x.", ".env..") is rejected.
func validDottedSuffix(s string) bool {
	for _, seg := range strings.Split(s, ".") {
		if seg == "" || !validSuffix(seg) {
			return false
		}
	}
	return true
}

func validSuffix(s string) bool {
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

// envFileRealPath resolves path and refuses a target outside dir. The project
// root itself may be a symlink (a checkout under /var on macOS), so both sides
// are resolved before the containment check.
//
// shortcut: a symlink swapped between this resolve and the open is not detected,
// and hard links cannot be detected at all; both need local write access to the
// checkout.
func envFileRealPath(dir, path string) (string, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("resolve env dir %s: %w", dir, err)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	rel, err := filepath.Rel(root, real)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("env file %q resolves outside the project root", filepath.Base(path))
	}
	return real, nil
}

// LoadNamed reads exactly one named dotenv file from dir. A missing file is an
// error: selecting .env.staging when it does not exist must not silently fall
// back to .env and connect to the wrong database. Use Load when no name was
// selected.
func LoadNamed(dir, name string) (map[string]string, error) {
	normalized, err := NormalizeName(name)
	if err != nil {
		return nil, err
	}
	if normalized == "" {
		return nil, fmt.Errorf("env file name is required")
	}
	path := filepath.Join(dir, normalized)
	real, err := envFileRealPath(dir, path)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(real)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	defer f.Close()
	values, err := Parse(f)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return values, nil
}

// List returns the sorted basenames of the dotenv files in dir: the
// non-directory entries whose name is exactly what NormalizeName accepts, so
// ".env" and ".env.<suffix>" with a valid suffix. Anything else in dir (".envrc",
// "env", a directory named ".env.d", ".env.", a suffix with an empty dot
// segment such as ".env.a..b", or a suffix with a space) is not an env file and
// is left out.
//
// Only names are returned, never contents. A missing or unreadable dir is an
// error. A symlink whose target resolves outside dir is skipped, and so is one
// that does not resolve to a regular file.
func List(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("list env files in %s: %w", dir, err)
	}
	out := []string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		normalized, err := NormalizeName(name)
		if err != nil || normalized != name {
			continue
		}
		real, err := envFileRealPath(dir, filepath.Join(dir, name))
		if err != nil {
			continue
		}
		if fi, err := os.Stat(real); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

// Load reads .env and .env.local from dir and returns their combined values.
//
// .env is read first and .env.local second, so a key in .env.local overrides
// the same key in .env. A missing file is not an error: its absence simply
// contributes no values. A file that exists but cannot be read IS an error.
//
// The returned map contains only file values. It does not include the process
// environment; the caller layers that on top (see Lookup).
func Load(dir string) (map[string]string, error) {
	out := make(map[string]string)
	for _, name := range []string{FileName, LocalFileName} {
		path := filepath.Join(dir, name)
		real, err := envFileRealPath(dir, path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, err
		}
		values, err := loadFile(real)
		if err != nil {
			return nil, err
		}
		for k, v := range values {
			out[k] = v
		}
	}
	return out, nil
}

// loadFile reads one dotenv file. A missing file yields no values and no
// error.
func loadFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	defer f.Close()
	values, err := Parse(f)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return values, nil
}

// Lookup returns the value of name, preferring the process environment over
// the file values.
//
// The precedence is process environment > .env.local > .env, so a value
// exported in the shell (or injected by CI) always beats the file, while
// .env.local still overrides the committed .env.
//
// A variable that is set but EMPTY counts as set: an empty value is a
// deliberate value, and treating it as missing would turn an intentional
// empty password into a confusing "not set" error.
func Lookup(name string, fileValues map[string]string) (string, bool) {
	if v, ok := os.LookupEnv(name); ok {
		return v, true
	}
	v, ok := fileValues[name]
	return v, ok
}
