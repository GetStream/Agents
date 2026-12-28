# internal/api/valuerule

This package holds the router's own value rules, the ones Huma has no tag for. A field of a request body names them in a `validate` tag, such as `validate:"notblank"`. `ApplyToOperation` runs as Huma adds each operation to the OpenAPI document (`newAPI` in `internal/api/openapi.go`) and writes each rule into the field's schema. Huma then checks the rule with its own tags, and it shows in `openapi.yaml`. The session socket calls `Apply` on its own copy of the session schema.

Every command below runs from `acceleration/`.

## Rules

- **A rule is one entry in the `rules` table.** It changes only the field's schema, so Huma checks it and the spec says it. A rule that needs code at request time is a `Validate` method, not a rule here.
- **A rule fits a `string` or `*string` field of a request body, and the field has no `pattern` tag.** `Apply` panics on an unknown rule, another type, a field with a `pattern` tag (the rule would replace it) or a property a `TransformSchema` removed, so the router does not start. Huma never gives a hidden operation to `ApplyToOperation`, so the guard test refuses `Hidden: true`. `TestRequestStructsFollowTheValidationRules` in `internal/api` fails on the same tags, and on one on a path or query parameter, which this package never reads.
- **Inside the repo, this package imports nothing.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/valuerule | grep Vision-Agents`, which must print nothing.

## Tests

`go test ./internal/api/valuerule` serves a probe operation and checks the answers and the schema. `go test ./internal/api -run FollowTheValidationRules` checks every tag in the router's source.
