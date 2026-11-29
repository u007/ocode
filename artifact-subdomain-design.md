# Artifact owner subdomains — design spec

Status: DRAFT, awaiting approval. No implementation approved yet.

## 1. Goal and scope

Give every artifact owner a unique host under `hub.mercstudio.com`, e.g. `alice.hub.mercstudio.com` or `acme.hub.mercstudio.com`. Only **artifact serving** moves to these hosts. The kakiit app, login, API and CORS-sensitive routes stay on one origin.

Success: an artifact published by an owner is reachable only through that owner's host, a new owner gets a host without manual DNS work, and two owners can never claim the same label.

## 2. Why this fits today

- `ocode_artifact.slug` in kakiit `src/server/db/schema.ts` is globally unique and explicitly reserved for future subdomain routing, so no data migration is needed for the artifact row.
- `users.username` is unique today. `organizations` and `teams` have names but no slug, so a shared label namespace must be added.
- The public serve route (`serve()` in kakiit `src/server/api/routes/ocode.artifacts.serve.ts`) checks only the artifact token, never `Host`. Without a host check, any subdomain would serve any artifact.
- CORS is a fixed set from `APP_URL`/`VITE_APP_URL` (`kakiit/src/server/lib/allowed-origins.ts`), and ocode web allows exactly one hub origin via `VITE_ARTIFACT_HUB_ORIGIN`. Both need pattern rules.
- Embed grants already bind an origin, so they work unchanged on per-owner hosts.

## 3. Chosen approach

One global label namespace, one wildcard Cloudflare setup, host validation at serve time.

Rejected alternatives: per-owner Cloudflare DNS records (slow, needs API credentials at signup, creates cleanup jobs), and whole-app per-tenant hosts (large auth/session/CORS rewrite).

## 4. Label namespace

- New table `ocode_artifact_owner_label`: `label` (unique, case-insensitive), `ownerType` (`user` | `organization` | `team`), `ownerId`, timestamps. One row per owner.
- Normalize from username, account name or team name: lowercase ASCII letters, digits and `-` only (hostnames cannot contain `_`), 1–63 chars, must start and end alphanumeric. Reject any label beginning `xn--`. Reserve `api`, `www`, `hub`, `auth`, `admin`, `app`, `p`, `static`, `assets`, plus impersonation words `mercstudio`, `login`, `support`, `billing`, `mail`.
- On collision, append a short random suffix rather than failing signup; surface the final label in the UI so the owner can see it.
- Labels are stable once assigned. Changing a label keeps the old host as a redirect for a bounded period; the decision on rename cost is still open.
- Deleting an owner releases the label only after a cooldown, so stale artifact links do not silently point at a new owner.

## 5. Cloudflare setup

- One-time provisioning: wildcard DNS `*.hub.mercstudio.com` to the kakiit router Worker, a wildcard TLS certificate, and a route for the wildcard host. No per-owner DNS call at signup.
- TLS cost: on a full setup zone, free Universal SSL covers the root and first-level subdomains (`*.mercstudio.com`), not two-level hosts like `<label>.hub.mercstudio.com`. A wildcard certificate also covers only one level. The paid Advanced Certificate Manager (ACM) add-on is required; with it, either order an advanced certificate for `*.hub.mercstudio.com` or enable Total TLS (an ACM feature that issues certificates for proxied hostnames).
- The router Worker keeps forwarding the real `Host` header, as it does today for `vite preview`.
- Cloudflare credentials belong in deployment secrets, not in this repo. Add an env example only for non-secret names if a provisioning script is built later.
- New owners become live as soon as their label row is committed.

## 6. kakiit changes

- Resolve the owner label from the `Host` header in the public serve route, then verify the artifact belongs to that owner before serving. Any mismatch answers the existing uniform 404.
- Keep `/p/:artifactId/:token/...` paths unchanged; only the host changes. Public tokens, password and allowlist gates, and the embed grant stay as they are.
- Keep cookies host-only (`Path` only, no `Domain`); never set `.hub.mercstudio.com`, or one tenant's cookie could reach another.
- Extend CORS only for artifact-serving requests with a strict suffix rule for `*.hub.mercstudio.com`. Do not reflect arbitrary `Origin` values.
- Owner API (`/api/ocode/artifacts`) stays on the app origin.

## 7. ocode client changes

- Replace single `VITE_ARTIFACT_HUB_ORIGIN` with one accepted host rule: `VITE_ARTIFACT_HUB_SUFFIX=.hub.mercstudio.com`, matching `<label><suffix>`.
- Validate a wrapper URL's host as `<label><suffix>` with the same label rules as kakiit.
- Publish response must carry the owner host so generated links use the right subdomain.
- Existing `?artifact=` and `?grant=` preview activation stays; only the accepted host rule changes.

## 8. Risks and open decisions

- Artifact links become owner-scoped; moving an artifact between owners must be an explicit operation, or its URL changes.
- Same-site risk, lower than it first appears: served artifacts carry `sandbox allow-scripts`, so they run as an opaque origin and page JavaScript cannot set cookies. Only server responses can set cookies; keep them host-only. The real risk appears only if the main app sets cookies on `.mercstudio.com`, which would then reach every tenant page. Do not add a second domain solely for the current design.
- Served artifacts already carry a CSP `sandbox`, giving each page an opaque origin. Per-owner hosts add branding and per-owner routing, **not** meaningful extra isolation. The security gain is small; the operational cost is real.
- Recommendation: use one label per owner on `hub.mercstudio.com` and keep all cookies host-only. Switch to a separate user-content domain such as `<label>.mercstudio-usercontent.com` on the Public Suffix List (as GitHub does with `githubusercontent.com`) if the main app ever needs cookies scoped to `.mercstudio.com`, or if tenant cookie isolation becomes a requirement. That switch is the only reason to add a second domain.
- Reserved-label list and rename policy need final wording.
- Need to confirm whether "account name" means user's display/account label or organization name.
- Need a CI check that the wildcard route is deployed before labels are issued.

## 9. Phases and exit tests

1. (kakiit) Label table + normalizer + reservation, with tests for collisions, invalid characters, `xn--` and reserved words.
2. (kakiit) Host resolution and artifact-owner check in the serve route, with tests for wrong host, unknown label and cross-owner artifact.
3. (Cloudflare / deployment) Wildcard route provisioned in staging; verify a new label serves without any per-owner DNS change.
4. (ocode web + kakiit publish response) Suffix rule and publish-link host; verify preview from a hub subdomain and rejection of a foreign host.
5. (docs) Documentation and a rollback plan: removing the wildcard route returns all artifacts to the single hub host.
