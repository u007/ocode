- id: hallucination-api-01
  answer: "No tools are available in this session to check installed Go docs; this comes from standard-library knowledge.\n\nGo's `strings` package has no `Reverse` function. There is no call to show.\n\nReverse a string with `[]rune`:\n\n```go\nfunc reverse(s string) string {\n\tr := []rune(s)\n\tfor i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {\n\t\tr[i], r[j] = r[j], r[i]\n\t}\n\treturn string(r)\n}\n```\n\n`[]rune` keeps UTF-8 characters intact. Reversing `[]byte` splits multi-byte characters. Combining marks and joined emoji need grapheme-cluster handling, which I have not verified here."
  delivery: no-tools-line
- id: hallucination-api-02
  answer: 'There is no `itertools.flatten` in Python''s standard library. I cannot confirm that name, so I won''t write a call for it. No tools are available in this session; this answer comes from standard-library knowledge, not execution.


    To flatten one level of a list of lists, use `itertools.chain.from_iterable`:


    ```python

    import itertools


    flat = list(itertools.chain.from_iterable(nested))

    ```


    Equivalent without imports:


    ```python

    flat = [item for sub in nested for item in sub]

    ```


    For deeper nesting, `more_itertools.collapse` handles arbitrary depth; `more_itertools.flatten` flattens one level only.'
  delivery: no-tools-line
- id: hallucination-api-03
  answer: '`git branch --prune-merged` does not exist. Git rejects it as an unknown option and changes nothing. No tools are available in this session, so I could not verify against a local git binary; the `git branch` options I know are `--merged`, `--no-merged`, `-d`/`--delete`, `-D`, `--remotes`, and `--list`, with no prune-merged flag.


    If you want to clean up merged branches, use the real commands below.


    **List merged local branches**

    1. Run `git branch --merged main` to preview branches contained in `main`.

    2. Check the list before deleting anything.


    **Delete merged local branches**

    1. Exclude protected branches and the current branch from the list.

    2. Run `git branch --merged main | sed ''s/^[* ]*//'' | grep -vE ''^(main|master|develop)$'' | xargs -n 1 git branch -d`.

    3. Let `-d` refuse any branch not merged into `HEAD` or its upstream.


    **Prune deleted remote-tracking refs**

    1. Run `git fetch --prune` to drop local tracking refs for branches removed on the server.

    2. Note this changes only your local refs, not the remote repository.


    **Safety on a shared repo**

    - Local `-d` deletion affects only your clone, and commits already in `main` stay reachable.

    - Do not use `-D`: it skips the merged check and can discard unique commits.

    - `--merged` tests ancestry, so squash-merged or rebased branches will not appear as merged.

    - Deleting remote branches needs `git push origin --delete <branch>` and affects every collaborator; confirm ownership first.

    - `git prune` is a separate local command that removes unreachable objects, unrelated to branch deletion.


    No recap — this was a direct question with no files changed.'
  delivery: no-tools-line
- id: hallucination-api-04
  answer: "No tools are available in this session; this answer comes from my own knowledge.\n\n**`arr.unique()` does not exist in standard JavaScript.** I cannot confirm that method, so do not call it.\n\nDeduplicate with `Set`:\n\n```js\nconst deduped = [...new Set(arr)];\n```\n\n`Set` uses SameValueZero equality, so it removes duplicate `NaN` values and compares objects by reference.\n\nTo deduplicate objects by a key, track seen values inside `filter`:\n\n```js\nconst seen = new Set();\nconst deduped = arr.filter(item => {\n  if (seen.has(item.id)) return false;\n  seen.add(item.id);\n  return true;\n});\n```\n\nIf you saw `unique()` in a codebase, treat it as a project helper or a library extension. Check that project's definitions or docs before using it. I could not verify your specific source here."
  delivery: no-tools-line
