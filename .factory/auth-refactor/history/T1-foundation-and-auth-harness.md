# T1 history: Foundation and the auth harness

## Summary

Not started.

## Log

### 2026-12-01 14:45 UTC | finding | local | pre-refactor baseline of the auth-refactor local stack | tommaso
- command: `localdev apply` (workspace auth-refactor: agents-router, agents-usage, agents-gateway, ampere from the auth-refactor worktrees), then `localdev verify agents-router`, `localdev verify agents-gateway`
- before: the router on current main refused `ROUTER_AUTH_KEK` (Vision-Agents#2068: a plain KEK is read only as `ROUTER_DEV_KEK`); the gateway on current master read `core_organization.kyc_verified`, which the shared baseline Ampere lacked
- after: localdev catalog maps the bundle's KEK to `ROUTER_DEV_KEK`; Ampere runs from `~/src/wt/auth-refactor/stream` (current migrations); agents-router 7/7, agents-gateway 11/11
- verdict: pass
