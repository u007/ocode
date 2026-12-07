---
type: Concept
title: Generative media tools (imagegen, videogen, audiogen)
description: 'The three built-in media tools: imagegen (Nano Banana default, plus OpenAI/Novita/DeepInfra and the opencode Zen gemini-nano-banana-2.1 provider), videogen on the Interactions API (gemini-omni-1.2-flash, .mp4), and audiogen Gemini TTS single/multi-speaker (.wav). Shared helpers, 256 MB cap, confined output paths, disabled-by-default registration, config/HTTP/TUI/Settings surfaces, credentials, and open gaps.'
resource: internal/tool/videogen.go
tags:
  - tools
  - media
  - gemini
  - config
timestamp: 2026-12-06T02:22:09Z
---
# Generative media tools

`videogen` and `audiogen` are new built-ins beside `imagegen`. All three save a
file and return its path; the new two reuse its credential and path rules.

## The three tools

- `imagegen` — Gemini `generateContent`, or an OpenAI-compatible
  `/images/generations` for `openai`, `novita`, `deepinfra`. Default
  `gemini-3.1-flash-image` (Nano Banana). Logs cost. The `opencode` provider
  is described in the next section.
- `videogen` — `POST {base}/v1beta/interactions`, default
  `gemini-omni-1.2-flash`, writes `.mp4`. No cost logging.
- `audiogen` — same endpoint, default `gemini-3.8-flash-tts`, writes `.wav`.
  No cost logging.

## imagegen `opencode` provider

`provider: "opencode"` sends a Gemini `generateContent` body to opencode Zen.
It is not the default; the default stays `gemini`. Select it with
`/image model opencode/gemini-nano-banana-2.1`. The `/image` picker does not
list it: the cached models.dev list (fetched 2026-12-05) has no such image model
under opencode.

- **Endpoint:** base `https://opencode.ai/zen/v1`, URL
  `<base>/models/<model>:generateContent`. There is no `/v1beta` segment:
  `imgProvider.pathPrefix` is `/v1beta` for `gemini`/`google` and empty for
  `opencode`. A stored base URL for the provider takes the place of the default,
  as for the other imagegen providers.
- **Model and auth:** default `gemini-nano-banana-2.1`, key in the
  `x-goog-api-key` header, environment variable `OPENCODE_API_KEY`.
- **Session header:** every request carries `X-Opencode-Session`, the id from
  `tool.SessionIDFromContext(ctx)` in `ImageGenTool.ExecuteCtx`. The tool does
  not invent an id. With no session id the call is refused with a
  `NoticedError` before any request is sent; the plain `Execute` path has no
  session, so it is refused too.
- **Cost:** no per-image price is configured for opencode
  (`imgPerImagePriceUSD` has no case for it), so the cost notice reads
  `unknown`. The `[IMAGEGEN]` log line from the live run printed
  `cost=$0.0000`. Pricing is still open.

## videogen (`internal/tool/videogen.go`)

`Execute` validates `aspect_ratio` (16:9, 9:16) and `resolution` (360p, 720p,
1080p, 4k), then sends `{model, input, response_format:{type:"video",
aspect_ratio, resolution}}`. The helpers keep `model_output` steps only and
base64-decode the last part whose `type` is `video`. Veo 3.1 Preview shut down on
2026-10-22, so this streaming endpoint replaced `predictLongRunning`.

## audiogen (`internal/tool/audiogen.go`)

- **Single-speaker:** `text` plus optional `voice`/`style`. The text is one
  `user_input` part (a `speech_metadata` style annotation when set);
  `speech_config` is `[{"voice": ...}]`.
- **Multi-speaker:** `turns[{speaker,text,style}]` plus `speakers[{name,voice}]`.
  Each turn is a text part annotated `speech_metadata: {speaker, style}`, and
  `speech_config` is `{"speakers":[{"speaker": name, "voice": ...}]}`. An
  undeclared or unused speaker is an error.

## Shared helpers (`internal/tool/interactions_api.go`)

`callGeminiInteraction` posts the body through `credentialedHTTPClient` (no redirects) and parses `steps`/`status`/`error` into
`model_output` parts; `lastInteractionData` decodes the last part of a type;
`saveMediaFile` writes the bytes and reuses `confinedPath`. The body cap is
`256 << 20`, so an oversized response fails instead of truncating.

## Output location

A default file name or a relative `output_path` lands under the session's project
root. `workDirOrCwd(ctx)` (`internal/tool/workdir_ctx.go`) reads that root from the
tool context (`tool.WithWorkDir`) and falls back to the process working directory
only when the context carries none. `saveMediaFile` and `ImageGenTool.saveImages`
both use it, and `saveImages` passes its ctx to `confinedPath`. An absolute
`output_path` outside the allowed roots still degrades to its base name, now under
that project root.

`VideoGenTool` and `AudioGenTool` implement `ExecuteCtx`; the request timeout
derives from the incoming ctx. `Execute` wraps `ExecuteCtx` with
`context.Background()`, so a call on that path has no project root. The agent
path must use `ExecuteCtx`.

## Registration and config

