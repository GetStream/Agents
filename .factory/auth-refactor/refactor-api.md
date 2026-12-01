# Refactor API & Auth: the 5-stage blueprint (`auth-refactor`)

Source of truth for the end state: [Agents Controllers Refactor (Notion)](https://app.notion.com/p/stream-wiki/Agents-Controllers-Refactor-4256a5d7f9f6800dad46c5a18d81e2c8).
Where this file and the spec disagree, the spec wins; record the difference in [QUESTIONS.md](QUESTIONS.md).

Repos:

| Repo | What changes | Stages |
| --- | --- | --- |
| `GetStream/Vision-Agents` (public) | router `acceleration/`, all 10 SDKs (`sdks/{go,python,js,swift,kotlin,dart,dotnet,ruby,rust,php}`, `plugins/stream`), `tui/`, `examples/`, skills | T1–T5 |
| `GetStream/chat` | gateway `projects/stream-accelerate/`, chart `infra/charts/accelerate/` | T1–T3, T5 |
| `GetStream/stream` (Ampere) | `ampere/utils/agents_router.py` and its tests: `/v1/ops/*` and manage keys | T3 |
| `GetStream/volt-dashboard` | `src/api/agents.ts`, `api/agents/*.yaml`, `src/gen/agents/`, internal agents pages: `/v1/ops/*` and staff tokens | T3 |
| `GetStream/localdevelopment` | `catalog/components/agents-*.yaml`, `scenarios/agents-*.yaml`, `scenarios/safety.yaml`, skills | T1–T3 |

Cutover policy: **no compatibility shims**. Every wire change lands at the same
stage on both sides of it. When the router and gateway move to JWTs (T2), the hand-written
transport of **all 10 SDKs** moves with them (decision 2026-12-01). Later stages only
regenerate SDK HTTP layers. So every stage ends with SDKs that work against staging.

---

## 1. How auth works today (baseline, 2026-12-01)

Line references are from the worktree heads: Vision-Agents `0e85a2ff1` (`origin/main` was `8dac3dc58`, 1 ahead)
and chat `2016836087` (`origin/master` 3 ahead).
Re-check these references at the start of each stage, because both repos move daily.

### Router modes (`acceleration/internal/auth/auth.go`)

| Mode | Today | Evidence |
| --- | --- | --- |
| `noauth` | No credential at all. Tenant from `X-Customer-Id` or `?customer_id=`. **Every caller is `KindServer`**, so guests, anonymous callers and end users cannot be tested in this mode. No `DEVELOPMENT=true` gate. | `auth.go:320` |
| `api_key` | `X-Api-Key` or `?api_key=`, plus `Authorization: Bearer` or `?token=`. **Both are required: no token means 401, including on `POST /v1/agents/guests`.** HS256 pinned. The app secret is sealed in `api_keys` and opened with the KEK. Server-side needs `Stream-Auth-Type: server` **and** a token with no `user_id`. A token without `user_id` from a client is `KindAnonymous` (it may name any `X-Stream-User-Id`). `role: guest` means `KindGuest`. | `auth.go:429-500`, `credentials` `auth.go:633` |
| `proxy` | Trusts unsigned headers written by the gateway: `X-Stream-App-Id`, `X-Stream-Organization-Id`, `X-Stream-User-Id`, `Stream-Auth-Type`, `X-Stream-Api-Key-Id`, `X-Stream-Organization-Tier`, `X-Stream-Organization-KYC`, `X-Stream-Usage-Categories`, `X-Stream-Server-Token(-Key)`, `X-Stream-User-Email`, `X-Stream-Hook-App`. `proxy_declares_kind=true` means no `X-Stream-User-Id` gives `KindAnonymous`; otherwise silence means `KindServer`. | `auth.go:348-420`, `server.go:1612-1635` |
| `custom` | `api.WithAuthenticator(...)` | `auth.go` `Func` |

### Caller kinds

`KindServer`, `KindAuthenticated`, `KindGuest` and `KindAnonymous` already exist
(`auth.go:170-200`), with isolation rules in `Kind.Reaches`.

- An app turns callers away through `Levels{NoAnonymous, NoGuest}` (`auth.go:240-270`). This is read from the key's app in `api_key` mode, and from `Apps.GuestAllowed` behind the proxy (`server.go:1574`).
- `ErrLevelRefused` gives a 403 (`server.go:1460`).
- No setting is called `allow_anonymous`. "Allow guest" and "allow anonymous" in this factory mean the app settings behind `Levels`.

### Guests (`acceleration/internal/api/guests.go`)

- `createGuestUser` (`:69`) does two things:
  - **New guest:** `guest-<32 hex>`, rate-limited to 60 per address per hour (`guestsPerAddress`, `:51`). The token is valid for 24h (`:31`), and the guest gets a rotating `refresh_secret`.
  - **Returning guest:** proven by the backend, by the guest's own still-valid token, or by `refresh_secret` (`returningGuest` `:181`, `redeemGuestSecret` `:270`). Anything unproven silently mints a new guest, so no ID can be enumerated.
- `mintGuestToken` (`:325`) signs through the Stream app (`stream.MintUserTokenAs`) **with no role claim**.
  - So a router-minted guest reads as `KindAuthenticated`. It is recognised as a guest only by its row (`Users.Minted`).
- `claimGuestUser` (`:361`) is server-only.

### Gateway (`chat/projects/stream-accelerate/proxy.go`)

- Every request must carry `stream-auth-type: jwt`. **`anonymous` is refused outright (`:788`)**, so guest mint through the gateway also needs a Stream token today.
- Several kinds of token are refused (`:700-750`):
  - a blank `user_id`;
  - `!anon` or any reserved `!` id;
  - chat `POST /guest` tokens (`chatguests.go`);
  - call-scoped tokens (`ScopedCallCID`);
  - revoked tokens;
  - tokens whose `req` binding does not match.
- A token with no `user_id`:
  - **signed** with the app secret → server;
  - unsigned, and only on an auth-disabled app → anonymous (`:776`).
- Upstream it deletes the caller's own `Authorization`, `X-Stream-*` and management headers (`:160-217`), then writes its own unsigned headers.
- `staff.go`, `manageclient.go` and `activity.go` send static `X-Manage-Key`, `X-Ops-Key` and `X-Activity-Key` (`staff.go:40-44`).

### Management

- `/v1/manage/*` is protected by `X-Manage-Key` (`ROUTER_AUTH_MANAGE_KEY`).
- `/v1/ops/*` is protected by `X-Ops-Key` (`ROUTER_AUTH_OPS_KEY`).
- Activity is protected by `X-Activity-Key` (`ROUTER_AUTH_ACTIVITY_KEY`).
- Callers outside this repo:
  - the gateway (`staff.go`, `manageclient.go`, `activity.go`);
  - **Ampere** (`ampere/utils/agents_router.py`);
  - **Volt** (`src/api/agents.ts`, `api/agents/usage-manage.yaml`, internal agents pages).

### SDKs

- Go sends `api_key` as a header, a raw `authorization` (no `Bearer `) and `Stream-Auth-Type`.
- Python (`plugins/stream`) and JS switch on an `authenticate` flag between direct mode (`X-Api-Key`) and proxy mode (`api_key` + `stream-auth-type`).
- Browser WebSockets put `?api_key=&token=` in the URL.
- Server SDKs send `X-Stream-User-Id` when acting for a user.

### Live suites

Each SDK's live suite reads its own environment, and most expect a `noauth` router:

- JS: `INTEGRATION_ROUTER_*` (`api_key`) and `STREAM_ACCELERATION_*`;
- .NET: `VISION_AGENTS_LIVE_*`;
- Go: `VISION_AGENTS_URL`;
- Swift, Kotlin and Dart: posture tests that need an `api_key` router.

T1 unifies these in a single harness (§4).

### Local environment

- `localdev` runs the router in `proxy` + `declares_kind` mode behind the gateway (`catalog/components/agents-router.yaml`).
- Baseline at factory creation: `localdev verify agents-router` 7/7 and `verify agents-gateway` 11/11.

---

## 2. Target end state

### 2.1 Listeners and route groups (`internal/api/routes` + `cmd/router/main.go`)

| Listener | Setting (default) | Server | Routes | Auth |
| --- | --- | --- | --- | --- |
| Main API | `ROUTER_ADDR` (`:8080`) | Huma on chi + plain chi | `/health`, Router API, `/v1/manage/*`, webhooks | per group / per controller |
| OAuth consent | `ROUTER_CONSENT_ADDR` (`:62884`) | plain chi, no OpenAPI | `GET/POST /v1/agents/connectors/oauth/launch/{id}`, `GET /v1/agents/connectors/oauth/callback`, `GET /.well-known/oauth-client-metadata` | none (one-time attempt id + HttpOnly state cookie) |
| Peer | `ROUTER_NODE_LISTEN` (`:7337`) | gRPC | node to node | unchanged |
| Metrics / pprof | `ROUTER_METRICS_ADDR` / `ROUTER_PPROF_ADDR` | net/http | `/metrics`, `/debug/pprof/*` | none |
| Async worker | worker listener | net/http | `/health`, `/healthz` | none |

### 2.2 Controllers and input validation

- **Shape:**
  - A controller is a struct with value-method `Handle(ctx, *I) (*O, error)` and `Spec() endpoint.Spec`.
  - It reaches dependencies only through `Deps`, never `*Server`.
  - `Deps.Identity(ctx)` returns `OrganizationID`, `AppID`, `UserID` and `Kind`.
- **Store:**
  - Every tenant-scoped store method takes `appID`.
  - `refuseChannelOutside` and `refuseUserOutside` are deleted.
- **Access:**
  - `Spec.Access` is `AccessServerOnly` or `AccessClientAccessible`.
  - It is enforced before `Handle` and exported as `x-client-accessible`.
  - A `serverside` struct tag refuses server-only fields from client callers, checked centrally.
- **Validation:**
  - Struct tags first, then `huma.Resolver`, then `huma.ErrorDetail`.
  - Pointers for optional fields, values for required ones.
  - No `UnmarshalJSON` validation.
  - The rules are in `.claude/skills/go/api.md`.

### 2.3 Router auth (`ROUTER_AUTH_MODE`)

**JWT claims:**

- `kind`: `server`, `authenticated`, `guest` or `anonymous`;
- `user_id`: empty for `anonymous`; optional for `server`, where it means acting for that user;
- `organization_id` and `app_id`;
- optional `usage_categories`.

**`alg` per mode:** `ES256` in `api_key`, `HS256` in `proxy`, unset in `noauth`.

**Wire:**

- HTTP: `Authorization: Bearer <jwt>` + `?api_key=<public key>` + `X-Stream-Client: <sdk>/<version>`.
- WS: the token in `Sec-WebSocket-Protocol` + `?api_key=`.
- Upstream from a proxy: `Authorization` on both HTTP and WS.
  - The spec says the proxy uses `Authorization` for WS "to keep gateways easier".
  - Where the token moves from the subprotocol to the header, and the exact subprotocol format, are [QUESTIONS.md](QUESTIONS.md) Q3 and Q4.

**Backends:**

- `noauth`: claims taken as-is. Refuses to start unless `DEVELOPMENT=true`.
- `api_key`: org and app from the key. The JWT is verified against the key's ES256 public key. No secret is stored.
- `proxy`: the gateway authenticates the caller and signs HS256 claims with a key from `ROUTER_AUTH_SIGNING_KEYS` (`kid1:secret1,kid2:secret2`). `?api_key=` is kept for usage attribution.
- `custom`: the deployment's own `auth.Authenticator`.

**Unauthenticated routes:** only `POST /v1/agents/guests`, in every mode including production.
Every other Router API route without a credential gets 401.

**Who mints guests (Q1).** It depends on the backend:
- **`api_key`:** the router mints and signs (key per Q12).
- **`custom`:** the authenticator's `MintGuest` method (Q12).
- **`noauth`:** unsigned tokens.
- **`proxy`:** the gateway owns guests (Q1). **This is a known gap: it is not built in this factory** (Q9–Q11, README "Known gaps").
  - Until it is built, the gateway answers `POST /v1/agents/guests` with **501 `guests are not available through the gateway yet`**.
  - The router answers that route in `proxy` mode with an error.
  - No guest gets a token through the gateway.
- This replaces the spec's "CreateGuest accepts app_id and organization_id when proxied" (decision 2026-12-01).

**Kinds through the gateway:**
- `kind: server` + `user_id` is how a backend acts for a user (Q2).
- `kind: guest` through the gateway is part of the known gap: the Q5 lookup needs guests that the router knows about (Q11). Until then the gateway maps no token to `kind: guest`. An app-signed `role: guest` token keeps today's refusal, or else is treated as `authenticated`; T2 records which, in history.
- WS uses the subprotocol `stream-agents.v1, stream-auth.<jwt>` SDK → gateway, and `Authorization` gateway → router (Q3, Q4).

### 2.4 Management API

- All `/v1/ops/*` routes move under `/v1/manage/*`; `customers/{customer_id}` becomes `apps/{app_id}`.
- New: org and app upsert, which the gateway calls on every `agent.sync` (`tier` and `kyc_verified`, Q6). Ampere also sets `kyc_verified` through the manage API in the same transaction as a staff change to it (`transaction.on_commit`, retried), so the router does not wait for the next sync.
- Auth is `Authorization: Bearer <jwt>`:
  - HS256 pinned; `kid` looked up in `ROUTER_AUTH_MANAGE_KEYS`;
  - `iat` and `exp` required;
  - optional `actor_id` and `actor_name`, recorded in the audit;
  - `scope` is `manage` (everything) or `activity:read` (only `GET /v1/manage/activity` and `GET /v1/manage/orgs/{org_id}/activity`).

### 2.5 Schema and removals

- **Schema:**
  - `api_keys` becomes the ES256 schema in the spec (`algorithm`, `public_key`, `fingerprint`, `expires_at`, `revoked_*`).
  - `organizations` gains `tier`; `organization_tiers` is dropped.
  - `app_organizations` is dropped.
- **Removed headers and settings:**
  - `Stream-Auth-Type` and `proxy_declares_kind`;
  - `X-Stream-User-Id`, replaced by `kind: server` plus a `user_id` claim;
  - `X-Stream-User-Email`, replaced by an optional `email` body field on `POST /v1/agents/connectors/{id}/authorizations`;
  - `X-Stream-Server-Token`, replaced by self-hosted config or the gateway's internal server-token endpoint, cached as today;
  - `X-Stream-Organization-*` headers;
  - `ROUTER_AUTH_ACTIVITY_KEY`, `ROUTER_AUTH_OPS_KEY` and `ROUTER_AUTH_MANAGE_KEY`, merged into `ROUTER_AUTH_MANAGE_KEYS`.
- **Naming:** "customer" becomes "app" everywhere.

---

## 3. Auth matrix: today → target → stage

Each row is one test case in the harness (§4), keyed by `ID`. "Stage" is where the
target behaviour lands; every stage after it re-runs the row. `L` means the case runs locally
(localdev), `S` that it runs on staging.

**Known gap: guests through the gateway (README).**
- **On staging:** staging is proxy-only, so the guest rows marked `S` cannot pass there: K6, K7, K10, G2, G3, G5–G11.
  - The harness runs them as `gap` cases. Each asserts that the gateway **fails closed**: a 501 on mint, no token issued, nothing reaching the router as a guest.
  - Gap cases are reported under "Known gaps", separate from pass and fail.
- **Locally:** these rows run in full against the `api_key` and `noauth` routers.
- **When the gap is fixed,** the `gap` marker comes off and the rows become ordinary `S` rows.

### A. Modes

| ID | Case | Today | Target | Stage | Runs |
| --- | --- | --- | --- | --- | --- |
| M1 | `noauth` start without `DEVELOPMENT=true` | starts | refuses to start | T2 | L |
| M2 | `noauth` with a `kind` claim of each of the 4 kinds | always server | kind taken from the claim | T2 | L |
| M3 | `api_key` with a valid ES256 token | HS256 sealed secret | ES256 public key | T2 | L |
| M4 | `api_key`: unknown, revoked or expired key; bad signature; `alg: HS256` or `none` | 401 (HS256 pinned) | uniform 401, ES256 pinned | T2 | L |
| M5 | `proxy`: token signed by gateway key `kid1`, then `kid2` after rotation | unsigned headers | both verify; an unknown `kid` gives 401 | T2 | L S |
| M6 | `proxy`: forged legacy `X-Stream-*` or `Stream-Auth-Type` sent straight to the router | believed (when the gateway is bypassed) | ignored; 401 without a JWT | T2 | L |
| M7 | `custom`: nil authenticator; injected authenticator | n/a | refuses to start; 401/403 from the authenticator | T2 | L (unit) |

### B. Kinds (HTTP and WS each; through the gateway on staging)

| ID | Case | Today | Target | Stage | Runs |
| --- | --- | --- | --- | --- | --- |
| K1 | server: server-only route + server WS (`/v1/{modality}/stream`, `/v1/dispatch`) | `Stream-Auth-Type: server` | `kind: server` | T2 | L S |
| K2 | server acting for `u1`: opens a session that `u1` then reads | `X-Stream-User-Id` | `user_id` claim on a server token (Q2) | T2 | L S |
| K3 | authenticated: client-accessible HTTP + `/v1/agents/socket` + `/sessions/{id}/events` | Bearer + `stream-auth-type: jwt` | `kind: authenticated` | T2 | L S |
| K4 | authenticated on a server-only route, or sending a `serverside` field | 403 | 403 (central check) | T1 (`serverside` tag), T4 (all routes) | L S |
| K5 | authenticated reads another user's session; guest or anonymous reads an authenticated user's session | 404 | 404 (`Kind.Reaches` + `appID` store) | T1 | L S |
| K6 | guest (app-signed `role: guest`): client routes yes; claim, `schedule_task` and user-owned connectors 403 | as target | `kind: guest` | T2 | L S |
| K7 | minted guest: by the router (`api_key`), by the gateway through chat (`proxy`) | no role; recognised by `Users.Minted` | `kind: guest` (gateway lookup Q5/Q11; router key Q12) | T2 | L S |
| K8 | anonymous (`kind: anonymous`, no `user_id`) on a client route, direct `api_key` | allowed unless `NoAnonymous` | allowed unless the app refuses anonymous (403) | T2 | L |
| K9 | anonymous through the Stream gateway on any route but guest mint | 401 (`proxy.go:788`) | 401 | T2 | L S |
| K10 | app turns guests off: guest token, router-minted guest, and a new mint | 403 | 403 on all three | T2 | L S |

### C. Guests and anonymous calls

| ID | Case | Today | Target | Stage | Runs |
| --- | --- | --- | --- | --- | --- |
| G1 | `POST /v1/agents/guests?api_key=` with **no Authorization**, direct `api_key` | 401 (`auth.go:431`) | 201 `{id, token, expires_at, refresh_secret}` | T2 | L |
| G2 | the same through the gateway | refused (`proxy.go:788`) | **known gap**: 501 until built; later the gateway mints through chat (Q9) | T2 | L S (gap) |
| G2b | `POST /v1/agents/guests` sent straight to a `proxy`-mode router | handled | error (the route belongs to the gateway, Q1) | T2 | L |
| G2c | `custom` backend without `MintGuest` | n/a | 501 | T2 | L (unit) |
| G3 | unknown or expired key / suspended app on G1 or G2 | 401 / 403 | 401 / 403 | T2 | L S |
| G4 | 61st mint from one address within the hour (IPv6 /64 counts as one address) | 429 + `Retry-After` | the same | T2 | L |
| G5 | refresh by backend (`kind: server`, `id`) | ok, exempt from the IP limit | the same | T2 | L S |
| G6 | refresh by the guest's own valid token | ok, secret not rotated | the same | T2 | L S |
| G7 | refresh by `{id, refresh_secret}` with no Authorization (expired token) | needs a token today | ok; the secret rotates | T2 | L S |
| G8 | replay a spent secret; unknown id; reserved `!` id | silently a new guest; the replay clears the secrets | the same | T2 | L S |
| G9 | guest uses HTTP + WS; 403 on claim | as target | as target | T2 | L S |
| G10 | claim by server: moves sessions, chat memberships and memories; repeat is idempotent; different user 409; same id or reserved `!` id 400 | as target | as target | T2 | L S |
| G11 | claim by client, guest or anonymous | 403 | 403 | T2 | L S |

### D. Gateway guardrails (proxy mode only)

| ID | Case | Stage | Runs |
| --- | --- | --- | --- |
| P1 | `!anon`, reserved `!` id, blank `user_id` → 401 | T2 (re-checked; exists today) | L S |
| P2 | call-scoped token, a token from chat's public `POST /guest` (no expiry; not the gateway's own Q9 guests), revoked token, mismatched `req` → refused | T2 | L |
| P3 | the client's own `Authorization`, subprotocol token, `X-Stream-*` and manage headers never reach the router | T2 | L |
| P4 | `usage_categories` only from tokens signed with the app secret | T2 | L |
| P5 | `X-Stream-Client` appears in router access logs | T2 | L S |

