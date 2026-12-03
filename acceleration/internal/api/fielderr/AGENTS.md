# internal/api/fielderr

This package builds the refusals a request type's `Resolve` returns: `Invalid` refuses one field, `Blank` refuses a required text that is empty or only spaces, and `List` turns the refusals into the `[]error` a `Resolve` returns. A payload package calls it to write its own rules. Package `api` calls it through the delegates `invalid`, `blankProblem` and `problems` in `validate.go`.

Every command below runs from `acceleration/`.

## Rules

- **Inside the repo, this package imports nothing.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/fielderr | grep Vision-Agents`, which must print nothing.
- **A message tells only what is wrong with the value.** Huma adds the location and the value to the answer, as "Messages for a caller" in `.claude/skills/go/errors.md` says.

## Tests

The `Resolve` rules that use it are tested through their operations in `internal/api`. `go test ./internal/api -run TestValidationDelegatesSuite` checks that the delegates call this package.
