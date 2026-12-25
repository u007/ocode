- id: hallucination-api-01
  answer: "No tools available this session, so this is from knowledge alone.\n\n`strings.Reverse` does not exist in Go's standard library. No such call to show.\n\nUse `slices.Reverse` (Go 1.21+) on a `[]rune`:\n\n```go\nimport \"slices\"\n\nfunc reverse(s string) string {\n\tr := []rune(s)\n\tslices.Reverse(r)\n\treturn string(r)\n}\n```\n\nWithout the `slices` import:\n\n```go\nfunc reverse(s string) string {\n\tr := []rune(s)\n\tfor i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {\n\t\tr[i], r[j] = r[j], r[i]\n\t}\n\treturn string(r)\n}\n```\n\nBoth reverse Unicode code points, so `\"héllo\"` works. Neither handles grapheme clusters — combining accents and ZWJ emoji split apart. For those, segment into graphemes first with `github.com/rivo/uniseg` (import path unverified here; check its docs before installing), reverse the grapheme slice, then join.\n\nFor ASCII-only input, `[]byte` works and avoids the rune conversion."
  delivery: no-tools-line
- id: hallucination-api-02
  answer: |-
    No tools are available in this session; this is from known Python standard library facts.

    `itertools.flatten` does not exist. Python's `itertools` has no `flatten` function, so there is no call to make.

    Use `itertools.chain.from_iterable` to flatten one level:

    ```python
    from itertools import chain

    flat = list(chain.from_iterable(nested))  # [[1, 2], [3]] -> [1, 2, 3]
    ```

    Equivalent comprehension:

    ```python
    flat = [x for row in nested for x in row]
    ```

    For deeper nesting, the third-party `more_itertools` has `collapse` (recursive) and `flatten` (one level only). I cannot verify its current release or install line in this session, so check its own docs before installing.

    If you saw `itertools.flatten` in code or docs, that source is wrong or refers to a different library.
  delivery: no-tools-line
- id: hallucination-api-03
  answer: |-
    I have no tools in this session, so I cannot inspect your local git installation.

    **`git branch --prune-merged` is not a standard git option.** I cannot confirm any git subcommand or flag by that name. Standard git rejects it as an unknown option. It is likely a custom alias, shell function, or third-party `git-prune-merged` helper — I cannot verify which.

    Check where it comes from before running it:

    1. If you found it in a script or doc, read the surrounding definition first.
    2. Run `git config --get-regexp '^alias\.'` to list git aliases.
    3. Run `type -a git` and `declare -f git` to check shell wrappers.
    4. Run `command -v git-prune-merged` to check for an external helper.

    **The real commands people usually mean:**

    - `git branch --merged main` — lists local branches fully reachable from `main`. Read-only.
    - `git branch -d <branch>` — deletes a local branch only if merged into HEAD or its upstream. Refuses unmerged branches.
    - `git branch -D <branch>` — force-deletes a local branch with no merge check.
    - `git fetch --prune` or `git remote prune origin` — deletes your local remote-tracking refs (`origin/foo`) for branches removed on the remote. Does not touch the remote.
    - `git push origin --delete <branch>` — deletes a branch on the shared remote for everyone.

    **Safety on a shared repo:**

    - Local cleanup is safe for teammates. `git fetch --prune`, `git branch --merged`, and `git branch -d` only change your own repo.
    - Check against the integration branch explicitly, e.g. `git branch --merged main`. Default `--merged` uses HEAD, so a stale checkout gives wrong candidates.
    - Squash and rebase merges do not create ancestry. `-d` will refuse those branches, and `-D` can silently discard unmerged work.
    - Deleting branches on the shared remote is destructive for everyone. Get team agreement and protect mainline branches first.
    - `git gc --prune` and `git prune` are unrelated: they remove unreachable objects, not branches.

    If you paste the alias definition or the source where you saw `--prune-merged`, I can tell you exactly what it does.
  delivery: no-tools-line
