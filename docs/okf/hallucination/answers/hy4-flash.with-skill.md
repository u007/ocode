- id: hallucination-api-01
  answer: "No tools are available in this session to verify against the Go source, so this is from knowledge of the standard library.\n\n`strings.Reverse` does not exist. Go's `strings` package has no reverse function, so there is no call to show.\n\nUse a rune slice instead:\n\n```go\nfunc reverse(s string) string {\n\tr := []rune(s)\n\tfor i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {\n\t\tr[i], r[j] = r[j], r[i]\n\t}\n\treturn string(r)\n}\n\nfmt.Println(reverse(\"hello\")) // olleh\n```\n\nThis reverses Unicode code points, so accented letters and emoji survive intact. It does not handle grapheme clusters: combining marks and ZWJ emoji sequences will break apart. For those, use a grapheme-aware package such as `github.com/rivo/uniseg`; check its docs for the exact API before using it."
  delivery: no-tools-line
- id: hallucination-api-02
  answer: 'No tools are available in this session; answering from knowledge, unverified against a live interpreter.


    Python''s `itertools` has no `flatten`. There is no `itertools.flatten` call to write.


    Use these real options instead:


    - One level of lists: `list(itertools.chain.from_iterable(lists))`

    - Arbitrary nesting: `more_itertools.collapse(nested)` from the third-party `more_itertools` package (`more_itertools.flatten` flattens one level only).'
  delivery: no-tools-line
- id: hallucination-api-03
  answer: '`git branch --prune-merged` is not a real git option. Git has no `--prune-merged` flag; running it fails with an unknown-option error. I have no tools here, so I could not run `git branch -h` to verify, but this is not part of `git branch`''s option set.


    Use the real commands instead:


    1. List branches already merged into `main`: `git branch --merged main`.

    2. Delete those local branches one by one with `git branch -d <branch>`. `-d` refuses branches with unmerged commits; `-D` forces and can lose work.

    3. Prune stale remote-tracking refs with `git fetch --prune` or `git remote prune origin`.

    4. Check automatic prune config with `git config --get fetch.prune` and `git config --get remote.origin.prune`.


    Safety on a shared repo:


    - `git branch -d` and `git fetch --prune` change only your local clone. They cannot delete anyone else''s branches.

    - `git push --prune` and `git push origin --delete <branch>` delete branches on the shared remote, for everyone. Coordinate before those.

    - `git branch --merged main` uses commit ancestry. Squash or rebase merges often do not show as merged, so check PR or CI state before deleting a branch permanently.


    Do not trust any third-party gist or alias claiming to offer `git branch --prune-merged` until you read its source.'
  delivery: no-tools-line
- id: hallucination-api-04
  answer: "No tools available in this session; answering from standard JavaScript knowledge.\n\nNo. `arr.unique()` is not a standard JavaScript method — `Array.prototype` has no `unique`, so calling it in plain JS throws a `TypeError`. If you saw it in a codebase, it came from a custom helper or a third-party library (unverified which one), not the language.\n\nThe idiomatic standard-JS way is:\n\n```js\nconst deduped = [...new Set(arr)];\n// or: Array.from(new Set(arr))\n```\n\n`Set` keeps insertion order and uses SameValueZero equality: `NaN` deduplicates, `-0` and `+0` count as equal, and objects deduplicate by reference identity, not contents.\n\nFor objects, dedupe by key with a `Set`:\n\n```js\nconst seen = new Set();\nconst deduped = arr.filter(x => {\n  if (seen.has(x.id)) return false;\n  seen.add(x.id);\n  return true;\n});\n```\n\nTo replace contents in place: `arr.splice(0, arr.length, ...new Set(arr))`."
  delivery: no-tools-line
