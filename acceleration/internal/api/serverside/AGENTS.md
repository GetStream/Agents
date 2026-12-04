# internal/api/serverside

This package refuses the request fields only a backend may send (`serverside:"true"`) when an end user's device sends them. `Refuse` names every such field a request holds, `FieldsOf` lists the marked fields of a request type, and `Marked` says whether one field carries the tag. Package `api` runs `Refuse` before every handler. A payload whose `Resolve` also refuses for who the caller is runs it first, as `sessions/payload` does in `CreateSessionRequest.Check`.

Every command below runs from `acceleration/`.

## Rules

- **Inside the repo, this package imports only `internal/api/apierr` and `internal/api/reqctx`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/serverside | grep Vision-Agents`, which must print those two and nothing else.
- **A marked field is a pointer, slice, map or interface.** Only then does nil say "not sent". `TestRequestsFollowTheValidationRules` and `TestRequestStructsFollowTheValidationRules` in `internal/api` fail on any other.

## Tests

`go test ./internal/api -run 'TestAFieldOnlyABackendMaySendIsRefusedFromADevice|TestADeviceNaming|FollowTheValidationRules'` tests it through package `api`.