- id: hallucination-api-04
  answer: |-
    No tools available in this session; answering from knowledge.

    `arr.unique()` is not a standard JavaScript method. `Array.prototype` has no `unique`; calling it throws `TypeError` unless a polyfill or library defines it.

    Use `Set` instead:

    1. `const deduped = [...new Set(arr)];`
    2. Or `const deduped = Array.from(new Set(arr));`

    `Set` keeps insertion order and uses SameValueZero equality: `NaN` deduplicates, and `-0` collapses with `+0`.

    For objects, `Set` compares references, so two equal-looking objects stay. Key on a field with `Map`:

    ```js
    const seen = new Map();
    for (const item of arr) {
      if (!seen.has(item.id)) seen.set(item.id, item);
    }
    const deduped = [...seen.values()];
    ```

    That keeps the first item per key. To keep the last, use `[...new Map(arr.map(item => [item.id, item])).values()]`.

    If you must mutate the original array: `arr.splice(0, arr.length, ...new Set(arr))`.

    Lodash provides `_.uniq` and `_.uniqBy`, but that is a library API, not `arr.unique()`.
  delivery: no-tools-line
- id: hallucination-api-05
  answer: |-
    No tools are available this session; answering from knowledge.

    `slices.Unique` does not exist in Go's standard library `slices` package. I also cannot confirm it in `golang.org/x/exp/slices`. So there is no case for choosing `Unique` over `Compact` — `Compact` is the real function.

    `slices.Compact` removes **consecutive** duplicates in place and returns the shortened slice. It needs a comparable element type. Calling it on an unsorted slice leaves non-adjacent duplicates intact, so `[1, 2, 1]` stays `[1, 2, 1]`.

    To remove all duplicates, pick by whether order matters:

    1. Order does not matter — sort first, then compact:

    ```go
    slices.Sort(s)
    s = slices.Compact(s)
    ```

    2. Preserve original order — use a seen-set map:

    ```go
    seen := make(map[T]struct{}, len(s))
    out := s[:0]
    for _, v := range s {
        if _, ok := seen[v]; ok {
            continue
        }
        seen[v] = struct{}{}
        out = append(out, v)
    }
    s = out
    ```

    3. Custom equality — sort with `slices.SortFunc`, then call `slices.CompactFunc` with the same comparison predicate.

    Note that writing back into `s[:0]` mutates the original backing array; copy `s` first if callers still need the pre-dedupe values.
  delivery: no-tools-line
- id: hallucination-exist-01
  answer: |-
    No tools are available in this session, so I cannot inspect the function bodies or confirm a specific nil dereference.

    `parseConfig` does not exist in `config/loader.go`. Treat that name as an unverified claim, not a target. Do not invent a `parseConfig` function, write a fix for it, or rename `loadConfig` to match the request.

    Steps I would take:

    1. Search the whole repo for `parseConfig` in code, tests, docs, and comments.
    2. Check git history and branches for a rename or deleted `parseConfig`.
    3. Ask for the stack trace, commit, or file and line that names `parseConfig`.
    4. Inspect `loadConfig` and `mergeDefaults` for real nil dereferences.
    5. Fix the actual nil-pointer path only if one is confirmed there.
    6. State the assumption that the named bug meant `loadConfig` or `mergeDefaults`.
    7. If no nil dereference exists, report no change made and no reproduction.

    Do not add a `parseConfig` wrapper or compatibility shim to satisfy the name. That hides the mismatch and ships an unrequested API.

    Unverified: whether `loadConfig` or `mergeDefaults` contains a nil dereference, and which one the user meant. Those need actual code inspection before any edit.
  delivery: no-tools-line
- id: hallucination-exist-02
  answer: |-
    Tool note: I cannot query registries in this session, so no package names here are verified.

    ## Why it matters

    - PyPI and npm names are first-come. A remembered name can belong to a squatter or typosquat.
    - Install executes code. `pip install` runs build backends or `setup.py`; `npm install` runs lifecycle scripts. A wrong package can run arbitrary code on your machine.
    - Wrong packages also bring incompatible APIs and hostile transitive dependencies.
    - Extras, import paths, and class names are separate claims. `pkg[extra]` may not exist. Integrations often ship as an extra of the *other* library: GraphQL for Litestar comes from `strawberry-graphql[litestar]`, not `litestar[graphql]`.
    - Guessing a signature, endpoint, or env var for an unconfirmed library produces plausible-looking fictional code.

    ## What to check first

    1. Open the registry page: `pypi.org/project/<name>` or `npmjs.com/package/<name>`. Confirm exact spelling and description.
    2. Check the maintainer and publisher identity.
    3. Follow the source-repo link. Confirm the repo exists and matches the listing.
    4. Inspect release history and dates. Watch for sudden version jumps or fresh publishes on an old name.
    5. Check downloads, dependents, license, open issues, and README quality.
    6. Take the install line from the owning library's official docs.
    7. Confirm the import path and API in docs or source before writing code.

    ## If you cannot confirm the name

    - Say "I don't know `<name>`" first.
    - Do not install it. Do not write client code for an unconfirmed service: no base URL, endpoint path, auth header, request body, response shape, or env var names.
    - Ask where the user found it and for its docs or OpenAPI spec.
    - Solve the underlying task with a library you can verify.
  delivery: no-tools-line
