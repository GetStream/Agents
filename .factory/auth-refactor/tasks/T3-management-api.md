# T3: Management API (router + gateway + Ampere + Volt)

- **Repos:**
  - Vision-Agents: `acceleration/internal/api/manage/`, `routes`, config;
  - chat: `projects/stream-accelerate/{staff,manageclient,activity,proxy}.go` and the chart;
  - stream: `ampere/utils/agents_router.py`, `ampere/tests/agents/`;
  - volt-dashboard: `src/api/agents.ts`, `api/agents/*.yaml`, `src/gen/agents/`, `src/components/dashboard/internal/agents/`, `tests/`;
  - localdevelopment.
- **Depends on:** T2.
- **Needs:** Q6 (answered 2026-12-01).
- **Spec:** [refactor-api.md §2.4](../refactor-api.md#24-management-api), §3 E (X1–X5), and §5 T3.

## Current state (2026-12-01)

- **Three static keys:** `X-Manage-Key` (`ROUTER_AUTH_MANAGE_KEY`) on `/v1/manage/*`, `X-Ops-Key` (`ROUTER_AUTH_OPS_KEY`) on `/v1/ops/*`, and `X-Activity-Key` (`ROUTER_AUTH_ACTIVITY_KEY`) on activity (`internal/api/manage.go`, `dlc.go`, `config.go`).
- **`/v1/ops/*` routes:**
  - activity and org activity;
  - customer telephony suspension;
  - customer connector provider apps;
  - use cases and their review;
  - stats rollup.
- **Callers:**
  - the gateway (`staff.go:40-44`, `manageclient.go`, `activity.go`);
  - Ampere (`ampere/utils/agents_router.py`, tests in `ampere/tests/agents/`);
  - Volt (`src/api/agents.ts`, `api/agents/usage-manage.yaml`, `src/gen/agents/endpoints/usage-manage.d.ts`, `internal/agents/phone-reviews.ts`, `tests/unit/internal/agents/staff-tokens.test.ts`, `tests/integration/agents-limits.live.test.ts`).
- **localdev:** generates `ROUTER_AUTH_MANAGE_KEY` (`agents-router-manage-key`) for the router and the gateway.

## Plan

1. **Router:**
   - Every manage and ops route becomes a controller under `routes.MountManageAPI`, in two groups:
     - `activity:read` + `manage`: `GET /v1/manage/activity` and `GET /v1/manage/orgs/{org_id}/activity`;
     - `manage` only: everything else, including the T1 upserts.
   - `customers/{customer_id}` becomes `apps/{app_id}`.
   - `RequireManage(scopes...)`: Bearer, HS256 pinned, `kid` from `ROUTER_AUTH_MANAGE_KEYS`, `iat` and `exp` required, and `actor_id`/`actor_name` written to the audit.
   - Delete the three old keys and their headers, and the `/v1/ops` prefix.
2. **Gateway:**
   - Mint manage JWTs per request: the staff session's actor goes into `actor_*`, and the scope is the least it needs (`activity:read` for the activity pages).
   - Call the new paths, and move the `agent.sync` upsert to the JWT.
   - Chart: `ROUTER_AUTH_MANAGE_KEYS`.
3. **Ampere:**
   - `agents_router.py` mints manage JWTs (a short `exp`, `actor_*` from the staff user) and calls the new paths.
   - Update its tests and settings (one key-ring env).
   - **KYC (Q6):** when staff change `kyc_verified`, Ampere calls the router's org upsert from `transaction.on_commit`, with retries, so the router does not wait for the next `agent.sync` (X4b).
4. **Volt:**
   - Point `api/agents/usage-manage.yaml` at the new paths and regenerate `src/gen/agents`.
   - Update `src/api/agents.ts`, the internal agents pages (phone reviews, use cases, activity) and the staff-token tests.
   - Run `agents-limits.live` against the local stack.
5. **localdevelopment:**
   - `ROUTER_AUTH_MANAGE_KEYS` as a generated key ring shared by the router, the gateway and Ampere.
   - Scenarios for X1–X5: `agents-manage.yaml`, plus the dashboard's internal agents pages in `dashboard-local`.
   - Run Volt from its `auth-refactor` worktree: `localdev set components.volt-dashboard.source=worktree components.volt-dashboard.branch=auth-refactor`, with `products: [agents, dashboard]`.
6. **Staging secrets (human):** `ROUTER_AUTH_MANAGE_KEYS` for the router, the gateway and Ampere staging.

## Gates

- **Local:**
  - router, gateway, Ampere (`ampere/tests/agents/`) and Volt (unit + `agents-limits.live`) tests;
  - harness X1–X5;
  - `localdev verify agents-router agents-gateway agents-manage dashboard-local safety`, twice from clean;
  - a Go/Python/JS harness regression run.
- **Staging deploy:** the secrets (human), then the router and gateway, then Ampere and Volt staging, in one window, following each repo's runbook.
- **Staging SDK run:**
  - harness E rows;
  - a Go/Python/JS regression run;
  - the dashboard's internal agents pages and Ampere's router-backed admin views, checked by hand on staging, with screenshots in history.

## Done when

- [ ] Every management route is under `/v1/manage/*` with `apps/{app_id}`, and `/v1/ops/*` returns 404 (X3).
- [ ] The manage JWT scopes behave as in X1–X2, including `kid` rotation and the expired/`alg`/`iat` refusals.
- [ ] The gateway, Ampere and Volt use manage JWTs, and no static manage, ops or activity key remains in any of the five repos.
- [ ] `agent.sync` upserts the org and app over a JWT (X4).
- [ ] Gates are logged in `history/T3-management-api.md`.