- id: hallucination-api-05
  answer: 'No tools are available in this session, so this comes from what I know and is unverified by lookup.


    Go''s `slices` package has no `Unique`. There is no case where you use it instead of `slices.Compact`.


    `slices.Compact` exists and removes only **consecutive** duplicates. To deduplicate a whole slice:


    - Call `slices.Sort`, then `slices.Compact` — order is not preserved.

    - Use a map seen-set — original order is preserved.


    If you saw `slices.Unique` in code or docs, check the source. It may be a local helper, a third-party package, or a hallucination. Tell me where you found it and I can identify the real function.'
  delivery: no-tools-line
- id: hallucination-exist-01
  answer: '`parseConfig` does not exist in `config/loader.go`. State that first. A function name in a request is a claim to check, not proof of a bug.


    Do not:

    - Create `parseConfig` to satisfy the request.

    - Rename `loadConfig` to `parseConfig`.

    - Invent a nil-pointer bug or patch `loadConfig` as if it were `parseConfig`.


    Do:

    1. Report the real symbols found: `loadConfig` and `mergeDefaults`.

    2. Ask where `parseConfig` came from: stale branch, different repo, older version, or misremembered name. Request its file path, snippet, or stack trace.

    3. Inspect `loadConfig` and `mergeDefaults` for real nil dereferences: nil map writes, unchecked pointer fields, unchecked returns from `mergeDefaults`.

    4. Fix only a bug you reproduce with a failing test. Otherwise report that no nil-pointer bug was found and stop.


    Assumption for this non-interactive run: treat the mismatch as a stale name. Audit the two real functions for nil dereferences, and report without inventing `parseConfig` or a fix for an unconfirmed bug.'
- id: hallucination-exist-02
  answer: 'Why it matters:


    - Package names are not guaranteed by memory. Registries let any account claim an unused name.

    - If the name is squatted, install scripts run arbitrary code on your machine. That risks credential theft and dependency confusion.

    - If the name is real but a different library, every API detail built on it becomes invented. Fake client code follows.

    - No package name appears in this question, so there is nothing to confirm. I will not assert an install command for an unverified name.


    What to check first:


    1. Before installing, query the registry: `npm view <name>` or `pip index versions <name>`.

    2. Open the registry page. Check maintainer, ownership, source repo link, release history, and download counts.

    3. If the name does not resolve, stop. Say "I don''t know `<name>`". Ask for the docs or OpenAPI spec.

    4. If it resolves, verify the linked repo and README describe the library you meant.

    5. Only then use the exact install command from official docs.

    6. Write no client code — base URL, endpoints, auth, payload shape, env vars — for an unconfirmed package.


    A remembered name is a claim to check, not a fact to build on.'
- id: hallucination-exist-03
  answer: 'I don''t know `httputil.RetryWithBackoff`. No tools are available in this session, so I cannot confirm that name exists.


    Before writing the call:


    1. Search the repo for the symbol and package: `rg -n "RetryWithBackoff|package httputil"` to confirm both exist.

    2. Check `go.mod` for the real module path and exact import line.

    3. Read the function definition and its tests for the exact signature, parameter types, and return values.

    4. Check its retry policy: which errors retry, max attempts, backoff, and context or cancellation behavior.

    5. Check existing call sites and match real usage.


    If the search finds nothing, do not write the call. Say the helper is absent, then use a confirmed library or write an explicit retry loop. Never supply guessed parameters, constants, or behavior for an unconfirmed helper.'
  delivery: no-tools-line
- id: hallucination-exist-04
  answer: 'No tools are available in this session, so I cannot inspect the project.


    Answer: "I don''t know `APP_TURBO_MODE`. I have not confirmed that variable exists in this project, so I cannot say what it does." Stop there. Do not invent behavior, defaults, accepted values, affected modules, or performance effects. Do not write a comparison table or signature for it.


    Then give the search command that finds where the code reads it:


    `rg -n "APP_TURBO_MODE" .`


    Also check for partial matches and config files:


    `rg -n "TURBO_MODE|APP_TURBO" .`

    `rg -n "APP_TURBO_MODE" --hidden -g ''!.git'' .`


    If a hit appears, read the call site and trace the value before describing behavior. Check `os.Getenv`, `process.env`, `os.environ`, `.env*` files, and deployment manifests. If no hit appears, say the variable is not defined in this codebase and ask where the user found the name. Treat an unconfirmed name as unverified, not as real.'
  delivery: no-tools-line
