# internal/api/validation

This package holds the rules for values that more than one request type checks, with no dependency on the HTTP transport. `ReservedUserID` says whether a user id is one Stream keeps for itself (it starts with `!`, after trimming), and `UserID` refuses such an id in a field as a `field.Error`. Package `api` turns that refusal into an `APIError` in `refuseReservedUserID` (`user_policies.go`), and `actingfor` uses it for the user a backend acts for. `field/` builds the refusals themselves.

Every command below runs from `acceleration/`.

## Rules

- **Inside the repo, this package imports only `internal/api/validation/field`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/validation | grep Vision-Agents`, which must print only that package.
- **Never import `huma/v2`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/validation | grep huma`, which must print nothing.
- **The `!` prefix stays unexported.** A caller asks `ReservedUserID` rather than checking the prefix itself, so the trim and the prefix have one home.

## Tests

`go test ./internal/api/validation` tests the rules directly. `go test ./internal/api -run 'Reserved'` tests them through the requests that use them.
