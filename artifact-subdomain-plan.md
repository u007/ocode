# Artifact Owner Subdomains Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans (default) or superpowers:subagent-driven-development (long plans of independent tasks) to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Serve each owner's published artifacts from a unique `<label>.hub.mercstudio.com` host, with one global label namespace and host validation at serve time.

**Architecture:** kakiit claims a normalized label for an owner at first publish and returns that host with the publish result. The public serve route resolves the label from `Host` and verifies the artifact belongs to that owner. ocode uses the returned host in published links and accepts only hosts matching a configured suffix. Cloudflare is provisioned once with a wildcard DNS record and route; there is no per-owner DNS call.

**Tech Stack:** kakiit (Hono 4, Drizzle/Postgres, bun test), ocode Go server, ocode React web.

**Spec:** `artifact-subdomain-design.md` (repo root). Recommended option assumed: labels on `hub.mercstudio.com`, host-only cookies; a separate user-content domain is the fallback only if `.mercstudio.com` cookies become necessary.

**Assumption to confirm before Task 1:** "account name" means the user's account label (their `username`) for user owners; organization and team labels come from their names. Owner key is either user, organization or team, as chosen earlier. Say so if that is wrong.

**Detail:** decisions, not code — the implementer writes the implementation.

**Plan location:** repo root, not `docs/superpowers/plans/`, because `docs/` is the OKF bundle with a sole writer.

## Global Constraints

- Label grammar: lowercase `a-z`, `0-9`, `-`; 1–63 chars; start and end alphanumeric; reject `xn--` prefixes. No underscores.
- Reserved labels: `api`, `www`, `hub`, `auth`, `admin`, `app`, `p`, `static`, `assets`, `mercstudio`, `login`, `support`, `billing`, `mail`.
- One global unique namespace across user, organization and team owners. Collisions append a short random suffix. Labels never silently move between owners.
- Public artifact serving only stays on subdomains; the kakiit app, login and owner API stay on one origin.
- Cookies remain host-only; never set `Domain=.mercstudio.com` or `Domain=.hub.mercstudio.com`.
- Published artifacts keep their `sandbox allow-scripts` CSP and uniform 404 on any refusal path.
- Drizzle migrations are append-only and idempotent (`CREATE ... IF NOT EXISTS`); fresh-DB check still needs a reachable Postgres.
- No committed changes to `docs/`, no commits of the proposal, spec or plan unless asked.

## Review Focus

- A wrong host must never serve another owner's artifact. Pin in Task 3.
- A label collision must not let one owner use another's host. Pin in Task 1.
- A team or org label must not be claimable by a user who is not a member. Pin in Task 2.
- A foreign host in `?artifact=` must be rejected by the SPA. Pin in Task 5.
- A missing Cloudflare wildcard route must fail visibly in staging, not silently fall back to the old hub host. Pin in Task 6.

---

### Task 1: Label namespace and normalizer (kakiit)

**Risk:** high — persistence, uniqueness and owner isolation.

**Files:**
- Modify: `src/server/db/schema.ts` (new `ocode_artifact_owner_label` table)
- Create migration under `drizzle/` with `bun run db:generate`
- Create: `src/server/services/ocode-artifacts/labels.ts`
- Test: `src/server/services/ocode-artifacts/labels.test.ts`

**Interfaces:**
- Consumes: nothing from earlier tasks.
- Produces: `normalizeOwnerLabel(input: string): string | null` and `claimOwnerLabel(ownerType, ownerId, preferred): Promise<string>`, plus a case-insensitive unique `label` column.

- [ ] **Step 1: Write failing tests for label rules**

Name tests for: lowercase alphanumeric with `-` accepted, underscore rejected, `xn--` rejected, reserved word rejected, overlong label rejected, duplicate claim returns a suffixed label, same owner reclaiming gets the same label.

- [ ] **Step 2: Run them and confirm failure**

Run: `cd /Users/james/www/kakiit && bun test --serial --isolate --timeout 60000 --preload ./src/test-preload.ts src/server/services/ocode-artifacts/labels.test.ts`
Expected: FAIL with missing module.

- [ ] **Step 3: Add table, migration and service**

Store labels only in normalized lowercase form with a unique index. Collision suffix uses a short random hex, matching the `slugify` approach in `manifest.ts`. Tests mock the database where needed.

