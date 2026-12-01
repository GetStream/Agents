# Auth & Controllers Refactor (`auth-refactor`)

**Status: ready to start (2026-12-01).** Every question in [QUESTIONS.md](QUESTIONS.md) is answered. One known gap, guests through the gateway, is listed at the bottom of this file.

Design source of truth: the Notion spec [Agents Controllers Refactor](https://app.notion.com/p/stream-wiki/Agents-Controllers-Refactor-4256a5d7f9f6800dad46c5a18d81e2c8).
Every step, the current-behaviour baseline and the auth test matrix are in [refactor-api.md](refactor-api.md).

## Goal

1. **Controllers and routes.**
   - Every endpoint is mounted through `internal/api/routes`.
   - Router and Management API handlers are `endpoint.Controller[I, O]` value structs that reach `Deps` and `Identity`, never `*Server`.
   - Input validation is centralized (struct tags, `huma.Resolver`, `serverside` tags).
   - `x-client-accessible` route access is enforced.
   - Every tenant-scoped store method takes `appID`.
2. **One auth contract across router, gateway and all 10 SDKs.**
   - `Authorization: Bearer <jwt>` on HTTP and the token in `Sec-WebSocket-Protocol` on WS, plus `?api_key=` and `X-Stream-Client` on both.
   - JWT claims carry `kind`, `user_id`, `organization_id`, `app_id` and `usage_categories`.
   - Four `ROUTER_AUTH_MODE` backends: `noauth` (requires `DEVELOPMENT=true`), `api_key` (ES256 public keys), `proxy` (HS256, `ROUTER_AUTH_SIGNING_KEYS`) and `custom`.
   - Every caller kind (server, server acting for a user, authenticated, guest, anonymous) and the whole guest lifecycle are tested at every stage.
3. **One Management API.**
   - `/v1/ops/*` moves under `/v1/manage/*`, authenticated by HS256 JWTs from `ROUTER_AUTH_MANAGE_KEYS` (`manage`, `activity:read`).
   - Its callers move too: the gateway, Ampere and Volt.
   - OAuth consent runs on its own listener (`:62884`); webhooks run on chi outside OpenAPI.
4. **Simpler tenancy.**
   - `api_keys` holds ES256 public keys only.
   - `organizations.tier` replaces `organization_tiers`; `app_organizations` is dropped.
   - The gateway upserts the org and app on `agent.sync`.
   - "customer" becomes "app".

## Done when

- T1–T5 are `done` in `state/`.
- Each stage passed its three gates (local E2E, staging deploy, staging SDK integration run), with evidence in `history/`.
- The [auth matrix](refactor-api.md#3-auth-matrix-today--target--stage) passes on staging with all 10 SDKs, except the guest rows of the known gap, which must fail closed:
  - modes;
  - kinds, over HTTP and WS;
  - guest mint, refresh, replay and claim;
  - anonymous calls;
  - gateway guardrails;
  - manage scopes, webhooks and consent.
- No name from [refactor-api.md §2.5](refactor-api.md#25-schema-and-removals) remains in Vision-Agents, chat (`projects/stream-accelerate`, `infra/charts/accelerate`), stream (Ampere), volt-dashboard or localdevelopment.
- `.factory/features/auth.md` and `acceleration/README.md` describe the final architecture.

## Not in scope

- The permission system and rate limits. Both are owned separately and layer onto `Identity` and the routes after T4.
- The peer (node-to-node) gRPC listener, which stays as it is.
- Backwards-compatible dual-mode shims. Every wire change moves both sides in the same stage.
- Production rollout. This factory ends at staging sign-off; production follows the normal accelerate release from `main`/`master`.

## Decisions (2026-12-01)

- **SDKs move with the wire.**
  - T2 flips the router, the gateway and the hand-written transport of all 10 SDKs together.
  - T4 and T5 only regenerate SDK HTTP layers.
  - This way every stage ends with working SDKs on staging (QUESTIONS Q0a).
- **Ampere and Volt are in scope** for the Management API stage (T3) (Q0b).
- **Management before controllers.**
  - T3 moves the Management API, building those routes as controllers from day one.
  - T4 ports the rest of the Router API.
  - This keeps T3 small enough to coordinate four repos.
- **Inherited from the spec:**
  - `kid1:secret1,kid2:secret2` key rings for signing and manage keys;
  - explicit `appID` store scoping;
  - `organizations.tier`;
  - guest minting moves to whoever holds the credentials: the router in `api_key` mode, the authenticator in `custom` mode, the gateway (through chat) in `proxy` mode (Q1). This replaces the spec's CreateGuest `app_id`/`organization_id` inputs;
  - an `email` body field replaces `X-Stream-User-Email`;
  - server tokens are pulled on demand;
  - "customer" → "app".

## Stages (tasks)

| ID | Stage | Repos | Depends on |
| --- | --- | --- | --- |
| T1 | [Foundation and the auth harness (no wire change)](tasks/T1-foundation-and-auth-harness.md) | Vision-Agents, chat, localdevelopment | — |
| T2 | [JWT wire cutover: router + gateway + all 10 SDK transports](tasks/T2-jwt-wire-cutover.md) | Vision-Agents, chat, localdevelopment | T1 |
| T3 | [Management API: router + gateway + Ampere + Volt](tasks/T3-management-api.md) | Vision-Agents, chat, stream, volt-dashboard, localdevelopment | T2 |
| T4 | [Every route on controllers; core SDK regeneration](tasks/T4-controllers-and-core-sdks.md) | Vision-Agents | T3 |
| T5 | [Remaining SDK regeneration, cleanup and sign-off](tasks/T5-remaining-sdks-and-signoff.md) | Vision-Agents, chat, stream, volt-dashboard, localdevelopment | T4 |

```mermaid
flowchart LR
  T1["T1: schema, store, endpoint + routes,<br/>consent listener, auth harness"]
  T2["T2: JWT wire cutover<br/>router + gateway + 10 SDK transports"]
  T3["T3: /v1/manage + manage JWTs<br/>gateway, Ampere, Volt"]
  T4["T4: all routes on controllers,<br/>OpenAPI, Go/Python/JS regen"]
  T5["T5: 7 SDKs regen, cleanup,<br/>10-SDK staging sign-off"]
  T1 --> T2 --> T3 --> T4 --> T5
```

Every stage ends with **local E2E → staging deploy → staging SDK integration run** ([ROLLOUT.md](ROLLOUT.md)).

## Delivery

- **Working environment:** the localdev workspace `auth-refactor`, with worktrees under `~/src/wt/auth-refactor/`:
  - `vision-agents` on `auth-refactor` from `origin/main`;
  - `chat` on `auth-refactor` from `origin/master`;
  - `stream` on `auth-refactor` from `origin/master`.
  - T3 adds `volt-dashboard` (`localdev ws` / `components.volt-dashboard.source=worktree`).
  - `~/src/localdevelopment/localdev.yaml` runs the router, usage service, gateway and Ampere from them (`localdev status`).
- **PRs:** each stage lands as PRs in each repo it touches, based on that repo's default branch; see [RULES.md](RULES.md).
  - Stage branches are named `auth-refactor-t<n>-<what>`.
  - The `auth-refactor` worktree branch is for exploration and is never pushed as a PR.
- **This folder:** its own docs-only PR in Vision-Agents. Until it merges, `state/` and `history/` updates go into that PR.

## How to work here

1. [refactor-api.md](refactor-api.md): today's behaviour, the target, the auth matrix, the harness, the stages.
2. [QUESTIONS.md](QUESTIONS.md): answer what a stage needs before starting it.
3. [RULES.md](RULES.md): how to run a stage.
4. [ROLLOUT.md](ROLLOUT.md): local E2E, staging deploy and staging SDK commands per stage; rollback.
5. `state/<T#>-<slug>.yaml`: the only progress record (`rg -H '^status:' .factory/auth-refactor/state/`).
6. `history/<T#>-<slug>.md`: an append-only log, summarized at close.

## Key references

- Router: `acceleration/cmd/router/main.go`, `acceleration/internal/{api,auth,store}/`, `acceleration/migrations/`, `acceleration/README.md`.
- Gateway and chart (private `GetStream/chat`): `projects/stream-accelerate/{proxy,staff,manageclient,activity,hooks,mint}.go`, `infra/charts/accelerate/`, `infra/docs/accelerate_launch.md`, `infra/docs/accelerate_overlap_deploy.md`.
- Ampere (private): `ampere/utils/agents_router.py`, `ampere/tests/agents/`.
- Volt (private): `src/api/agents.ts`, `api/agents/`, `src/components/dashboard/internal/agents/`.
- Skills: `.claude/skills/deploy/SKILL.md`, `.claude/skills/sdk/SKILL.md`, `.claude/skills/go/api.md`, `.claude/skills/security/SKILL.md`.
- Local stack: `~/src/localdevelopment` skills `localdev-agents-router`, `localdev-agents-gateway`, `localdev-ampere`, `localdev-dashboard`.

## Known gaps (to fix after this factory)

**Guests through the gateway (proxy mode) are broken. Decision 2026-12-01: leave them broken for now.**

- **What is missing:**
  - The gateway should mint guests by calling chat (Q9).
  - It should own the rest of the guest lifecycle: the address limit, `refresh_secret` renewal and replay protection (Q10).
  - It should register each guest with the router, so that its `kind: guest` lookup works (Q5, Q11).
  - None of this is built here.
- **What ships instead:**
  - The gateway answers `POST /v1/agents/guests` with 501 and maps no token to `kind: guest`.
  - Hosted apps therefore have no guests from T2 until this is fixed.
  - Today's gateway already refuses guest mint (`proxy.go:788`), so hosted apps lose nothing that works now.
- **Still covered:**
  - Guests work in `api_key` (the router signs with its guest key, Q12), `custom` (`MintGuest`) and `noauth`.
  - The harness runs the full guest lifecycle against those backends.
  - On staging the guest rows run as `gap` cases that must fail closed.
- **To fix:**
  - answer Q9–Q11 again (each keeps its recommendation);
  - build them in chat's gateway;
  - take the `gap` marker off K6, K7, K10, G2, G3 and G5–G11;
  - run them on staging with all 10 SDKs.

