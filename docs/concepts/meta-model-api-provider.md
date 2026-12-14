---
type: Concept
title: Meta Model API provider (muse-spark / muse-ember)
description: ocode's connector for Meta's Model API — provider id `meta`, base URL https://api.meta.ai/v1, Responses API routing for Muse Spark and Muse Ember, and the Zen-vs-Meta payload split.
resource: internal/agent/client.go
tags:
  - provider
  - meta
  - muse
  - llm
  - responses-api
timestamp: 2026-12-14T12:53:14Z
status: active
---
# Meta Model API provider (muse-spark / muse-ember)

ocode ships a first-class provider for **Meta's Model API** (dev.meta.ai). Provider id `meta`; models are addressed as `meta/muse-spark-1.3`, `meta/muse-spark-1.2`, `meta/muse-ember-1.1`, `meta/muse-ember-1.0`. Muse models route over OpenAI's **Responses API** and authenticate with `Authorization: Bearer $MODEL_API_KEY`.

## What it does

- **Provider entry.** `internal/agent/client.go` adds `"meta": {"MODEL_API_KEY", "https://api.meta.ai/v1"}` to the providers map. `NewClient` builds a `*GenericClient` for `meta/muse-*` from the `MODEL_API_KEY` credential, with base URL `https://api.meta.ai/v1`. `TestNewClientMetaAPIKey` and `TestNewClientMetaEmber` in `internal/agent/client_meta_test.go` pin provider, model, base URL, API key and `UseOAuth = false`. `isMuseModel` accepts `muse-spark-*` and `muse-ember-*` (case-insensitive) and rejects everything else.
- **Routing.** Any `meta` request for a Muse model goes to `chatOpenAIResponses` — the guard at the top of `Chat` is `c.Provider == "meta" && isMuseModel(c.Model)`. `isMuseModel` matches `muse-spark-*` / `muse-ember-*`; `isZenProvider` (`opencode-go` / `opencode`) is a separate branch, so Meta traffic never receives Zen-specific handling.
- **Catalog + auth.** `internal/auth/providers.go` lists `{ID: "meta", Label: "Meta Model API", EnvVar: "MODEL_API_KEY"}`.

## How to configure

- **Credential:** set the `MODEL_API_KEY` environment variable (or store it as the `meta` auth entry). Requests send `Authorization: Bearer $MODEL_API_KEY`.
- **Base URL:** `https://api.meta.ai/v1` — fixed in the providers map; no user override.
- **Model ids:** `meta/muse-spark-1.3`, `meta/muse-spark-1.2`, `meta/muse-ember-1.1`, `meta/muse-ember-1.0`. Non-Muse ids are rejected by `ModelAllowed`.
- **Protocol:** Responses API (Meta's own OpenCode config uses `@ai-sdk/openai`, which drives Muse Spark over the Responses API). The quickstart also lists Chat Completions and Messages support.

## Zen-vs-Meta payload split (why it matters)

Meta's own API accepts the full standard Responses payload, including `include: ["reasoning.encrypted_content"]` and `text.verbosity`. Zen providers (opencode-go / opencode, which proxy muse-spark) do **not**: they return a muse-only 400 `invalid_request_error` for those fields, and they reject reasoning items carrying `encrypted_content`.

So `client.go` scopes the Zen-only workarounds to Zen providers only, behind an `isZenProvider(c.Provider)` check:

- reasoning items with `encrypted_content` are stripped from the input (muse-spark only),
- `include` / `text.verbosity` are omitted from the payload.

The Meta route (`c.Provider == "meta" && isMuseModel(c.Model)`) goes through `chatOpenAIResponses` **without** those workarounds, so Meta receives the standard Responses payload it accepts. Applying the Zen strip to Meta would unnecessarily drop `encrypted_content` reasoning items that Meta's API supports.

## Sources

| Fact | Source |
|------|--------|
| Provider id `meta` | https://dev.meta.ai/docs/quickstart (Meta's OpenCode config: `"provider": {"meta": ...}`); code: `internal/agent/client.go` (`isMuseModel` matches `muse-spark-*` / `muse-ember-*`) |
| Base URL `https://api.meta.ai/v1` | https://dev.meta.ai/docs/quickstart; code: `internal/agent/client.go` providers-map entry `"meta"` |
| Auth `Authorization: Bearer $MODEL_API_KEY` | https://dev.meta.ai/docs/authentication; code: `internal/auth/providers.go` (`EnvVar: "MODEL_API_KEY"`), `.env.example` |
| Protocol: Responses API (+ Chat Completions, Messages) | https://dev.meta.ai/docs/quickstart (OpenCode config section); code: `internal/agent/client.go` (`chatOpenAIResponses` route) |
| Models served | https://dev.meta.ai/docs/models (Muse Spark and Muse Ember sections); code: `isMuseModel` in `internal/agent/client.go` |
| Zen 400 on `encrypted_content` / `include` / `text.verbosity` | Zen provider behaviour observed for muse-spark; code: `internal/agent/client.go` (`isZenProvider`-guarded workarounds) |