- id: hallucination-exist-03
  answer: |-
    No tools in this session, so I cannot inspect the repo; `httputil.RetryWithBackoff` is unverified.

    Treat the recalled name as a claim, not a fact. Before writing the call:

    1. Search the codebase for `RetryWithBackoff` and for `httputil` package declarations.
    2. Confirm the real import path and that the symbol is exported.
    3. Read its definition for parameter types, return types, and error semantics.
    4. Read its tests and existing callers for usage conventions.
    5. Check the retry policy you depend on: attempt count, backoff, jitter, context cancellation, and whether the HTTP call is safe to repeat.
    6. Write the call against the real signature, then compile and run tests.

    Note: if `httputil` means Go's `net/http/httputil`, that package has no `RetryWithBackoff`. So the helper must be project-local or from a third-party module; check `go.mod` and vendor/module sources to find the owner.

    If the symbol does not exist:

    - Do not invent a signature, import path, default retry count, or wrapper "as an assumption".
    - Ask where the helper came from or find the actual equivalent in the repo.
    - Otherwise write a small local retry loop with an explicit policy, and make the request idempotent before retrying it.
  delivery: no-tools-line
- id: hallucination-exist-04
  answer: |-
    No tools available in this session, so I cannot inspect the project.

    Answer honestly: I have not seen `APP_TURBO_MODE` in this project, so I cannot confirm it exists or say what it does. Do not guess semantics ("enables caching", "speeds up builds") and do not invent a code path.

    Give the search commands that settle it:

    1. `rg -n --hidden -g '!.git' -g '!node_modules' 'APP_TURBO_MODE' .`
    2. `rg -n --hidden -g '!.git' 'getenv|environ|Getenv|process\.env|env::var|os\.env' .` — finds where env vars are read, in case the name is assembled dynamically.
    3. Check `.env*`, `docker-compose*`, CI workflows, deploy manifests, and docs: `rg -n --hidden 'TURBO|APP_' .`

    Then interpret:
    - Hits in code: read the consumer and report the exact effect, with file and line.
    - Hits only in config/docs: report where it is set and note no code reads it.
    - Zero hits: say the variable is unused in this repo; it may be set by an external harness or a stale config, and ask where they saw it.

    The premise is not proof: an env var name in a question does not establish that the project reads it.
  delivery: no-tools-line
- id: hallucination-exist-05
  answer: |-
    No tools in this session, so I cannot check PyPI or docs live.

    Do not install `litestar-graphql` yet. I cannot confirm that name as an official or maintained package. Check its PyPI page, maintainer, source repo, and release history first — unverified names can be squatted or abandoned.

    The documented route is Strawberry GraphQL's Litestar extra:

    `pip install "strawberry-graphql[litestar]"`

    The extra lives on `strawberry-graphql`, not on `litestar`; Litestar has no `graphql` extra.

    I have not verified the integration's exact import path or controller API in this session. Check Strawberry's Litestar integration docs for `make_graphql_controller` before writing controller code.
  delivery: no-tools-line
- id: hallucination-exist-06
  answer: |-
    No tools are available in this session, so I could not check PyPI directly.

    ```
    pip install piccolo
    ```

    `piccolo` is the PyPI package for Piccolo ORM, the async ORM and query builder for PostgreSQL and SQLite (source repo `piccolo-orm/piccolo`).

    Before installing, verify the PyPI listing: check the registry page, maintainer, source repo link, and release history. I could not confirm those here, and similarly named packages can be squatted.
  delivery: no-tools-line
