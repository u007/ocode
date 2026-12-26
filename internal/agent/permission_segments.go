package agent

import (
	"encoding/json"
	"reflect"
	"regexp"
	"strings"

	"github.com/u007/ocode/internal/redact"
)

// shellStateBuiltins change the shell that later statements run in, so a line
// that uses one is not a plain sequence of commands.
var shellStateBuiltins = map[string]bool{
	"cd": true, "pushd": true, "popd": true, "export": true, "unset": true, "set": true,
	"shopt": true, "source": true, ".": true, "eval": true, "exec": true, "alias": true,
	"unalias": true, "trap": true, "readonly": true, "declare": true, "typeset": true,
	"local": true, "umask": true, "ulimit": true, "hash": true, "enable": true,
	"builtin": true, "command": true, "wait": true,
}

// shellKeywords open compound statements, which the split does not model.
var shellKeywords = map[string]bool{
	"if": true, "then": true, "else": true, "elif": true, "fi": true, "for": true,
	"while": true, "until": true, "do": true, "done": true, "case": true, "esac": true,
	"select": true, "function": true, "{": true, "}": true, "!": true, "[[": true, "time": true,
}

// fdDupRedirect matches a file-descriptor duplication (2>&1, >&2, 2>&-). It names
// no file, so it needs no target.
var fdDupRedirect = regexp.MustCompile(`^[0-9]*>&[0-9-]+$`)

// fileRedirectOp matches the redirect operators that take a target word.
var fileRedirectOp = regexp.MustCompile(`^(&|[0-9]*)>>?$|^<$`)

// digitRedirGlued matches a digit-prefixed redirect glued to the word before it
// (x2>f). The shell reads that as one word; the tokenizer splits it in two.
var digitRedirGlued = regexp.MustCompile(`\S[0-9]>`)

// bareWord matches a word the shell reads as itself, with no quoting needed.
var bareWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// hasUnquotedExpansion reports whether the shell would expand something in the
// command: a glob, brace, tilde, parameter, substitution or backslash outside
// quotes, or $ and backtick inside double quotes. An unquoted # is a comment to
// the tokenizer, so it counts too. Single quotes are literal.
func hasUnquotedExpansion(command string) bool {
	const unquoted = "*?[]{}~$`\\#"
	inSingle, inDouble := false, false
	for i := 0; i < len(command); i++ {
		c := command[i]
		switch {
		case inSingle:
			if c == '\'' {
				inSingle = false
			}
		case inDouble:
			switch c {
			case '\\':
				i++
			case '"':
				inDouble = false
			case '$', '`':
				return true
			}
		case c == '\'':
			inSingle = true
		case c == '"':
			inDouble = true
		case strings.IndexByte(unquoted, c) >= 0:
			return true
		}
	}
	return false
}

// quoteSegmentWord returns the text the shell reads as exactly w: bare when w
// needs no quoting, otherwise single-quoted, which keeps every character literal.
func quoteSegmentWord(w string) string {
	if bareWord.MatchString(w) {
		return w
	}
	return "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
}

// plainSegments returns the simple commands of a line that is a plain sequence:
// commands joined only by && or ;, each with at most redirects to a device path
// or a file-descriptor duplication. Each is returned as text rebuilt from its
// words and redirects, and that text must parse back to the same words. A line
// with a pipe, other redirect, substitution, subshell, background job, env prefix,
// shell-state builtin, compound statement or expansion returns ok=false, so a
// caller makes no claim about segments it cannot reproduce exactly.
func plainSegments(command string) ([]string, bool) {
	// The tokenizer accepts an unclosed quote as a word, but the shell rejects
	// the line outright. An odd count fails closed, escaped quotes included.
	if strings.Count(command, "'")%2 != 0 || strings.Count(command, `"`)%2 != 0 {
		return nil, false
	}
	if hasUnquotedExpansion(command) || digitRedirGlued.MatchString(command) {
		return nil, false
	}
	tokens, err := tokenizeShell(command)
	if err != nil {
		return nil, false
	}
	var segments []string
	var words, redirs []string
	flush := func() bool {
		text, ok := plainSegmentText(words, redirs)
		if ok {
			segments = append(segments, text)
		}
		words, redirs = nil, nil
		return ok
	}
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		switch {
		case tok.typ == tokWord:
			words = append(words, tok.value)
		case tok.typ == tokOp && (tok.value == "&&" || tok.value == ";"):
			if !flush() {
				return nil, false
			}
		case tok.typ == tokRedir && fdDupRedirect.MatchString(tok.value):
			redirs = append(redirs, tok.value)
		case tok.typ == tokRedir && fileRedirectOp.MatchString(tok.value):
			if i+1 >= len(tokens) || tokens[i+1].typ != tokWord || !isAllowedDevicePath(tokens[i+1].value) {
				return nil, false
			}
			redirs = append(redirs, tok.value+tokens[i+1].value)
			i++
		default:
			return nil, false
		}
	}
	if !flush() {
		return nil, false
	}
	return segments, true
}