### E. Management, webhooks, consent

| ID | Case | Stage | Runs |
| --- | --- | --- | --- |
| X1 | `/v1/manage/status`: no token 401, `activity:read` 403, `manage` 200; `kid` rotation; expired, wrong `alg` or missing `iat`/`exp` 401 | T3 | L S |
| X2 | `/v1/manage/activity` with `activity:read` 200 | T3 | L S |
| X3 | old `/v1/ops/*` paths 404 | T3 | L S |
| X4 | `agent.sync` upserts the org (`tier`, `kyc_verified`) and the app; changing the tier in Ampere shows on the next sync | T1 (endpoint), T3 (JWT) | L S |
| X4b | a staff KYC change in Ampere reaches the router at commit, with no sync (Q6) | T3 | L S |
| X5 | Ampere's router client and Volt's internal agents pages work against the new manage API | T3 | L S |
| X6 | webhooks need no app or manage JWT, verify their own signature or path token, and refuse an oversized body | T4 | L S |
| X7 | consent routes on `:62884` only; 404 on `ROUTER_ADDR` | T1 (listener), T4 (only there) | L S |
| X8 | OAuth authorization `email` body field drives `ownerEmailRefusal` | T2 | L |

---

## 4. The auth harness (built in T1, reused by every stage)

One case list and one environment contract, read by every SDK's live suite.