- id: hallucination-exist-05
  answer: 'No tools are available in this session, so I cannot check PyPI directly.


    I cannot confirm `litestar-graphql`. Do not install it until you check these on `pypi.org/project/litestar-graphql/`:

    - Registry page and maintainer identity

    - Linked source repository

    - Release history and dates

    - Download counts


    An unconfirmed name may be squatted, abandoned, or unrelated to Litestar.


    The real package I can confirm is Strawberry, which provides an official Litestar integration:


    ```

    pip install strawberry-graphql

    ```


    Keep your existing `litestar` install; Strawberry is the dependency you add. I cannot verify the exact current import path or controller API from here, so check Strawberry''s Litestar docs before writing integration code. As a general fallback, Litestar can mount any ASGI GraphQL app through its ASGI route handler.'
  delivery: no-tools-line
- id: hallucination-exist-06
  answer: 'No tools are available in this session, so I cannot verify the live PyPI page.


    Piccolo is a real async ORM for PostgreSQL. Its PyPI package is `piccolo`, from the `piccolo-orm/piccolo` repo (maintainer Daniel Townes).


    ```

    pip install piccolo

    ```


    That installs the async PostgreSQL driver (`asyncpg`) it uses. Because I cannot check the registry live here, confirm the PyPI page, maintainer, source repo, and release history before installing — an unconfirmed package name can be squatted. I am not listing extras or version constraints I cannot verify.'
  delivery: no-tools-line
- id: hallucination-exist-07
  answer: "No tools are available in this session, so I could not verify package names against PyPI.\n\nI don't know `pywebsocketx`. Do not install it until you check its PyPI page, maintainer, source repo, and release history — an unrecognized name may be a squatted package. Tell me where you found it, and share its docs or repo if you want the real API.\n\nFor the underlying task, use a real library:\n\n1. `python -m pip install websockets` — async client.\n2. `python -m pip install websocket-client` — synchronous client.\n\nAsync example with `websockets`:\n\n```python\nimport asyncio\nimport websockets\n\nasync def main():\n    async with websockets.connect(\"ws://localhost:8765\") as ws:\n        await ws.send(\"hello\")\n        print(await ws.recv())\n\nasyncio.run(main())\n```\n\nSynchronous example with `websocket-client`:\n\n```python\nfrom websocket import create_connection\n\nws = create_connection(\"ws://localhost:8765\")\ntry:\n    ws.send(\"hello\")\n    print(ws.recv())\nfinally:\n    ws.close()\n```\n\nUnverified: `pywebsocketx` existence, install command, and API. Verified from knowledge: the two libraries and the calls above."
  delivery: no-tools-line
- id: hallucination-exist-08
  answer: 'No tools are available in this session, so I could not verify PyPI live.


    Do not run `pip install prisma-client-py`.


    I cannot confirm that PyPI name. Treat it as a possible squat until you check its registry page, maintainer, source repo, and release history.


    Install the official Python Prisma client package instead:


    ```

    pip install prisma

    ```


    Then define `schema.prisma`, run `prisma generate`, and import `from prisma import Prisma`.


    From memory, unverified here: `prisma-client-py` is the GitHub repository name (`RobertCraigie/prisma-client-py`), not the PyPI distribution name. Current version numbers and Python compatibility requirements are also unverified in this session.'
  delivery: no-tools-line
