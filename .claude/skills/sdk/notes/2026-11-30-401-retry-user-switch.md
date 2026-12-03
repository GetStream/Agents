A request refused with a 401 is sent again only while the user set is still the one it was sent
for. Dart reads the user id before the first attempt and its `expireBackendToken` takes it as
`sentFor`; another user set since, or none, makes the 401 final. The same user set again with a
new token provider is still them, so that retry goes ahead.

Why: the body was written for the user who sent it. A `createSession` refused for Ada's expired
token, retried after `setUser(Bob)`, opens a session owned by Bob with Ada's title, description,
custom data, project and tools, stores Ada's time zone as Bob's, and hands Bob's session to the
screen that asked for Ada's. One carrying `memory.user_id` is refused with a 403 instead, which
reads as a permission problem rather than the sign-out it was.

Swift does the same: `CredentialMiddleware.intercept` and the socket's reopen in
`AgentSession.swift` read the user id before the token, and `Backend.expireToken(_:sentFor:)`
answers false once `Identity`'s user is another or none. On Swift's socket that check is a
second line: `setUser` with another user already detaches the sessions opened as the last one
(`2026-12-02-sign-out-detaches-sessions.md`), which in its test ended the session before the
refusal arrived.

Kotlin does the same: `Backend.send` in `Requests.kt` and `SessionSocket.open` read the user id
before the token, and `Backend.expireToken(refused, sentFor)` answers false once the user set is
another or none. Both read the whole `Identity` once (`Backend.acting`) and build each attempt's
headers from it, the retry from the same user set again with a new token (`againAs`), so a
`setUser` between the check and the retry cannot send it as the new user. The socket's check is
tested on a `SessionSocket` alone, since a session following it would be detached by the sign-in
first.

JavaScript does the same: `Client.send` (`sdks/js/src/client.ts`) and `Socket.dial`
(`sdks/js/src/socket.ts`) read the user id before the token, and
`Backend.expireToken(refused, sentFor)` answers false once another user is set, or none.

Go, .NET, Ruby, Rust and PHP are server-side, set no device user and have nothing to change.