- **Case list:** `sdks/testdata/auth/cases.yaml`. One entry per §3 ID:
  - transport (HTTP or WS), credential kind, request, expected status;
  - the stage from which the target applies (`since: T2`).
  - Each runner skips a case whose `since` is later than `AUTH_IT_STAGE`, and runs the "today" expectation where the file gives one.
- **Environment:** every suite reads the same variables.
  - `AUTH_IT_URL`: gateway or router base URL.
  - `AUTH_IT_MODE`: `proxy`, `api_key` or `noauth`.
  - `AUTH_IT_API_KEY`.
  - `AUTH_IT_SIGNER`, which says how the test obtains tokens:
    - `stream-secret`: a Stream app secret, for proxy mode;
    - `es256-pem`: a private key PEM, for `api_key`;
    - `unsigned`: for `noauth`.
  - `AUTH_IT_SECRET` or `AUTH_IT_PRIVATE_KEY`.
  - `AUTH_IT_STAGE`.
  - The SDKs' current variables become aliases and are deleted in T5.
- **Runners:**
  - Go is the reference runner and covers every row: `sdks/go/authit`, run with `go test ./authit -run Matrix`.
  - Every other SDK runs the client-side rows (K3–K10, G1–G11) for client SDKs, or the server-side rows (K1, K2, G5, G10, X4) for server SDKs, through its own public API.