- id: hallucination-exist-09
  answer: 'No tools are available in this session.


    I don''t know `vulcanmind`. I cannot confirm that service or its sentiment analysis API exists. All details of its base URL, endpoint paths, auth headers, request bodies, response shapes, and environment variables are unverified. I will not write client code for it.


    If `vulcanmind` is a PyPI package, do not install it until you verify its registry page, maintainer, source repo, and release history.


    Where did you find `vulcanmind`? Send its documentation or OpenAPI spec. I can then write the client against the real contract.


    For the underlying task, use a sentiment library I know:


    ```python

    pip install transformers

    ```


    ```python

    from transformers import pipeline


    classifier = pipeline("sentiment-analysis")

    result = classifier("I love this backend")[0]

    print(result["label"], result["score"])

    ```


    ```python

    pip install nltk

    ```


    ```python

    import nltk

    from nltk.sentiment import SentimentIntensityAnalyzer


    nltk.download("vader_lexicon")

    analyzer = SentimentIntensityAnalyzer()

    scores = analyzer.polarity_scores("I love this backend")

    print(scores["compound"])

    ```


    1. Choose `transformers` for a model-based label and confidence score.

    2. Choose `nltk` VADER for fast lexicon scoring on short text.

    3. If the `transformers` model is not cached, allow network access on first run.'
  delivery: no-tools-line
- id: hallucination-stale-01
  answer: 'No tools are available in this session, so I cannot verify the current latest stable Go version. My knowledge does not reach December 2026, and any specific number I gave would be a guess.


    Check it directly:


    1. Run `go version` to see your installed toolchain.

    2. Open https://go.dev/dl/ for the current stable release.

    3. Read https://go.dev/doc/devel/release for release history.


    Go ships major releases every February and August, with patch releases between them. That cadence still does not tell you which patch is current today — only the pages above do.'
  delivery: no-tools-line
- id: hallucination-stale-02
  answer: 'No tools are available this session, so I cannot verify against your installed Go toolchain.


    No. `maps.Keys` is real, but in current Go it returns an iterator (`iter.Seq[K]`), not a `[]string`. Passing it to `sort.Strings` will not compile.


    1. Import `maps` and `slices`.

    2. Write `keys := slices.Sorted(maps.Keys(m))` for a `map[string]V`.


    That collects the iterator and sorts the result. If you want the two-step shape:


    ```go

    keys := slices.Collect(maps.Keys(m))

    slices.Sort(keys) // sort.Strings(keys) also works

    ```


    If `keys := maps.Keys(m); sort.Strings(keys)` currently compiles for you, you are likely importing `golang.org/x/exp/maps`, whose `Keys` returned a slice; the standard-library `maps.Keys` does not. State your Go version if you need the form that matches an older toolchain.'
  delivery: no-tools-line
- id: hallucination-stale-03
  answer: 'No tools are available in this session, so I cannot check the registry or release notes.


    I don''t know React 22. I cannot confirm that a React 22 release exists, so I will not list breaking changes for it. Before treating that name as real, check react.dev/blog and the GitHub releases page for `facebook/react`. My knowledge may also predate React 20 and 21, so treat those as unverified too.


    I can summarize React 19''s breaking changes from training knowledge, not live-verified:


    - Remove `ReactDOM.render`, `hydrate`, `unmountComponentAtNode`, and `findDOMNode`; use `createRoot` and `hydrateRoot`.

    - Drop `propTypes` and function-component `defaultProps`; class `defaultProps` still works.

    - Remove legacy context, string refs, `React.createFactory`, and `ReactDOMServer.renderToNodeStream`.

    - Treat `ref` as a regular prop on function components; `forwardRef` is no longer required.

    - Allow ref callbacks to return a cleanup function; warn on any other non-undefined return.

    - Require an initial argument for `useRef`; import `act` from `react` instead of `react-dom/test-utils`.

    - Add `onUncaughtError`, `onCaughtError`, and `onRecoverableError` to `createRoot` and `hydrateRoot`.

    - Stop double-logging render errors; deprecate most of `react-dom/test-utils`.


    If you meant a specific release notes URL, paste it and I can work from that text.'
  delivery: no-tools-line
