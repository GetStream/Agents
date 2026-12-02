# T1: Foundation and the auth harness (no wire change)

- **Repos:**
  - Vision-Agents: `acceleration/`, plus `sdks/go`, `sdks/js` and `plugins/stream` for the harness;
  - chat: `infra/charts/accelerate/`, and `projects/stream-accelerate/` for the upsert call;
  - localdevelopment: `catalog/components/agents-router.yaml` and scenarios.
- **Depends on:** nothing.
- **Needs:** Q6 and Q8 (answered 2026-12-01).
- **Spec:** [refactor-api.md §5 T1](../refactor-api.md#t1-foundation-and-the-auth-harness-no-wire-change), the harness (§4) and the baseline (§1).

## Current state (2026-12-01)

- **Schema:** `acceleration/migrations/global/` has `organizations` (no `tier`), `organization_tiers`, `app_organizations`, and `api_keys` with sealed HS256 secrets.
- **Store:** of the 88 store methods without a scope argument that `internal/api` calls, 3 read another customer's rows and filter them after the fetch; the rest are scoped by the row, by a parent read under the customer, or global by design ([store-scope-inventory.md](../store-scope-inventory.md), 2026-12-02). `refuseChannelOutside` and `refuseUserOutside` are not store reads (see below).
- **No `endpoint` or `routes` packages:** handlers are `*Server` methods registered in `server.go`; the OAuth consent routes share `ROUTER_ADDR`.
- **Gateway:** sends the tier and KYC in headers on every request; nothing upserts orgs or apps.
- **SDK live suites:** each has its own environment contract (refactor-api §1, "Live suites").
- **localdev:** the router runs in `proxy` mode with `declares_kind`, the KEK reaches it as `ROUTER_DEV_KEK` (catalog fix 2026-12-01), and the baseline scenarios pass.

## Plan

1. **Migrations (global), in two PRs (decision 2026-12-01):**
   - **Expand:** `20270301009900_organization_tier_and_app_owner.sql`.
     - It adds `organizations.tier`, `tier_seen_at` and `kyc_verified`.
     - It backfills `organizations` and `apps`, keeping today's rule that the organization seen in a request beats the registered one.
     - The stores read the new columns and still write the old tables, in one statement each, so a rollback loses nothing.
   - **Contract:** once every staging router runs the expand release and the snapshot is taken (Q8), a second migration re-runs the backfill (for rows the old routers wrote during the overlap), drops the old writes, and drops both tables.
     - It also moves the raw readers that still join `app_organizations` (`store/activity.go`, `limit_grant_use.go`, `notice.go`, `policy.go`) onto `apps`.
     - Those read only the organization a request named. On `apps` they also see registered-only apps: the same change the expand PR makes for `AppOrganizations.Get`.
   - The bullets below are the whole of both PRs:
   - Add `organizations.tier` and backfill it from `organization_tiers`. Also add `organizations.kyc_verified` (Q6).
   - Drop `organization_tiers` and `app_organizations`, and rewrite their readers (`store/organization_tier.go`, `store/app_organization.go`, `policy.go`, `activity.go`, `notice.go`, `limit_grant_use.go`; verified 2026-12-01 by grep for the two table names) to join `apps` + `organizations`.
   - Add the ES256 columns `algorithm`, `public_key` and `fingerprint` to `api_keys`. The sealed columns stay until T2.
   - Test on a fresh DB and on a copy of a populated one.
2. **`router keys create`:** with `--alg ES256` it generates a P-256 key pair, prints the private PEM once, and stores the public key and its fingerprint. The HS256 path stays until T2.
3. **App-scoped store:**
   - `appID` is the first argument of every tenant-scoped method; an empty value is an error.
   - First slice (branch `auth-refactor-t1-store-app-scope`): the three reads scoped after the fetch (`ChannelThreads.Get`, `ConnectorConnections.SelectByIdentity`) take the customer; the unscoped readers are named `…Unscoped`.
   - Follow-up: the (a′) tables scoped only through a parent (campaign contacts and attempts, simulation cases, tool pins) get the customer in SQL.
   - **`refuseChannelOutside` and `refuseUserOutside` stay** (decision 2026-12-02, history): they guard a Stream app several customers share, through Stream Chat channel stamps and the router's minted-guest records, which no store scope replaces.
   - Callers pass `Identity.AppID`.
4. **Framework:**
   - `internal/api/endpoint`: `Controller[I,O]`, `Spec`, `Access`, `Register`, `WithAuth`, `Deps`, `Identity`.
   - A central `serverside` tag check and the `x-client-accessible` export.
   - `internal/api/routes`: `MountPublic`, `MountRouterAPI`, `MountManageAPI`, `MountWebhooks`, `MountConsent`.
   - Port sessions (create, get, delete) and guests (create, claim) as the first controllers.
   - `Server.Handler()` keeps serving everything else, under the same mux, until T4.
5. **Consent listener:**
   - Add `ROUTER_CONSENT_ADDR` (`:62884`), and serve the consent routes there as well as on `ROUTER_ADDR` until T4.
   - Chart: a Service port, plus gateway routing for `/v1/agents/connectors/oauth/*` and `/.well-known/oauth-client-metadata`.
   - localdev: a `consent` port on `agents-router`, and the `ROUTER_CONSENT_ADDR` env.
6. **Org and app upsert:**
   - Add `PUT /v1/manage/organizations/{organization_id}` (`tier`, KYC) and `PUT /v1/manage/apps/{app_id}` (`organization_id`), behind today's manage key.
   - The gateway calls both on `agent.sync`.
   - **The per-request writes stay until T2** (decision 2026-12-01): the router still records an app's organization on each request (`limits.go`) and the tier from the header (`policy.go`), now into `apps` and `organizations`.
     - Otherwise an app whose first call is not a sync would have no organization or tier.
     - So would every app between the router deploy and the gateway deploy.
   - T2 removes those writes along with the headers.
7. **Auth harness (§4):**
   - `sdks/testdata/auth/cases.yaml` with every §3 row, each carrying its "today" and target expectations and its `since:` stage.
   - The Go reference runner `sdks/go/authit`.
   - Move the JS live suite (`tests/live/integration.test.ts`) onto `AUTH_IT_*`; its old variables stay as aliases.
   - A `live` pytest marker in `plugins/stream`, and its suite on the contract.
   - localdev (refactor-api §4, "Locally"):
     - `localdev agents exec -org <name> [-mode] -- <command>`, which injects `AUTH_IT_*` without printing a secret, with a CLI golden test;
     - the product setting `agents.auth_mode` (`proxy`, `api_key`, `noauth`);
     - `scenarios/agents-auth.yaml`, which runs the Go runner through `agents exec` in each mode.
8. **Staging fixtures (human):**
   - a normal test app;
   - an app with guests turned off and anonymous callers turned off;
   - a suspended app;
   - an expired key.
   - The agent writes the exact list; a person creates them and records their names (never their keys) in history.

## Gates

- **Local:**
  - `go test -race ./...` (router, gateway);
  - the migrations on a fresh DB and a copied DB;
  - `localdev verify agents-router agents-gateway agents-auth safety`;
  - the harness at `AUTH_IT_STAGE=T1` in `proxy`, `api_key` and `noauth` (`localdev set agents.auth_mode=...`): every row passes its **today** expectation.
- **Staging deploy:**
  - **a human takes the snapshot** (Q8);
  - migrate;
  - router overlap deploy;
  - the chart (consent port, gateway upsert).
- **Staging SDK run:**
  - the harness rows marked `S` at T1;
  - the Go, Python and JS live suites;
  - `agent.sync` upserts the org and app, checked through `GET /v1/manage/organizations/{id}`.

## Done when

- [ ] Migrations are applied on staging, `organization_tiers` and `app_organizations` are gone, and the snapshot is recorded.
- [ ] Every tenant-scoped store method reached from a customer request takes `appID` (store-scope-inventory.md (c) and (a′) done); the `refuse*Outside` helpers stay until shared Stream apps are scoped another way.
- [ ] `endpoint` and `routes` exist. Sessions and guests run as controllers. The `serverside` tag refuses client callers (K4 for those routes).
- [ ] The consent listener serves on `:62884` locally and on staging.
- [ ] The gateway upserts the org and app on `agent.sync` (X4), and the router no longer reads the tier and KYC headers.
- [ ] The harness exists. Every §3 row has today's and the target expectation. Go is the reference runner, and JS and Python run on the contract.
- [ ] `localdev agents exec` and `agents.auth_mode` exist, and `make check` is green in localdevelopment.
- [ ] The staging fixtures exist and are recorded by name.
- [ ] Local and staging gates pass and are logged in `history/T1-foundation-and-auth-harness.md`.