- [ ] **Step 4: Run tests and typecheck**

Run: the Step 2 command, then `bun check .`.
Expected: PASS on both. Fresh-DB migration check stays blocked until Postgres is reachable.

### Task 2: Claim a label at publish time (kakiit)

**Risk:** high — authorization across owner types. Team and organization labels stay in scope because the user explicitly asked for team names; if that changes, defer them to `TODO.md` and ship user labels only.

**Files:**
- Modify: `src/server/api/routes/ocode.artifacts.ts` (`createArtifact`, publish response)
- Modify: `src/server/services/ocode-artifacts/artifact-service.ts` (store owner label on artifact)
- Test: `src/server/api/routes/ocode.artifacts.labels.test.ts`

**Interfaces:**
- Consumes: `claimOwnerLabel` from Task 1.
- Produces: publish request accepts optional `ownerType` (`user` | `organization` | `team`) and `ownerId`, defaulting to the sync user; publish response includes `host`.

- [ ] **Step 1: Write failing tests for owner claims**

Name tests for: default user claim, team claim accepted for a member, team claim refused for a non-member, organization claim refused for a non-member, invalid owner type refused, response host matches the claimed label.

- [ ] **Step 2: Run and confirm failure**

Run: `cd /Users/james/www/kakiit && bun test --serial --isolate --timeout 60000 --preload ./src/test-preload.ts src/server/api/routes/ocode.artifacts.labels.test.ts`
Expected: FAIL with missing fields.

- [ ] **Step 3: Implement claim and membership check**

Validate team/org membership through `userTeams` and `teamOrganizations`; refuse with a uniform 404, never a 403 that reveals existence. Persist the owner label on the artifact row without changing immutable version rows.

- [ ] **Step 4: Run the new tests and existing artifact tests**

Run: the Step 2 command plus `ocode.artifacts.test.ts` and `bun check .`.
Expected: PASS.

### Task 3: Host validation in the public serve route (kakiit)

**Risk:** high — this is the cross-tenant boundary.

**Files:**
- Modify: `src/server/api/routes/ocode.artifacts.serve.ts` (`serve()`)
- Modify: `src/env-schema.ts` and `.env.example` (`OCODE_ARTIFACT_HUB_SUFFIX`)
- Test: `src/server/api/routes/ocode.artifacts.serve.host.test.ts`

**Interfaces:**
- Consumes: owner label stored in Task 2.
- Produces: every `/p/...` request resolves `<label><suffix>` from `Host` and answers uniform 404 when the host or owner mismatches.

- [ ] **Step 1: Write failing host-isolation tests**

Name tests for: correct host serves, wrong label 404, unknown label 404, artifact of another owner 404, missing suffix config fails closed, path grant still works on the correct host, and an existing `hub.mercstudio.com/p/...` link redirects to the owner host with token and query preserved.

- [ ] **Step 2: Run and confirm failure**

Run: `cd /Users/james/www/kakiit && bun test --serial --isolate --timeout 60000 --preload ./src/test-preload.ts src/server/api/routes/ocode.artifacts.serve.host.test.ts`
Expected: FAIL — no host check.

- [ ] **Step 3: Implement host resolution**

Parse the leftmost host label, validate it against the namespace, compare with the artifact owner, and keep the existing token, password, allowlist and embed-grant checks. On the legacy bare hub host, redirect a known artifact to its owner host with token and query preserved; unknown artifacts keep the uniform 404. No `Host` value may be reflected into a response.

- [ ] **Step 4: Run all public-serve tests**

Run: the Step 2 command plus `ocode.artifacts.serve.test.ts`, `ocode.artifacts.serve.access.test.ts`, `ocode.artifacts.bridge.test.ts`.
Expected: PASS.

### Task 4: Suffix-scoped CORS and published host (kakiit)

**Risk:** high — CORS widening affects the whole app.

**Files:**
- Modify: `src/server/lib/allowed-origins.ts` (new artifact-only origin predicate)
- Modify: `src/server/api/index.ts` (apply suffix predicate to artifact routes only)
- Modify: `src/server/api/routes/ocode.artifacts.ts` (publish response host)
- Test: `src/server/api/routes/ocode.artifacts.origin.test.ts`

