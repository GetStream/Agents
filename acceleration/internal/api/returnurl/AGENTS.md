# internal/api/returnurl

This package checks a `return_url`: the page the browser goes back to when a consent ends. `Check` says why a URL cannot be one, `NativeAppScheme` says whether a scheme is a native app's own, and `LoopbackHost` says whether a host is this machine. A consent (`createAuthorization`) and a session (`createSession`) both take a `return_url`, so they both call `Check`.

An app lists the return URLs its devices may set in `allowed_return_urls` of the app policy. `CheckEntry` says why a URL cannot be an entry of that list, and `Allowed` says whether a `return_url` matches an entry. Only a session that a client device opens is checked against the list: a backend chooses its own `return_url`, and only a backend can call `createAuthorization`. A continued or forked session is checked again when a client device opened the session it comes from (`controller.CarriedReturnURL`). The app may have removed the entry since then, so the new session drops a `return_url` that no entry matches. A fork counts as opened by the caller who forks it: a backend's fork of a device's session is checked once, at the fork, and its later continues keep the `return_url`. A device's fork of a backend's session keeps the backend's `return_url` at the fork and is checked at its later continues.

Every command below runs from `acceleration/`.

## Rules

- **This package imports only the standard library.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/returnurl | grep '\.'`, which must print nothing.
- **A consent and a session take the same URLs.** Both call `Check`; never add a rule to `Check` for one of them only. The `allowed_return_urls` list is a separate rule, and only a device's session meets it.
- **An entry is compared on its escaped form.** A `return_url` with a `.` or `..` segment, `%2e`, `%2f`, `%5c` or `\` in its path matches no entry, and `CheckEntry` refuses an entry with one.
- **A `/*` entry does not cover a path with a `;` parameter, an encoded dot, slash, backslash or `;`, or bytes that are not UTF-8, at any depth of percent-encoding up to five rounds of decoding (`%252e`, `%25252f`, `%255c`, any case).** A path that still decodes after five rounds matches nothing either. An exact entry compares the path as before.

## Tests

`go test -tags integration ./internal/api -run TestAuthorizationsSuite -testify.m ReturnURL` tests each rule through `createAuthorization`. `SessionCreateSuite` and `SocketSessionSuite` test a refused `return_url` through `createSession` and the session socket. `go test ./internal/api/returnurl` tests the matching rules. `AllowedReturnURLsSuite` and `PoliciesSuite` test the list through `createSession` and `PUT /v1/policies/app`, and `AllowedReturnURLsSuite` also tests it on each way a session is continued or forked.