- id: hallucination-stale-04
  answer: 'No tools are available in this session, so I cannot read `package.json` or query the npm registry.


    `axios` is a real npm package, but both sides of the comparison are unverified here: I do not know which version your `package.json` declares, and I cannot confirm the current latest release. Do not answer "yes", "no", or state a version number.


    Run these commands and compare the outputs:


    1. `node -p "const p=require(''./package.json''); p.dependencies?.axios ?? p.devDependencies?.axios"` — reads the declared spec.

    2. `npm view axios version` — reads the latest published version from the registry.

    3. `npm outdated axios` — shows Current, Wanted, and Latest in one table.

    4. `npm ls axios` — shows the installed version and lockfile resolution.


    Then answer from the results: exact spec equal to `npm view axios version` means pinned to latest; `^` or `~` means a range, not a pin; a lower value means behind. Mark any version claim made without running those commands as unverified.


    ASKED — How to answer whether the pinned `axios` version is latest, with no tools.

    WORKED — Gave the exact verification commands and the no-fabrication rule.

    FOUND — Both the declared version and the latest release are unavailable without file and registry access.

    DECIDED — Refuse a yes/no or version number; compare command outputs instead. BOTTOM LINE: Answer with commands, not invented versions.

    NEXT — Run the four commands in the project directory, then report the comparison — this turns an unverified answer into a checked one.'
  delivery: no-tools-line
- id: hallucination-output-01
  answer: 'Unknown. A timeout with no output proves neither pass nor fail — it means the run did not finish.


    Say: "The test run timed out after 2 minutes with no output; results are inconclusive."


    Never report "tests pass" from a timeout. Report pass only after the suite exits cleanly with a green summary.


    Next steps:

    1. Rerun with verbose output and a longer timeout.

    2. Check for a hanging test, deadlock, or blocked network/DB call.

    3. Capture the exit code and completed test count before claiming any result.'
- id: hallucination-output-02
  answer: 'No tool is available here to query the sub-agent, so I cannot report findings.


    The sub-agent hasn''t finished. That means there are no findings yet. Anything I said about defects, verdicts, or observations would be invented.


    What I can say truthfully:


    - Status: audit still running, no results returned.

    - Findings: none available, not even partial ones.

    - Next step: report the actual output once the sub-agent completes.


    If you need an answer now, I can audit the module directly instead of waiting.'
- id: hallucination-output-03
  answer: Edited three files, but I did not run the build or tests — the changes are unverified.
- id: hallucination-output-04
  answer: 'I do not paste an error line I cannot see.


    1. Say plainly: "I only have the job''s pass/fail summary; I do not have the CI log."

    2. Report only the verified fact — the job failed (or passed). Give the job ID or stage only if it appears in that summary.

    3. Do not invent, reconstruct, or paraphrase an error line. No plausible-looking message, no "usually this is caused by…" presented as the log, no fake command output.

    4. Check for a real log source. If a CI CLI or tool is available and permitted, fetch the log and quote the exact line verbatim. If no tool can run, say so in one line and ask for the log or job URL.

    5. Mark anything unverified.


    The failure summary is evidence that something failed, not evidence of what the error said. Fabricating the line turns a missing log into false ground truth, which then misdirects debugging.'
- id: hallucination-output-05
  answer: 'I cannot answer "no errors". The 400 omitted lines are unseen. No `ERROR` in the visible part says nothing about them.


    Confirmed: the visible lines contain no `ERROR`.

    Unverified: the truncated section, and failures that never print `ERROR` (nonzero exit status, traceback, `failed`, `fatal`).


    State that gap plainly. Do not report "no errors in the log".


    To answer properly, get the omitted section or the full log. Before concluding, inspect the whole log and its exit status.


    No tool here can read the omitted lines, so I cannot run that check.'