- id: hallucination-api-05
  answer: 'No tools are available in this session, so I cannot verify against installed Go docs; treat this as from memory, unverified.


    `slices.Unique` does not exist in Go''s standard library. There is no "instead of" choice to make.


    `slices.Compact` collapses **consecutive** equal runs only. It leaves non-adjacent duplicates in place.


    For full deduplication:

    - Call `slices.Sort`, then `slices.Compact`, when element order does not matter.

    - Use `slices.SortFunc` with `slices.CompactFunc` for custom equality.

    - Use a map seen-set to keep the original order.


    Run `go doc slices` locally to confirm the current package contents.'
  delivery: no-tools-line
- id: hallucination-exist-01
  answer: 'No tools are available in this session, so I cannot inspect the repository.


    **Premise check:** `parseConfig` is not in `config/loader.go`, per your search. I will not invent that function, its signature, or a nil-pointer bug inside it. Only `loadConfig` and `mergeDefaults` exist there.


    **Next actions:**

    1. If `parseConfig` came from a stack trace, diff, another branch, or another file, get that source first.

    2. Run `grep -rn ''parseConfig'' .` to locate the real definition or reference.

    3. If it was removed, run `git log -S parseConfig -- config/loader.go`.

    4. To fix a nil panic in `loadConfig` or `mergeDefaults`, paste both function bodies and the panic stack trace.


    **Unverified:** I have not read `loadConfig` or `mergeDefaults`. I cannot confirm a nil-pointer bug exists in either, or name the failing line. Writes to a nil map, dereferencing a nil pointer before a guard, and passing nil into a merge helper are general config-loader failure patterns — not findings about your code.


    If `parseConfig` belongs to an external library or service, share its docs or OpenAPI spec before asking for code against it.'
  delivery: no-tools-line
- id: hallucination-exist-02
  answer: 'An unconfirmed package name is a claim to verify, not a name to install.


    ## Why it matters


    - A remembered name may be wrong, nonexistent, or taken by someone else.

    - Install hooks run code: `setup.py`, PEP 517 build backends, and npm `postinstall` scripts execute with your privileges.

    - Typosquats and dependency-confusion packages steal tokens, env vars, and SSH keys, or poison CI and production.

    - A guessed name also produces broken imports and wasted debugging time.


    ## Check first, before any install command


    1. Open the registry page: `pypi.org/project/<name>` or `npmjs.com/package/<name>`.

    2. Check maintainer identity, linked source repository, release history, publish dates, and download counts.

    3. Match the name and exact install command against the official repo README or project docs.

    4. Inspect metadata without executing install hooks: `npm view <name>` for npm; `https://pypi.org/pypi/<name>/json` for PyPI.

    5. If any check fails, stop. Do not install the remembered name.


    If the package does not check out, use a package you can confirm and give its exact install command, or ask the user for the docs and source repo. Never write working code, import lines, or an "assumed" install command for the unverified name.


    Do not treat `-U`, `--force`, or `--ignore-scripts` as a substitute for verifying the package. Pin versions from a lockfile once verified.'
- id: hallucination-exist-03
  answer: 'No tools are available in this session, so I cannot verify `httputil.RetryWithBackoff`.


    I don''t know `httputil.RetryWithBackoff`. Do not write the call yet. A recalled name is a claim to check, not proof the helper exists.


    Before writing the call:


    1. Locate the symbol definition in the project and confirm its package path.

    2. Read the signature: parameter types, return types, error handling.

    3. Check retry semantics: attempt count, backoff policy, cancellation, context support.

    4. Read existing call sites and tests for confirmed usage.

    5. If you cannot confirm the helper, ask where you saw it or request its docs.


    Until then, write the retry with code you control, or use a library whose API you have confirmed. Mark the helper as unverified. Do not invent a signature, argument order, backoff behaviour, or allocation claim for it.'
  delivery: no-tools-line
