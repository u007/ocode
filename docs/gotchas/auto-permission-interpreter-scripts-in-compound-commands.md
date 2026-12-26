---
type: Gotcha
title: 'Auto-Permission — Interpreter Scripts in Compound Commands'
description: 'Script detection must cover interpreter forms in compound commands; local imports ship under interpreter.imports and refuse the grant unless every code import is shown in full.'
resource: internal/agent/script_detection.go
tags:
  - security
  - permissions
  - auto-permission
  - interpreter
  - gotcha
timestamp: 2026-12-26T12:55:09Z
---
# Auto-Permission — Interpreter Scripts in Compound Commands

**Type:** Gotcha  
**Description:** Auto-permission script detection must cover interpreter and runner forms (python x.py, node x.js, bun run x.ts, uv run x.py, npx tsx x.ts) in compound commands. The structured interpreter path sees only the first command, so later scripts need the generic path. Local imports ship to the Jev judge under `interpreter.imports`, and a local code import the judge is not shown in full refuses the grant; a package such as `@/x` does not.  
**Tags:** security, permissions, auto-permission, interpreter, gotcha  

---

## The Problem

Bash auto-permission has two LLM paths:

1. **Structured interpreter path** (`classifyInterpreterExecution` → `askPermissionModelInterpreter`) reads the full script, returns a structured effect summary, and denies on truncation. It classifies only `cmds[0]`, so the interpreter must be the first command word.
2. **Generic path** (`askPermissionModel` + `buildPermissionContext`) shows the LLM "Executed custom script" sections gathered by `detectExecutedCustomScripts`. `verifyAutoGrant` refuses to auto-grant when any detected script is truncated.

`detectExecutedCustomScripts` used to `continue` on any interpreter or runner binary, assuming path 1 covered it. That holds only for the first command. In

```
cd app && python3 migrate.py
make build && node scripts/publish.js
ls && uv run cleanup.py
true && npx tsx scripts/seed.ts
```

the second and later scripts reached the generic path with **no script content and no truncation guard**. The LLM judged them by name alone.

## The Fix: script detection

`internal/agent/script_detection.go`:

- `stripScriptRunner` strips runner prefixes (`npx`, `bunx`, `uv run`, `poetry run`, `pipenv run`, `npm exec`, `pnpm exec`, `pnpm dlx`, `bun x`) and classifies the wrapped words.
- `interpreterScriptEntrypoint` extracts the script operand, mirroring the rules in `classifyInterpreterExecution`. Inline eval, `-m module`, deno built-in subcommands and the REPL have no script operand. Bun goes through `bunEntrypoint` so both paths share one rule. File probes win over package scripts, so a name that is both asks. Over-asking is deliberate.
- `isScriptInterpreter` is `interpreterLanguages` plus `extraScriptInterpreters` (php, lua, Rscript, julia, ts-node, pwsh). It is used for context detection only. The structured path's language list is unchanged.

Both `buildPermissionContext` and `verifyAutoGrant` consume `detectExecutedCustomScripts`, so interpreter scripts in compound commands are shown to the LLM and block auto-grant when truncated.

## Leading exports (Jev state builder only)

Before the Jev state builder classifies the interpreter, `interpreterClassifyCommand` (`internal/agent/permission_typesafe.go`) peels leading `export NAME=value` statements. A statement must end in `;`, `&&` or a newline, and contain no `$(`, backtick or redirection. Any other shape is left unpeeled. The peel only chooses the source and argv that travel with the request. The judge still receives the full command, and Decide routing is unchanged.

## Plain sequences: `rule_allowed_segments` and the one interpreter

`plainSegments` (`internal/agent/permission_segments.go`) splits a line that is only `&&` or `;` between simple commands. Each command may redirect only to a device path or a file-descriptor duplication. A pipe, other redirect, substitution, subshell, background job, env prefix, shell-state builtin, compound statement or unquoted expansion makes it not a plain sequence, and none of the below applies.

- **`rule_allowed_segments`** lists the segments the fixed permission rules already allow. Each is decided with persistence off, so building the state writes no rule. It is set only when the line has two or more segments, no leading `cd` was folded, and at least one segment is allowed.
- **`interpreter`** comes from a later segment when the first command is not an interpreter. Exactly one later interpreter sets it, with `RawCommand` still the whole line. Zero, or two or more, give no interpreter block. A segment whose source is remote does not count.