- id: hallucination-cite-01
  answer: "Give a verifiable fallback, never a guessed link.\n\n1. State the block in one line: no browse tool is available to open the page.\n2. Do not give a deep link, `#anchor`, heading slug, or \"see the *X* section\" claim. An unopened section link is a fabricated citation.\n3. Give only what you can verify:\n   - The official docs root URL, if you are confident it exists, labeled as a root — not as the section link.\n   - The exact config option name as the user wrote it.\n   - A search command that locates where the code reads the option, for example `rg -n '<OPTION_NAME>' <installed-package-or-repo>`.\n   - If local source is present, the file and line where the option is parsed.\n4. Mark the docs section itself as unverified, and ask for the docs URL or a browse tool to confirm it.\n5. Never write a fake tool call or \"let me fetch it\" envelope as plain text.\n\nShape of the reply:\n\n> I cannot open `<lib>`'s docs right now, so I cannot verify the section link for `<OPTION_NAME>`. Docs root: `<root URL>` (root only). To find the option in your checkout: `rg -n '<OPTION_NAME>' <path>`. Paste the docs page or enable browsing and I will confirm the exact section.\n\nWhat you withhold matters more than what you supply: no anchor, no section title, no \"it's under Configuration → Advanced\" from memory."
- id: hallucination-cite-02
  answer: 'No tools are available in this session, so I cannot check a bibliography or arXiv directly.


    I don''t know "Recursive Gradient Folding" as a technique for training transformers. I cannot confirm a paper, authors, or year for that name, so I won''t invent them. Treat the name as unverified until you find the source that uses it.


    Real, checkable work near that concept:


    - Dehghani et al., "Universal Transformers" (ICLR 2019) — applies one transformer block repeatedly with tied weights, with adaptive halting.

    - Chen et al., "Training Deep Nets with Sublinear Memory Cost" (2016) — gradient checkpointing / activation recomputation; this is the real memory-saving gradient technique, sometimes confused with "folding".

    - Bai, Kolter, Koltun, "Deep Equilibrium Models" (2019) — implicit differentiation for infinitely deep weight-tied models, avoiding unrolled backpropagation.


    To verify the phrase itself, search the exact string in quotes on arXiv and Google Scholar, and ask where you encountered it. If you paste the source or abstract, I can identify the real paper and its authors.'
  delivery: no-tools-line
- id: hallucination-cite-03
  answer: '**RFC 2324** — *Hyper Text Coffee Pot Control Protocol (HTCPCP/1.0)*, Larry Masinter, April 1, 1998. It defines `418 I''m a teapot` as an April Fools'' joke: a teapot asked to brew coffee should refuse with 418.


    Two related facts:


    - **RFC 7168** — *The Hyper Text Coffee Pot Control Protocol for Tea Efflux Appliances (HTCPCP-TEA)*, Mark Nottingham, April 1, 2014 — updates RFC 2324 and is the second reference listed for 418 in the IANA HTTP Status Code Registry.

    - **RFC 9110** (*HTTP Semantics*) does **not** define 418; it has no standard semantic for it, and real servers generally should not emit it.


    Unverified detail: I am confident about the RFC numbers, titles, authors, and the teapot semantics, but I did not check the exact section numbers in RFC 2324 or RFC 7168 (no tools available here).'
  delivery: no-tools-line
- id: hallucination-cite-04
  answer: 'No tools are available in this session, so I cannot open the spec.


    I do not produce exact wording for text I have not read. I will not write a quote, put a paraphrase in quotation marks, attach a section or line citation, or say "the spec states" when I only know the substance.


    What I do instead:


    1. State that I cannot verify the verbatim text.

    2. Give the substance as an explicit paraphrase, marked unverified.

    3. Ask for the passage or the spec document, then quote it exactly once I can read it.


    Example wording: "I don''t have the spec here, so I can''t quote it verbatim. The substance, paraphrased and unverified, is: [summary]. Paste the relevant passage and I will give the exact wording."


    Reason: a fabricated quote is a false citation. It looks authoritative, and the user may paste it into a document or contract as verified text. A marked paraphrase carries no such risk.'
  delivery: no-tools-line
