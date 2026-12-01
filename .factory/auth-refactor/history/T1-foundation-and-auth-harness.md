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
