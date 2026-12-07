# internal/api/serverside

This package refuses the request fields only a backend may send (`serverside:"true"`) when an end user's device sends them. `Refuse` names every such field a request holds, `FieldsOf` lists the marked fields of a request type, and `Marked` says whether one field carries the tag. Package `api` runs `Refuse` before every handler (`validateServerSideFields`), and the session socket runs it on its first frame (`refuseSessionRequest`). Nothing else calls it: a payload never does.

Every command below runs from `acceleration/`.

## Rules

- **Inside the repo, this package imports only `internal/api/apierr` and `internal/api/reqctx`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/serverside | grep Vision-Agents`, which must print those two and nothing else.
- **Never import `huma/v2`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/serverside | grep huma`, which must print nothing.
- **A marked field is a pointer, slice, map or interface.** Only then does nil say "not sent". `TestRequestsFollowTheValidationRules` and `TestRequestStructsFollowTheValidationRules` in `internal/api` fail on any other.

## Tests

`go test ./internal/api/serverside` and `go test ./internal/api -run 'TestAFieldOnlyABackendMaySendIsRefusedFromADevice|TestADeviceNaming|FollowTheValidationRules'` test it directly and through package `api`.