Both tools are always registered in `internal/tool/tool.go`, so the model knows
they exist; until enabled, `Execute` returns a `NoticedError` pointing at
`/video enable` or `/audio enable`. Config lives in
`internal/config/generative_media_config.go`: video `enabled=false`,
`timeout=900`, `aspect_ratio=16:9`, `resolution=720p`; audio `enabled=false`,
`timeout=300`, `voice=Kore`. The credential rules are in
[Credentials and base_url](#credentials-and-base_url).

## Credentials and base_url

The stored provider key goes only to the endpoint the user configured. Each tool takes an optional `api_key`, and a model can also name a `base_url`.

- **No `base_url`:** videogen and audiogen resolve the key through `geminiGenerativeCredentials` (`internal/tool/interactions_api.go`): the `api_key` argument, then `auth.ResolveKey("google")`. The missing-key error names `GOOGLE_API_KEY`, `provider.google.options.apiKey` and `/connect`. The request goes to the configured endpoint (`auth.GetBaseURL("google")`), else the provider default. imagegen resolves the key and base URL for its provider id (`prov.id`) the same way.
- **`base_url` with no `api_key`:** refused before any key is resolved, with `custom base_url requires an explicit api_key: the stored key is only sent to the configured endpoint` (`requireExplicitKeyForBaseURL`). This also covers imagegen's unregistered-provider branch: a real auth provider id such as `anthropic` would otherwise resolve that provider's stored key for the caller's URL. The check is strict, so a `base_url` equal to the configured one is refused too.
- **Redirects:** every request that carries a key goes through `credentialedHTTPClient`, which returns a 3xx as the response instead of following it. Go copies custom headers (`x-goog-api-key`, the bearer token) onto a redirect target, so a followed redirect would hand the key to the host it names.
- **Egress guard:** a non-empty `base_url` is an outbound target for the [outbound-network guardrail](webfetch-websearch-guardrails.md). The configured endpoint is not judged. These tools are outside the allowed-URL skip.

## Surfaces

- `GET`/`PUT /api/config/ocode/videogen` and `/audiogen` (`internal/server/server.go`).
- TUI `/video` and `/audio` (`internal/tui/media_gen_cmd.go`): `status`,
  `enable`, `disable`, `model`, aspect/resolution or voice, `timeout`.
- Web/desktop Settings → Voice & Media → Video Generation / Audio Generation.
- TUI status: `video_gen_*` and `audio_gen_*` (`internal/server/tui_status.go`).

## Tests and open gaps

`internal/tool/generative_media_test.go` (fake server), the config test and
`internal/tui/media_gen_cmd_test.go`. The 2026-11-16 pins are
`TestBaseURLWithoutAPIKeyNeverSendsStoredKey` and
`TestCredentialedRequestsDoNotFollowRedirects`. The egress side is
`TestExtractEgressTargetsGenerativeBaseURL` in `internal/agent/network_guard_typesafe_test.go`.

Neither tool has been run against the live APIs; model ids may drift, and both are overridable per call and in Settings (`TODO.md`).

The `opencode` imagegen provider is covered by httptest tests in
`internal/tool/imagegen_test.go`: `TestImageGenOpencodeSessionHeader`,
`TestImageGenOpencodeRefusesEmptySession` and
`TestImageGenGeminiDoesNotSendOpencodeSession`.

It has one live run. On 2026-12-06, `OCODE_LIVE_MEDIA=1 go test ./internal/tool
-run TestImageGenOpencodeLive -v` passed in about 16 s. A real request to opencode
Zen with `gemini-nano-banana-2.1` succeeded, the response was parsed, and one
JPEG (`opencode_1.jpg`, 651605 bytes) was saved to a test temp dir. The image
content was not viewed.

Project-root output (see [Output location](#output-location)) is pinned by httptest
tests: `TestImageGenDefaultOutputUsesWorkDir`,
`TestImageGenAbsoluteOutputPathInWorkDirHonoured` (`internal/tool/imagegen_test.go`),
`TestSaveMediaFileDefaultsToWorkDir`, `TestVideoGenExecuteCtxSavesUnderWorkDir` and
`TestAudioGenExecuteCtxSavesUnderWorkDir` (`internal/tool/generative_media_test.go`).
Verified 2026-12-06 with gofmt, `go vet ./internal/tool`,
`go test ./internal/tool -count=1` and `go build ./...`. Not checked live in the
web/desktop app.

Not checked live: an `imagegen` call from a full agent turn, the `/image` picker,
the web Settings label, and the project-root output location in the web/desktop
app. Open: no price is configured (the log shows `cost=$0.0000`). Key-less probes
on the same day showed the model on Zen `/v1/models` but not on Go, and
`/zen/v1beta/...` returning 405.

Image-URL download: `fetchBytes(rawURL, baseURL)` (`internal/tool/imagegen.go`) downloads the image URL a provider response names. It sends no credentials. `imageURLRefusal` checks the URL and every redirect hop (5 at most): it refuses non-http(s) schemes and link-local or cloud-metadata addresses (`BrowserURLDenyReason`), and refuses a loopback or private target unless the API base host is itself loopback or private (`isLoopbackOrPrivateHost`), so a local image server still works. Known limit: only literal hosts are checked; a public name that resolves to a private address is not caught, and the network guard does not judge this download. Pinned by `TestOpenAIURLImageFetchGuard`.
