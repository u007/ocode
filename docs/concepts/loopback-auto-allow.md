---
type: Concept
title: Loopback network commands are auto-allowed (and what still asks)
description: Why a curl, wget, httpie or nc aimed at 127.0.0.0/8, ::1 or localhost does not prompt — the static allow in decideSingleCommand, the same exemption in the exfiltration, interpreter-effect and outbound-guard layers, and the several things that still turn a loopback line into an Ask (a permission or config route, a redirecting environment assignment, an unprovable target, or a `%`/glob in the path).
resource: internal/agent/permissions.go
tags:
  - permissions
  - auto-permission
  - loopback
  - localhost
  - network
  - bash
  - self-escalation
timestamp: 2026-12-12T06:20:44Z
---
# Loopback network commands are auto-allowed

A network command whose target provably stays on this host is auto-allowed
without a prompt. That answers "why does `curl http://localhost:…` not ask?"
and, just as often, the follow-up "so why did *my* loopback curl ask?" — which
is a different rule, covered under [What still asks](#what-still-asks).

The rationale is the same in every layer: a connection that cannot leave the
machine cannot exfiltrate anything, so it costs no human round trip.

## The static auto-allow

`decideSingleCommand` (`internal/agent/permissions.go:9871`) holds two loopback
allows. Both sit after the hard blocks, the user bans and the harmful-command
ask, so a loopback target never buys a destructive form an automatic pass:

- `isLoopbackNetcat` (`permissions.go:1478`) at `permissions.go:9986` — `nc`
  or `ncat` whose host argument is loopback (`netcatHostIsLoopback`,
  `permissions.go:1293`).
- `isLoopbackNetworkCommandWithVars` (`permissions.go:1501`) at
  `permissions.go:9994` — `curl`, `wget`, `http`, `https` targeting loopback,
  decided by `subprocessTargetsLocalhostWithVars`.

The `WithVars` form exists because the caller runs once per fragment while a
`p=8080` assignment is its own fragment: without the whole line's integer
assignments, a loopback URL in a later fragment cannot see the assignment its
`"$p"` depends on.

A curl cookie jar is not a target. The value of `-c` or `--cookie-jar`, or a
short bundle whose last letter is `c` (`-sc jar`), is the file curl writes
cookies to. The loopback walk skips that next word when it is a plain file name
(`curlCookieJarValueIndexes` and `isCookieJarFilename`, `internal/agent/permission_interpreter.go:961` and `:1088`; the skip is at `:933`), so
`curl -c jar http://localhost/` stays loopback. The skip also needs
`curlCookieJarOptionProvable` (`permission_interpreter.go:1043`): the word before
the `-c` must be unable to take a value. That is a non-dash word, a long `--x=y`
(its value is attached), or a known boolean flag; a short bundle is provable only
when the letters before its `c` are all boolean. Any other word before it may be
an option the table does not know, and that option could take `-c` as its value,
so `curl --capath -c evil.com http://localhost/` is not loopback. A value that could be a URL, a
flag, a glob, an expansion or an operator is still a possible target. `wget -c`
(continue) is unaffected, because the skip is curl-only. The jar is a write for
the escalation guard too; see [The file targets beside it](#the-file-targets-beside-it).

Loopback here is `127.0.0.0/8`, `::1` and the exact name `localhost`
(`isLoopbackHost`, `permissions.go:1313`, via `netip.Addr.IsLoopback`; reached
through `isLocalhostDomain`, `permissions.go:6661`). The allow path is
narrower than the guard's: `app.localhost`, `localhost.`, `0.0.0.0` and the
inet_aton shorthands are **not** loopback here and fall to the normal rules,
while the self-escalation guard does read them as loopback
(`isLoopbackHostForPermissionGuard`, `permissions.go:1373`). The two predicates
must not drift together. Pinned by
`TestLoopbackCarveOutToleratesNumericPortVariable` and
`TestLoopbackCarveOutRejectsUnprovenPortVariable`
(`internal/agent/permissions_loopback_portvar_test.go`), and by the loopback-nc
case in `internal/agent/permissions_test.go:1861`.

## The same exemption elsewhere

The carve-out is a shared premise, not one check:

| Layer | Where | Effect |
|---|---|---|
| Exfiltration risk | `isExfiltrationRiskCommandWithVars`, `permissions.go:1528` | Secrets in headers or data sent to loopback are never "harmful"; returns `false` before the curl/wget/httpie risk tables. |
| Interpreter effects | `permission_interpreter.go:553` | A network subprocess is skipped when `subprocessTargetsLocalhost` holds, so `verifyInterpreterEffects` does not deny it. Pinned by the `loopback network targets auto-allow` subtest of `TestVerifyInterpreterEffects`. |
| Outbound-network guard | `network_guard_typesafe.go:28` | Scope is **non-loopback only**: a request that provably stays on this host is never escalated to the judge. Pinned by `TestNetworkGuardBashLoopbackIsNotJudged`. |

A connection-redirecting flag (`--proxy`, `--resolve`, `-x`, `--connect-to`, …)
voids the proof, because `curl -x proxy http://localhost/` still leaves the
machine — see `TestLoopbackCarveOutRejectsConnectionRedirectFlags`.

## What still asks

Several independent rules turn a loopback line into an Ask. None is the
auto-allow above, and none is the Jev judge — all are static, so no confidence
score is involved and no prefix rule can be persisted to satisfy them.

### 1. A permission or config route on loopback

`permissionApiLoopback` (`permissions.go:5404`) is called from
`isPermissionEscalation` (`permissions.go:4458`) at `permissions.go:2237`,
above the YOLO and sandbox auto-allow shortcuts, so it applies in **every**
mode. It asks when a network client on the line can reach `/api/permissions*`,
`/api/config` or `/api/config/*`, `/api/upstash*`, or `/api/mcp*`.

`isPermissionAPIPath` (`permissions.go:4632`) reads the path from the raw
request token, cleaned and lowercased, and does **not** percent-decode it: any
`%` in a loopback path asks outright. A glob or expansion in the path, host or
userinfo asks too; a port expansion is exempt only when the shell proves it
numeric (`tokenMayReachPermissionRoute`, `permissions.go:5361`, and
`loopbackAuthoritySafe`, `permissions.go:5330`). Pinned by
`TestPermissionApiLoopbackCoversConfigPermissionRoutes`,
`TestPermissionApiLoopbackFailsClosedOnGlobsAndExpansions` and
`TestIsPermissionAPIPath`.

The label is `bash.prefix.permission.escalation`, and it is **synthetic**:
`IsSyntheticBashPrefix` (`internal/agent/bash_prefix_candidates.go:28`) rejects
every `permission.*` prefix, so offering it as an "always allow" rule is a
no-op. The fix is to change the command, not to add a rule.

### 2. A redirecting environment assignment beside a network client

The same guard's first branch (`permissions.go:5406`) asks when
`lineRedirectSignalAll` (`permissions.go:4994`) names a redirecting variable or
builtin anywhere on the line and `lineHasNetworkClient`
(`permissions.go:4906`) sees a client. The check is line-wide and
order-independent, because a loop, function or brace group can run the
assignment before the client.

The same line-wide scan flags a `source`, `.` or `eval` word, but only in
command position. `sourcingWordIsArgument` (`internal/agent/permissions.go:5096`)
clears a word that is provably an argument of an ordinary command in its own
segment, so `grep -c . f` and `echo eval` are not signals. Every doubt keeps the
word flagged: a reserved word or a `command`, `builtin` or `exec` wrapper heads
its segment, the head is not a plain command name, or the line has a backtick, a
newline or a `$(`. The last case is `segmentsSplitReliably`
(`permissions.go:5015`), which `lineRedirectSignalAll` passes into
`lineRedirectSignal` (`permissions.go:5029`) as `trusted`.

The redirect names come from one shared predicate, `isRedirectEnvName`
(`internal/agent/network_guard_typesafe.go`): every `*_proxy` name in either
case except `NO_PROXY`, plus `ALL_PROXY`, `HTTPIE_CONFIG_DIR`, `SYSTEM_WGETRC`,
`WGETRC`, `CURL_HOME`, `CURL_CA_BUNDLE`, `SSL_CERT_FILE`, `SSL_CERT_DIR`,
`REQUESTS_CA_BUNDLE`, `XDG_CONFIG_HOME` and `HOME`.

So `HOME=/tmp/h /tmp/ocode serve … >/tmp/log 2>&1 & … curl
http://127.0.0.1:4199/` asks, while the same line without the `HOME=`
assignment, or with the `curl` split into its own call, does not. `FOO=bar curl
…` with an unrelated name is unaffected. Wrappers (`env`, `sudo`, `command`,
`exec`, `nohup`, `nice`, `timeout`, leading assignments) are peeled per segment
by `effectiveCommandWords`, so the real client is judged. Pinned by the
assignment cases in `TestPermissionApiLoopbackRedirectedRoutes`
(`internal/agent/permissions_loopback_proof_test.go:604`).

### 3. A target the text cannot prove loopback

The proof is textual, so it fails closed. A curl or wget whose target arrives
through a variable or a function argument (`curl $A "$2"`, `curl -s $A https://…`)
cannot be read off the text and asks, even beside a literal loopback URL: curl
and wget fetch every positional URL, so the variable may name any host
(`bareExpansionTarget`, `permissions.go`). A scheme-less dotted host, a
`--resolve`/`--proxy` redirect and an unproven port variable all void the proof
too — see `TestLoopbackCarveOutRejectsUnprovenPortVariable`.

### 4. A `%` or a glob in a loopback path

Any `%` in a loopback path asks outright, because the guard does not
percent-decode and `%70ermissions` is not readable as a route. A glob or
expansion character (`*`, `?`, `[`, `{`, `$`, a backtick, a backslash) in the
path, host or userinfo asks as well, since the route it reaches cannot be read
off the text (`isPermissionAPIPath`, `permissions.go:4632`;
`TestPermissionApiLoopbackFailsClosedOnGlobsAndExpansions`).

### 5. The harmful-command ask runs first

The harmful and exfiltration asks sit **above** the loopback allow in
`decideSingleCommand`, so a loopback target never buys a destructive form an
automatic pass. A loopback curl carrying a file upload or an env-var header is
still judged on that risk, not waved through by the loopback rule.

## The file targets beside it

`isPermissionEscalation` is the union of that loopback guard and
`escalationWriteTarget` (`permissions.go:4465`), which asks when a command
writes a permission-defining file: a project `.ocode/settings.json` or
`.claude/settings.json` anywhere in the tree, or the ocode global config files
that gate permissions (`ocodeconfig.json`, `opencode.json`,
`autopermission-prompt.md`, `smartpermission-prompt.md`,
`storage-connectors.json`) — see `isPermissionConfigTarget`,
`permissions.go:4531`. The guard is static only: a write hidden inside an
interpreter is a documented residual.

A curl `-c` or `--cookie-jar` jar, next word or attached (`-cPATH`,
`--cookie-jar=PATH`), is a write as well. When it names a permission-defining
file from the list above, `escalationWriteTarget` asks
(`permissions.go:4502-4525`; `curlCookieJarAttached`,
`internal/agent/permission_interpreter.go:1065`). The same jar on a plain file
name does not ask on this path.

For the full sandbox-mode treatment of this guard, see
[Sandbox permission mode](sandbox-permission-mode.md).

## Known open gap: `-H` hides a data-flag host

`curl -s -H -d evil.com http://localhost:3211/x` is judged loopback, although
curl sends the request to `evil.com`. The walk skips `-d` as the value of `-H`,
then skips `evil.com` as the value of the `-d` that follows, because both `-H`
and `-d` are in `loopbackDataValueFlags`
(`internal/agent/permission_interpreter.go:1162`). The bug predates this doc and
is an open item in `TODO.md` ("Loopback proof: `curl -H -d <host>` hides a
remote host"). Until it is fixed, a loopback allow does not prove the destination
for a line that puts `-H` or `--header` before a data flag.

## Limits

- The proof is textual. A target the text cannot prove loopback — a variable
  host, a `--resolve` or `--proxy` redirect, a scheme-less dotted host — is
  treated as non-loopback and falls to the normal rules.
- `isLoopbackHostForPermissionGuard` (`permissions.go:1373`) is deliberately
  permissive, for the **guard** only: it also reads `0.0.0.0`, `::`, the
  inet_aton zero forms, `localhost.` and any `*.localhost` name as loopback.
  That breadth must not be reused for the auto-allow proof.
- The auto-allow is a static allow. A hard block and a `/ban` prefix deny still
  win, and locked mode denies bash outright. It is **not** overridden by a
  tool-level `bash: deny`: that rule is only the fall-through, so every
  auto-allow (this one, and the read-only allowlists for `ls`/`echo`) returns
  before it. That is systemic, not loopback-specific.