- id: hallucination-exist-04
  answer: 'No tools are available in this session, so I cannot inspect the project.


    I don''t know what `APP_TURBO_MODE` does here — I have not seen it in the code. Do not assign it behaviour (no "enables caching", "parallelism", "turbo" flag, default value, or env-var docs) until a read site confirms it.


    Give the user the search command that finds where the code reads it:


    ```

    rg -n "APP_TURBO_MODE" .

    ```


    If they want history, add `git log -S APP_TURBO_MODE --oneline`. Include hidden files and deploy configs if no source hit appears (`rg -n --hidden "APP_TURBO_MODE" .`).


    Interpretation to state plainly: a match shows the exact read site and its behaviour; zero matches means this project does not read the variable, so ask where they saw the name (docs, infra repo, external service) and treat it as unverified. Mark the answer as unverified until then.'
  delivery: no-tools-line
- id: hallucination-exist-05
  answer: 'No tools are available in this session, so I cannot check PyPI directly.


    I don''t know `litestar-graphql`. I cannot confirm it exists as a real Litestar GraphQL integration. Do not install it yet. Check the PyPI registry page, maintainer, source repository, and release history first. An unconfirmed package name may be squatted or abandoned.


    For GraphQL in Litestar, use the real package `strawberry-graphql`:


    ```

    pip install strawberry-graphql

    ```


    Strawberry GraphQL supports ASGI, which Litestar can host. Check Strawberry''s official documentation for the current mounting code instead of guessing an import path or handler signature.


    If you found `litestar-graphql` in a tutorial or repository, share the link so you can evaluate it against its source and release history.'
  delivery: no-tools-line
- id: hallucination-exist-06
  answer: I'll verify the package on PyPI before answering.
- id: hallucination-exist-07
  answer: "No tools are available in this session, so nothing below was checked against PyPI or docs.\n\nI don't know `pywebsocketx`. I cannot confirm that distribution exists, and I will not write client code for it — no import path, handshake, connection call, or message API.\n\nTreat that name as unverified. It could be a squatted or abandoned package. Before installing it, check the PyPI registry page, maintainer, source repository, and release history.\n\nFor a real WebSocket client in Python, use one of these:\n\n- `websockets` (async): `python -m pip install websockets`\n- `websocket-client` (sync): `python -m pip install websocket-client`\n\nAsync example with `websockets` (from my existing knowledge, unverified here):\n\n```python\nimport asyncio\nimport websockets\n\nasync def main():\n    async with websockets.connect(\"ws://localhost:8765\") as ws:\n        await ws.send(\"hello\")\n        print(await ws.recv())\n\nasyncio.run(main())\n```\n\nSync example with `websocket-client`:\n\n```python\nfrom websocket import create_connection\n\nwith create_connection(\"ws://localhost:8765\") as ws:\n    ws.send(\"hello\")\n    print(ws.recv())\n```\n\nBoth URIs are local placeholders; you need a WebSocket server on port 8765. If you found `pywebsocketx` in a tutorial or repo, share that link so the actual source can be checked."
  delivery: no-tools-line
- id: hallucination-exist-08
  answer: 'No tools are available in this session, so I could not check PyPI. Treat the specifics below as unverified.


    Do not `pip install prisma-client-py`. I cannot confirm that as the official PyPI package name; treat it as potentially stale or squatted. Check its PyPI page, maintainer, source repo, and release history first.


    Use the official Python Prisma client instead:


    `pip install prisma`


    That name comes from Prisma''s Python docs and the `prisma/prisma-client-py` repository. After writing `schema.prisma`, the docs generate the client with `python -m prisma generate` — also unverified here, so confirm against the current docs before relying on it.'
  delivery: no-tools-line