**Interfaces:**
- Consumes: suffix config from Task 3 and owner label from Task 2.
- Produces: `isArtifactOriginAllowed(origin)` accepting only `<label><suffix>`; global `allowedOrigins` unchanged.

- [ ] **Step 1: Write failing origin tests**

Name tests for: own-host origin accepted, another valid tenant origin accepted, `evilhub.mercstudio.com` refused, arbitrary origin refused, path/query-bearing origin refused, global app API origin unchanged.

- [ ] **Step 2: Run and confirm failure**

Run: `cd /Users/james/www/kakiit && bun test --serial --isolate --timeout 60000 --preload ./src/test-preload.ts src/server/api/routes/ocode.artifacts.origin.test.ts`
Expected: FAIL.

- [ ] **Step 3: Implement the artifact-only predicate**

Use a strict anchored suffix rule (`^[a-z0-9-]+\.hub\.mercstudio\.com$`), never `endsWith("hub.mercstudio.com")` — that also matches `evilhub.mercstudio.com`. Never reflect arbitrary `Origin`. Keep the owner API and all non-artifact routes on the existing strict allowlist.

- [ ] **Step 4: Run origin and artifact tests**

Run: the Step 2 command plus `ocode.artifacts.test.ts` and `bun check .`.
Expected: PASS.

### Task 5: ocode client uses the owner host

**Risk:** standard — new URL rule in an existing surface.

**Files:**
- Modify: `internal/artifacts/hubclient.go` (`HubPublishResult`, `PublicURL`)
- Modify: `internal/server/handler_artifacts.go` (publish response)
- Modify: `web/src/components/Preview/PreviewHost.tsx` (`artifactUrlFromLocation`)
- Modify: `web/.env.example` and deployment reminder (rename to suffix)
- Test: `internal/artifacts/hubclient_test.go`, `web/src/components/Preview/PreviewHost.artifact.test.tsx`

**Interfaces:**
- Consumes: publish response `host` from Task 4.
- Produces: a single accepted web rule — host equals `<label><suffix>`; no same-origin fallback.

- [ ] **Step 1: Write failing client tests**

Name tests for: `PublicURL` uses returned host, host field absent fails loudly, SPA accepts a matching tenant host, SPA rejects a foreign host, SPA rejects a bare hub root, `grant` still forwarded as `access`.

- [ ] **Step 2: Run and confirm failure**

Run: `cd /Users/james/www/ocode && go test ./internal/artifacts/...` and `cd web && pnpm vitest run src/components/Preview/PreviewHost.artifact.test.tsx`
Expected: FAIL.

- [ ] **Step 3: Implement host propagation and the suffix rule**

Remove `VITE_ARTIFACT_HUB_ORIGIN`; use `VITE_ARTIFACT_HUB_SUFFIX` only. Update the deployment note to say the suffix must be set in every build environment. Go server keeps hub failure semantics unchanged.

- [ ] **Step 4: Run client tests**

Run: the Step 2 commands plus `pnpm typecheck`.
Expected: PASS.

### Task 6: Cloudflare wildcard provisioning (deployment, not code)

**Risk:** standard — external configuration with no repository test.

**Files:**
- No product code. Deployment runbook in the ocode repo root, named with the date.

**Dependency:** staging provisioning and its verification must pass before Task 2 issues production labels; Task 5 depends on Tasks 2 and 4.

- [ ] **Step 1: Provision staging**

Add wildcard DNS `*.hub.mercstudio.com` to the kakiit router Worker and a matching route. Free Universal SSL covers only `*.mercstudio.com`, so purchase Advanced Certificate Manager for the zone, then either order an advanced certificate for `*.hub.mercstudio.com` or enable Total TLS (an ACM feature). Without this, every owner host fails the TLS handshake. Record the steps in the runbook.

- [ ] **Step 2: Verify with a new label**

Create a staging label, open `https://<label>.hub.mercstudio.com/p/...` with a valid token, and confirm no per-owner DNS change was needed. Confirm a wrong host returns 404.

- [ ] **Step 3: Production gate**

Do not point production at the wildcard route until Tasks 1–5 pass and the rollback (remove wildcard route, single hub host) is documented.

## Exit test

With one user and one team label: publish from each, open both hosts, confirm each serves only its owner's artifact, confirm a forged host and a cross-owner token both 404, and confirm the SPA accepts both hosts but rejects a foreign one.
