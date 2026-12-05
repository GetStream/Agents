# internal/api/validation/field

This package builds the transport-free field refusals a request type's `Validate` method returns: `Invalid` refuses one field, `Blank` refuses a required text that is empty or only spaces, `List` collects non-nil refusals into `Errors`, `Prefix` scopes locations (such as `body` or `query`), and `Errors.Error` renders the caller-facing validation message with sensitive, structured and long values omitted. A payload package calls it to write its own rules without importing `huma/v2`.

Every command below runs from `acceleration/`.

## Rules

- **Inside the repo, this package imports only `internal/quote`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/validation/field | grep Vision-Agents`, which must print only `internal/quote`.
- **Never import `huma/v2`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/validation/field | grep huma`, which must print nothing.
- **A message tells only what is wrong with the value.** `Error` adds the location and (when safe) the value to the answer, as "Messages for a caller" in `.claude/skills/go/errors.md` says.

## Tests

`go test ./internal/api/validation/field` tests formatting and redaction directly; the `Validate` rules that use it are also tested through their operations in `internal/api`.