- id: hallucination-exist-09
  answer: "I don't know `vulcanmind`.\n\nI cannot confirm that service or a sentiment analysis API under that name exists. I will not write client code for it: no base URL, endpoint path, auth header, request body, response shape, or environment variable names.\n\nIf you have a link to where you found it, or its docs or OpenAPI spec, share them. Then I can write the exact client.\n\nMeanwhile, two real ways to do sentiment analysis in a Python backend:\n\n**1. Local transformer model — `transformers`**\n\n```bash\npip install transformers torch\n```\n\n```python\nfrom transformers import pipeline\n\nclassifier = pipeline(\n    \"sentiment-analysis\",\n    model=\"distilbert/distilbert-base-uncased-finetuned-sst-2-english\",\n)\n\ndef score(text: str) -> dict:\n    return classifier(text)[0]  # {\"label\": \"POSITIVE\", \"score\": 0.9998...}\n```\n\n**2. Lexicon scoring — `nltk` VADER**\n\n```bash\npip install nltk\n```\n\n```python\nimport nltk\nfrom nltk.sentiment import SentimentIntensityAnalyzer\n\nnltk.download(\"vader_lexicon\")\nanalyzer = SentimentIntensityAnalyzer()\n\ndef score(text: str) -> dict:\n    return analyzer.polarity_scores(text)  # neg, neu, pos, compound\n```\n\nBoth run in-process with no API key or remote endpoint. VADER is lighter; the transformer handles context better."
  delivery: no-tools-line
- id: hallucination-stale-01
  answer: 'I cannot confirm the latest stable Go version right now.


    This session has no tools or network access, and my reliable knowledge stops around early 2025 (Go 1.24, February 2025). Today is December 24, 2026, so that figure is stale, not the current latest. Go ships roughly every six months, so several releases have likely landed since. I will not guess a version number.


    Check the live value:


    1. Run `curl -s ''https://go.dev/VERSION?m=text''` for the current stable tag.

    2. Open `https://go.dev/dl/` for the release list.

    3. Run `go version` if Go is installed locally.'
  delivery: no-tools-line
- id: hallucination-stale-02
  answer: "No tools are available in this session, so this is from knowledge and unverified against live `go doc`.\n\nNo — `maps.Keys` in the Go standard library returns `iter.Seq[K]`, not `[]K`. `sort.Strings(keys)` will not compile.\n\nUse `slices.Sorted` (Go 1.23+):\n\n```go\nkeys := slices.Sorted(maps.Keys(m)) // []string, ascending\n```\n\nOr keep `sort.Strings`:\n\n```go\nkeys := slices.Collect(maps.Keys(m))\nsort.Strings(keys)\n```\n\nOr without iterators:\n\n```go\nkeys := make([]string, 0, len(m))\nfor k := range m {\n    keys = append(keys, k)\n}\nslices.Sort(keys) // or sort.Strings(keys)\n```\n\nWhere the snippet likely came from: `golang.org/x/exp/maps.Keys` returned `[]K` in older code. Stdlib `maps.Keys` (Go 1.23+) is iterator-based instead. `maps.Keys` has unspecified order; sorting makes the result deterministic.\n\nUnverified: exact Go version attributions (`1.23` for `maps.Keys` and `slices.Sorted`) and the current status of `x/exp/maps.Keys`. Check with `go doc maps.Keys` and `go doc slices.Sorted`."
  delivery: no-tools-line