// plainSegmentText rebuilds one simple command from its words and redirects.
// The text must parse back to the same command words and carry no env prefix.
func plainSegmentText(words, redirs []string) (string, bool) {
	if len(words) == 0 || shellStateBuiltins[words[0]] || shellKeywords[words[0]] {
		return "", false
	}
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = quoteSegmentWord(w)
	}
	text := strings.Join(quoted, " ")
	if len(redirs) > 0 {
		text += " " + strings.Join(redirs, " ")
	}
	back, err := parseShellCommandLine(text)
	if err != nil || len(back) != 1 || len(back[0].envVars) > 0 || !reflect.DeepEqual(back[0].cmdWords, words) {
		return "", false
	}
	return text, true
}

// judgeInterpreterSegment is the interpreter a bash line runs for the judge, and
// the text of the statement it was found in. The first statement decides exactly
// as before. When the first is not an interpreter, the one later segment of a
// plain line that is decides. Zero or several later interpreters give none, so
// the judge sees no interpreter block. The interpreter's RawCommand stays the
// whole line.
func judgeInterpreterSegment(command, workDir string) (*InterpreterExec, string, bool) {
	if ie, ok := classifyInterpreterExecution(command, workDir); ok {
		return ie, command, true
	}
	segments, ok := plainSegments(command)
	if !ok {
		return nil, "", false
	}
	var found *InterpreterExec
	var text string
	for _, seg := range segments {
		ie, ok := classifyInterpreterExecution(seg, workDir)
		if ok && ie.SourceMode != "remote" {
			if found != nil {
				return nil, "", false
			}
			found, text = ie, seg
			continue
		}
		// A statement before the interpreter runs first, so it must be known
		// read-only: a write there could create the file the interpreter runs.
		if found == nil && !readOnlyStatement(seg) {
			return nil, "", false
		}
	}
	if found == nil {
		return nil, "", false
	}
	found.RawCommand = command
	return found, text, true
}

// readOnlyStatementCommands are the commands a statement may run before a later
// interpreter. They print or read files, and plainSegments already refused any
// redirect to a file.
var readOnlyStatementCommands = map[string]bool{
	"cat": true, "ls": true, "echo": true, "head": true, "tail": true, "wc": true, "grep": true,
}

// readOnlyStatement reports whether one rebuilt statement runs only a read-only
// command.
func readOnlyStatement(seg string) bool {
	cmds, err := parseShellCommandLine(seg)
	return err == nil && len(cmds) == 1 && len(cmds[0].cmdWords) > 0 && readOnlyStatementCommands[cmds[0].cmdWords[0]]
}

// addRuleAllowedSegments tells the judge which statements of a multi-statement
// line the permission rules already allow. Each rebuilt segment is decided with
// persist off, so building the judge's state writes no permission rule. The
// caller passes the line only when no leading cd was folded, so the segments
// resolve from the directory the judge sees.
func (a *Agent) addRuleAllowedSegments(state map[string]any, command string, maskReg *redact.Registry) {
	segments, ok := plainSegments(command)
	if !ok || len(segments) < 2 {
		return
	}
	var allowed []string
	for _, seg := range segments {
		args, err := json.Marshal(map[string]string{"command": seg})
		if err != nil {
			a.emitDebug("perm", "rule_allowed_segments: marshal failed: "+err.Error())
			return
		}
		if a.permissions.decide("bash", args, false).Level == PermissionAllow {
			allowed = append(allowed, redactFileText(seg, maskReg))
		}
	}
	if len(allowed) == 0 {
		return
	}
	state["rule_allowed_segments"] = map[string]any{
		"note":     "ocode's fixed rules already allow these segments to run without asking",
		"segments": allowed,
	}
}
