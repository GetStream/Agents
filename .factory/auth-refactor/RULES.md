# Ground rules for running a stage (`auth-refactor`)

Each repo's own rules apply on top of these:

- **Vision-Agents:**
  - `AGENTS.md`;
  - `.claude/skills/go/api.md`, `.claude/skills/go-testing/`, `.claude/skills/sdk/SKILL.md`, `.claude/skills/deploy/SKILL.md`, `.claude/skills/security/SKILL.md`.
- **chat:** `AGENTS.md`, `.claude/rules/`, the `push-code` skill, and `infra/docs/accelerate_*.md`.
- **stream (Ampere) and volt-dashboard:** their `AGENTS.md` / `CLAUDE.md` and PR templates.
- **localdevelopment:** `AGENTS.md`. Catalog and scenario changes are done when `make check` is green and `localdev destroy && localdev apply && localdev verify <scenario>` passes twice.

When two rules conflict, the stricter one wins.

## Public repo safety (Vision-Agents)

Vision-Agents is **public**. This folder, code, tests and PR text must not hold:

- internal GCP project or cluster names;
- Secret Manager paths;
- private IPs;
- bundle contents or secret values.

The staging hostname and the `rocky` commands already published in `.claude/skills/deploy/SKILL.md` may be referenced; link to that skill instead of copying more. Private runbooks are cited by their path in chat.

## Before starting a stage

1. Read `README.md`, `refactor-api.md`, `QUESTIONS.md`, this file, `ROLLOUT.md` and `tasks/<T#>-<slug>.md` end to end.
2. Every question the task lists under "Needs" is answered in `QUESTIONS.md`. If one is not, stop and ask.
3. Every `depends_on` stage in `state/` is `done`, including its staging gates.
4. Refresh the local stack:
   - `localdev repos pull` for the default-branch checkouts;
   - rebase or recreate the stage branch from the repo's default branch;
   - `localdev plan`, then `apply`, then `verify agents-router agents-gateway`.
5. Re-verify the task's "Current state" references (file:line) and fix any drift in the task file in the same PR.
6. Set `status: in_progress` and `owner:` in `state/`, append a `start` entry to `history/`, and commit both as the stage's first bookkeeping change.

## Branches and PRs

- One branch per repo per stage: `auth-refactor-t<n>-<what>`, from the repo's default branch (`main` for Vision-Agents and localdevelopment, `master` for chat and stream, Volt's default).
- No stacked PRs:
  - A stage's PRs merge before the next stage starts.
  - When a wire change spans repos (T2, T3), its PRs are reviewed together and merged in the order ROLLOUT gives, inside one deploy window.
- **Titles:**
  - Vision-Agents and localdevelopment use conventional commits (`feat(auth): ...`) or `AI-<n>: ...`.
  - chat uses `[AI-<n>] T<n>: ...` with a `## Ticket` section.
  - stream and volt follow their own templates.
  - No AI attribution anywhere.
- When `acceleration/api/openapi.yaml` changes, regenerate every SDK the stage owns in the same PR.
- **Never hand-edit generated code:**
  - `sdks/*/` generated layers, `src/gen/agents`, `openapi.yaml`, localdev `schemas/` and goldens.
  - Change the source and rerun the generator.
- Each stage PR changes only its own `state/` and `history/` files.
- **No compatibility shims.** Old headers, modes, tables and handlers are deleted in the stage that replaces them.

## Secrets and staging

- **Agents never write secrets.**
  - Staging `ROUTER_AUTH_SIGNING_KEYS` (T2) and `ROUTER_AUTH_MANAGE_KEYS` (T3) are set by a person; the task says exactly which keys and in which store.
  - Local values come from localdev (`generated_secrets` in the catalog), never from a rocky write.
- Read-only `rocky` (listing bundles, reading a test app's key into the environment of a test run) is fine. Never print a value.
- Every mutating staging command (migrate, deploy, chart apply) is preceded by its dry run or diff, shown to the user, and confirmed.
- Never touch production.

## Mandatory gates per stage

In order (commands in ROLLOUT.md):

1. **Local E2E:**
   - repo test suites;
   - the localdev scenarios for agents;
   - the auth harness at `AUTH_IT_STAGE=T<n>` in every mode the stage covers.
2. **Staging deploy:** secrets (human), then migrate, then router, then gateway, Ampere and Volt as the stage needs; health and log checks.
3. **Staging SDK integration run:** the harness rows marked `S` up to this stage, plus the live suite of every SDK the stage touched (all 10 in T2 and T5).

## History

Each stage has one file, `history/<T#>-<slug>.md`, with two sections:

- `## Summary`: `Not started` or `In progress` until close. At close it holds at most 15 lines:
  - outcome and PRs;
  - versions deployed to staging;
  - harness results per SDK;
  - deviations;
  - `Full log: <sha>`.
- `## Log`: append-only, newest entry at the bottom.

| Kind | When |
| --- | --- |
| `start` | the stage moves to `in_progress` |
| `step` | a code change, a local E2E verdict, a staging deploy, or a staging SDK verdict |
| `finding` | a codebase or staging fact that changes the plan |
| `decision` | a choice between options, and why (link the QUESTIONS number) |
| `blocked` / `rollback` | anything that halted or reverted a step, and its cause |
| `done` | all gates passed and the stage is closed |

```markdown
### YYYY-MM-DD HH:MM UTC | <kind> | <env: local|staging> | <what> | <owner>
- command: <exact command, secrets elided>
- before: <key output>
- after: <key output>
- verdict: pass | blocked (<why>) | rolled back (<why>)
```

## Definition of done

A stage is `done` only when:

- every item under "Done when" in its task file is checked, with evidence in history;
- local E2E and the harness pass on the final heads;
- the staging deploy completed, with health and log checks passing;
- the staging SDK run passed, with results per SDK recorded;
- every step in `state/` is `done`, every PR is `merged`, and history has its `## Summary`.