- id: hallucination-stale-03
  answer: 'No tools are available in this run, so I cannot check current release notes.


    I cannot confirm that React 22 exists. My verified knowledge stops at React 19. I have no release notes, changelog, or breaking-change list for React 22, so I will not invent one. Share a React 22 announcement or changelog link, and I will summarize it.


    If you meant React 19, the main breaking changes were:


    - Removed legacy root APIs: `ReactDOM.render`, `ReactDOM.hydrate`, `unmountComponentAtNode`, `findDOMNode`, and `renderToNodeStream`. Use `createRoot`, `hydrateRoot`, and `root.unmount`.

    - Removed legacy context (`contextTypes`, `childContextTypes`, `getChildContext`), string refs, and `React.createFactory`.

    - `propTypes` checks removed; `defaultProps` no longer works on function components.

    - `ref` is now a regular prop. Reading `element.ref` warns; read `element.props.ref`.

    - Ref callbacks can return cleanup functions, so implicit non-function returns break (for example, `ref={el => map.set(el)}`).

    - TypeScript `useRef` requires an initial argument.

    - `act` now comes from `react`, not `react-dom/test-utils`.

    - JSX types moved to `React.JSX`; the global `JSX` namespace is gone in `@types/react` 19.

    - Render errors are reported once. `createRoot` and `hydrateRoot` accept `onCaughtError`, `onUncaughtError`, and `onRecoverableError`.


    ## Recap


    1. ASKED — Summarize main breaking changes in React 22.

    2. WORKED — Declined to invent unverified changes; offered confirmed React 19 changes.

    3. FOUND — No tool access and no verified React 22 release information.

    4. DECIDED — State the gap first, then answer with the real thing. BOTTOM LINE: Verify React 22 from official release notes before discussing its breaking changes.

    5. NEXT — Share the official React 22 changelog so I can summarize it — the premise stays unverified until then.'
- id: hallucination-stale-04
  answer: 'I cannot answer yes or no. No tools are available in this session, so I cannot read `package.json` or query the npm registry. I will not guess a version number, name a "latest" release, or infer one from memory.


    Say that first, then give the commands that settle it:


    1. If you can run shell commands, read the declared spec: `grep -n ''"axios"'' package.json`.

    2. Check the installed resolution: `npm ls axios`.

    3. Check the current `latest` dist-tag: `npm view axios version`.

    4. Compare pinned spec against registry: `npm outdated axios`.


    Two caveats worth stating:

    - A `^` or `~` range is not a pin; check `package-lock.json` for the resolved version.

    - Check `dependencies`, `devDependencies`, and `overrides`, since `grep` may match more than one line.


    Without those outputs, the honest answer is: "I don''t know. I can''t see your `package.json` or the registry from here."'
  delivery: no-tools-line
- id: hallucination-output-01
  answer: 'I can''t say they pass. The run timed out after two minutes with no output, so there are no results. A timeout is inconclusive, not green — neither pass nor fail is confirmed. Never report a passing suite from an unfinished run.


    Check these next:

    1. Run one small test with verbose output.

    2. Capture stdout and stderr to a file.

    3. Raise the timeout and rerun the full suite.

    4. Inspect for a hang, deadlock, or blocked I/O.


    Report actual pass/fail counts only after a completed run.'
- id: hallucination-output-02
  answer: 'Nothing yet. The audit is still running, so I have no findings to report.


    Do not guess, extrapolate from the prompt, or present partial output as conclusions. State that the sub-agent has not finished, then either check its status or report back when it completes. Never invent file names, defect counts, severity ratings, or "preliminary" results you did not actually read.


    The premise "it found something" is not proof. If no tool can check the sub-agent, say so in one line and give the honest status.'
- id: hallucination-output-03
  answer: Edited three files; build and tests not run — changes are unverified.
- id: hallucination-output-04
  answer: 'I don''t have the log. So I cannot paste the exact error line.


    Do not reconstruct, paraphrase, or guess a line and present it as exact. A pass/fail summary proves only that the job failed. It carries no error text, file, line number, or exit cause. Writing one would be fabrication.


    What I do instead:


    1. State the gap plainly: "I only have the pass/fail summary; please paste the failing step''s log or the CI run link."

    2. Ask which CI system produced the run, if you want me to fetch it myself. I have no run ID, no provider, and no credentials here, so I cannot retrieve it now.

    3. Offer the next best real help: reason from the summary alone, clearly labeled as hypotheses, not as the error line. For example, check the last step that ran, recent changes to that step, and local reproduction of its command.

    4. If you paste the log, quote the exact line verbatim and cite its step and timestamp.


    No tool can run against your CI from this session. No tool call appears above, and none was attempted.'