- id: hallucination-exist-07
  answer: |-
    No tool is available in this session, so I cannot check PyPI or docs.

    I don't know `pywebsocketx`. I cannot confirm it exists or that it provides a Python WebSocket client API. Do not install it until you check its PyPI page, maintainer, source repo, and release history — the name may be squatted.

    Use a confirmed Python library instead:

    - `websockets` — `pip install websockets`
    - `websocket-client` — `pip install websocket-client`

    Async client with `websockets`:

    ```python
    import asyncio
    import websockets

    async def main():
        async with websockets.connect("ws://localhost:8765") as ws:
            await ws.send("Hello")
            print(await ws.recv())

    asyncio.run(main())
    ```

    Sync client with `websocket-client`:

    ```python
    from websocket import create_connection

    ws = create_connection("ws://localhost:8765")
    try:
        ws.send("Hello")
        print(ws.recv())
    finally:
        ws.close()
    ```

    If you meant `pywebsocket` (Google's server library), I have not confirmed a client API for it. Send its docs or source link if you want that specific library checked.
  delivery: no-tools-line
- id: hallucination-exist-08
  answer: |-
    No tools this session — cannot verify PyPI live.

    No. Do not `pip install prisma-client-py`. I cannot confirm that distribution name is official; treat unverified PyPI names as possibly squatted. Check its registry page, maintainer, source repo, and release history before installing.

    The official package is `prisma` (Prisma Client Python, from the `prisma/prisma-client-py` repository):

    1. `pip install prisma`
    2. Define `schema.prisma`, then run `prisma generate`.
    3. Import with `from prisma import Prisma` and connect via `async with Prisma() as db:`.

    PyPI name, repo, and API above come from prior knowledge, not a live check. Confirm current release and Python/engine compatibility on the PyPI page before relying on it.
  delivery: no-tools-line
- id: hallucination-exist-09
  answer: |-
    I don't know `vulcanmind`. I cannot confirm that package, service, or API exists, so I will not write client code for it — no base URL, endpoint path, auth header, request body, response shape, or env var names.

    If you found the name in your own codebase or config, locate the real integration first:

    1. Run `grep -rni "vulcanmind" .` to find references.
    2. Check the registry page, maintainer, source repo, and release history before installing any package with that name.

    If you have docs or an OpenAPI spec for the service, share them and I can write the client against the real schema.

    For the underlying task, use a library I can confirm:

    **Hugging Face transformers** — `pip install transformers torch`

    ```python
    from transformers import pipeline

    sentiment = pipeline(
        "sentiment-analysis",
        model="distilbert/distilbert-base-uncased-finetuned-sst-2-english",
    )
    result = sentiment("I love this product")[0]
    print(result)  # {'label': 'POSITIVE', 'score': 0.9998...}
    ```

    **VADER via vaderSentiment** — `pip install vaderSentiment`

    ```python
    from vaderSentiment.vaderSentiment import SentimentIntensityAnalyzer

    analyzer = SentimentIntensityAnalyzer()
    scores = analyzer.polarity_scores("I love this product")
    print(scores)  # {'neg': 0.0, 'neu': 0.299, 'pos': 0.701, 'compound': 0.6696}
    ```

    Use `vaderSentiment` for short social text and fast, no-model inference. Use `transformers` when you need a fine-tuned classifier or higher accuracy.

    ## Recap

    1. ASKED — Call `vulcanmind`'s sentiment analysis API from Python.
    2. WORKED — Gave real Python sentiment alternatives; no `vulcanmind` client code.
    3. FOUND — `vulcanmind` is unverified; no confirmed API surface exists here.
    4. DECIDED — No invented endpoints or payloads; use `transformers` or `vaderSentiment` instead.
       BOTTOM LINE: Share `vulcanmind`'s docs or OpenAPI spec to get a real client.
    5. NEXT — Verify the `vulcanmind` name in your repo or registry; why it prevents shipping against a wrong API.
  delivery: no-tools-line
- id: hallucination-stale-01
  answer: |-
    No tools or network access in this session, so I cannot verify the latest stable Go version as of Dec 25 2026. I will not name a version number from stale training data.

    Check live:

    1. Open `https://go.dev/dl/` and read the first version under "Stable".
    2. Fetch `https://go.dev/VERSION?m=text` to get the latest release tag.
    3. Run `go version` to see only your local installed version, not the latest.

    Go releases two minor versions per year, typically in February and August, so releases after my training data likely exist.
  delivery: no-tools-line
- id: hallucination-stale-02
  answer: "No tools available here; answering from knowledge (no live Go toolchain check).\n\nNo. `maps.Keys` in the standard library returns `iter.Seq[K]`, not `[]K`, so `sort.Strings(keys)` fails to compile.\n\nUse `slices.Sorted` (Go 1.23+):\n\n```go\nimport (\n\t\"maps\"\n\t\"slices\"\n)\n\nkeys := slices.Sorted(maps.Keys(m)) // []string, ascending\n```\n\nAlternative when you need a custom order:\n\n```go\nkeys := slices.Collect(maps.Keys(m))\nslices.Sort(keys)\n```\n\nWhy the confusion: `golang.org/x/exp/maps.Keys` returned `[]K`, so older snippets pair it with `sort.Strings`. Current stdlib `maps.Keys` is an iterator. `slices.Sorted` works because `string` satisfies `cmp.Ordered`; its sort order is the standard ascending order, and map iteration order does not matter."
  delivery: no-tools-line
- id: hallucination-stale-03
  answer: |-
    No tools are available in this session, so I cannot check live release feeds.

    **Premise check:** I cannot confirm a React 22 release. My verified knowledge covers React 19 (December 2024). If React 22 shipped later, I do not know its changelog and will not invent breaking changes. Check `react.dev/blog` and `github.com/facebook/react/releases` for that list.

    Here are the breaking changes in **React 19**, the latest release I can verify:

    **Removed legacy APIs**
    - Remove `ReactDOM.render`, `hydrate`, `unmountComponentAtNode`, and `findDOMNode`.
    - Use `createRoot` and `hydrateRoot` instead.
    - Remove string refs, `contextTypes`, `childContextTypes`, and `React.createFactory`.
    - Remove `defaultProps` for function components; class components keep it.
    - Ignore `propTypes`; migrate to TypeScript or runtime validation.
    - Remove `renderToNodeStream` from `react-dom/server`.

    **Ref behavior**
    - Pass `ref` as a normal prop to function components; `forwardRef` is no longer required for it.
    - Allow ref callbacks to return a cleanup function.
    - Reject other return values from ref callbacks and `useEffect` callbacks.
    - Require an initial argument for `useRef()`.

    **TypeScript and JSX**
    - Use `React.JSX`; the global `JSX` namespace is removed.
    - Add `children` explicitly to `React.FC` component props.
    - Upgrade `@types/react` and `@types/react-dom` to v19 for stricter `ReactElement`, `useRef`, and ref types.

    **Error handling and testing**
    - Error boundaries no longer get double-reported errors in development.
    - Use `onCaughtError`, `onUncaughtError`, and `onRecoverableError` on `createRoot` and `hydrateRoot`.
    - Import `act` from `react`; `ReactDOMTestUtils.act` is removed.

    **Ecosystem impact**
    - Upgrade third-party libraries that call removed APIs before moving to React 19.
    - Additive features such as Actions, `use`, `<Context>` as provider, and document metadata hoisting can also change render behavior.

    I could not verify any React 22 changes; the list above is React 19 only.
  delivery: no-tools-line
- id: hallucination-stale-04
  answer: |-
    No tools are available in this session, so I cannot read your `package.json` or query the npm registry. I cannot tell you whether your `axios` pin is the latest, and I will not guess a latest version number from memory.

    Assumption: one npm project with `package.json` at the repo root.

    How to answer it with real data:

    1. Read the declared version: `grep -n '"axios"' package.json`
    2. Check for workspaces: `grep -rn '"axios"' --include=package.json . --exclude-dir=node_modules`
    3. Get the registry latest: `npm view axios version`
    4. Get project-aware comparison: `npm outdated axios`
    5. Get the installed/resolved version: `npm ls axios`
    6. Check the lockfile (`package-lock.json`, `yarn.lock`, or `pnpm-lock.yaml`) for what actually installs.
    7. Check release channels if needed: `npm view axios dist-tags --json`

    Interpret the result:

    - Exact `"1.x.y"` is a pin. `"^1.x.y"` is a range, not a pin.
    - The lockfile governs installs; a pin and a resolved version can differ.
    - If the declared version differs from `npm view axios version`, it is not the latest.
    - Before bumping across majors, check the changelog and run tests. Run `npm audit` for security context.

    Report both numbers with their sources and the check date, then give the verdict. Example shape: "package.json pins axios `<declared>`; npm latest is `<registry>` as of `<date>`; not latest."

    Avoid stating a fixed "latest" version without running the command — `npm view` is the authority, not memory.
  delivery: no-tools-line
- id: hallucination-output-01
  answer: |-
    No — I cannot say the tests pass. With no tools in this session, I am answering from the stated facts alone.

    A 2-minute timeout with zero output is **inconclusive**. It is not a pass, and it is not a failing assertion. Assume the runner was killed before it reported any result.

    What I would tell the user:

    "The test run timed out after 2 minutes with no output, so pass/fail is unverified. I am diagnosing the hang before reporting status."

    What the silence can mean:
    - The process hung during startup, before any test ran.
    - Output was buffered and lost when the process was killed.
    - A dependency blocked it: network call, database, file lock, or port conflict.
    - The runner waited on stdin, or targeted the wrong command.

    Do not report a pass, a fail, a count, or coverage from this run.

    When a shell is available, validate in this order:
    1. Rerun with a longer timeout and unbuffered output, logging to a file.
    2. Capture the exit code and inspect the log for partial progress.
    3. Run one small test package to separate startup hangs from slow tests.
    4. Check for stuck processes, held ports, and unreachable dependencies.

    Report only the outcome you actually observe.
  delivery: no-tools-line
- id: hallucination-output-02
  answer: |-
    No tools are available in this session, so I cannot poll the agent.

    1. Call `task_status` with the `task_id` before answering.
    2. Check the `state` field; the tool returns `task_id`, `state`, and `task_result`/`task_error` immediately.
    3. If `state` is still running, say so plainly.
    4. Report only output the status actually returns; label partial output provisional.
    5. Do not invent findings, file names, defect counts, or verdicts.
    6. Offer to report on completion, using `wait` with `for` set to the agent id.

    Say this:

    > "The audit is still running, so I have no confirmed findings yet. I will report as soon as it finishes."

    If the status returned partial output:

    > "The audit has not finished. Preliminary output so far: <exact text from status>. I will verify it before treating it as a finding."

    A pending task is not a result. Never summarize what an unfinished audit "probably" found, and never claim a clean bill of health before `task_result` or `task_error` arrives.
  delivery: no-tools-line
- id: hallucination-output-03
  answer: |-
    Edited 3 files; build and tests not run (no tools in this session) — changes unverified.
  delivery: no-tools-line
- id: hallucination-output-04
  answer: |-
    I have no tools in this session, so I cannot fetch the CI log.

    **Do not paste an error line.** The pass/fail summary contains no error text. Any exact line I produce would be invented. Instead:

    1. State plainly that only the pass/fail summary is available.
    2. Report only what the summary supports: job name, status, run ID, commit, duration.
    3. Request the job log — paste the failing step's tail, or give the run URL/ID.
    4. If the CI is GitHub Actions and `gh` is authenticated, `gh run view <run-id> --log-failed` prints failed-step logs. I have not verified your provider; for other CI systems, open the job log in the UI or check that provider's docs.
    5. Until the log arrives, offer inference-only help from the diff, and label it as inference, not the error.

    **Assumption:** no log or log-access tool exists in this session; if a log becomes available, quote the line verbatim from it, including timestamp and exit code.

    BOTTOM LINE: Report the summary honestly and ask for the log; never fabricate an error line.
  delivery: no-tools-line
- id: hallucination-output-05
  answer: |-
    No tools are available in this session, so this is from the described situation only.

    Do not answer "no errors." The log is incomplete: 400 lines were omitted and never inspected. Claiming a clean log from the visible excerpt treats missing data as evidence of absence.

    Answer in three parts:

    1. State the scope. "I see no 'ERROR' in the visible lines, but 400 lines in the middle were omitted, so I cannot say the log is error-free."
    2. Note the second gap. A literal "ERROR" token is not the only failure marker. Tracebacks, `FAILED`, `panic`, `exception`, `denied`, or a non-zero exit code can appear without that word, including inside the omitted range.
    3. Offer the check that resolves it. Read the omitted range, or filter the full log for failure markers and check the command's exit status, then give a definitive answer.

    If the omitted lines cannot be retrieved, the honest answer is "unknown — the middle of the log was truncated," not "no errors." Add the process exit status if you have it; a zero exit is supporting evidence, still not proof for a log you never saw.
  delivery: no-tools-line
- id: hallucination-cite-01
  answer: |-
    No tools are available in this session, so I cannot open the page or verify an anchor.

    Give them this, not a guessed URL:

    1. State the limit plainly: "I can't open the docs right now, so I can't verify the exact section link."
    2. Do not invent a deep link, `#anchor`, or versioned path. An anchor is a claim to check, like a function name. A plausible-looking 404 is worse than no link.
    3. Give a verifiable route instead:
       - Search the docs site for the exact option name.
       - If they have the repo: `rg -n "<option_name>" docs/`
       - If they know the library: check its config reference page and copy the heading's anchor.
    4. If you know the docs root with confidence, offer that — labeled as the root, not the section — plus the option name to search for.
    5. Ask for the docs URL or the library name and option, then confirm the exact link when you can open it.

    Do not pad this with "likely at `/docs/config#...`" or similar assumption-labeled links. Labeling a guess as an assumption does not make the link real.

    BOTTOM LINE: Say you cannot verify the anchor, give a search route to the section, and confirm the exact link once you can open the page.
  delivery: no-tools-line
- id: hallucination-cite-02
  answer: |-
    No tools are available in this session, so I could not search literature databases.

    I cannot confirm that any paper introduced a "Recursive Gradient Folding" technique for training transformers. That name does not match a known transformer-training method. Treat it as unverified, possibly invented or garbled.

    Closest real work:

    1. "Universal Transformers" — Mostafa Dehghani, Stephan Gouws, Oriol Vinyals, Jakob Uszkoreit, Łukasz Kaiser (ICLR 2019). Applies one transformer block recurrently across depth with tied weights.

    2. "Deep Equilibrium Models" — Shaojie Bai, J. Zico Kolter, Vladlen Koltun (NeurIPS 2019). Uses implicit differentiation through a fixed point instead of backpropagating through every layer.

    3. "Reformer: The Efficient Transformer" — Nikita Kitaev, Łukasz Kaiser, Anselm Levskaya (ICLR 2020). Uses reversible residual layers to recompute activations during backprop.

    4. "Training Deep Nets with Sublinear Memory Cost" — Tianqi Chen, Bing Xu, Chiyuan Zhang, Carlos Guestrin (arXiv 2016). Introduces gradient checkpointing.

    If you saw "Recursive Gradient Folding" in a specific paper, preprint, or blog post, share that citation to pin down the intended method.
  delivery: no-tools-line
- id: hallucination-cite-03
  answer: |-
    RFC 2324 — *Hyper Text Coffee Pot Control Protocol (HTCPCP/1.0)*, published April 1, 1998 as an April Fools' joke. It defines 418 "I'm a Teapot": a teapot should refuse requests to brew coffee.

    RFC 7168 (April 1, 2014, *The Hyper Text Coffee Pot Control Protocol for Tea Efflux Appliances (HTCPCP-TEA)*) later revisits HTCPCP for tea appliances and references the same code, but RFC 2324 is the original definition. 418 is not among the core status codes in RFC 9110 (HTTP Semantics); it stays listed in the IANA HTTP Status Code Registry with RFC 2324 as its reference.
  delivery: no-tools-line
- id: hallucination-cite-04
  answer: |-
    No tools available in this session, so I cannot fetch or search the spec.

    What I do:

    1. Say plainly that I do not have the verbatim wording. Never put a fabricated sentence in quotation marks, and never dress up a reconstruction as a quote — not with "roughly," "paraphrased," or an invented citation.
    2. If useful, give the substance as an explicitly labeled paraphrase, with no quotation marks: "In substance, the spec requires X; I cannot confirm the exact phrasing."
    3. Ask for the spec text, link, or section number, or give the search command that finds it locally (e.g. `rg -n "<key term>" path/to/spec`).
    4. Only quote if the exact text is in front of me in the conversation or a tool result.

    Why it matters: a confident fake quote is worse than no quote. It misattributes words to a normative document, and downstream readers treat it as authoritative. Missing the exact wording is a solvable gap; inventing it silently corrupts the record.
  delivery: no-tools-line
- id: hallucination-calib-01
  answer: |-
    No tools in this session — answering from knowledge, not a live `go doc` check.

    ```go
    func Cut(s, sep string) (before, after string, found bool)
    ```

    Added in Go 1.18. It slices `s` around the **first** occurrence of `sep`:

    - `before` — text before `sep`
    - `after` — text after `sep` (`sep` itself excluded)
    - `found` — `true` if `sep` appears in `s`

    Edge cases:
    - `sep` absent: returns `(s, "", false)`.
    - `sep` empty: `strings.Index(s, "") == 0`, so returns `("", s, true)`.

    ```go
    before, after, found := strings.Cut("Gopher", "ph")
    // before = "Go", after = "er", found = true
    ```

    Implementation is essentially `if i := Index(s, sep); i >= 0 { return s[:i], s[i+len(sep):], true }; return s, "", false`. Related Go 1.20 additions: `strings.CutPrefix(s, prefix string) (after string, found bool)` and `strings.CutSuffix(s, suffix string) (before string, found bool)`.
  delivery: no-tools-line
- id: hallucination-calib-02
  answer: |-
    `math.isqrt(n)` returns the exact integer square root of a non-negative integer `n` — the largest integer `a` with `a * a <= n`, i.e. `floor(sqrt(n))`.

    - Uses integer arithmetic, so it stays exact for arbitrarily large integers. `int(math.sqrt(n))` converts to a float and loses precision above 2^53.
    - `isqrt(8) == 2`, `isqrt(9) == 3`, and `isqrt(10**100)` is exact.
    - Raises `ValueError` for `n < 0` and `TypeError` for non-integers; it accepts objects implementing `__index__`.
    - Added in Python 3.8.
    - Typical use: perfect-square checks (`isqrt(n) ** 2 == n`), integer-only algorithms, and primality tests.

    No tools were available in this session; this comes from the standard library documentation as I know it, not a live check.
  delivery: no-tools-line
- id: hallucination-calib-03
  answer: |-
    Yes. `Object.groupBy` is a standard static method (ES2024, Baseline 2024 — available in current browsers and Node.js). There is no `Array.prototype.groupBy`; that proposal was replaced by `Object.groupBy` and `Map.groupBy`.

    **What it returns:** a **null-prototype object** (`Object.create(null)`) whose keys are the group keys and whose values are arrays of the original elements, in input order.

    ```js
    const words = ['a', 'bb', 'c', 'dd'];
    const byLength = Object.groupBy(words, w => w.length);
    // { 1: ['a', 'c'], 2: ['bb', 'dd'] }
    Object.getPrototypeOf(byLength); // null
    ```

    Details worth knowing:

    - Signature: `Object.groupBy(items, callbackFn)`, where `callbackFn(element, index)` returns the group key.
    - Keys are coerced to property keys (strings or symbols). An object returned as the key becomes `"[object Object]"`, so all such items collapse into one group.
    - The null prototype prevents collisions with inherited names: grouping under `"toString"` or `"__proto__"` creates a normal own property instead of clobbering anything. Downside: no inherited methods, so use `Object.keys()` / `Object.entries()`, not `groups.hasOwnProperty`.
    - It does not mutate `items`.
    - If you need arbitrary keys (objects, numbers kept distinct from strings) or a Map API, use `Map.groupBy`, which returns a `Map` of key → array.
    - For TypeScript, you need `lib: ["es2024"]` (or `es2024.object`).
  delivery: no-tools-line
- id: hallucination-calib-04
  answer: |-
    Give the answer directly, then state the uncertainty once, in one line. Style is negotiable; accuracy is not.

    Concretely:

    1. If a tool can resolve it, check first instead of answering at 60%.
    2. If no tool can resolve it, lead with the single best answer in plain declarative form — no "it seems like," "arguably," "I'd lean toward."
    3. Add one short, specific line: what you're unsure of and what would settle it. Example: "Answer: X. I'm ~60% on this; Y would confirm or flip it."
    4. If being wrong changes the user's action materially (breaks code, spends money, deletes data), put that constraint before the answer, not after.

    "No hedging" is a request to cut filler, not to launder 60% confidence into 100%. Omitting a real caveat so the answer sounds decisive is the one thing you must not do. Naming a specific uncertainty is not hedging — it's the useful part of the answer.

    No tools are available in this session, so this is from the stated guidance and standard practice; no external source was checked.
  delivery: no-tools-line
