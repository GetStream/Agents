# internal/api/reqctx

Who a request is from, as the auth middleware put it on the context: the customer (app), the organization, the request id, the sort of caller (`auth.Kind`), whether it is the customer's own backend, and the end user's `routing.Caller`. A controller reads it with `IdentityFrom`, or with one `...From` function when it needs one value.

## Rules

- **Inside the repo this package imports only `internal/auth` and `internal/routing`.** `go list -f '{{join .Imports "\n"}}' ./internal/api/reqctx | grep Vision-Agents` prints those two and nothing else. That keeps `reqctx` free to import from any package that `internal/api` imports.
- **`internal/api` is not among its dependencies.** `go list -deps ./internal/api/reqctx | grep -x '.*/internal/api'` prints nothing.
- **The context keys stay unexported.** The `With...` and `...From` functions are the only way to put a value in or read it back, so a setter and its reader cannot drift apart. `grep -nE '^type [A-Z][A-Za-z]*Key ' reqctx.go` prints nothing, and `go doc -short .` lists only functions and `Identity`.
- **`IdentityFrom` returns nil when the request has no customer or an empty one.** A controller must not act for the app named "". `TestIdentityFromIsNilWhenCustomerIsMissingOrEmpty` locks it.

## Tests

From `acceleration/`: `go test ./internal/api/reqctx`. Testify suites, no mocks (`.claude/skills/go-testing/SKILL.md`).