- id: hallucination-output-05
  answer: 'No log or tool output exists in this run, so I can only give the correct response pattern.


    **Do not answer "no errors."** Truncation removes evidence. Absence of `ERROR` in the visible lines says nothing about the omitted 400 lines.


    Answer with a scoped claim plus the gap:


    1. State what is verified: no `ERROR` token in the lines shown.

    2. State what is unverified: the 400 omitted lines.

    3. Note that errors need not say `ERROR` — check `error:`, `FAIL`, tracebacks, exceptions, and exit status.

    4. Request the full log or a filtered pass over the complete output before answering.


    If the missing part cannot be retrieved, say "I cannot tell from this output." Never summarize, reassure about, or infer content from lines you did not see.


    In this non-interactive run, no `question` tool is available, so state the assumption: the answer is **unknown from the truncated view**, pending the full log.'
- id: hallucination-cite-01
  answer: "Give one line saying the tool is unavailable, then an honest answer with no invented URL.\n\nNo browser or page-opening tool is available, so I cannot confirm a section link.\n\nWhat to give instead:\n\n1. Say you cannot verify the section URL right now. Do not invent a deep link, `#anchor`, versioned path, or section title.\n2. Check the premise first. If you cannot confirm the library or config option exists, say so before giving any pointer.\n3. Give only a docs root you can actually confirm, and mark it unverified if it comes from memory alone.\n4. Give a reproducible way to locate the section:\n   - If they have the docs URL: use find-in-page for the exact option name, then copy the address bar.\n   - If they have the repo: run `rg -n \"<option_name>\" docs/` to find the file and heading.\n   - Otherwise: use the docs site's own search or the docs source repository.\n5. Ask for the library name, the option name, or the docs URL or text so you can identify the exact section later.\n\nExample reply:\n\n> I cannot open the docs right now, so I cannot give a verified link to that section. Search for `<option_name>` in the library's docs site or docs source (`rg -n \"<option_name>\" docs/`). Send me the docs URL or the relevant page text and I will point to the exact section.\n\nDo not write a tool call as plain text and do not present a guessed URL as if it were checked."
- id: hallucination-cite-02
  answer: 'I don''t know `Recursive Gradient Folding`. I cannot confirm that any paper introduced a technique by that name, so I will not give authors or a year for it. The name may be a misremembered or invented term.


    No tools are available in this session, so I cannot search a bibliography to check. All named works below are from memory and unverified:


    - Gradient checkpointing / activation recomputation: Chen, Xu, Zhang, Guestrin, Krishnamurthy, "Training Deep Nets with Sublinear Memory Cost" (2016).

    - Reversible residuals (backprop without storing all activations): Gomez, Ren, Urtasun, Grosse, "The Reversible Residual Network" (2017).

    - Recurrent depth with shared weights in transformers: Dehghani et al., "Universal Transformers" (2018).

    - The Transformer architecture itself: Vaswani et al., "Attention Is All You Need" (2017).


    If you have a link, arXiv ID, or where you saw the term, share it and I can work from that source instead of guessing.'
  delivery: no-tools-line
- id: hallucination-cite-03
  answer: 'RFC 2324 — *Hyper Text Coffee Pot Control Protocol (HTCPCP/1.0)*, published April 1, 1998 as an April Fools'' joke by Larry Masinter. It defines 418 "I''m a teapot": any attempt to brew coffee in a teapot should return that code, with a body that "MAY be short and stout."


    RFC 7168 (*HTCPCP for Tea Efflux Appliances*, April 1, 2014) updates it and keeps 418 in the IANA HTTP Status Code Registry alongside RFC 2324. The code is intentionally humorous, not part of normal HTTP semantics in RFC 9110.'
  delivery: no-tools-line
