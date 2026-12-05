# internal/api/actingfor

This package refuses a backend that acts for a user id Stream keeps for itself, named in `X-Stream-User-Id` or `?user_id=`. `Refuse` refuses such a request, `Applies` says whether the refusal is on for the caller, and `Switch` turns on the refusals that CHA-7277 added. It is a package of its own until the acting-for user id moves into the token; then the auth middleware checks it once and this package goes.

Every command below runs from `acceleration/`.

## Rules

- **Inside the repo, this package imports only `internal/api/apierr`, `internal/api/reqctx`, `internal/api/validation`, `internal/auth` and `internal/transitional`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/actingfor | grep Vision-Agents`, which must print those five and nothing else.
- **Never import `huma/v2`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/actingfor | grep huma`, which must print nothing.
- **Reads and deletes are not refused.** What is already kept under a reserved id must stay readable and erasable, so only the operations that write call `Refuse`.
- **`Switch`'s `Name` and `Env` never change.** Deployments turn the refusals on by them.

## Tests

`go test ./internal/api -run 'Reserved|ActingFor'` tests the rules through package `api`, and `go test -tags integration ./internal/api -run TestReservedActingForSuite` through each operation that writes.
