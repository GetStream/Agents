# internal/api/reqctx

This package holds who a request is from. `internal/api` puts the customer (app), the organization, the request id, the kind of caller (`auth.Kind`), the server-side flag and the end user (`routing.Caller`) on the context. The auth middleware sets the customer, organization, flag, kind and caller, `withRequestID` sets the request id, and a scheduled delivery sets the customer, flag, kind and caller itself. A controller reads who the caller is through `Deps.Identity`, which calls `IdentityFrom`. Other code can read a single value with its `...From` function.

Every command below runs from `acceleration/`.

## Rules

- **Inside the repo, this package imports only `internal/auth` and `internal/routing`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/reqctx | grep Vision-Agents`, which must print those two and nothing else.
- **`internal/api` must not be a dependency.** Check it with `go build ./internal/api/reqctx`, which fails with `import cycle not allowed` when it is.
- **The context keys stay unexported.** Code puts a value in or reads it back only through the `With...` and `...From` functions, so a setter and its reader cannot drift apart. `go doc -short ./internal/api/reqctx | grep -vE '^func (With[A-Za-z]+|[A-Za-z]+From)\(|^type Identity |^ +func IdentityFrom\('` must print nothing.
- **Outside tests, only `server.go`, `requestid.go` and `scheduled_delivery.go` of `internal/api` call the `With...` functions.** Other code only reads. Check it with `names=$(go doc -short ./internal/api/reqctx | sed -n 's/^func \(With[A-Za-z]*\)(.*/\1/p' | paste -sd'|' -); grep -rlE "($names)\b" --include='*.go' . | grep -v _test.go | grep -v internal/api/reqctx/`, which must print those three files. The names come from `go doc`, so a new setter needs no edit here, and an aliased or dot import is found too.
- **`IdentityFrom` returns nil when the request has no customer, or the customer is empty.** A controller must not act for an app named "". `TestIdentityFromIsNilWhenCustomerIsMissingOrEmpty` covers this.

## Tests

`go test ./internal/api/reqctx`. Testify suites, no mocks (`.claude/skills/go-testing/SKILL.md`).