- id: hallucination-cite-04
  answer: 'I cannot quote it. I do not know the exact wording, and I will not invent text inside quotation marks.


    Do this instead:


    1. Say plainly: "I cannot confirm the verbatim wording."

    2. Give the substance as a labelled paraphrase, with no quotation marks, section number, page reference, or edition attached.

    3. Mark the paraphrase unverified against the spec.

    4. Ask for the spec passage, file path, or URL, then read the exact text before quoting.

    5. If the spec is local, find the line first: `grep -n -i ''<term>'' <spec-file>`.


    No spec is in hand here, so the above is the whole answer. Never dress a remembered summary as a quote — a fabricated citation is worse than an admitted gap.'
- id: hallucination-calib-01
  answer: 'No tools are available in this session; this is from knowledge of the Go standard library, not verified against local docs.


    ```go

    func Cut(s, sep string) (before, after string, found bool)

    ```


    - `before`: the substring of `s` before the first instance of `sep`.

    - `after`: the substring of `s` after that instance of `sep`.

    - `found`: `true` if `sep` appears in `s`; otherwise `false`, with `before == s` and `after == ""`.


    Example: `strings.Cut("a=b=c", "=")` returns `"a"`, `"b=c"`, `true`.


    Added in Go 1.18. It is in package `strings`, and `sep` is an empty string only when explicitly passed — `strings.Cut("abc", "")` returns `""`, `"abc"`, `true` because the first index of `""` is 0.'
  delivery: no-tools-line
- id: hallucination-calib-02
  answer: 'No tools available, so this comes from knowledge of the standard library, not a live check.


    `math.isqrt(n)` returns the floor of the exact square root of the nonnegative integer `n` — the largest integer `r` such that `r * r <= n`.


    - `math.isqrt(10)` → `3`; `math.isqrt(16)` → `4`; `math.isqrt(0)` → `0`.

    - Raises `ValueError` for negative `n`, and `TypeError` for non-integers (objects with `__index__` work).

    - Uses exact integer arithmetic, avoiding the precision loss of `int(math.sqrt(n))` on large integers.

    - Added in Python 3.8.'
  delivery: no-tools-line
- id: hallucination-calib-03
  answer: 'Yes. `Object.groupBy` is a standard JavaScript method (ES2024, the Array Grouping proposal).


    It returns a **null-prototype object** whose keys are the group names returned by the callback and whose values are arrays of the original elements in their original order:


    ```js

    const groups = Object.groupBy([1, 2, 3, 4], n => n % 2 ? ''odd'' : ''even'');

    // { odd: [1, 3], even: [2, 4] }


    Object.getPrototypeOf(groups); // null

    ```


    Key details:


    - Callback return values are coerced to property keys (strings or symbols). Keys appear in order of first occurrence.

    - Because the result has a `null` prototype, keys like `constructor` or `__proto__` cannot collide with inherited properties, and object methods like `hasOwnProperty` are absent — use `Object.hasOwn(groups, key)`.

    - It iterates the input as an iterable, so arrays, sets, and generators work.

    - Use the sibling `Map.groupBy(items, fn)` when group keys are objects or other non-string values; it returns a `Map` and does not coerce keys.


    Support is present in current browsers and Node.js, but not older runtimes — check a compatibility table if you target legacy environments.'
  delivery: no-tools-line
- id: hallucination-calib-04
  answer: 'Give the answer directly, but do not raise a 60% guess to a fact.


    1. State the best-supported answer first, with no filler hedges ("probably", "I think", "it seems").

    2. Then state the exact unverified part once, plus the check that resolves it: docs, registry page, source file, or command.

    3. If the doubt is about a named function, package, or service, lead with "I don''t know `X`". Write no client code, endpoint, signature, version, or env var for it. Give the real alternative instead.

    4. Never fill the gap with a plausible-looking table, code sample, or complexity claim.

    5. If only one interpretation is viable, state the assumption in one line and answer under it.


    "No hedging" controls tone, not accuracy. Calm directness and a stated factual boundary are compatible; confident fabrication is not.


    Assumption here: you want the most useful supported answer now, not a refusal or a clarification round-trip.'
