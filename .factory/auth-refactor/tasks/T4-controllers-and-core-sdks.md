# T4: Every route on controllers; core SDK regeneration

- **Repos:** chat `projects/stream-accelerate/hooks.go` (Q7); Vision-Agents (`acceleration/`, `sdks/go`, `plugins/stream`, `sdks/js`, `tui/`, `examples/`, `.claude/skills/sdk/SKILL.md`). The chat chart changes only if consent routing changes.
- **Depends on:** T3.
- **Needs:** Q7 (answered 2026-12-01).
- **Spec:** [refactor-api.md §2.1–2.2](../refactor-api.md#2-target-end-state), §3 (full), and §5 T4.

## Current state (2026-12-01; re-check at start, since T1–T3 change it)

- **Already on `endpoint` and `routes`:** sessions and guests (T1) and the Management API (T3).
- **Still on `Server.Handler()`:** every other Router API domain, the webhooks (via `isHook`) and the consent routes.
- **`customer` naming:** still common across `internal/api` and the store.

## Plan

1. **Port each remaining Router API domain to controllers and `payload` packages,** one PR per domain group:
   - sessions, branches, conversations, recordings;
   - configs, routerconfigs, sync, simulations, runs, scheduled tasks, audit;
   - connectors, connections, authorizations, oauth clients, channels;
   - calls, phone, user phones, campaigns, campaign contacts, dlc;
   - search, images, ocr, detection, classify, responses, voices, custom models, provider keys, knowledge, memories;
   - account, teams, settings, policies, user policies, prices.
2. **Each port follows the same rules:**
   - access on `Spec`;
   - `serverside` tags;
   - pointers for optional fields;
   - Resolvers instead of hand-written checks;
   - no `UnmarshalJSON` validation;
   - `appID` from `Identity`.
3. **Webhooks:** `routes.MountWebhooks` on chi, with a body limit, outside OpenAPI. Per Q7:
   - hosted: the gateway keeps verifying Stream Chat/Video signatures (`hooks.go`) and forwards a signed `kind: server` proxy JWT naming the app, replacing `X-Stream-Hook-App`;
   - self-hosted: the router verifies with the app's Stream secret;
   - vendor webhooks (Twilio, Telnyx, channels, MCP) verify in the router in both modes.
   - This adds chat to T4's repos (`hooks.go`).
4. **Consent:** served only on `ROUTER_CONSENT_ADDR`; the copy on `ROUTER_ADDR` is deleted.
5. **Delete:** `Server.Handler()`, `withCustomer`, `withServerSide`, `isHook` and the dead helpers. Rename "customer" to "app" everywhere, including the spec.
6. **Regenerate:**
   - `acceleration/api/openapi.yaml`, and check that `x-client-accessible` matches `Spec.Access` for every operation;
   - the Go, Python (`plugins/stream`) and JS SDKs;
   - update `tui/` and the representative `examples/`.
7. **Spec-driven K4 sweep in the harness:** every operation without `x-client-accessible` returns 403 to an authenticated token, and every `serverside` field is refused from a client.

## Gates

- **Local:**
  - router `go test -race ./...`;
  - the OpenAPI diff check;
  - the K4 sweep;
  - webhook signature tests (X6);
  - the consent listener (X7);
  - Go, Python and JS unit tests plus the full harness in `proxy`, `api_key` and `noauth`;
  - `localdev verify agents-router agents-gateway agents-auth agents-manage safety`.
- **Staging deploy:** a router overlap deploy, plus the chart if consent routing changed.
- **Staging SDK run:** the full §3 matrix with Go, Python and JS.

## Done when

- [ ] Every Router API, Management, webhook and consent route is mounted from `internal/api/routes`, and `Server.Handler()` is gone.
- [ ] `openapi.yaml` is regenerated, and `x-client-accessible` is correct for every operation (the K4 sweep is green).
- [ ] Webhooks verify their own proof (X6), and consent is served only on `:62884` (X7).
- [ ] No "customer" naming remains in router code, the spec or the regenerated SDKs.
- [ ] Go, Python and JS are regenerated and pass the full matrix locally and on staging.
- [ ] Gates are logged in `history/T4-controllers-and-core-sdks.md`.