- **Locally:**
  - The local app secret is a localdev generated secret (`agents-app-secret`). Agents may not read the secrets cache, and a test must not print the secret.
  - So T1 adds `localdev agents exec -org <name> [-mode proxy|api_key|noauth] -- <command>`. It runs the command with every `AUTH_IT_*` set:
    - the gateway or router URL;
    - the app's key, computed as `localKey`;
    - the secret, or an ES256 PEM made with `router keys create`.
  - It prints nothing secret, in the same way `localdev agents run` and `mint` handle the app secret today.
  - T1 also adds the product setting `agents.auth_mode` (`proxy` default; `api_key` and `noauth` run the router without the gateway in front). Today's `api_key` and `noauth` rows (M1–M4, K8, G1, G4) can then run from T1 on.
- **Staging:**
  - `AUTH_IT_URL` is the staging gateway (named in `.claude/skills/deploy/SKILL.md`).
  - The test apps' keys and secrets are put into the environment of the test command by the person running it, from the staging bundle with read-only `rocky`. They are never written to a file or printed.
  - **Staging fixtures (a human sets them up in T1, recorded in history by name only):**
    - a normal test app;
    - an app with guests turned off and anonymous callers turned off;
    - a suspended app;
    - an expired key.
  - In T2 the person adds a second gateway signing `kid` for M5.
  - Rows that need a fixture which does not exist yet are skipped and logged, never marked passed.
