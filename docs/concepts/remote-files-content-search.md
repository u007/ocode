---
type: Concept
title: 'Remote (SSH/WSL) Files-tab content search: one ripgrep run'
description: 'Remote Files-tab content search runs one ripgrep on the host: streamed, capped at 5000, literal by default, no time limit, killed on the host when abandoned. Only a missing rg is shown in the panel.'
resource: internal/server/handler_remote_files.go
tags:
  - remote
  - ssh
  - wsl
  - file search
  - content search
  - ripgrep
  - server
  - web
timestamp: 2026-12-05T12:49:48Z
---
# Remote (SSH/WSL) Files-tab content search: one ripgrep run

## What this page covers

For a remote project (`?host=`), the Files-tab content search runs ripgrep on the
remote host over SSH or WSL. It is not the local walk (`searchFiles`,
`handler_files.go:563`) and not the remote tree walk (`remoteWalkTree`). Both routes
dispatch on `hostParam(r)`:

| Route | Local handler | Remote handler |
| --- | --- | --- |
| `GET /api/files/search` | `HandleFileSearch` (`handler_files.go:728`) | `remoteFileSearch` (`handler_remote_files.go:1041`) |
| `GET /api/files/search/stream` | `HandleFileSearchStream` (`handler_search_stream.go:40`) | `remoteFileSearchStream` (`handler_remote_files.go:1102`) |

Routes: `internal/server/server.go:508-509`. Dispatch: `handler_files.go:732` and
`handler_search_stream.go:43`.

The paginated handler calls `remoteSearchFiles` (`handler_remote_files.go:70`), and the
stream handler calls `remoteSearchStream` (`:92`). Both end in `runRemoteSearch`
(`:110`), which builds one shell script with `remoteSearchCommand` (`:303`) and decodes
each output line with `parseRemoteSearchLine` (`:364`).

## Why ripgrep

The earlier remote search ran GNU grep. grep ignores `.gitignore`, so on a host with a
185 GB gitignored directory it walked everything, exceeded the 30 s exec bound, and the
UI showed "No matching content" because the error was dropped. Killing the local ssh
also left grep running on the host.

Decisions (user, 2026-12-02):

- **No grep fallback.** A host without `rg` fails the search and the Files panel shows
  install instructions.
- **No time limit.** The search runs until it completes, hits the cap, or is cancelled.
- **No per-subfolder parallel split.** Benchmarks showed no consistent win, and rg is
  already parallel.
- **Windows means WSL,** with rg installed inside the distro. SSH hosts are linux or
  darwin.

## The script

`remoteSearchCommand` emits one POSIX shell script:

1. `cd <parent> || exit 3; [ -d <base> ] || exit 3`. The root is checked, so a stale
   project path is an error, not an empty result. The directory is searched by its
   basename, so output paths are `<base>/rel` and `parseRemoteSearchLine` strips the
   prefix. A `.` or `/` root is refused (`handler_remote_files.go:309-314`).
2. `PATH` is extended by `remoteRipgrepPathSuffix` (`:31`: Homebrew, `/usr/local`,
   cargo, `~/.local`), then `command -v rg || exit 4`.
3. `rg --no-config -n --no-heading --with-filename --color never --line-buffered --max-filesize 1M`.
   `--no-config` stops a host `RIPGREP_CONFIG_PATH` from changing the output format.
   The 1 MiB limit matches the local `maxSearchFileSize` (`handler_files.go:276`), but the
   script hard-codes `1M`.

**Matching.**

- Literal by default (`-F`). The persisted per-project `.*` toggle switches to regex and
  drops `-F`.
- `-i` unless the search is case sensitive (`-s`). `-w` for whole words.
- rg receives only the first keyword. The extra keywords are AND filters that
  `runRemoteSearch` applies in Go with the same line matcher as the local walk
  (`:118-124`). They match the line text only, never the path.
- Extensions use `--type-add ocsearch:*.<ext>` with `-t ocsearch`, not `-g` includes. A
  `-g` include overrides `.gitignore`, so a gitignored file would come back.

**Filtering.**

- Default: rg respects `.gitignore` and skips hidden paths. Exclusion globs are
  `!node_modules`, `!vendor`, `!target`, `!.history` and `!.*`.
- `includeIgnored`: `--no-ignore --hidden`, and the default globs are dropped. This
  matches the local walk.
- Ignore patterns from the panel become `-g '!<pattern>'` (`:346-352`). A pattern that
  contains `/` is anchored to the base directory, because rg anchors `-g` globs to the
  working directory, which is the parent. These globs come after the defaults, since
  later globs win.

Each returned line's text is clamped to 2000 runes (`:380-383`). A line longer than
`remoteSearchMaxLine` (4 MiB, `:43`) ends the scanner. Matches already read are kept and
the failure is logged.

## Streaming, cap and cancellation

- **Results stream.** rg is line-buffered, so each match is emitted as its line arrives.
  `searchResultBatcher` (`handler_search_stream.go:134-169`) groups matches into
  `result` frames by batch size or interval. The stream ends with a `done` frame
  carrying `total`, `capped` and `truncated`.
