# T2: JWT wire cutover (router + gateway + all 10 SDK transports)

- **Repos:**
  - Vision-Agents: `acceleration/` and the hand-written transport in every `sdks/*` and `plugins/stream`;
  - chat: `projects/stream-accelerate/` and `infra/charts/accelerate/`;
  - localdevelopment.
- **Depends on:** T1.
- **Needs:** Q1–Q5 and Q12 (answered 2026-12-01). Q9–Q11 are left as the README's known gap.
- **Spec:** [refactor-api.md §2.3](../refactor-api.md#23-router-auth-router_auth_mode), §3 A–D, and §5 T2.

## Current state (2026-12-01)

See [refactor-api.md §1](../refactor-api.md#1-how-auth-works-today-baseline-2026-12-01). In short:

- **Router:** `noauth` is always server; `api_key` needs a key **and** a token (no tokenless guest mint); `proxy` trusts unsigned gateway headers.
- **Gateway:** refuses `stream-auth-type: anonymous` (`proxy.go:788`).
- **Router-minted guests:** they carry no role claim.
- **SDKs:** they send `Stream-Auth-Type`, `X-Stream-User-Id` and a browser `?token=`, and switch on an `authenticate` flag.

## Plan

1. **Router auth (`internal/auth`, `internal/api/auth`):**
   - A key-ring parser (`kid:secret,...`) for `ROUTER_AUTH_SIGNING_KEYS`, shared with the manage keys in T3.
   - Token extraction:
     - Bearer (HTTP);
     - the subprotocol (WS, direct modes; Q4);
     - Bearer on WS in `proxy` mode (Q3).
   - The four backends:
     - `noauth` is gated on `DEVELOPMENT=true` and takes claims as-is;
     - `api_key` pins ES256 and verifies against `api_keys.public_key`;
     - `proxy` pins HS256 and looks up the `kid`;
     - `custom` refuses to start with a nil authenticator.
   - Errors: a uniform 401 for any credential failure, and 403 only when an app refuses the caller's level.
   - Middlewares `RequireApp`, `RequireAppHTTP`, `AllowAnonymous` (only `POST /v1/agents/guests`) and `ServerOnly`.
   - Keep `Kind.Reaches`, `Levels`, the guest restrictions and the non-attribution of anonymous `user_id`s exactly as they are.
   - Guests:
     - minting per backend (Q1):
       - `api_key` signs with `ROUTER_AUTH_GUEST_SIGNING_KEYS` (Q12);
       - `custom` calls `Authenticator.MintGuest`, and answers 501 if it is missing;
       - `noauth` issues unsigned tokens;
       - `proxy` answers the route with an error;
     - tokenless refresh by `refresh_secret` (G7) in the router's own modes.
   - `X-Stream-Client` in access logs and metrics.
   - The `email` body field on `POST /v1/agents/connectors/{id}/authorizations`.
   - Server tokens come from config or the gateway's internal server-token endpoint, cached.
   - Delete:
     - `Stream-Auth-Type`, `proxy_declares_kind`, `X-Stream-User-Id` and `X-Stream-User-Email`;
     - `X-Stream-Server-Token(-Key)` and `X-Stream-Organization-*`;
     - `X-Api-Key` and `?token=`;
     - the sealed `api_keys` columns, via a migration. **Snapshot first** (Q8).
2. **Gateway:**
   - Inbound: `?api_key=` + Bearer (HTTP) or the subprotocol (WS).
   - Map Stream tokens to kinds:
     - server;
     - server + `user_id`: a server token carrying `user_id` (Q2);
     - authenticated;
     - guest: **known gap**. No token maps to `kind: guest` yet; record in history what an app-signed `role: guest` token now does.
   - **Guests in proxy mode: known gap (Q9–Q11).**
     - The gateway answers `POST /v1/agents/guests` with 501 `guests are not available through the gateway yet`, after resolving the key (401 unknown or expired, 403 suspended).
     - It never forwards that route and never mints a guest.
     - The harness checks this fails closed.
   - Every other tokenless request gets 401 (K9).
   - Keep every guardrail in §3 D.
   - Upstream: strip everything the client sent, and sign an HS256 proxy JWT (`kid`, `iat`, a short `exp`) as `Authorization` on HTTP and WS.
   - Keep `?api_key=`.
   - Chart and ExternalSecret: `ROUTER_AUTH_SIGNING_KEYS` for the router and the gateway's signing key.
3. **SDKs, the hand-written transport of all 10 (no regeneration):**
   - **Go, Python (`plugins/stream`), JS:**
     - Bearer + `?api_key=`, the subprotocol, `X-Stream-Client`;
     - token builders: ES256 PEM for `api_key`, Stream HS256 for the gateway, unsigned for `noauth`;
     - a `kind`/`user_id` acting-for-user helper;
     - tokenless guest mint and refresh;
     - remove `authenticate`, `Stream-Auth-Type`, `X-Stream-User-*` and `?token=`.
   - **Swift, Kotlin, Dart:** client transport, the subprotocol, `X-Stream-Client`, tokenless guest mint and refresh.
   - **.NET, Ruby, Rust, PHP:** server transport, the token builders, acting for a user.
   - Move the .NET live suite and the Swift, Kotlin and Dart posture suites onto `AUTH_IT_*`. The mobile posture suites gain `AUTH_IT_MODE=proxy`, so they run through the gateway.
   - **Create** live suites for Ruby, Rust and PHP, covering the server rows (K1, K2, G5, G10).
   - Update `.claude/skills/sdk/SKILL.md`: the security section and the wire contract.
4. **localdevelopment:**
   - `agents-router`: `ROUTER_AUTH_SIGNING_KEYS` (generated secret, shared with `agents-gateway`); drop `ROUTER_AUTH_PROXY_DECLARES_KIND`.
   - Move `agents.auth_mode` (from T1) onto the new contract: ES256 keys for `api_key`, `DEVELOPMENT=true` for `noauth`. `agents exec` builds the new token kinds.
   - Update the `agents-router`, `agents-gateway` and `agents-auth` scenarios, and add `plan_refused` cases to `safety.yaml` (for example, `noauth` without `DEVELOPMENT`).
   - Update the `localdev-agents-router` and `localdev-agents-gateway` skills.
5. **Staging secrets (human):**
   - `ROUTER_AUTH_SIGNING_KEYS` for the router and the gateway, in the stores the chat runbook names, with **two `kid`s** so M5 can be shown on staging.
   - The agent prepares the exact list and waits.

## Gates

- **Local:**
  - router and gateway `go test -race ./...`;
  - every SDK's unit tests;
  - the harness at `AUTH_IT_STAGE=T2` in `proxy` (through the gateway), `api_key` (with an ES256 key from `router keys create`) and `noauth`, covering every §3 A–D row;
  - `localdev verify agents-router agents-gateway agents-auth safety`, twice from clean.
- **Staging deploy:**
  - the secrets (human);
  - snapshot, then migrate;
  - the gateway and router deployed together in one window.
- **Staging SDK run:**
  - the harness §3 B–D rows marked `S`;
  - all 10 SDKs' live and posture suites on `AUTH_IT_*`, each recorded in history.

## Done when

- [ ] All four modes behave as in §3 A (M1–M7).
- [ ] Every kind works over HTTP and WS as in §3 B (K1–K10), with isolation intact.
- [ ] The whole guest lifecycle works, including tokenless mint and refresh, in `api_key`, `noauth` and `custom` (G1–G11 locally). Through the gateway, the guest rows fail closed as `gap` cases (known gap).
- [ ] The gateway guardrails hold (P1–P5).
- [ ] No legacy header, mode or setting from §2.5 (auth part) remains in the router, gateway, SDKs or localdev catalog.
- [ ] All 10 SDKs pass their harness rows locally and on staging.
- [ ] Gates are logged in `history/T2-jwt-wire-cutover.md`.
