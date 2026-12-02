# T1 history: Foundation and the auth harness

## Summary

In progress.

## Log

### 2026-12-01 14:45 UTC | finding | local | pre-refactor baseline of the auth-refactor local stack | tommaso
- command: `localdev apply` (workspace auth-refactor: agents-router, agents-usage, agents-gateway, ampere from the auth-refactor worktrees), then `localdev verify agents-router`, `localdev verify agents-gateway`
- before: the router on current main refused `ROUTER_AUTH_KEK` (Vision-Agents#2068: a plain KEK is read only as `ROUTER_DEV_KEK`); the gateway on current master read `core_organization.kyc_verified`, which the shared baseline Ampere lacked
- after: localdev catalog maps the bundle's KEK to `ROUTER_DEV_KEK`; Ampere runs from `~/src/wt/auth-refactor/stream` (current migrations); agents-router 7/7, agents-gateway 11/11
- verdict: pass

### 2026-12-01 16:30 UTC | start | local | T1 started | tommaso
- command: factory committed on `auth-refactor-factory` (b08c0b6b0); localdev workspace auth-refactor applied (plan: no changes)
- before: all stages todo; Q1-Q12 answered (Q9-Q11 left as the known gap)
- after: T1 in_progress; work on stage branches `auth-refactor-t1-<what>` from origin/main
- verdict: pass

### 2026-12-01 17:20 UTC | decision | local | split the T1 schema change into expand and contract PRs | tommaso
- command: n/a (plan change; T1 task text updated)
- before: one migration that drops `organization_tiers` and `app_organizations`; org and tier only from the gateway's `agent.sync` upsert
- after: staging migrates before an overlap deploy, so the old router still reads both tables when the migration lands. The expand PR adds the columns, backfills and moves the readers, keeping the old tables written; the contract PR drops them after staging runs the expand and the snapshot is taken (Q8). The per-request org and tier writes stay, now into `apps`/`organizations`, until T2 removes the headers; otherwise an app that never syncs, or any app between the router and gateway deploys, would have no org or tier
- verdict: pass

### 2026-12-01 17:20 UTC | finding | local | the router does not read KYC from the gateway today | tommaso
- command: `rg 'Organization-KYC|kyc' acceleration/` (no reader); `acceleration/internal/phone/service.go:494`
- before: Q6 assumed the router uses the gateway's `X-Stream-Organization-KYC`
- after: number purchase is gated on the tier `unverified` (Vision-Agents#2290); the KYC header is sent by the gateway (chat#21743) and read by nothing. T1 adds and writes `organizations.kyc_verified`; switching the phone gate to read it is a separate change, not part of this factory unless decided
- verdict: pass

### 2026-12-01 18:40 UTC | finding | local | moving app membership onto `apps` changes what `AppOrganizations.Get` answers for registered-only apps | tommaso
- command: `go test -tags integration ./internal/api/ -run TestTelnyxHookSuite` (branch vs `origin/main` b9c2c773b)
- before: `Get` read `app_organizations` only, so an app registered under an organization but never named by a request read as in no organization. Its callers, phone legs (`phone/legs.go:74`) and the leg sweeper (`routing/sweeper.go:226`), recorded such an app's calls with no organization
- after: `Get` reads `apps`, so those calls carry the registered organization. `OrganizationOf`, `Holds` and `Members` already counted registered apps, so this aligns `Get` with them. Tests whose intent was "a forged header does not move the app" now assert exactly that. The four raw readers still on `app_organizations` move in the contract PR
- verdict: pass (behaviour change stated in the PR)

### 2026-12-01 23:30 UTC | step | local | expand migration pushed | tommaso
- command: `go test -tags integration -p 1 -count=1 -timeout 90m ./...` on `auth-refactor-t1-schema-expand` vs `origin/main`
- before: `migration-expand-org-tier-and-app-owner` in_progress
- after: pushed as `auth-refactor-t1-schema-expand` (PR not opened). Every failure on the branch also fails on clean `main`: provider keys, Stream "Not Found" in phone/chatlog/conversation, ChatEpisodes, and suite databases from before the migration split (fixed separately on `fix-integration-tests-parallel`, which also lets `go test ./...` run packages in parallel)
- verdict: pass

### 2026-12-02 03:30 UTC | finding | local | `refuseChannelOutside` and `refuseUserOutside` stay; the store scope gap is three reads, not many | tommaso
- command: inventory of `acceleration/internal/store` methods called from `internal/api` (store-scope-inventory.md); `acceleration/internal/api/calls.go:422-463`
- before: the plan deleted both helpers as part of the app-scoped store, as if they scoped store reads after the fetch
- after: neither reads the store for the row it guards. `refuseChannelOutside` asks Stream Chat whether an agent channel is stamped for another customer; `refuseUserOutside` refuses a token for a user id in a Stream app the customer shares with others unless the router minted that guest for it. Both protect deployments where several customers share one Stream app (self-hosted, the router's shared app), and an app-scoped store does not replace them: deleting them would let one customer mint a token for another customer's user, or read another customer's agent channel, in a shared app. They stay until shared Stream apps are scoped another way (for example app-prefixed channel and user ids). The real after-fetch store reads are three: `ChannelThreads.Get` (`threadhooks.go:577`, `scheduled_thread_delivery.go:51`) and `ConnectorConnections.SelectByIdentity` (`connector_events.go:419`), now scoped on `auth-refactor-t1-store-app-scope`
- verdict: pass (plan changed; T1 task text updated)

### 2026-12-02 06:30 UTC | step | local | T1 pieces built on their own branches | tommaso
- command: per-branch `go test` (unit) and the touched packages' integration suites on a separate tmpfs Postgres; `make check` in localdevelopment with the example config
- before: only the expand migration existed
- after: pushed, no PRs opened:
  - Agents `auth-refactor-t1-schema-expand`: + manage upsert `PUT/GET /v1/manage/organizations/{id}`, `PUT /v1/manage/apps/{id}` (manage key; not audited)
  - Agents `auth-refactor-t1-consent-listener`: `ROUTER_CONSENT_ADDR`, unset by default (the chart and localdev set `:62884`)
  - Agents `auth-refactor-t1-auth-harness`: `sdks/testdata/auth/cases.yaml` (44 rows) + `sdks/go/authit`
  - Agents `auth-refactor-t1-store-app-scope`: 3 customer-reachable reads scoped in SQL; inventory in `store-scope-inventory.md`
  - chat `auth-refactor-t1-gateway-upsert`: upsert after a 2xx `POST /v1/agents/sync`; consent upstream + chart `router.consent` (off by default)
  - localdevelopment `feat/agents-auth-exec`: `localdev agents exec`, `agents.auth_mode`, consent port, `agents-auth` and `agents-consent` scenarios
  - Agents `auth-refactor-t1-es256-keys` is local until its store integration rerun passes
- verdict: pass (local units and touched suites); live harness rows needing the app secret not yet run

### 2026-12-02 06:30 UTC | finding | local | harness: today's auth differs from refactor-api §1 in four places | tommaso
- command: reading `acceleration/internal/auth/auth.go`, chat `projects/stream-accelerate/proxy.go`, `internal/api/money.go`
- before: §1 as written
- after: (1) `api_key` mode takes only `Authorization: Bearer <token>` (`auth.go:633-647`); if the Go SDK sends a bare token it fails against an `api_key` router, to check in the T2 cutover. (2) A server caller needs `server: true` in the token (`auth.go:560`), not just no `user_id`. (3) Through the gateway a backend is `stream-auth-type: jwt` with an app-signed token naming no user. (4) A suspended org is 403 at the router; behind the gateway a suspended app is 403 and an expired key 401
- verdict: pass (cases.yaml encodes the actual behaviour)

### 2026-12-02 06:30 UTC | finding | local | migration ordering between the expand and ES256 branches | tommaso
- command: reading the store's goose setup
- before: two unmerged global migrations, 20270301009900 (expand) and 20270301009910 (ES256)
- after: the store refuses a lower version that has not run once a higher one has, so expand must merge (and migrate) first; if ES256 merges first, renumber one at merge
- verdict: pass
