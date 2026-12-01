# internal/api/userteams

This package holds `Scope`, which says whether an end user's teams let them open an agent config.

Every command below runs from `acceleration/`.

## Rules

- **Inside the repo, this package imports only `internal/session` and `internal/store`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/userteams | grep Vision-Agents`, which must print those two and nothing else. `internal/session` is there for `TeamTag`.
- **The zero `Scope` refuses nothing.** Code that cannot read a user's teams returns an error instead of going on with a zero `Scope`, since that would open every team's agents. `go test ./internal/api/userteams -run TestUserTeamsSuite/TestTheZeroScopeRefusesNothing -v` covers the first sentence.
- **`NewScope` trusts the teams it is given.** Outside tests, only `internal/api/teams.go` calls it. Check it with `grep -rlE '\bNewScope\b' --include='*.go' . | grep -v _test.go | grep -v internal/api/userteams/`, which must print `./internal/api/teams.go` and nothing else.

## Tests

`go test ./internal/api/userteams`. Testify suites, no mocks (`.claude/skills/go-testing/SKILL.md`).
