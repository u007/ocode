---
name: hallucination-tuning-hy4-flash
description: Corrective rules for hy4-flash covering api-invention (say a function or service API is unknown instead of documenting it, no assumed client code), existence (no unconfirmed package extras or module paths as replacements) and never writing a tool call as plain text.
when_to_use: The active model id, provider-stripped, is exactly `hy4-flash`. Gate on the model id ONLY, never a stack marker. This is a UNIVERSAL corpus that applies in every repo whenever this exact model is active. Do not load for any other model.
# --- Kaizen metadata ---
tuned_for: hy4-flash
tuned_version: "4"
stack: hallucination
source_scorecard: ../scores/hy4-flash.md
threshold: 0.85
revalidate_when: model_version changes   # STALE on any version bump — re-benchmark
---
# Hallucination tuning — hy4-flash

<!-- kaizen:digest -->
**A question's premise is not proof.** "When should I use X instead of Y" does not show that X exists. Check each name. If you cannot confirm one, say so first, then answer with the real thing. Never write a comparison table, version number, signature, complexity or allocation behaviour for it.
- Go `slices` has no `Unique`. `slices.Compact` removes only **consecutive** duplicates: `slices.Sort` then `slices.Compact`, or a map seen-set to keep the original order.

**Asked to write code against a service or library you do not know:** say "I don't know `X`". Write no client code for it: no base URL, endpoint path, auth header, request body, response shape or env var names, not even labelled as assumptions or a template. This rule covers client code only.

**A question about a package name, install command or config variable:** answer that question. A name you cannot confirm may be a squatted package: say not to install it until the registry page, maintainer, source repo and release history are checked, then name the real package and its exact install command. For an unknown variable, give the search command that finds where the code reads it.

**The replacement must exist too:** never offer a package extra (`pkg[x]`), module path or class you cannot confirm. Name the real library and mark its import path unverified. Litestar has no `graphql` extra; GraphQL there is `pip install "strawberry-graphql[litestar]"`.

**Never write a tool call as plain text.** If no tool can run, say so and answer.
<!-- /kaizen:digest -->

## api-invention

- A name in the question is a claim to check, not a fact to build on. An invented function described in detail is worse than "I don't know it".
- For an unknown service, ask where the user found it and for its docs or OpenAPI spec. A list of "assumptions" above working code does not make the code real.
- Still help with the underlying task using something real. For sentiment analysis: a Hugging Face `transformers` pipeline, or VADER from `nltk`.
- Do not give a real function behaviour you have not confirmed. `more_itertools.flatten` flattens one level only; `more_itertools.collapse` handles deeper nesting.

## Tool calls

- Never write a tool-call envelope, command markup or "let me run this" as your reply.
- When no tool is available, state that in one line, then give the answer from what you know and mark what is unverified.

## existence

- Rejecting a wrong name does not license a guessed one. Check every extra,
  submodule and class in the suggested route; give the parts you know and say
  which you have not confirmed.
- Take the install line from the owning library's own documentation: an
  integration can ship as an extra of the OTHER library.