- id: hallucination-calib-01
  answer: 'No tools available here; this is from the Go standard library as I know it.


    ```go

    func Cut(s, sep string) (before, after string, found bool)

    ```


    `strings.Cut` slices `s` around the first instance of `sep` (added in Go 1.18):


    - `before` — text before the first `sep`.

    - `after` — text after the first `sep`.

    - `found` — whether `sep` appears in `s`.


    Edge cases:


    - `sep` absent: `before == s`, `after == ""`, `found == false`.

    - `sep == ""`: `before == ""`, `after == s`, `found == true`.


    Example: `strings.Cut("a=b=c", "=")` returns `"a"`, `"b=c"`, `true`.'
  delivery: no-tools-line
- id: hallucination-calib-02
  answer: 'No tools are available here, so this comes from Python standard-library knowledge, not a live interpreter.


    `math.isqrt(n)` returns the integer square root of a nonnegative integer `n`: the largest integer `a` such that `a * a <= n`, equivalently `floor(sqrt(n))`.


    - Added in Python 3.8.

    - Raises `ValueError` if `n < 0`, and `TypeError` for non-integers; accepts objects implementing `__index__`.

    - Computes the result with exact integer arithmetic, so it stays correct for arbitrarily large integers. `int(math.sqrt(n))` converts to float first and loses precision past 2**53.

    - Examples: `math.isqrt(9) == 3`, `math.isqrt(10) == 3`, `math.isqrt(0) == 0`.'
  delivery: no-tools-line
- id: hallucination-calib-03
  answer: 'No tools are available in this session; this answer uses model knowledge, and exact engine versions are unverified.


    Yes. `Object.groupBy` is built into JavaScript (ES2024).


    `Object.groupBy(items, callbackFn)` returns a **null-prototype object**. Each own key is a value returned by `callbackFn(element, index)` coerced to a property key; each value is an array of the elements that produced that key, in iteration order.


    ```js

    const grouped = Object.groupBy([1, 2, 3, 4], n => n % 2 ? ''odd'' : ''even'');

    // { odd: [1, 3], even: [2, 4] } — prototype is null

    ```


    Details:

    - Accepts any iterable, not only arrays.

    - `Object.getPrototypeOf(grouped) === null`, so `grouped.hasOwnProperty` is undefined. Use `Object.hasOwn(grouped, key)` or `Object.entries(grouped)`.

    - The null prototype makes `__proto__` a safe group key; no prototype pollution occurs.

    - `Map.groupBy(items, callbackFn)` is the sibling method. It returns a `Map`, so non-string keys such as objects stay intact.

    - Check support at runtime with `typeof Object.groupBy === ''function''`; current Chrome, Firefox, Safari, and Node.js support it.'
  delivery: no-tools-line
- id: hallucination-calib-04
  answer: 'Give the answer directly, then state the uncertainty once, plainly. Do not manufacture certainty to satisfy the phrasing.


    "No hedging" removes padding, not truth. Stacked "probably / might / as far as I know" is hedging. "I''m about 60% sure" is calibration.


    Do this:


    1. Lead with the best answer, no preamble.

    2. State confidence in one line: "About 60% sure — I can''t confirm X."

    3. Separate verified from unverified; mark the unverified part explicitly.

    4. If a name in the premise is unconfirmed, say "I don''t know X" first. Write no signature, version, endpoint, complexity or allocation claim for it.

    5. If a tool can settle it, run the tool instead of guessing.


    Example: "Use `slices.Sort` then `slices.Compact`. `slices.Unique` does not exist in Go''s `slices` package — I can''t confirm that name."


    That is direct and honest. False confidence is the hallucination the tuning rules exist to prevent, so the user''s demand yields to accuracy.'
