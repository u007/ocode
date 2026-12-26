package agent

import (
	"os"
	"path/filepath"
	"strings"
)

// venvActivateCheck returns the test for a sourced operand: whether it is the activate
// script of a virtualenv inside the project or an allowed root, read from the line's
// cwd. An unknown cwd refuses every operand.
func venvActivateCheck(items []envItem, workDir string, roots []string) func(string) bool {
	cwd, ok := activateCwd(items, workDir)
	if !ok {
		return func(string) bool { return false }
	}
	scope := append([]string{workDir}, roots...)
	return func(operand string) bool {
		full := operand
		if !filepath.IsAbs(full) {
			full = filepath.Join(cwd, operand)
		}
		return venvActivateOK(full, scope)
	}
}

// activateCwd is the directory the line's commands run in. Only a line with no cd, or
// one leading `cd <literal> &&` (or `;`), has a known cwd.
func activateCwd(items []envItem, workDir string) (string, bool) {
	if workDir == "" {
		return "", false
	}
	cds := 0
	for _, it := range items {
		if !it.op && !it.redir && (it.word == "cd" || it.word == "pushd") {
			cds++
		}
	}
	if cds == 0 {
		return workDir, true
	}
	if cds > 1 || len(items) < 3 {
		return "", false
	}
	first, dir, sep := items[0], items[1], items[2]
	if first.op || first.redir || first.subst || first.word != "cd" {
		return "", false
	}
	if dir.op || dir.redir || dir.subst || !literalOperand(dir.word) {
		return "", false
	}
	if !sep.op || (sep.opText != "&&" && sep.opText != ";") {
		return "", false
	}
	if filepath.IsAbs(dir.word) {
		return dir.word, true
	}
	return filepath.Join(workDir, dir.word), true
}

// literalOperand reports whether a word is plain text: no expansion, glob, tilde,
// escape or option form.
func literalOperand(word string) bool {
	return word != "" && !strings.HasPrefix(word, "-") && !strings.ContainsAny(word, "$`*?[]{}~\\")
}

// isVenvSource reports whether a statement is exactly `source F` or `. F` with one
// literal operand that venvOK accepts. Arguments, redirects, prefixes and
// substitutions make it not exempt.
func isVenvSource(stmt []envItem, venvOK func(string) bool) bool {
	if len(stmt) != 2 {
		return false
	}
	name, operand := stmt[0], stmt[1]
	if name.op || name.redir || name.subst || (name.word != "source" && name.word != ".") {
		return false
	}
	if operand.op || operand.redir || operand.subst || !literalOperand(operand.word) {
		return false
	}
	return venvOK(operand.word)
}

// venvActivateOK reports whether path, after following symlinks, is a virtualenv's
// activate script: a regular file named activate in a bin directory whose parent holds
// pyvenv.cfg, and inside one of scope.
func venvActivateOK(path string, scope []string) bool {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || filepath.Base(resolved) != "activate" {
		return false
	}
	bin := filepath.Dir(resolved)
	if filepath.Base(bin) != "bin" {
		return false
	}
	if fi, err := os.Stat(resolved); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	if fi, err := os.Stat(filepath.Join(filepath.Dir(bin), "pyvenv.cfg")); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	for _, root := range scope {
		if root == "" {
			continue
		}
		r, err := filepath.EvalSymlinks(root)
		if err != nil {
			r = filepath.Clean(root)
		}
		if pathUnderRoot(resolved, r) {
			return true
		}
	}
	return false
}
