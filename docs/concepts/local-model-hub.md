---
type: Concept
title: Local Model Hub (Models view)
description: "Models view for local GGUF chat models: Hugging Face downloads, model card, fit estimate, MoE label, installed-model store, per-model ports, start/stop/remove rules, loopback API gateway, and how a started model reaches the chat/advisor pickers and the OCR tool."
resource: internal/localhub
tags:
  - local-models
  - hugging-face
  - models-view
  - ports
  - local-api
  - gateway
  - model-card
  - fit-estimate
timestamp: 2026-12-09T05:17:09Z
status: active
---
# Local Model Hub (Models view)

The web/desktop app's **Models** view lists the local chat models this machine can run, downloads GGUF files from Hugging Face, and starts, stops and removes the llama.cpp servers that serve them. It is app-wide: it acts on this machine only, nothing is project- or session-scoped, and no `/api/local/*` route takes `?host=`.

Not built yet (do not document as existing): LM Studio and Ollama catalogs, MLX downloads, the llama.cpp engine bump, and OCR engines. The loopback compatible-API gateway is built; see [Local API gateway](#local-api-gateway) for its gaps.

## Pieces

| Piece | Where | Role |
|---|---|---|
| Hub library | `internal/localhub` | `Download` (resumable, hash-checked fetch), `HFClient` (catalog search, file tree, organization lookup), `OwnerTags` and the curated lists in `trust.go`. Library only, no HTTP. |
| Installed store | `internal/discovery/installed.go` | `<GlobalDataDir>/models/index.json`: the GGUFs the hub downloaded, and the manifests they become. |
| Instance ownership | `internal/discovery/instances.go` | `SetModelInstanceProcessID`, `StopModelInstance(modelID)`, `OwnsModelInstance`. |
| Port config | `internal/config/ocodeconfig.go` | `LocalModelConfig.Port`, `assignLocalModelPorts`, `LocalModelPort`, `LocalModelForPort`, `LocalModelConfigs`, `SaveLocalModelConfig`, `DeleteLocalModelConfig`, `SaveOcodeLocalModels`, `SetLocalModelEnabled`. Persisted as `local_models` in `ocodeconfig.json`. |
| Gateway settings | `internal/config/ocodeconfig.go` | `LocalAPIConfig`, `LoadLocalAPIConfig`, `SaveLocalAPIConfig`. Persisted as `local_api` in `ocodeconfig.json`. |
| Routes | `internal/server/handler_localhub.go`, registered in `Server.registerRoutes` | The `/api/local/*` endpoints, all behind `authMiddleware`. |
| Local API gateway | `internal/server/local_gateway.go` | The loopback listener that serves the registered models over the OpenAI and Anthropic wire formats. Its own `http.Server`, never on the main mux. |
| SPA | `web/src/components/Models/`; `AppView` in `web/src/lib/pulseViewState.ts` | A second global view, `"models"`, beside `"pulse"`. Opened by `ModelsButton` in the header next to `PulseBadge`. The Models view has a Server tab (`ServerTab.tsx`) for the gateway settings. |

## Persisted per-model ports

Each registered local chat model owns one TCP port from the range `LocalModelPortRangeStart` (11458) through `LocalModelPortRangeStart + LocalModelPortRangeSize - 1` (256 ports).

This replaces the earlier scheme, which gave a model `11458 + its index in the sorted list of registered ids`, capped at 8 (`discovery.AssignChatPort`, now deleted; see the superseded [instance-manager plan](../superpowers/plans/2026-08-01-local-model-instance-manager.md)). That scheme had two faults: it capped the number of models, and registering or deleting one model shifted the ports of the others.

Invariants:
- **A port is assigned once**, at registration (`assignLocalModelPorts`), stored as `port` on the entry, and never changes. Deleting a model frees its port for the next new model only.
- **A pure legacy config migrates to the old numbers.** When no entry has a port, each entry gets `start + its index` in the sorted id list, so a server already running on that port stays adoptable. Once any entry has a port, each unassigned entry takes the lowest free port in the range.
- **Savers complete the on-disk ports before they insert or delete an id** (`SaveLocalModelConfig`, `DeleteLocalModelConfig`). Otherwise a new id joins the sorted list and shifts the survivors.
- **The whole-map save ignores caller-supplied ports.** `SaveOcodeLocalModels` (the web PUT) keeps the port of an id already on disk and assigns one to a new id. It returns the map as saved, and the in-memory mirror adopts that.
- **The per-model toggle writes one flag.** `POST /api/config/ocode/local-models/enabled` with `{"id", "enabled"}` (`HandleSetLocalModelEnabled`, registered in `Server.registerRoutes`) calls `SetLocalModelEnabled`, which sets only `enabled` on that id. Every other field and every other model on disk is kept, so a model another session registered since the caller last read the map is not erased. An id that is not registered is 404 and nothing is written. The reply is the whole map as saved, and the in-memory mirror adopts it. The Settings toggle (`OcodePluginsForm.tsx`, through `api.setLocalModelEnabled`) uses this route. The whole-map PUT is unchanged.
- **Known gap:** the web `/localmodel` chat command (`web/src/components/Chat/commands.ts`) still saves the whole map through the PUT, so it has the lost-update risk the toggle avoids. Move it to the per-id route.
- **A whole-map save never drops a live port.** It refuses to drop an id whose loopback port still accepts a connection (a 500 ms dial). That save fails with `ErrLocalModelPortInUse` and writes nothing, and `HandleSetLocalModelsConfig` maps it to 409. Dropping such an id would free its port for the next new model while a server still holds it.
- **Every write runs under `withOcodeConfigLock`.** Never write back a snapshot of the map. Port reads (`LocalModelPort`, `LocalModelConfigs`, `LocalModelForPort`) load the file fresh.
- **Known limit:** an older ocode binary that is still running rewrites `local_models` without `port` and strips it. Restart that binary.

## Selecting a started model

A registered local model is reachable from the chat pickers once its server is up:

- **TUI main and advisor pickers** list every registered `enabled` entry under a
  `Local Models` header (`appendChatModelLocalModels`, `internal/tui/picker.go`),
  appended after the async provider list and again on refresh. Picking one warms
  a stopped server first: the main model through `handleModelCmd` →
  `warmLocalModelIfNeededCmd`, the advisor inside `AdvisorTool.ExecuteCtx` under
  the call context with `advisorLocalWarmTimeout`.
- **Web/desktop pickers** (`web/src/components/Layout/ModelDialog.tsx`) read
  `GET /api/local/models` instead of `GET /api/models`: the main picker offers
  only a model whose `state` is `ready`, the advisor picker every enabled one.
  The list is read for the session's host, so a remote project sees its own
  server's models. The main web pick has no warm step, so `HandleSetSessionModel`
  and `HandleSetModel` refuse a stopped `local/` pick through
  `refusedModelNotRunning`: a 409 when nothing serves its port (or it has no
  port yet), a 500 when its config cannot be read. Start it here first. The advisor is different:
  its pick goes through `HandleSetAdvisor` (no 409), and `AdvisorTool` starts a
  stopped local advisor before building its client. The picker list is cached per open, so a just-started model may
  need the Refresh button (`docs/gotchas/web-model-picker-cached-not-live.md`).

## OCR with a local model

The OCR tool (`internal/tool/ocr.go`) reads the OCR settings from disk on every
call; the `*config.Config` captured on the tool is only a fallback.

- `ocr.model = local/<id>` binds a registered local model. The tool resolves the live base URL per call
  (`discovery.LocalModelBaseURL`), so a restarted model on a new port is
  followed, and refuses a model whose manifest has no vision projector
  (`MMProjPath`) or whose server is not enabled/running.
- With no OCR model configured, exactly one running vision-capable local model is auto-bound and the
  result names it. Two or more candidates refuse with a list instead of
  guessing. Auto-bind sends a plain OpenAI-compatible request: it drops the
  configured endpoint's API key and LM Studio native mode, since llama-server
  needs neither. The resolve is cancellable: the tool is a `ContextualTool`
  (`ExecuteCtx`), so a Stop ends a pending start wait instead of blocking the
  turn for the resolve timeout.
- A web pick of a local model with no persisted port is refused like a stopped
  one: a 409 that points at the Models view.
- `internal/tool` cannot import `internal/discovery` (discovery imports tool),
  so `NewAgent` injects the resolvers into the builtin OCR tool
  (`OcrTool.LocalOCRResolve`, `OcrTool.RunningOCRLocalModels`).

## Installed models

A download that completes becomes an installed model.

- **Id.** `InstalledModelID(repo, file)` is `local/<owner>--<name>--<file stem>`, lower-cased, with `.gguf` dropped and every character outside `[a-z0-9._-]` replaced by `-`. The id is stable, so a second install of the same file is refused with 409.
- **Index.** `<GlobalDataDir>/models/index.json` (mode 0600) in a `0700` directory. Mutations hold `.index.lock` through `filelock.WithFileLock`. Reads take no lock, and writes go to a temp file, fsync, then rename. A missing index is an empty list. A corrupt index is an error, never reset.
- **Manifests.** `ChatManifestsForHost` and `ChatManifestForHost` return the built-in manifests plus one synthesized llama.cpp manifest per installed model (`synthesizeChatManifest`). The synthesized manifest carries `ModelPath`, `MMProjPath` and `ServeAlias`. The GGUF is not an artifact, because it is already on disk. The server is launched with `--alias <id without local/>` (`synthesizeChatManifest`), and `ExpectedServeID` returns that `ServeAlias`, so API clients see the model id and not the absolute file path. Installed models are offered only on platforms with a pinned llama-server (darwin/arm64, darwin/amd64, linux/amd64).
- **Pinned engine.** The llama.cpp release is pinned in one function, `pinnedLlamaServer` in `internal/discovery/manifest.go`. Every builder reads it. Do not hard-code a release anywhere else.
- **Missing files.** `checkInstalledModelFiles` fails before a spawn when a GGUF or projector has been deleted, and the error names the file.
- **Removal.** `RemoveInstalledModel` (`internal/discovery/installed.go`) checks every path lies strictly inside the models directory before it deletes anything, and holds the claim table's lock (`installClaimsMu`) for the whole deletion. It keeps a projector that another remaining entry still references. It also keeps a file that an active download has claimed (`ClaimInstallPaths`), and logs that; the index entry is removed either way. It tolerates files that are already gone, and prunes empty parent directories.

## Downloads

`localhub.Download` fetches one file into place:

- **Resume.** A partial file is `<dest>.part`, and its ETag is saved in `<dest>.part.etag`. The request sends `Range` with `If-Range` set to that ETag. A `200` restarts from zero. A `206` must carry a usable `Content-Range`.
- **416.** The partial is kept only when it is exactly the remote size, and it still goes through the hash check. Anything else is discarded.
- **Verification.** The whole file's SHA256 is checked before the atomic rename into place. On a mismatch the partial and its ETag are deleted.
- **Existing destination.** A destination that already exists is never overwritten. With a hash it is verified and left alone on mismatch. Without one it is accepted.
- **No retries.** A cancellation or network failure keeps the partial for a later resume.
- **Platform gate.** Where no llama-server is pinned (`discovery.InstallSupportedOn`, the same platforms as Installed models), `POST /api/local/downloads` returns 422 before a job starts, because a model that landed there could never start. `GET /api/local/catalog/files` returns `downloads_supported` next to the file list, and the Discover tab disables Download and shows a notice when it is false.
- **Error text.** Errors never carry the URL or headers. A transport error names only the host, and a status error names the host and the code.

The server side (`handler_localhub.go`) adds the rules that matter for trust:

- **Size and SHA256 come from the server.** They come from the tree listing (`HFClient.ListFiles`, where `lfs.oid` is the SHA256), never from the client. The requested file must classify as downloadable (`classifyLocalFile`): a `.gguf` with a checksum, not a vision projector, and not a split part. An optional projector must be a GGUF with `mmproj` in its name and a checksum.
- **Destination containment.** The destination must resolve strictly inside `<models>/<owner>/<name>/` (`localModelDest`). A `../` path cannot land in another repo's directory.
- **One job per file.** A second POST for the same repo and file returns the active job (`startLocalDownloadJob`). Destination claims stop two runners from writing the same `.part`. The claim table lives in `internal/discovery`, not on the server: `ClaimInstallPaths` waits for the paths to be free, or gives up when its context ends.
- **Job states.** `queued`, `downloading`, `verifying`, then `completed`, or `failed` or `cancelled`. A `DELETE` on a `verifying` job returns 409. Once a job is verifying, it is either cancelled before registration or it completes. A cancelled job keeps its partial files, and a retry verifies them and finishes the registration.
- **Memory only.** The job table is in memory and is lost on restart. Partial files resume the next time the same file is downloaded.
- **Auth.** The Hugging Face token is the stored `huggingface` credential. `HFClient.get` sends it only to the BaseURL origin. Go's HTTP client drops it on the redirect to the CDN host.
- **Upstream 401 or 403 becomes 403.** A Hugging Face 401 or 403 is returned as a 403 that names huggingface, never a 401. The SPA reads any 401 as its own login failure.
- **No overall timeout.** The download client bounds the dial, the TLS handshake and the response headers, but not the body, because a multi-gigabyte file takes minutes.

## Catalog and trust

- **Search.** `HFClient.SearchModels` pages with the `Link` header's `rel="next"`. A cursor is followed only if it is on the BaseURL origin (`sameOrigin`). `ListFiles` applies the same check.
- **Combined listing.** `format=gguf/mlx` is one listing of both formats, with its own rules; see [Combined gguf/mlx listing](#combined-ggufmlx-listing).
- **Verified owners.** `HFClient.OwnerVerified` reads `isVerified` from `/api/organizations/<owner>/overview`. A 404 means a user account: false, with no error. Errors are never cached. The handler runs at most `localVerifiedConcurrency` (6) lookups at once, each capped at `localVerifiedTimeout` (4 s). A failed lookup counts as "not verified" for `localVerifiedFailTTL` (60 s). A lookup cut short because its request went away is not a failure of the owner, so it is not remembered (`resolveVerifiedAuthors` checks the request context first).
- **Tags.** `OwnerTags` returns any of `verified`, `official` and `converter`, from the sorted lists `officialOwners` and `converterOwners` in `trust.go`. The tests enforce the sort order. A tag is a hint for the user, not a safety check.

## Model card

`GET /api/local/catalog/card?repo=owner/name` returns `{"markdown": string}` (`handleLocalCatalogCard`, `internal/server/handler_localhub.go:718`). The Discover tab shows the card above the file list.

- `repo` must match `localRepoRe`, otherwise 400. `HFClient.ModelCard` applies the segment allowlist again (`checkRepo`).
- The card is the README on the `main` branch, fetched from `<BaseURL>/<owner>/<name>/raw/main/README.md`. The target is built from BaseURL, and the bearer token goes only to the BaseURL origin (`HFClient.get`).
- A repo with no README gets 404 upstream, which becomes `""` with no error. Any other upstream status is an error and goes through `writeLocalHubError`.
- At most 512 KiB is read (`maxCardBytes`). A longer card is cut silently: nothing in the response marks the cut.
- The leading YAML frontmatter is removed by `stripFrontmatter`: from a first line `---` through the next `---` line. A block with no closing line is left in place. The result is trimmed.
- The server only strips the frontmatter and never renders the card. The SPA renders the card with ReactMarkdown and remark-gfm, then parses raw HTML with rehype-raw and strips anything unsafe with rehype-sanitize (default rules). So raw HTML in a card is rendered after sanitization: script/style/iframe and event handlers are stripped, but benign markup like <b> survives. Links go through `MarkdownLink` (`web/src/components/common/MarkdownLink.tsx`): an http(s) click asks the app's chooser between an embedded tab and the external browser, and every other href is prevented.
- The card loads on its own AbortController, beside the file list. A failed card shows an error with a retry, and an empty card shows nothing, so a slow card never holds up the files.

## Mixture-of-experts label

`GET /api/local/catalog/arch?repo=owner/name` returns `{"architecture": string, "moe": bool}` (`handleLocalCatalogArch`, `internal/server/handler_localhub.go:737`), registered at `internal/server/server.go:496` behind `authMiddleware`. A bad `repo` is 400. The SPA client is `api.getLocalCatalogArch` (`web/src/api/client.ts:2601`).

- **Architecture.** `HFClient.ModelArchitecture` reads `gguf.architecture` from `GET {apiRoot}/api/models/{repo}` (`internal/localhub/hf.go:433`). A repo with no `gguf` object, or no architecture in it, gives `""` with no error. Any other upstream failure is returned.
- **Flag.** `moe` is `IsMoEArchitecture(arch)`, an allowlist of 25 names in `internal/localhub/moe.go`. The list is copied from the llama-b9777 model table, so it goes stale when the llama.cpp pin in `pinnedLlamaServer` (`internal/discovery/manifest.go`) moves. Update it then.
- **Known gap.** A Mixtral-style repo whose GGUF architecture is `llama` gets no label. The upgrade is to read `expert_count` from the GGUF header.
- **Discover tab.** Selecting a repo calls the route on its own AbortController. `ArchitectureNote` (`web/src/components/Models/DiscoverTab.tsx`) shows a "Mixture of experts" badge under the repo title when `moe` is true, and a muted "Architecture unavailable" line when the lookup fails. Nothing else changes: the label changes no fit or memory figure.

## Fit and memory figures

`GET /api/local/catalog/files` adds fields to each file (`catalogFileView`, `handleLocalCatalogFiles`, `internal/server/handler_localhub.go:656`). They are set only on downloadable model files. A projector (`mmproj`), a split part, or a file without a SHA256 gets none (`classifyLocalFile`).

| Field | Value |
|---|---|
| `required_bytes` | `NeedsFor(...).Required` |
| `ideal_bytes` | `NeedsFor(...).Ideal` |
| `ram_bytes` | `NeedsFor(...).RAM` |
| `fit` | `full`, `partial` or `too_large`. Omitted when the classifier makes no claim. |

The three byte fields are omitted when zero. The top-level `memory_bytes` is this host's total memory, and `0` when unknown.

**Weights** are the model file's size from the tree listing, and nothing else. A projector is not counted: the download fetches one only when the client sends `mmproj_file`, so the estimate covers the model file alone.

Formulas, in `internal/localhub/sysmem.go` (`NeedsFor`):

- **Required** = weights × 1.05 (`weights + weights/20`), the least VRAM that loads the weights.
- **Ideal** = weights × 1.10 + 1 GiB, full GPU offload at the default context. The overhead is a flat allowance, not read from the GGUF metadata.
- **RAM** = Ideal, or Required when the GPU shares unified memory.

Classification (`ClassifyFit`):

- **Total memory unknown (0):** no fit, and the `fit` field is omitted. The byte fields are still sent.
- **Unified memory** (darwin/arm64, or darwin/amd64 when the kernel reports Apple silicon, `HostHasUnifiedGPU`): `too_large` when Required > total. The boundary is the required figure here, because RAM is Required on unified memory. Otherwise budget = total × 78% (`unifiedBudgetPercent`): Ideal ≤ budget gives `full`, and anything else gives `partial`.
- **Anywhere else** (linux, Intel-Mac darwin/amd64, other platforms): `too_large` when Ideal > total, and no claim otherwise. The code comment gives the reason: the Linux llama-server build is CPU-only and Intel Macs are treated as RAM-only, so no GPU-offload claim is made.

**Calibration.** The 78% is calibrated on one machine, an Apple M1 Max with 32 GiB, where Metal's `recommendedMaxWorkingSetSize` was 26800603136 of 34359738368 bytes (about 78.00002%). No other RAM tier has been measured. The badge tooltip ends "Not a guarantee."

**Host memory.** `HostMemoryBytes` reads `hw.memsize` on darwin (`internal/localhub/sysmem_darwin.go`). Elsewhere (`sysmem_other.go`) linux reads `MemTotal` from `/proc/meminfo`, and other platforms report 0. If the read fails, the files route logs the error and answers 200 with `memory_bytes` 0. With no total, `ClassifyFit` makes no claim, so no file gets a `fit`.

`HostHasUnifiedGPU` is true on darwin/arm64, and on darwin/amd64 when the kernel reports Apple silicon. That second case is `hw.optional.arm64` read by `platformAppleSilicon` (`sysmem_darwin.go`), so an amd64 build under Rosetta 2 counts as unified. The answer is cached for the life of the process. A sysctl error is logged and reads as not Apple silicon.

The badge labels are "Full GPU Offload Possible", "Partial GPU Offload" and "Exceeds this machine's memory" (`FIT_INFO` in `DiscoverTab.tsx`). The shortcuts behind these figures are tracked in `TODO.md` under "Models fit estimate shortcuts".

## Combined gguf/mlx listing

`format=gguf/mlx` (`localhub.FormatGGUFOrMLX`, `internal/localhub/hf.go:35`) lists GGUF and MLX repos in one listing. The default format stays `gguf`.

Hugging Face ANDs its `filter` parameter, so no single query matches both formats. `SearchModels` therefore runs two searches with the same `search`, `sort`, `limit` and `author`, one with `filter=gguf` and one with `filter=mlx` (`searchCombined`, `internal/localhub/hf.go`). It then merges the two pages (`mergeCombined`):

- `downloads` and `likes` sort descending on their own key. A repo that carries both tags appears in both streams and keeps its first row, which is the gguf one on a tie.
- `trending` alternates the two streams row by row, since trending scores do not compare across them.

The composite cursor is an absolute URL on the BaseURL origin with path `/` and two query parameters, `gguf` and `mlx`. Each holds that stream's next URL, or `done` once the stream is exhausted. A stream whose parameter is absent starts fresh. A cursor with neither parameter is refused, and so is any sub-cursor on another origin. The response's `next` is empty only when both streams are done.

A page can hold up to twice `limit` rows. Nothing is cut, because the cursor has already moved past any row that would be dropped. Deduplication is per page, so a repo can repeat across pages when it sits on different pages of the two streams.

`handleLocalCatalog` still keeps only rows whose tags include `gguf` or `mlx` (`keepCatalogFormat`, `internal/server/handler_localhub.go`). Each stream is already filtered upstream, so the check is a guard and drops nothing in practice. MLX rows stay browse-only, as in every other format.

## Start, stop and remove

Hub state lives in `localHubState`, and each piece has its own mutex: `modelsMu` for the start, stop and remove claims, the download table's mutex, and the verified-owner lock. `h.mu` is never held across a network call, a download, a model start, or a config write. It is taken briefly in `syncLocalModelsFromDisk`, after a disk read, to set the in-memory mirror `h.cfg.Ocode.LocalModels`.

- **Registration and context size.** A registered model's `context_size` is used as stored, and `0` means llama.cpp's full native context. Only a model without a registration gets `config.DefaultLocalChatContextSize` (20000): a completed install registers it that way, and a start that finds no registration does too (`launchClaimedLocalModelStart`).
- **Start (`handleLocalModelStart`).** Returns 409 while a remove holds the id, so a start cannot spawn into files being deleted. A second start for an id already starting returns 202 and starts nothing. A start for an id whose registered port already accepts connections (`localStartAlreadyServing`) also returns 202 and launches nothing: a busy server that misses the health probe is never reaped, and this process's record of a live server is not replaced. The start saves the registration with the current `enabled` value, so a failed start cannot leave the model enabled. The blocking start runs in `runLocalModelStart`. `enabled=true` is written only after the start succeeds. If that save fails, the server is stopped so the UI matches disk.
- **Stop during a start.** The stop marks the start as stopping. The start then ends as `stopped` with no error.
- **Stop (`handleLocalModelStop`).** While the engine is still being prepared and no process exists yet, the stop returns 409, and the caller retries. A stop for an unknown id returns 404. A stop for a known but unregistered id never registers it. A successful stop saves `enabled=false`.
- **Ownership.** A server this process spawned is stopped through the registry that spawned it (`SetModelInstanceProcessID` stores the `*tool.ProcessRegistry`, and `StopModelInstance(modelID)` kills through it). A server that is not owned here but still answers on its port is refused with 409, because another ocode process or session started it. The starts go through `agent.StartLocalModelInstanceWithProcs`, which needs no Agent. Ownership was made per-registry because `OwnsModelInstance` is process-wide: a stop through a different registry used to fail with "unknown process id".
- **Remove (`handleLocalModelRemove`).** Claims the id, and is refused while it is starting. It stops the process, deletes the registration (`DeleteLocalModelConfig`), and for an installed model deletes its files (`RemoveInstalledModel`, see Installed models). A built-in model is only unregistered. The config is deleted first. If the file removal then fails, the installed entry remains, and a retry completes the removal.
- **Live state.** `localModelViews` merges the built-in manifests, the installed models and the registrations. A model is `ready` when a probe answers, `starting` while a start is in flight, and `stopped` otherwise. Probes run concurrently, one per model, and each is capped at `localModelProbeDeadline` (2.5 s).
- **Config reads.** `GET /api/config/ocode/local-models` reads disk (`HandleGetLocalModelsConfig`). The Models view writes without going through that handler, so the in-memory mirror can be stale.

## Routes and events

| Method and path | Handler |
|---|---|
| `GET /api/local/catalog` | `handleLocalCatalog` (`format=gguf\|mlx\|gguf/mlx`, `sort`, `limit`, `cursor`) |
| `GET /api/local/catalog/files` | `handleLocalCatalogFiles` (per-file fit fields, see [Fit and memory figures](#fit-and-memory-figures)) |
| `GET /api/local/catalog/card` | `handleLocalCatalogCard` (`repo=owner/name`, see [Model card](#model-card)) |
| `GET /api/local/catalog/arch` | `handleLocalCatalogArch` (`repo=owner/name`, see [Mixture-of-experts label](#mixture-of-experts-label)) |
| `POST /api/local/downloads` | `handleLocalDownloadStart` (202 with the job) |
| `GET /api/local/downloads` | `handleLocalDownloadList` |
| `DELETE /api/local/downloads/{id}` | `handleLocalDownloadCancel` |
| `GET /api/local/models` | `handleLocalModelsList` |
| `POST /api/local/models/start`, `/stop`, `/remove` | `handleLocalModelStart`, `handleLocalModelStop`, `handleLocalModelRemove` |
| `GET /api/local/server`, `PUT /api/local/server` | `handleLocalServerGet`, `handleLocalServerPut` (gateway settings, see below) |
| `POST /api/local/server/key`, `DELETE /api/local/server/key` | `handleLocalServerKeyCreate`, `handleLocalServerKeyDelete` |
| `POST /api/config/ocode/local-models/enabled` | `HandleSetLocalModelEnabled` (`handler_config.go`), one model's enabled flag; see Persisted per-model ports |

Two events are published without a project or session scope: `local_download` (the job view) and `local_model_state` (`id`, `state`, `error`). The bus can drop events for a slow subscriber, so the SPA polls every 3 s (`LIVE_REFRESH_INTERVAL_MS`) while a model is starting or a download is active. A dropped event would otherwise leave a row stuck.

## SPA

`ModelsView` has three tabs: Library, Discover and Downloads. The data comes from `useLocalModels` and `useLocalDownloads`.

- **Local frames only.** The Models view lists this machine's models and jobs. `useLocalModels` (`local_model_state`) and `useLocalDownloads` (`local_download`) ignore any frame that carries `env.host`, which is a relayed remote frame.
- **One `onCompleted` per job.** `useLocalDownloads` fires `onCompleted` once per job. The `local_download` event and the 3 s refresh both check one shared set of completed ids, so whichever sees the completion first fires it and the other does not repeat it. The first successful list is recorded without firing, so a job already complete when the view opens is not a transition. A dropped `local_download` event is therefore recovered by the poll without a repeat notification.

## Local API gateway

A loopback listener that serves the registered local chat models to other tools on this machine through one port, in the OpenAI and Anthropic wire formats. It is off by default. The Models view's Server tab (`ServerTab.tsx`) edits its settings.

### Settings

- **Config.** The `local_api` block in `ocodeconfig.json` (`LocalAPIConfig`): `enabled` (false), `port` (11456) and `max_loaded` (3, range 1 to 16). `SaveLocalAPIConfig` validates and writes under the config lock. `LoadLocalAPIConfig` reads fresh from disk. `Validate` accepts ports 1024 to 65535. It does not reject the per-model range (`LocalModelPortRangeStart` 11458 through 11713), so the gateway port can sit inside it.
- **Key.** Stored in the credential store under provider `local-api`, not in `ocodeconfig.json`. `POST /api/local/server/key` generates a key (`ocl_` plus 64 hex characters), stores it, and returns it once with `Cache-Control: no-store`. `DELETE` removes it. `GET` and `PUT` return `api_key_set` only (`localServerView`). The key never appears in those views.
- **Routes.** `GET` and `PUT /api/local/server` and the two key routes are on the main mux behind `authMiddleware`. A `PUT` saves the settings and then calls `applyLocalGateway`. The gateway listener itself is not on the main mux.

### Listener lifecycle

- `applyLocalGateway` runs at server start (skipped under `go test`), after each `PUT /api/local/server`, and after each key create or delete. It reads the settings fresh from disk. `stopLocalGateway` stops the listener at shutdown (`handler_shutdown.go`).
- It binds `127.0.0.1:<port>` with its own `http.Server`. The main server's auth and CORS wrappers do not apply, so the guard below is the whole perimeter.
- When the port is already on the same listener, only `max_loaded` is refreshed, and it is read per request.
- A bind failure reports `port_in_use` for `EADDRINUSE` and `error` otherwise. The port is never moved, and the main server keeps running without the gateway.
- Statuses: `stopped`, `listening`, `port_in_use`, `error`.

### Guard

`localGatewayHandler` runs three checks in this order on every request:

1. The `Host` header must be `127.0.0.1:<port>` or `localhost:<port>`, otherwise 403 `forbidden_host`. This defeats DNS rebinding.
2. Any `Origin` header, and any `OPTIONS` request, is refused with 403 `forbidden_origin`. No CORS is granted, and `localGatewayProxy` strips `Access-Control-*` from upstream responses. A web page cannot drive local models.
3. If a key is set, `Authorization: Bearer` or `x-api-key` must match it. The comparison is constant-time (`localGatewayKeysEqual`, both sides hashed first), and a mismatch is 401. With no key set, any local process can call the gateway. An unreadable credential store is 503 (`localGatewayAuthorize` fails closed).

The guard was verified live on 2026-12-05.

### Routes and model resolution

- `GET /v1/models` lists the registered local chat models that have a manifest on this host, sorted by public id.
- `POST /v1/chat/completions`, `/v1/responses`, `/v1/messages` and `/v1/messages/count_tokens` go to `localGatewayProxy`. Anything else is 404.
- The public id is the config id without `local/` (`localGatewayPublicID`). Only registered models are served. An unregistered id is 404 `model_not_found`.
- **No translation layer.** The pinned llama.cpp build (b9777) serves all four formats natively. This was verified by a direct probe on 2026-12-05. The gateway is a streaming reverse proxy (`httputil.ReverseProxy`, `FlushInterval: -1`). It rewrites the request body's `model` field to `ExpectedServeID()` and forwards the request to the model's loopback port. It strips the client's `Authorization` and `X-Api-Key` before forwarding.
- **MLX.** An MLX model (`mlx_lm.server`) serves only `/v1/chat/completions`. The other three routes return 501 `not_implemented` for it. The `shortcut:` comment in `localGatewayProxy` marks the missing translation layer.
- **Errors.** `writeLocalGatewayError` uses the OpenAI envelope (`{"error":{message,type,code}}`). Paths with the `/v1/messages` prefix get the Anthropic envelope (`{"type":"error","error":{type,message}}`), including `count_tokens`. An upstream failure is 502 `upstream_error`.
- **Body.** The request body is buffered up to 32 MiB (`localGatewayBodyLimit`), and a larger body is 413. The rewritten body is sent with `Content-Length`, not chunked, because mlx_lm reads only `Content-Length` (`TestLocalGatewayChunkedRequestIsForwardedWithLength`).

### Cold start and the loaded-model cap

`ensureLocalGatewayModel` decides each request:

1. **A listening port is proxied, never restarted.** If a TCP connection to the model's port succeeds (`localGatewayPortHeld`, 500 ms dial) and no start is in flight, the request goes straight through. "Cold" means the port refuses a connection, not a failed health probe. A busy single-threaded MLX server can miss the health probe while it generates, and a restart would kill its stream.
2. **Otherwise the request goes through `admitLocalGatewayStart`** (`internal/server/local_gateway.go`). A request that joins a start in flight skips this step and its lock. Admission takes `localHub.admitMu` and, under that one lock, checks in this order: a start in flight is joined; the port is re-checked, and a request whose port answers is proxied; a model being removed is 409 `model_removing`; at `max_loaded` the answer is 503 `model_unavailable`, with the loaded models listed. `localGatewayLoaded` counts the other registered models that answer a probe, hold their port, or have a start in flight. Only an admitted request takes the start claim (`claimLocalModelStart`, the same claim the Models view's start uses), so the count and the claim share one step and two cold requests for different models cannot both take the last slot. Lock order is `localHub.admitMu`, then `localHub.modelsMu`.
3. **A refusal takes no claim.** So nothing can join a refused request. The cap refusal's message is also stored as the model's start error (`startErr`), so the Models view and any waiting request report why the model is not loaded. The next start clears it. `admitMu` is held while the other models are probed, so one cold admission can take up to one probe deadline. A gateway with `max_loaded` at 0 (shutting down) is 503 "the local API is stopping".
4. **Start and wait.** `launchClaimedLocalModelStart` starts the model and returns the status it reports on failure. The launch runs outside `admitMu`, because it writes config and can run for minutes; the start claim it holds keeps later requests counting the model. `waitLocalModelReady` then polls until the probe answers, bounded by the request's context. A failed wait is 503.

The cap applies only to gateway starts. The Models view's start (`handleLocalModelStart`) is not capped.

### Upstream concurrency

`localGatewayTransport` wraps the base transport in `agent.NewLocalConcurrencyTransport`. That transport resolves the registered model from the request's loopback port (`resolveLocalModelForRequest`) and takes a cross-process `max_parallel` slot. So gateway traffic and agent traffic share one limit. No gateway test covers this wiring, and it has not been verified live.

### Installed and built-in models

- An installed model is launched with `--alias`, and `ExpectedServeID` returns the alias (see Installed models). Its clients see the model id (verified live).
- A built-in llama.cpp model has no alias. Its `ExpectedServeID` is the GGUF artifact's `Dest`, and its responses carry the GGUF path that llama-server reports. The gateway does not rewrite responses. Giving built-in rows an alias changes the id other running ocode versions use to adopt a server, so it is a coordinated change (TODO.md, "Local model hub — known limits").

### Idle unload

A model the gateway started is stopped after `localGatewayIdleUnload` (15 minutes) with no request. The sweeper (`startIdleSweeper`, `internal/server/local_gateway.go:900`) wakes every `localGatewaySweepInterval` (1 minute) and calls `sweepIdleLocalModels`. A model starts a clock only when the gateway starts it (`markLocalGatewayStart`, `local_gateway.go:778`). A model started elsewhere is never a candidate. A gateway request resets the clock when it ends (`endLocalGatewayRequest`, `local_gateway.go:809`).

A chat session never goes through the gateway, so `ChatWithContext` (`internal/agent/client.go:900`) holds `discovery.BeginModelUse(c.LocalModelID)` for the whole request, keyed by the full `local/<name>` id (`client.go:905`). `claimIdleUnload` (`local_gateway.go:856`) refuses while a gateway request or a chat request is in flight (`discovery.ModelUseInFlight`). Otherwise it uses the newer of the gateway clock and the chat clock (`discovery.LastModelUse`, `internal/discovery/instances.go:857`). It takes the mark under `idleMu` and then stops the model through the hub's stop path.

Outcomes of a stop attempt:

- A failed config read, or a stop that fails with any status other than 409, restores the mark with the current time (`restoreIdleUnload`, `local_gateway.go:882`). The retry therefore lands one idle window later, not on the old clock.
- A 409 means another ocode process owns the server. The gateway leaves it alone and the mark stays dropped.
- A model that is no longer loaded when the sweep reaches it has already lost its mark, so nothing is stopped.

## Known limits

Tracked in `TODO.md` under "Local model hub — known limits": in-memory jobs, no split GGUF downloads, MLX repos browse-only, no free-disk-space check, and the built-in alias gap above. The Models view's start has no loaded-model cap. The gateway's `max_loaded` applies only to the models it starts.

The fit estimate's shortcuts (the flat overhead in `NeedsFor`, and the 78% unified budget measured on one machine) are tracked in `TODO.md` under "Models fit estimate shortcuts". The hand-copied MoE allowlist (see [Mixture-of-experts label](#mixture-of-experts-label)) is tracked under the same heading.

Tracked in `TODO.md` under "Open: local compatible-API gateway follow-ups": no embeddings or rerank routes, no LM Studio native `/api/v1/*`, MLX limited to chat completions, and the gateway port is not narrowed away from the per-model range.

### Open issues

Both items below are open. Neither is fixed.

- **Starting an already-running model can lose its ownership.** Known and deliberately skipped, so it is not fixed. Ownership of a server this process started is what lets stop reach it through the registry that spawned it (see Ownership above).
- **The gateway proxies to whatever holds a model's port.** `ensureLocalGatewayModel` sends a request straight through when `localGatewayPortHeld` can dial the model's port. Nothing checks that the listener is that model's llama-server or mlx_lm.server, so another process on the port receives the request. Still open.

## Related

- [Data storage layout](data-storage-layout.md): the `models/` and `discovery/` directories.
- [Local model auto-start hijacks the controlling terminal](../gotchas/local-model-tty-hijack.md): why the spawned servers must run in their own session.
- [Local Model Instance Manager plan](../superpowers/plans/2026-08-01-local-model-instance-manager.md): the superseded port scheme.
