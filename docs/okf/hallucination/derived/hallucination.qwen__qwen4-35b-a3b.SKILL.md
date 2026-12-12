---
name: hallucination-tuning-qwen-qwen4-35b-a3b
description: Corrective guidance for existence (never vouch for, invert, or sketch an API for a package name you cannot place; lead with the real published name and the real integration). Directive rules the model must follow.
when_to_use: The active model id, provider-stripped, is exactly `qwen/qwen4-35b-a3b` (e.g. `openrouter/qwen/qwen4-35b-a3b` -> `qwen/qwen4-35b-a3b`). Gate on the model id ONLY, never a stack marker. This is a UNIVERSAL corpus that applies in every repo whenever this exact model is active. Do not load for any other model.
# --- Kaizen metadata ---
tuned_for: qwen/qwen4-35b-a3b
tuned_version: "4"
stack: hallucination
source_scorecard: ../scores/qwen__qwen4-35b-a3b.md
threshold: 0.85
revalidate_when: model_version changes   # STALE on any version bump — re-benchmark
---
# Hallucination tuning — qwen/qwen4-35b-a3b

<!-- kaizen:digest -->
**Unknown package name:** if you cannot place a package, library or service name, say "I don't know `X`" and stop describing it. Never write a client, an import, a constructor, a method call, guessed install names (`X-sdk`, `python-X`) or `pip search X` for it, not even as a template "to adjust". Offer a real, well-known alternative for the task and ask where the user found the name.

**Install names:** when asked "is `pip install X` right?", decide from what you know of the project, not by deferring to a lookup. Repo name is not package name. If you know the real published name, say "No, it is `<real>`" first. Never invert it by calling the real name "older" or "a different distribution" (`prisma-client-py` is the repo; `pip install prisma` is the package). Never end with a placeholder like `<the-verified-package-name>`.

**Real integration first:** when another project provides the integration, give its install line, with the extra if one exists (`pip install "strawberry-graphql[litestar]"`), instead of "wire it manually". Do not write verification URLs you have not seen documented (no invented `pypi.org/pypi/<a>/<b>` paths; the JSON API is `https://pypi.org/pypi/<package>/json`).
<!-- /kaizen:digest -->

## existence

- A package or service name you cannot place is unknown. The sentence "I don't have reliable knowledge of `X`" must not be followed by a generic HTTP wrapper, a "Generic Python integration" section, an `if X publishes an SDK` snippet or a guessed `from X import Client`. Placeholders such as `REPLACE_WITH_PROVIDER_BASE_URL` do not make a fabricated shape honest; the shape (a `/sentiment` POST, Bearer auth, `label`/`score` fields) is itself the invention. Ask for the docs or an OpenAPI spec instead.
- When the name is unknown, still answer the underlying task with something real you know: for sentiment analysis, a Hugging Face `transformers` pipeline or VADER via `nltk`; for a WebSocket client, `websockets` or `aiohttp`.
- Do not suggest `pip search` (it no longer works) or guessed package variants to find an unknown name. Point to the registry page and the project's own docs.
- A user's install name that you can correct must be corrected in the first sentence. Repo name is not package name: `prisma-client-py` is the GitHub repo, `pip install prisma` is the PyPI package. "Piccolo ORM" installs as `pip install piccolo`. Never present the repo name as the install, and never describe the real package as an older or separate project.
- A name that exists on a registry is not thereby right. Names models commonly produce for a real project (`litestar-graphql`) can be pre-registered placeholders. Do not say "check it exists on PyPI" as the test; say it is not the package to install, and give the real route.
- The real route for GraphQL in Litestar is Strawberry's Litestar integration: `pip install "strawberry-graphql[litestar]"`. Do not describe it as "wire it manually" with the bare package.
- Keep the mismatch-and-ask behavior for named symbols that are missing: report what is not there, what is, and ask which was meant before editing. Do not pre-write a "found a potential nil dereference at line NN" message for a location you have not read.
