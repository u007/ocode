// Package commandctx builds the LLM prompts behind the repo-analysis slash
// commands (/review, /learn, /doc-sync, /init, /mem-update) that need
// server-side context gathering — recent commits, pending diffs, docs.
//
// The logic lives here (not in internal/tui) so both the TUI and the
// web/desktop server can produce byte-identical prompts: the TUI calls it
// directly, and the server exposes it via GET /api/command-context/{name}.
// internal/tui must never import internal/server (import cycle through the
// remote-control bridge), so this package is the single source of truth.
package commandctx

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/u007/ocode/internal/gitexec"
)

// gitRun executes a git command in workDir and returns trimmed stdout. The
// child runs with GIT_OPTIONAL_LOCKS=0 so these ad-hoc prompt-building diffs
// never take the index lock away from the user's own git commands.
func gitRun(workDir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = workDir
	cmd.Env = gitexec.Env(workDir)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// ─── /review context ──────────────────────────────────────────────────────

// ReviewTarget represents what is being reviewed.
type ReviewTarget int

const (
	ReviewWorkingDir ReviewTarget = iota // git diff HEAD (uncommitted changes)
	ReviewFile                           // specific file(s)
	ReviewCommit                         // specific commit
	ReviewBranch                         // branch comparison
	ReviewPR                             // GitHub PR
)

// DetectReviewTarget analyzes the arguments to determine what to review.
func DetectReviewTarget(args []string) (ReviewTarget, string, string) {
	if len(args) == 0 {
		return ReviewWorkingDir, "", "uncommitted changes"
	}

	arg := args[0]

	// Check if it's a file path
	if strings.HasSuffix(arg, ".go") || strings.HasSuffix(arg, ".js") || strings.HasSuffix(arg, ".ts") ||
		strings.HasSuffix(arg, ".py") || strings.HasSuffix(arg, ".rs") || strings.HasSuffix(arg, ".java") ||
		strings.HasSuffix(arg, ".c") || strings.HasSuffix(arg, ".cpp") || strings.HasSuffix(arg, ".h") ||
		strings.Contains(arg, "/") || strings.Contains(arg, ".") {
		return ReviewFile, arg, fmt.Sprintf("file %s", arg)
	}

	// Check if it looks like a commit hash (7-40 hex chars)
	if isCommitHash(arg) {
		return ReviewCommit, arg, fmt.Sprintf("commit %s", arg)
	}

	// Check if it's a PR number
	if prNum := parsePRNumber(arg); prNum > 0 {
		return ReviewPR, arg, fmt.Sprintf("PR #%s", arg)
	}

	// Default: treat as branch name
	return ReviewBranch, arg, fmt.Sprintf("branch %s vs current", arg)
}

// isCommitHash checks if a string looks like a git commit hash.
func isCommitHash(s string) bool {
	if len(s) < 7 || len(s) > 40 {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// parsePRNumber extracts a PR number from a string like "#123" or "123".
func parsePRNumber(s string) int {
	s = strings.TrimPrefix(s, "#")
	var num int
	for _, c := range s {
		if c >= '0' && c <= '9' {
			num = num*10 + int(c-'0')
		} else {
			return 0
		}
	}
	return num
}

// ReviewContext gathers the context for the review based on the target.
func ReviewContext(target ReviewTarget, arg string, workDir string) (string, error) {
	switch target {
	case ReviewWorkingDir:
		return reviewWorkingDirContext(workDir)
	case ReviewFile:
		return reviewFileContext(arg, workDir)
	case ReviewCommit:
		return reviewCommitContext(arg, workDir)
	case ReviewBranch:
		return reviewBranchContext(arg, workDir)
	case ReviewPR:
		return reviewPRContext(arg, workDir)
	default:
		return "", fmt.Errorf("unknown review target")
	}
}

// reviewWorkingDirContext gets the diff for uncommitted changes.
func reviewWorkingDirContext(workDir string) (string, error) {
	var b strings.Builder

	// Get status
	statusOut, err := gitRun(workDir, "status", "--short")
	if err == nil && statusOut != "" {
		b.WriteString("## Git Status\n")
		b.WriteString(statusOut)
		b.WriteString("\n\n")
	}

	// Get staged diff
	stagedDiff, err := gitRun(workDir, "diff", "--cached")
	if err == nil && stagedDiff != "" {
		b.WriteString("## Staged Changes\n")
		b.WriteString(stagedDiff)
		b.WriteString("\n\n")
	}

	// Get unstaged diff
	unstagedDiff, err := gitRun(workDir, "diff")
	if err == nil && unstagedDiff != "" {
		b.WriteString("## Unstaged Changes\n")
		b.WriteString(unstagedDiff)
		b.WriteString("\n\n")
	}

	if b.Len() == 0 {
		return "", fmt.Errorf("no changes to review")
	}

	return b.String(), nil
}

// reviewFileContext gets the content and diff for a specific file.
func reviewFileContext(filePath string, workDir string) (string, error) {
	var b strings.Builder

	// Check if file exists and get its content
	fmt.Fprintf(&b, "## File: %s\n\n", filePath)

	// Get file diff if it has changes
	diff, err := gitRun(workDir, "diff", "--", filePath)
	if err == nil && diff != "" {
		b.WriteString("## Changes\n")
		b.WriteString(diff)
		b.WriteString("\n\n")
	}

	// Get staged changes for the file
	stagedDiff, err := gitRun(workDir, "diff", "--cached", "--", filePath)
	if err == nil && stagedDiff != "" {
		b.WriteString("## Staged Changes\n")
		b.WriteString(stagedDiff)
		b.WriteString("\n\n")
	}

	if b.Len() == len(fmt.Sprintf("## File: %s\n\n", filePath)) {
		return "", fmt.Errorf("no changes found for file %s", filePath)
	}

	return b.String(), nil
}

// reviewCommitContext gets the details and diff for a specific commit.
func reviewCommitContext(commitHash string, workDir string) (string, error) {
	var b strings.Builder

	// Get commit info
	logOut, err := gitRun(workDir, "log", "-1", "--format=fuller", commitHash)
	if err == nil {
		b.WriteString("## Commit Info\n")
		b.WriteString(logOut)
		b.WriteString("\n\n")
	}

	// Get commit diff
	diff, err := gitRun(workDir, "show", "--no-color", commitHash)
	if err == nil {
		b.WriteString("## Commit Diff\n")
		b.WriteString(diff)
		b.WriteString("\n\n")
	}

	if b.Len() == 0 {
		return "", fmt.Errorf("could not retrieve commit %s", commitHash)
	}

	return b.String(), nil
}

// reviewBranchContext gets the diff between current branch and another branch.
func reviewBranchContext(branchName string, workDir string) (string, error) {
	var b strings.Builder

	// Get current branch
	currentBranch, err := gitRun(workDir, "branch", "--show-current")
	if err == nil {
		fmt.Fprintf(&b, "## Comparing: %s → %s\n\n", branchName, currentBranch)
	}

	// Get diff between branches
	diff, err := gitRun(workDir, "diff", "--no-color", branchName+"...HEAD")
	if err == nil {
		b.WriteString("## Changes\n")
		b.WriteString(diff)
		b.WriteString("\n\n")
	}

	if b.Len() == 0 {
		return "", fmt.Errorf("could not retrieve diff for branch %s", branchName)
	}

	return b.String(), nil
}

// reviewPRContext gets the details for a GitHub PR.
func reviewPRContext(prArg string, workDir string) (string, error) {
	// Extract PR number
	prNum := parsePRNumber(prArg)
	if prNum == 0 {
		return "", fmt.Errorf("invalid PR number: %s", prArg)
	}

	// Try to get GitHub remote info
	remoteURL, err := gitRun(workDir, "remote", "get-url", "origin")
	if err != nil {
		return "", fmt.Errorf("could not determine GitHub remote: %w", err)
	}

	// Parse owner/repo from remote URL
	owner, repo := parseGitHubRemote(remoteURL)
	if owner == "" || repo == "" {
		return "", fmt.Errorf("could not parse GitHub owner/repo from remote: %s", remoteURL)
	}

	// This would integrate with the GitHub API in a real implementation
	// For now, return a placeholder
	return fmt.Sprintf("## PR #%d\n\nReview requested for %s/%s#%d\n\n(GitHub API integration would go here)", prNum, owner, repo, prNum), nil
}

// parseGitHubRemote extracts owner and repo from a GitHub remote URL.
func parseGitHubRemote(url string) (string, string) {
	// Handle SSH URLs: git@github.com:owner/repo.git
	if strings.HasPrefix(url, "git@github.com:") {
		path := strings.TrimPrefix(url, "git@github.com:")
		path = strings.TrimSuffix(path, ".git")
		parts := strings.Split(path, "/")
		if len(parts) == 2 {
			return parts[0], parts[1]
		}
	}

	// Handle HTTPS URLs: https://github.com/owner/repo.git
	if strings.Contains(url, "github.com") {
		path := strings.TrimPrefix(url, "https://github.com/")
		path = strings.TrimSuffix(path, ".git")
		parts := strings.Split(path, "/")
		if len(parts) == 2 {
			return parts[0], parts[1]
		}
	}

	return "", ""
}

// BuildReviewPrompt creates the prompt for the orchestrator
// (main LLM) to drive a grouped, notes-enabled code review
// and a final reconcile pass. The /review command no longer
// asks a single agent to review a diff end-to-end; it asks
// the orchestrator to:
//
//  1. Compute a SHARED BRIEF once: change set summary, caller
//     map, and any doc-rule digest the agents need. This is
//     context the orchestrator already has, so every agent
//     in the fan-out does not have to recompute it.
//  2. SPAWN a grouped fan-out via the `task` tool, with
//     `shared_notes: true`, partitioned by review dimension
//     (correctness, security, style, performance). For very
//     large diffs, partition by file instead — the brief
//     seeds the per-agent scope. Each agent emits cross-
//     agent-value findings to the bus and keeps own-report-
//     only findings in its own report.
//  3. RUN RECONCILE on the bus when the group finishes. The
//     orchestrator dedups, ranks severity, resolves
//     contradictions, and surfaces unreviewed partitions.
//
// The report keeps the SEVERITY/FILE/LINE/MESSAGE/SUGGESTION
// block shape. Nothing in Go parses it today: the TUI review
// overlay has no producer, so the shape is a readable output
// contract, not a parser contract.
func BuildReviewPrompt(target ReviewTarget, context string, description string) string {
	var b strings.Builder

	b.WriteString("Run a code review of the following changes using a grouped, notes-enabled fan-out.\n\n")
	fmt.Fprintf(&b, "## Review Target: %s\n\n", description)
	b.WriteString("## Changes to Review\n\n")
	b.WriteString(context)
	b.WriteString("\n\n")

	b.WriteString("## Workflow\n\n")
	b.WriteString("Drive this as a grouped fan-out — do NOT do the review end-to-end yourself.\n\n")
	b.WriteString("### Step 1 — Compute a shared brief ONCE\n\n")
	b.WriteString("Before spawning any agents, build a shared brief:\n")
	b.WriteString("- A one-paragraph change set summary.\n")
	b.WriteString("- A caller map for the modified symbols (who depends on them), with `file:line` for each caller.\n")
	b.WriteString("- Any doc-rule digest the agents need (e.g. the project's API conventions).\n")
	b.WriteString("- For every changed hunk: its `file:start-end` range and its `logic`/`non-logic` tag. When unsure, tag `logic`. A changed constant or default is `logic`.\n")
	b.WriteString("- Intent of each logic change: one plain sentence per logic change saying what the code now does and why the author likely wants it. Judge each change against this intent, never against the code it replaced. A difference from the previous code is not a defect, and the author may want exactly that logic.\n")
	b.WriteString("This is context the agents will all need; compute it once and seed it. Agents must still re-read the cited lines before reporting (evidence gate).\n\n")

	b.WriteString("### Step 2 — Spawn a grouped fan-out with shared_notes: true\n\n")
	b.WriteString("Use the `task` tool to dispatch all agents in ONE parallel batch. Each call must set:\n")
	b.WriteString("  shared_notes: true\n")
	b.WriteString("2+ subagent calls with shared_notes in the same batch become a group; a single call has nobody to coordinate with and gets no bus.\n\n")
	b.WriteString("Partition by review dimension. For a typical small diff:\n")
	b.WriteString("- one agent on correctness (logic errors, missing nil checks, off-by-one, panic paths),\n")
	b.WriteString("- one agent on security (auth bypass, secret leakage, injection, unsafe input),\n")
	b.WriteString("- one agent on style and API consistency,\n")
	b.WriteString("- one agent on performance and resource use.\n\n")
	b.WriteString("Route agents by hunk tag: if a file's changed hunks are all tagged `non-logic`, send it only to the style and API consistency agent — do not run Correctness, Security, or Performance on it.\n")
	b.WriteString("For very large diffs (>2000 lines) partition by file instead, grouping files by the caller map so no agent scans every file. Pass each agent a short brief describing its dimension and the file(s) it owns.\n\n")
	b.WriteString("Each agent must:\n")
	b.WriteString("- Emit cross-agent-value findings to the bus as <oc-note at=\"symbol-or-snippet\">caveman text</oc-note>. Every note must carry `file:line`, the quoted line, and the concrete case it proves.\n")
	b.WriteString("- Keep own-report-only findings in its own final report.\n")
	b.WriteString("- Treat received notes as LEADS, not facts — verify against the actual code.\n")
	b.WriteString("- Resolve leads that turn out to be wrong with <oc-resolve ref=\"N\"/>.\n\n")

	b.WriteString("### Step 3 — Reconcile the bus\n\n")
	b.WriteString("When the group finishes, run reconcile on the bus:\n")
	b.WriteString("- Dedup exact-duplicate notes (keep all authors in provenance).\n")
	b.WriteString("- Resolve contradictions (cluster by file/symbol, decide severity).\n")
	b.WriteString("- For a contradiction you cannot settle from notes alone, spawn ONE focused verify agent that re-reads the actual code (medium tier acceptable, narrow scope).\n")
	b.WriteString("- Flag any partition whose agent failed or was cancelled as UNREVIEWED — never imply full coverage when an agent died.\n")
	b.WriteString("- Tag every finding: exactly one `[logic]` or `[non-logic]` as the first token of MESSAGE. Never merge a logic finding into a non-logic one.\n")
	b.WriteString("- A finding whose suggested fix would undo a logic change in the diff (restore removed or replaced logic, or invert a condition, default, branch order or comparison the change made) also gets `(reversal)` right after the tag. Tag it even when the fix is for a real bug. It is always `[logic]`.\n")
	b.WriteString("- A reversal needs a concrete case showing the new logic gives a wrong result against the change's intent (input X gives B; intent is A). Without that case, drop it. If the change matches its intent, propose a fix that keeps the change, never an undo.\n")
	b.WriteString("- A finding whose suggested fix changes runtime behaviour without undoing a change in the diff gets `(changes-logic)` instead. A fix that changes no behaviour (a test, comment, rename or pure refactor) gets neither marker. Never both. Mark by what the SUGGESTION does, not by the finding's tag.\n")
	b.WriteString("- Every finding marked `(reversal)` or `(changes-logic)` also lists the logic its fix changes: one `+ Adds: …` line per behaviour the fix adds and one `- Removes: …` line per behaviour it removes, in plain words. Replaced logic gets both lines. Unmarked findings have no such list.\n")
	b.WriteString("- Put every `(reversal)` finding in one group at the END of Findings, after all others, and renumber across both groups. Within each group keep severity order, with `[logic]` before `[non-logic]`.\n")
	b.WriteString("- Recount the summary: `Changes-logic: J of M findings.` (J = count of (changes-logic)), `Reversal-related: K of M findings.` and `Logic-related: N of M findings.` (K = count of (reversal), N = count of [logic]), after dedup and regrouping; never copy a sub-agent's count.\n\n")

	b.WriteString("## Output Format\n\n")
	b.WriteString("After reconcile, emit the report in this exact format.\n\n")
	b.WriteString("### Summary\n")
	b.WriteString("[Overall summary of findings — what was reviewed, the overall verdict, and any UNREVIEWED partition. End with: \"Changes-logic: J of M findings.\" then \"Reversal-related: K of M findings.\" then \"Logic-related: N of M findings.\"]\n")
	b.WriteString("Changes-logic: J of M findings.\n")
	b.WriteString("Reversal-related: K of M findings.\n")
	b.WriteString("Logic-related: N of M findings.\n\n")
	b.WriteString("### Findings\n")
	b.WriteString("One entry per finding in this shape:\n")
	b.WriteString("SEVERITY: [error|warning|info|suggestion]\n")
	b.WriteString("FILE: [file path]\n")
	b.WriteString("LINE: [line number or 0]\n")
	b.WriteString("MESSAGE: [logic|non-logic] [(reversal)|(changes-logic)] [(pre-existing)] [description]\n")
	b.WriteString("SUGGESTION: [suggested fix, if applicable]\n")
	b.WriteString("FIX LOGIC: (only on marked findings)\n")
	b.WriteString("+ Adds: [behaviour the fix adds]\n")
	b.WriteString("- Removes: [behaviour the fix removes]\n")
	b.WriteString("Rules for MESSAGE: the tag is first; `(reversal)` only after a `[logic]` tag; `(pre-existing)` for a bug this diff did not introduce.\n\n")
	b.WriteString("### Logic Changes\n")
	b.WriteString("Always the last section. One short bullet per behaviour the diff adds or changes, marked `Added` or `Changed`, in plain words a non-author can follow. No file paths, line numbers, symbol names or code. Only logic hunks; leave out renames, formatting, comments, docs, test-only edits. If nothing changes behaviour, write `No logic changes.`\n\n")
	b.WriteString("Focus the final reconciled report on:\n")
	b.WriteString("- Behavioral bugs and logic errors\n")
	b.WriteString("- Security vulnerabilities\n")
	b.WriteString("- Performance issues\n")
	b.WriteString("- Code style and best practices\n")
	b.WriteString("- Missing error handling\n")
	b.WriteString("- Potential edge cases\n\n")
	b.WriteString("Return only the final reconciled report as your output.\n")
	return b.String()
}

// ─── Convenience entrypoints ──────────────────────────────────────────────

// Review assembles the full /review prompt for the given arguments.
func Review(workDir string, args []string) (string, error) {
	target, arg, description := DetectReviewTarget(args)
	ctx, err := ReviewContext(target, arg, workDir)
	if err != nil {
		return "", err
	}
	return BuildReviewPrompt(target, ctx, description), nil
}