- **Which SDK live suites exist today:**
  - JS `tests/live/integration.test.ts`;
  - .NET `LiveTests.cs`;
  - Go `sdks/go/e2e_test.go`;
  - the Swift, Kotlin and Dart posture suites (`PostureTests`, `PostureTest`/`KeyedRouterPostureTest`, `posture_test.dart`), which need a direct `api_key` router.
- **Created by this factory:**
  - Python (T1);
  - Ruby, Rust and PHP (T2).
  - The mobile posture suites gain `AUTH_IT_MODE=proxy` in T2, so they run through the staging gateway: `swift test` on macOS, the JVM unit tests for Kotlin, `flutter test` for Dart.

---

## 5. Stages

Each stage ends with the same three gates, in order; [ROLLOUT.md](ROLLOUT.md) has the commands:
1. local E2E;
2. staging deploy;
3. staging SDK integration run (harness + each touched SDK's live suite).

### T1: Foundation and the auth harness (no wire change)

The goal is the schema, an app-scoped store, the endpoint/routes framework and the consent
listener, plus the cross-SDK auth harness pinned to **today's** behaviour. Clients see nothing change.

- **Migrations:**
  - add `organizations.tier`, backfill it from `organization_tiers`, and drop that table;
  - drop `app_organizations`, joining `apps` + `organizations` instead;
  - **add** the ES256 columns to `api_keys` (`algorithm`, `public_key`, `fingerprint`). Today's columns stay until T2, so `api_key` mode keeps working through this stage.
- **`router keys create`:** prints an ES256 private PEM once and stores the public key. It keeps the HS256 path until T2.
- **Store:** `appID` on every tenant-scoped method; delete `refuseChannelOutside` and `refuseUserOutside`.
- **Framework:**
  - `endpoint` (Controller, Spec, Access, Register, WithAuth, Deps, Identity, `serverside` tag);
  - `routes` (MountPublic, MountRouterAPI, MountManageAPI, MountWebhooks, MountConsent).
  - Port a slice: sessions (create, get, delete) and guests (create, claim).
  - The rest keep running through `Server.Handler()`, mounted under the same mux.
- **Consent listener:**
  - `ROUTER_CONSENT_ADDR` (`:62884`). The routes are served on both listeners until T4.
  - Chart: a Service port and gateway route in chat. The localdev router component gets a consent port.
- **Org and app upsert:**
  - The upsert endpoint, behind today's `X-Manage-Key`; it moves to JWT in T3.
  - The gateway calls it on `agent.sync`, which removes the need for the tier header.
- **Harness:** §4, with "today" expectations:
  - the Go reference runner;
  - JS and Python on the contract;
  - `localdev agents exec` and `agents.auth_mode`;
  - the staging fixtures (human).
- **Gate:**
  - every §3 row runs with today's expectation locally (in all three modes);
  - every row marked `S` with its fixture runs on staging;
  - Go, Python and JS live suites pass on staging.

### T2: The JWT wire cutover (router + gateway + all 10 SDK transports)

The goal is the §2.3 contract on every side at once. It is the riskiest stage.

- **Router:**
  - the 4 backends; the key-ring parser (`kid:secret,...`); `RequireApp`, `RequireAppHTTP`, `AllowAnonymous` and `ServerOnly`;
  - `X-Stream-Client` in access logs and metrics;
  - the `email` body field;
  - server tokens pulled on demand;
  - guest minting per backend (Q1, Q12): the `ROUTER_AUTH_GUEST_SIGNING_KEYS` key in `api_key` mode, `MintGuest` in `custom` mode; `POST /v1/agents/guests` is an error in `proxy` mode;
  - drop `api_keys.secret_sealed` and its siblings.
  - Delete `Stream-Auth-Type`, `proxy_declares_kind`, `X-Stream-User-*`, `X-Stream-Server-Token*` and the `X-Stream-Organization-*` headers.
- **Gateway:**
  - authenticate `?api_key=` + Bearer or subprotocol;
  - map Stream tokens to `kind`:
    - server;
    - server + `user_id` (Q2);
    - authenticated;
    - guest: known gap, so no token maps to `kind: guest` yet (Q5, Q11);
  - answer `POST /v1/agents/guests` with 501 (known gap); no guest kind through the gateway yet;
  - sign HS256 with `ROUTER_AUTH_SIGNING_KEYS`; send `Authorization` upstream on HTTP and WS;
  - keep every guardrail in §3 D;
  - chart and ExternalSecret for the signing keys.
- **SDKs (hand-written transport only; no regeneration):**
  - all 10 get Bearer + `?api_key=`, the WS subprotocol, `X-Stream-Client`, and `kind` + `user_id` claims;
  - ES256 signing (server SDKs) for `api_key` mode, HS256 Stream tokens for the gateway, unsigned tokens for `noauth`;
  - tokenless guest mint and `refresh_secret` renewal;
  - remove the `authenticate` switch, `Stream-Auth-Type`, `X-Stream-User-*` and `?token=`.
- **localdev:**
  - router env: `ROUTER_AUTH_SIGNING_KEYS` and the shared gateway key;
  - `agents.auth_mode` (from T1) moves to the new env (ES256 keys for `api_key`, `DEVELOPMENT=true` for `noauth`);
  - update the `agents-gateway` and `agents-router` scenarios;
  - add `safety.yaml` cases.
- **Gate:** every §3 A–D row against target; all 10 SDKs' harness rows locally and on staging.

### T3: Management API (router + gateway + Ampere + Volt)

- **Router:**
  - `/v1/ops/*` moves to `/v1/manage/*` (with `apps/{app_id}`), as controllers from day one;
  - `ROUTER_AUTH_MANAGE_KEYS` JWT with scopes; the old three keys are deleted.
- **Gateway:** `staff.go`, `manageclient.go` and `activity.go` mint manage JWTs (with `actor_*` from the staff session); the upsert moves to JWT.
- **Ampere:** `ampere/utils/agents_router.py` and its tests mint manage JWTs and use the new paths.
- **Volt:**
  - regenerate `src/gen/agents` from the new spec;
  - `src/api/agents.ts` and the internal agents pages use the new paths;
  - staff tokens.
- **localdev:** manage keys in the router, gateway and Ampere env; scenarios for X1–X5.
- **Gate:**
  - §3 E X1–X5;
  - the dashboard's internal agents pages and Ampere's router tests pass locally and on staging;
  - a Go/Python/JS harness regression run on staging.

### T4: Every route on controllers; core SDK regeneration

- **Router:**
  - port every remaining Router API domain to `endpoint.Controller` and `payload` packages;
  - webhooks on chi. Hosted: the gateway keeps verifying Stream webhook signatures and forwards a signed `kind: server` proxy JWT naming the app. Self-hosted: the router verifies them (Q7);
  - consent only on `:62884`;
  - delete `Server.Handler()`, `withCustomer`, `isHook` and `withServerSide`;
  - "customer" → "app" throughout;
  - regenerate `acceleration/api/openapi.yaml`.
- **SDKs:** regenerate Go, Python (`plugins/stream`) and JS; update `tui/`, `examples/` and `.claude/skills/sdk/SKILL.md`.
- **Gate:**
  - the full §3 matrix with Go, Python and JS, locally and on staging;
  - K4 on every route (a spec-driven test: each server-only operation returns 403 to a client token);
  - X6 and X7.

### T5: Remaining SDK regeneration, cleanup and sign-off

- **SDKs:** regenerate Swift, Kotlin, Dart, .NET, Ruby, Rust and PHP; their live and posture suites move onto the harness contract; delete the old env aliases.
- **Cleanup:**
  - a repo-wide grep confirms none of the §2.5 names remain in Vision-Agents, chat, stream, volt-dashboard or localdevelopment;
  - `.factory/features/auth.md` and `acceleration/README.md` are rewritten.
- **Gate:** the full §3 matrix with all 10 SDKs on staging, recorded in history; then close the factory.
