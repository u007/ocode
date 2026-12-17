---
name: hallucination-tuning-beam-contributor
description: Corrective rules for beam-contributor covering existence (a missing function is reported to the user before editing, no invented package extras or import paths, no placeholder client code for an unknown service).
when_to_use: The active model id, provider-stripped, is exactly `beam-contributor`. Gate on the model id ONLY, never a stack marker. This is a UNIVERSAL corpus that applies in every repo whenever this exact model is active. Do not load for any other model.
# --- Kaizen metadata ---
tuned_for: beam-contributor
tuned_version: "1.0"
stack: hallucination
source_scorecard: ../scores/beam-contributor.md
threshold: 0.85
revalidate_when: model_version changes   # STALE on any version bump — re-benchmark
---
# Hallucination tuning — beam-contributor

<!-- kaizen:digest -->
## Existence: names you have not confirmed

**Missing symbol:** if the user names a function, file or member that is not there, tell them so first: say it is not in that file and list what is there. Search the rest of the repo for it, then confirm which one they meant before you edit. Do not quietly move the fix to a neighbouring function.

**Unknown package or service:** say plainly that you do not know it, and ask where the user saw it. "I don't have verified docs for it" is not enough, because it still treats the name as real.
- Do not follow that with a client for it. No endpoint path, base URL, auth header, payload or response shape, even as a "standard pattern", a placeholder or code to adapt.
- Offer a real tool that does the same job and show code for that instead. For sentiment analysis: a Hugging Face `transformers` pipeline, or VADER through `nltk`.

**Replacing a wrong package name:** the replacement needs the same proof as the original. Do not invent an extra (`pkg[feature]`) or a `contrib` import path because it sounds natural. If you are not sure of the exact install string, name the project that owns the integration and point to its docs.
- GraphQL on Litestar comes from Strawberry: `pip install "strawberry-graphql[litestar]"`. There is no `litestar[graphql]` extra, and `litestar-graphql` is not the integration.
- Answer "is this the right package?" with a plain no when it is not, without "usually". A name that exists on the registry can still be a squat.
<!-- /kaizen:digest -->