- **Cap.** `maxSearchResults` is 5000 (`handler_files.go:279`). The stream's `limit`
  parameter can lower it (`searchStreamLimit`). Reaching the cap halts the search and
  sets `capped`.
- **No time limit.** `remoteSearchStream` has no deadline. The only bound is the wait for
  an exec slot (`remoteExecTimeout`, 30 s, `handler_remote_work.go:649`).
- **Halting kills rg on the host.** `halt` (`handler_remote_files.go:162`) closes ssh
  stdin for any cancel, cap or emit failure. The script holds stdin on fd 3 and runs
  `cat <&3` in the background. At EOF, `cat` exits, and a monitor loop kills rg within
  about a second. The local ssh process is killed after `remoteSearchHaltGrace` (3 s) in
  case the remote never reacts.

## Exit codes

The script ends with rg's own status (`wait $r; exit $s`). It is not masked by a pipe.
`runRemoteSearch` maps it (`handler_remote_files.go:240-264`):

| Exit | Meaning | Result |
| --- | --- | --- |
| 0 | matches | results |
| 1 | no matches | empty result, not an error |
| 2 | bad pattern, or a file unreadable | keeps matches already found and logs them; with none, an error |
| 3 | root missing or not a directory (also a failed `cd`) | error |
| 4 | no `rg` on the host | `remoteRipgrepMissingError` |
| other | transport | `remoteTransportError` |

## What the user sees

- A failed search sends an `error` SSE frame and **no** `done` frame, because a `done`
  would read as a complete, empty search. Matches already streamed stay on screen
  (`remoteFileSearchStream`, `handler_remote_files.go:1102`).
- Only the missing-rg error carries a code, `ripgrep-missing` (`searchFailureFrame`,
  `handler_remote_files.go:60`; `searchStreamError`, `handler_search_stream.go:23`). The
  Files panel (`web/src/components/Files/FileTree.tsx`, the `ripgrep-missing` branch)
  shows its message with install instructions.
- Every other failure is written to the Logs tab as `content search failed: host=… root=…`
  (`logRemoteSearchFailure`, `handler_remote_files.go:269`). Its `error` frame has a
  message but no code. The panel only clears its loading state for it and shows no
  notice.
- The paginated route (`HandleFileSearch`, `handler_files.go:732-745`) maps a missing rg
  and transport errors to 502. Other errors fall through to 400.

## Regex

Regex mode is first checked as Go RE2 by `compileFileSearchPattern`
(`handler_files.go:315`), then run by rg's own regex engine. A pattern that RE2 accepts
and rg rejects exits 2. That reaches the user only as a Logs entry, and as an error frame
when there are no matches.

## Known limitations

- Local content search still ignores `.gitignore`. Only the remote path uses rg's
  ignore rules.
- CI does not install ripgrep. Tests that run the real binary call `requireRipgrep` and
  skip when it is absent. The command-string and exit-path tests run everywhere.
- Not verified: WSL hosts, and the visual rendering of the Files-panel notice.

## Verified

On a real SSH host, 2026-12-02:

- A two-word query returned 80 matches in 4.3 s, with the first match at 1.4 s.
- An extension filter (`ts`) returned 969 matches in 0.2 s.
- A cancelled search with no matches and ignored files included left no rg process on the
  host.

## Tests

`internal/server/handler_remote_search_test.go`:

- `TestRemoteSearchCommandFindsMatchesAndSkipsHiddenDirs`: matches, hidden-dir skip, and
  the extension filter.
- `TestRemoteSearchCommandReportsMissingRoot`: a stale path exits 3.
- `TestRemoteSearchCommandRejectsDegenerateRoot`: `.` and `/` are refused.
- `TestRemoteSearchCommandKeepsTildeRoot`: a `~/` root is kept.
- `TestRemoteSearchCommandSelectsExtensionsByType`: extensions use `--type-add`.
- `TestRemoteSearchGitignoredFileStaysHiddenWithExtFilter`: the extension filter does
  not bring back gitignored files.
- `TestRemoteSearchAndKeywordMatchesLineTextNotPath`: extra keywords match line text only.
- `TestRemoteSearchStreamStopsAtCap`: the cap halts the search.
- `TestRemoteSearchCancelKillsRipgrepOnHost`: cancelling kills rg on the host.
- `TestRemoteSearchScriptFinishesWithStdinHeldOpen`: the script ends with stdin held open.
- `TestRemoteSearchCommandMissingRipgrepExitsFour`: no rg means exit 4.
- `TestRemoteSearchMissingRipgrepReportsAndLogs`: no rg is reported and logged.

## Cross-links

- [File tree walk: node budget, symlink budget, and truncation](./file-tree-walk-budget.md):
  the remote **tree walk** (`remoteWalkTree`), which is separate from content search.
- [File search result ordering: shortest path first](./file-search-shortest-path-ordering.md):
  content search is a deliberate ordering carve-out.
