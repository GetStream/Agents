# internal/api/refusal

This package turns an error returned by a session, a turn or routing into the `apierr.APIError` the caller reads. It covers refusals about money and their `Retry-After`, a session that is not incognito on a deployment that cannot keep its history, connector bindings, and mistakes the caller can correct.

Every command below runs from `acceleration/`.

## Rules

- **This package imports only `apierr` from `internal/api`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/refusal | grep internal/api`, which must print one line, the path of `apierr`.
- **`RefusedRequest` does not hide what a connector binding refused.** Such a refusal is also a `session.ErrInvalid`, so `RefusedRequest` answers with its full text, which names the app's bindings. `RefusalFor` swaps that text for fixed words when the caller is a device. Pass the error of opening a session through `RefusalFor` before `RefusedRequest`. `go test ./internal/api/refusal -run TestRefusalSuite/TestADeviceIsNotToldWhatAConnectorBindingRefused -v` covers this.

## Tests

`go test ./internal/api/refusal`. Testify suites, no mocks (`.claude/skills/go-testing/SKILL.md`).
