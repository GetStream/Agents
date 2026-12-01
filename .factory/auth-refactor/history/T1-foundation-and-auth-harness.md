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