Both are information for the judge. The judge still decides the whole line. Measured on a six-part benign command, scores rose from 0.54–0.70 to 0.88–0.96. Harmful segments were still denied 10/10.

## Local imports: `interpreter.imports`

`walkLocalImports` (`internal/agent/permission_imports.go`) follows Python and JavaScript/TypeScript imports transitively, breadth-first. JS treats `./`, `../`, `.`, `..`, absolute `/` paths and `file:` URLs as local. Any other specifier, a bare name or an alias such as `@/x`, is a package and resolves to nothing. A Python relative import resolves from its package directory.

- Shown files ship under the Jev state key **`interpreter.imports`** as `{path, imported_by, truncated, text}`. They do **not** ship as `executed_scripts` and do **not** count against `max_context_sources`.
- Bounds: 24 KB total for all shown imports (`maxImportedSourceBytes`) and a 32-file walk (`maxImportTraversalFiles`). A file past either bound is listed under `_import_projection.not_shown`, not shown.
- `verifyAutoGrant` refuses (`truncatedImportedModuleReason`, `internal/agent/permission_imports.go`) when any existing local **code** import is not shown in full or resolves ambiguously. That covers: over the per-file ceiling (`maxInterpreterSourceBytes`, 48 KiB), past either bound, credential-named, a symlink, outside the allowed roots, unreadable or not text, a package directory, an unresolved relative import, an ambiguous JS specifier, or a `.node` module.
- Only `.json` is advisory. It is listed in `_import_projection` and does not refuse. A `.css` import is not inert: node's `require()` runs it as JavaScript, so it refuses like code. Installed packages and a missing absolute Python module are silent. A missing relative JS specifier (`./missing`) refuses, and so does a Python relative import that finds no file.
- The judge decides where a call goes, not the import statement. Measured: Jev denies when told a file is missing. A sample bun command scored 0.94–0.98 allow, and harmful imported files were denied 10/10.

## Environment and PATH settings (verifyAutoGrant)

Two more guards in `verifyAutoGrant` refuse an auto-grant for bash lines that set the environment. They run only when the judge answers ALLOW, and in sandbox mode also when the judge gates a static bash allow. They never turn a DENY or an Ask into a grant, and they change no static rule.

- **Interpreter environment** (`envRefusal`, `internal/agent/permission_imports.go`, reached from `truncatedImportedModuleReason`). It applies only when the line names an interpreter or runner, matched by the base name of any word, arguments included. It refuses when the line:
  - sets a name outside `harmlessEnv` (`CI`, `NO_COLOR`, `FORCE_COLOR`, `TZ`, `LANG`, `LC_ALL`, `NODE_ENV`, `PYTHONUNBUFFERED`, `PYTHONDONTWRITEBYTECODE`) with `NAME=value`, `export`, `declare`, `typeset`, `readonly`, or a bare name given to one of those. A standalone shell variable (no command after it) and `PATH` are not judged here;
  - sources a file (`source` or `.`) other than a virtualenv activate (see below), or turns on `set -a`;
  - uses an `env` option other than `-`, `-i`, `--ignore-environment`, `-0` or `--null`;
  - does not tokenize, and its text contains an interpreter name.

  A line that names no interpreter is not refused on these grounds.
- **PATH** (`pathEntryReason`, `internal/agent/permission_path_entries.go`, reached from `pathEntryVetoReason`). It applies to any line that sets PATH, interpreter or not. It refuses:
  - an entry that is empty (the current directory), relative, or cannot be resolved;
  - an entry that resolves into a temp dir, the project work dir or an extra writable root;
  - a `$` form other than exact `$NAME` or `${NAME}` with NAME `PATH`, `HOME` or `PWD`. A parameter operation such as `${HOME%/x}` leaves a `$` and refuses. `$PWD` refuses on a line that also runs `cd`;
  - `$HOME` and `~` once the command sets HOME in any form (`HOME=`, `export HOME`, `read HOME`, and so on), because HOME is then unknown;
  - a PATH set from a command substitution, and a line that does not tokenize while it names PATH.
  - a PATH write that is not a plain `PATH=` or `PATH+=`. `PATH+=` is checked entry by entry like `PATH=`. `PATH[0]=`, `PATH=(…)`, `read PATH`, `printf -v PATH`, `mapfile PATH`, `for PATH in`, `unset PATH` and `local PATH=` refuse. A read-only mention such as `echo PATH` does not.

  Fixed absolute directories, `~` and `$HOME` (while HOME is not set on the line), and a bare `$PATH` pass.
