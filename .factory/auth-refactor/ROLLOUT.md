# Rollout and verification (`auth-refactor`)

Every stage runs the same three gates in order: **local E2E → staging deploy → staging SDK
integration run**. A stage is not `done` until all three pass on its final heads, with
evidence in `history/`.

- Staging only. Production is out of scope.
- The staging hostname, `rocky` commands, floors and secrets procedure are in
  `.claude/skills/deploy/SKILL.md` (this repo) and in `infra/docs/accelerate_launch.md` and
  `infra/docs/accelerate_overlap_deploy.md` (chat).
- Do not copy internal project IDs, secret paths or values into this folder: Vision-Agents is public.

## Stage matrix

| Stage | Local E2E | Staging deploy | Staging SDK run | Rollback |
| --- | --- | --- | --- | --- |
| T1 | Router `go test -race ./...`; migrations on a fresh and a copied DB; gateway tests; `localdev verify agents-router agents-gateway`; harness at `AUTH_IT_STAGE=T1` (today's expectations) | migrate (snapshot first, Q8), router overlap deploy, chart for the consent port and the upsert call | harness T1 rows + Go, Python and JS live suites against the staging gateway | previous router + chart. The table drops are one way: restore from the snapshot |
| T2 | Router and gateway tests; harness at `T2` in **proxy, api_key and noauth** modes; all 10 SDKs' unit tests + harness rows; `localdev verify agents-router agents-gateway safety` | **staging secrets first** (`ROUTER_AUTH_SIGNING_KEYS`; a human sets them), then gateway and router together | harness §3 A–D against staging with **all 10 SDKs** | router and gateway together to the T1 versions; SDK changes revert on the branch |
| T3 | Router, gateway, Ampere (`ampere/tests/agents/`) and Volt (unit + `agents-limits.live`) tests; harness X1–X5; `localdev verify agents-router agents-gateway dashboard-local` | staging `ROUTER_AUTH_MANAGE_KEYS` (human), then router + gateway; Ampere and Volt staging deploys per their repos' runbooks, in the same window | harness E rows + Go/Python/JS regression; dashboard internal agents pages on staging | all four back to their T2 versions, together |
| T4 | Router tests + OpenAPI diff check; spec-driven K4 sweep; webhook signature tests; Go/Python/JS regenerated, unit tests + full harness locally | router overlap deploy (+ chart if consent routing changed) | full §3 matrix with Go, Python and JS | previous router; SDK regeneration reverts on the branch |
| T5 | All 10 SDKs' unit, codegen-check and live suites on the harness contract; the §2.5 grep comes back empty | final router + gateway deploy if anything server-side changed | full §3 matrix with all 10 SDKs; recorded per SDK in history | per-SDK revert; server rollback to the T4 versions |

## Local E2E

The local stack is the localdev workspace `auth-refactor` (see README "Delivery"). Before each stage:

```bash
cd ~/src/localdevelopment
bin/localdev plan              # read it; a [DATA LOSS] line needs the user
bin/localdev apply
bin/localdev status            # gateway, router, Ampere URLs and ports
bin/localdev verify agents-router
bin/localdev verify agents-gateway
bin/localdev verify safety
```

Repo tests (run them from the worktrees):

```bash
# Router (its own compose Postgres/Redis, as acceleration/README.md describes)
cd ~/src/wt/auth-refactor/vision-agents/acceleration && go test -race ./...

# Gateway
cd ~/src/wt/auth-refactor/chat/projects/stream-accelerate && go test -race ./...

# Harness, Go reference runner, against the local stack (T1+).
# `agents exec` (added in T1) sets every AUTH_IT_* from localdev and prints no secret.
cd ~/src/wt/auth-refactor/vision-agents/sdks/go
AUTH_IT_STAGE=T<n> ~/src/localdevelopment/bin/localdev agents exec -org auth-it -- go test ./authit -run Matrix -v

# The same in the direct modes
cd ~/src/localdevelopment
bin/localdev set agents.auth_mode=api_key && bin/localdev apply   # then noauth; then back to proxy
```

Never print or paste a secret into history. Record only the command and its verdict.

## Staging deploy

- Follow `.claude/skills/deploy/SKILL.md` and the chat runbooks above.
- **Order per stage:**
  1. secrets (a human runs secret writes);
  2. migrations;
  3. router overlap deploy;
  4. gateway/chart;
  5. Ampere and Volt (T3).
- Review every dry run or diff with the user before the mutating command.
- After the deploy: `/health` gives 200 on the gateway and router, the access logs show `X-Stream-Client` (T2+), and the logs have no new 5xx.

## Staging SDK integration run

```bash
# Go reference runner: every row marked S in refactor-api.md §3 up to this stage
cd ~/src/wt/auth-refactor/vision-agents/sdks/go
AUTH_IT_URL=<staging gateway> AUTH_IT_MODE=proxy AUTH_IT_STAGE=T<n> ... go test ./authit -run Matrix -v
```

Per-SDK live suites on the harness contract, with the same `AUTH_IT_*`:

| SDK | Command | Rows | From |
| --- | --- | --- | --- |
| JS (Node + browser WS) | `cd sdks/js && npm run test:integration` (exists) | client + server | T1 |
| Python | `cd plugins/stream && uv run pytest -m live` (marker added in T1) | server | T1 |
| Go | `cd sdks/go && go test ./authit ./... -run 'Matrix\|Live'` (`authit` added in T1; `e2e_test.go` today) | server | T1 |
| Swift / Kotlin / Dart | posture suites (`PostureTests`, `PostureTest`, `posture_test.dart`; exist, `api_key` only today; `AUTH_IT_MODE=proxy` added in T2) | client | T2 |
| .NET | `LiveTests.cs` (exists) | server | T2 |
| Ruby / Rust / PHP | live suites (created in T2) | server | T2 |

On staging, the rows of the README's known gap (guests through the gateway) run as `gap`
cases. They must fail closed (501, no token, no 5xx) and are recorded under "Known gaps" in
history, never as passes.

T1 moves the JS, Python and Go suites onto `AUTH_IT_*`. T2 moves the other seven. Their old
variables stay as aliases until T5.

## Rollback floors

- Honour the floors in `.claude/skills/deploy/SKILL.md`.
- T1's drops of `organization_tiers` and `app_organizations` and T2's drop of the sealed `api_keys` columns are one way. Snapshot before each (Q8), and roll back only by restoring the snapshot.
- Roll back the router and gateway together from T2 on, because the wire contract binds them.
