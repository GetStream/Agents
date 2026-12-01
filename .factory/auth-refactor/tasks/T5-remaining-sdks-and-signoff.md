# T5: Remaining SDK regeneration, cleanup and sign-off

- **Repos:**
  - Vision-Agents: `sdks/{swift,kotlin,dart,dotnet,ruby,rust,php}`, docs, `.factory/features/auth.md`;
  - chat, stream, volt-dashboard and localdevelopment: cleanup only.
- **Depends on:** T4.
- **Needs:** nothing open.
- **Spec:** [refactor-api.md §2.5](../refactor-api.md#25-schema-and-removals), §3 (full), and §5 T5.

## Current state (2026-12-01; re-check at start)

- **Seven SDKs:** after T2 they speak the new wire, but their generated layers predate T4's spec.
- **Live and posture suites:** they read `AUTH_IT_*`, and their old variables are still aliases.
- **Docs:** `.factory/features/auth.md` and `acceleration/README.md` still describe the old modes.

## Plan

1. **Regenerate**, following `acceleration/README.md` ("Regenerate the HTTP layer") and the per-language SDK skills:
   - Swift, Kotlin and Dart (client-accessible filter);
   - .NET, Ruby, Rust and PHP (Docker generators).
2. **Fix the hand-written wrappers** for the renamed models ("app", the new fields).
3. **Delete the old environment aliases** from every live suite: `INTEGRATION_ROUTER_*`, `STREAM_ACCELERATION_*`, `VISION_AGENTS_LIVE_*`, `VISION_AGENTS_URL`.
4. **Grep for every §2.5 name** across Vision-Agents, chat (`projects/stream-accelerate`, `infra/charts/accelerate`), stream, volt-dashboard and localdevelopment, and remove whatever is left:
   - `Stream-Auth-Type`, `X-Stream-User-Id`, `X-Stream-User-Email`, `X-Stream-Server-Token`;
   - `X-Stream-Organization-Tier`, `X-Stream-Organization-KYC`;
   - `X-Manage-Key`, `X-Ops-Key`, `X-Activity-Key`;
   - `proxy_declares_kind`, `ROUTER_AUTH_OPS_KEY`, `ROUTER_AUTH_ACTIVITY_KEY`, `ROUTER_AUTH_MANAGE_KEY` (singular);
   - `app_organizations`, `organization_tiers`, `/v1/ops/`, `customer_id`.
5. **Rewrite the docs:**
   - `.factory/features/auth.md` and the auth and config sections of `acceleration/README.md`;
   - `.claude/skills/sdk/SKILL.md`;
   - the localdev agents skills and `docs/spec` mentions.

## Gates

- **Local:**
  - all 10 SDKs' unit, codegen-check and live suites against the local stack;
  - the full harness in all three modes;
  - the §2.5 grep comes back empty;
  - `localdev destroy && localdev apply && localdev verify agents-router agents-gateway agents-auth agents-manage safety`, twice.
- **Staging deploy:** the final router and gateway deploy, if anything server-side changed since T4.
- **Staging SDK run:** the full §3 matrix with **all 10 SDKs**, one history entry per SDK with its result.

## Done when

- [ ] All 10 SDKs are regenerated from the final spec and pass their suites locally and on staging.
- [ ] The §2.5 grep is empty in all five repos.
- [ ] The docs and skills describe the final architecture.
- [ ] The full auth matrix passes on staging with all 10 SDKs.
- [ ] README's "Done when" holds. Factory status is set to `done`, and the history summary is written.
