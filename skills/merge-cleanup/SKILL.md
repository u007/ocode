---
name: merge-cleanup
description: Commit pending work, code review (low) and merge completed branches and worktrees into main or master, resolve merge conflicts, delete merged worktrees and local and remote branches, then report unfinished ones and follow up. Use for "merge all completed work", "clean up branches", "clean up worktrees", "delete stale branches", "what is still unmerged".
when_to_use: When the user asks to merge finished branches or worktrees into main/master, remove merged or stale branches and worktrees, or list unmerged work. Also triggered by "/merge-cleanup".
skip_advisor: true
---

# Merge and cleanup

Goal: finished work lands on the base branch, merged leftovers go away, unfinished work gets a follow-up.

## Hard rules

- Never run `git stash`, `git reset --hard`, `git checkout -- <file>`, `git restore`, `git clean`, `git branch -D`, `git worktree remove --force` or a force push of commits.
- Never merge, delete or push before the user confirms it in step 4.
- Never guess that a branch is complete. Show evidence; the user decides.
- If git reports `index.lock` exists, retry briefly, then report it. Never delete the lock.
- If git refuses a command, report the refusal. Do not escalate to a forcing flag.

## 1. Inspect the current checkout

1. Run `git status`. If a merge, rebase or cherry-pick is in progress, resolve it first (see "Conflicts") and continue it.
2. If files are uncommitted, review `git status --porcelain` and the diff.
3. If a file looks like a secret (`.env*`, keys, credentials) or a large artifact, ask before staging it.
4. Commit the rest on the current branch, with a message that describes the diff. If that branch is already merged into the base, switch to the base and commit there. A detached HEAD: ask for a branch name first.

This step covers the current checkout only. Uncommitted files in another worktree mean that work is unfinished: report them, do not commit them.

## 2. Find the base and refresh

1. Base is the target of `git symbolic-ref refs/remotes/origin/HEAD`; otherwise whichever of `main` or `master` exists. If both exist and `origin/HEAD` is unset, ask.
2. Run `git fetch --prune origin`. If it fails, stop: every verdict below would be stale. Skip remote steps only when the repo has no remote.
3. Compare: `git rev-list --left-right --count origin/<base>...<base>`.

## 3. Inventory

Collect, for every local branch, remote branch and worktree (exclude the base and `origin/HEAD`):

```bash
git worktree list --porcelain
git for-each-ref --sort=-committerdate --format='%(refname:short)|%(upstream:short)|%(upstream:track)|%(committerdate:short)|%(authorname)|%(subject)' refs/heads refs/remotes/origin
git branch --merged <base>
git branch -r --merged origin/<base>
git rev-list --count <base>..<branch>
git -C <worktree> status --porcelain --ignored
gh pr list --state all --limit 200 --json number,state,headRefName,baseRefName,headRefOid,isDraft
```

- If `gh` is unavailable, say PR state is unknown.
- If `ocode` is installed, run `ocode session ls` to find live sessions in worktrees.
- Map a local branch to its remote through `%(upstream)`, never by matching names.
- For each branch not merged by ancestry, run `git merge-tree --write-tree <base> <branch>`. Exit 1 means conflicts. If the first output line equals `git rev-parse <base>^{tree}`, its content is already in the base (squash or rebase).

Classify each item:

| Class | Test |
|---|---|
| Merged, local | tip is an ancestor of local `<base>` |
| Merged, remote | tip is an ancestor of `origin/<base>` |
| Content merged | not an ancestor, but the tree test passes or its PR is merged at the same head SHA |
| Candidate | unmerged, clean worktree or none, no live session, no draft PR, no WIP commits |
| Incomplete | dirty worktree, live session, draft or closed-unmerged PR, WIP commits, or open items in its plan or TODO.md |

Not safe to delete, even when merged:

- A dirty or locked worktree, or one with a live session.
- A worktree whose branch has no commits of its own and was created recently: it may be work about to start. Ask.
- Orchestrator checkouts (`.worktrees/orchestrator-*`). Ask.
- `main`, `master`, `develop`, `release/*`, the current branch.
- A remote branch with an open PR using it as head or base.
- A remote branch merged into local `<base>` but not yet into `origin/<base>`.

