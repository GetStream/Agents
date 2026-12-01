# internal/api/refusal

This package turns an error that a session, a turn or routing refused a request with into the `apierr.APIError` the caller reads. It covers refusals about money and their `Retry-After`, a deployment that cannot keep a session, connector bindings, and mistakes the caller can correct.

Every command below runs from `acceleration/`.

## Rules

- **This package imports nothing under `internal/api` but `apierr`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/refusal | grep internal/api`, which must print that package and nothing else.
- **`RefusedRequest` does not hide what a connector binding refused.** Such a refusal is also a `session.ErrInvalid`, so `RefusedRequest` answers with its text, which names the app's bindings. `RefusalFor` replaces it for a device. Pass the error of opening a session through `RefusalFor` before `RefusedRequest`. `go test ./internal/api/refusal -run TestRefusalSuite/TestADeviceIsNotToldWhatAConnectorBindingRefused -v` covers this.

## Tests

`go test ./internal/api/refusal`. Testify suites, no mocks (`.claude/skills/go-testing/SKILL.md`).