- **Sourced and eval'd code.** `eval`, and `source` or `.` of anything other than a virtualenv activate, make the line dynamic. The PATH guard then refuses it as "eval or source can set PATH", whether or not the line names PATH, so `source ./env.sh && ls` refuses. On a line that names an interpreter, the interpreter guard refuses the `source` too (`envSourceReason`).
- **Virtualenv activate exemption** (`venvActivateCheck` and `venvActivateOK`, `internal/agent/permission_venv_activate.go`, used by the shared env scan). A statement that is exactly `source F` or `. F` is exempt when:
  - F is one literal operand: no `$`, `~`, glob, backslash or leading `-`;
  - after symlinks are followed, F is a regular file named `activate` in a `bin` directory whose parent holds a regular `pyvenv.cfg`;
  - it lies inside the project work dir or an allowed extra root;
  - the line's cwd is known: no `cd`, or one leading literal `cd <dir> &&` (or `;`). `cd $X` and two `cd`s make no operand exempt.

  Only that statement is exempt. Every other statement is judged as before, so `source .venv/bin/activate && PATH=/tmp/x:$PATH python3 x.py` still refuses. Extra arguments or options, a redirect, a second sourced file, an expanded path, a symlink that leads outside the scope, an `activate` with no `pyvenv.cfg`, and a path outside the scope all refuse.

  **Known limit:** the contents of the activate file are not inspected. The exemption trusts only the location and the presence of `pyvenv.cfg`, so a virtualenv a cloned repo ships inside the project is trusted as written.

Tests: `TestEnvLoadingCommandsRefuseGrant`, `TestEnvScanRefusesUnlistedSettings` and `TestEnvScanAllowsHarmlessSettings` (`permission_env_guard_test.go`); `TestPathEntryRefusesUnsafeEntries`, `TestPathEntryAllowsFixedEntries`, `TestPathEntryVetoWiredIntoAutoGrant`, `TestPathEntryParameterOperationRefuses`, `TestPathEntryHomeSetInCommandRefuses` and `TestPathEntryAppendAndOpaqueWritesRefuse` (`permission_path_entries_test.go`); `TestVenvActivateSourceAllowed`, `TestVenvActivateExtraRootAllowed` and `TestVenvActivateSourceRefusals` (`permission_venv_activate_test.go`). All pass as of 2026-12-26.

## Rules

- Never assume the structured interpreter path covers a form. It sees only the first command, after the leading-export peel above. Any new "execute a local file" syntax must also be added to `detectExecutedCustomScripts`.
- Keep `interpreterScriptEntrypoint` and `classifyInterpreterExecution` in agreement. `TestDetectExecutedCustomScripts` and `TestVerifyAutoGrantDeniesTruncatedInterpreterScript` (`internal/agent/custom_script_test.go`) pin the shared rules.
- Imports are not scripts. Never ship an import as `executed_scripts` or count it against `max_context_sources`.
- The state view and the guard both come from `judgeImportView`. A change to one must reach the other, or the judge is shown a view the guard does not check.
- `cd` is not tracked: relative paths resolve against the agent's cwd, not the post-`cd` directory (pre-existing behaviour, applies to shell wrappers too).
- The installed-apps `ls` allow (`installedAppsSegment`, `internal/agent/permission_apps.go`) refuses any operand containing `$`, a backtick, `{}`, `*?[]`, `~` or `\`. The shell expands those before `ls` runs, so the literal word cannot be checked against the app roots. Such a listing asks.

## Related

- [Bash Control-Flow Loops Are Not Commands](bash-control-flow-loops-are-not-commands.md): control-flow keywords (`for`/`while`/`case`/`select`) leaking as command prefixes in `parseShellCommandLine`, causing benign loops to be refused by the LLM judge.
- [Auto-Permission Enforced Categories](../concepts/auto-permission-enforced-categories.md): the `executed_scripts` contract and the installed-app listing rule.