## 4. Report and confirm

Show these lists, newest first. If a list is long, show 20 rows at a time and give the total.

1. **Ready to merge**: candidates with commit count, last date, author, PR, conflicts yes/no.
2. **Ready to delete**: each worktree, local branch and remote branch, with the reason. List ignored files in a worktree (for example `.env`, local databases): removing the worktree destroys them.
3. **Content merged, not by ancestry**: deletion needs its own approval.
4. **Pending**: incomplete items with what is missing.
5. **Unpushed commits** on local `<base>` (`git log origin/<base>..<base>`), with authors.

Ask the user, then stop and wait:

- Which candidates are complete and should merge?
- Delete the listed items, including the remote branches?
- Push `<base>` to origin?

An approval covers only the items shown.

## 5. Review before merging

1. For each approved branch, run a code review at level `low`. Use the code review skill or command your harness has (`code-review low <branch>`, `/review`); otherwise review the diff yourself.
   - Also check what the merge would really change: `git diff <base> $(git merge-tree --write-tree <base> <branch> | head -1)`. A `<base>...<branch>` diff cannot show newer base code being undone. Every removed base line is a candidate reversal.
2. Do not pass `--fix`. The review only reports.
3. Show the findings per branch. If there are findings, ask the user: fix, merge as is, or hold the branch. Wait for the answer.
4. Apply approved fixes as new commits on that branch.

### No reversal without confirmation

A change is a reversal if it reverts a commit, removes or undoes code that the branch or `<base>` added, restores old behaviour, or drops one side of a conflict. This covers review fixes, conflict resolution and fixes for a broken build or test.

Before any reversal, show the files, the lines that would be lost, the commit that added them and the reason. Then wait for the user's confirmation. The approval to merge does not cover it. If the user declines, keep the code and hold the branch.

## 6. Merge

1. Switch to `<base>` (or work in the worktree that has it checked out).
2. Run `git merge --ff-only origin/<base>`. If histories diverged, run `git merge --no-ff origin/<base>`.
3. For each approved branch, one at a time: `git merge --no-ff <branch>`.
4. Resolve conflicts.
5. Run the project's build and tests as its CLAUDE.md, AGENTS.md or manifest defines them.
6. If a merge breaks them, fix it and commit the fix before the next branch. If you cannot, report it and keep that branch.

### Conflicts

- Read both sides and the commits that made them. Keep the intent of both. If that is impossible, it is a reversal (step 5).
- Never resolve a whole file with `-X ours`, `-X theirs` or `checkout --ours`/`--theirs`.
- Regenerate lockfiles and generated files with their tool.
- Never edit a committed migration; add a new one.
- If the two intents contradict each other, ask the user. `git merge --abort` is the way out.
- Before committing, run `git diff --check` and confirm no conflict markers remain.

## 7. Push and clean up

1. If the user approved the push: `git push origin <base>`. If rejected, fetch, merge and test again.
2. Fetch again and recheck each approved deletion, including merges done in step 6.
3. Worktree: `git worktree remove <path>`.
4. Local branch: confirm `git merge-base --is-ancestor <branch> <base>`, then `git branch -d <branch>`.
5. Remote branch: confirm `git merge-base --is-ancestor origin/<branch> origin/<base>`, then `git push origin --delete <branch>`. If the push to `<base>` did not happen, keep remote branches merged only locally.
6. Content merged items (separately approved only): `git branch -d` will refuse. Show the user the command and its tip SHA; run `-D` only on that explicit approval, the single exception to the hard rule.
7. Run `git worktree prune`.

Print each deleted branch with its tip SHA so it can be recreated.

## 8. Follow up

End with:

- **Done**: merged, conflicts resolved, deleted, pushed.
- **Failed or skipped**: with the error.
- **Pending**: each unmerged branch and worktree, its state, and one concrete next step (finish a named item, commit, rebase onto base, review a PR, abandon).

Ask which pending item to pick up next.
