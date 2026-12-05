# internal/api/reservedid

This package refuses the user ids Stream keeps for itself, which start with `!`, where a request names one. `Reserved` says whether an id is one, `Refuse` and `Check` refuse such an id in a field, `RefuseActingFor` refuses a backend acting for one, and `Switch` turns on the refusals that CHA-7277 added. Package `api` calls it through the delegates in `user_policies.go`.

Every command below runs from `acceleration/`.

## Rules

- **Inside the repo, this package imports only `internal/api/apierr`, `internal/api/reqctx`, `internal/api/validation/field`, `internal/auth` and `internal/transitional`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/reservedid | grep Vision-Agents`, which must print those five and nothing else.
- **Never import `huma/v2`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/reservedid | grep huma`, which must print nothing.
- **Reads and deletes are not refused.** What is already kept under a reserved id must stay readable and erasable, so only the operations that write call `RefuseActingFor`.

## Tests

`go test ./internal/api -run 'Reserved|ActingFor|TestValidationDelegatesSuite'` tests the rules through package `api`.
