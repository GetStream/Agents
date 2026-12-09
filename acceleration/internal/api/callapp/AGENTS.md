# internal/api/callapp

This package says which Stream app a call is in (`App`, `PinApp`), and refuses a call that a session acting in an app may not name (`RefuseOutside`).

Every command below runs from `acceleration/`.

## Rules

- **This package imports only `apierr` from `internal/api`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/callapp | grep internal/api`, which must print one line, the path of `apierr`. A call's type and id are plain strings, so phone code can pass its own.
- **`PinApp` does not see running sessions.** A call that a session is running can be in another app than the one `PinApp` answers. Call `App` for the app a live call is in. `TestTheAppOfACallASessionIsRunningIsTheSessions` in the `TestCallAppSuite` of `internal/api` covers this; it needs `-tags integration`, Postgres and Redis.

## Tests

`go test ./internal/api/callapp`. Testify suites, no mocks (`.claude/skills/go-testing/SKILL.md`).
