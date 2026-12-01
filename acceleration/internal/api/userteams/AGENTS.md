# internal/api/userteams

This package holds `Resolver`, which reads an end user's teams from Stream and holds them for a short time, and `Scope`, which says whether those teams let them open an agent config.

Every command below runs from `acceleration/`.

## Rules

- **Inside the repo, this package imports only `internal/conversation`, `internal/routing`, `internal/session`, `internal/store` and `internal/streamapp`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/userteams | grep Vision-Agents`, which must print those five and nothing else.
- **The zero `Scope` refuses nothing.** Code that cannot read a user's teams must return an error. If it went on with a zero `Scope`, every team's agents would open. A resolver that is nil or has no store returns `ErrUnreadable` for an end user. `go test ./internal/api/userteams -run 'TestUserTeamsSuite/(TestTheZeroScopeRefusesNothing|TestNilResolverFailsClosedForEndUsers)' -v` checks this.
- **`WithClock` is for tests.** A clock that stands still would hold a user's teams for as long as the router runs. Check it with `grep -rn 'WithClock(' --include='*.go' . | grep -v _test.go`, which must print only its definition in `internal/api/userteams/resolver.go`.

## Tests

`go test ./internal/api/userteams`. Testify suites, no mocks (`.claude/skills/go-testing/SKILL.md`).
