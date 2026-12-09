# internal/api/returnurl

This package checks a `return_url`: the page the browser goes back to when a consent ends. `Check` says why a URL cannot be one, `NativeAppScheme` says whether a scheme is a native app's own, and `LoopbackHost` says whether a host is this machine. A consent (`createAuthorization`) and a session (`createSession`) both take a `return_url`, so they both call `Check`.

Every command below runs from `acceleration/`.

## Rules

- **This package imports only the standard library.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/returnurl | grep '\.'`, which must print nothing.
- **A consent and a session take the same URLs.** Both call `Check`; never add a rule for one of them only.

## Tests

`go test -tags integration ./internal/api -run TestAuthorizationsSuite -testify.m ReturnURL` tests each rule through `createAuthorization`. `SessionCreateSuite` and `SocketSessionSuite` test a refused `return_url` through `createSession` and the session socket.
