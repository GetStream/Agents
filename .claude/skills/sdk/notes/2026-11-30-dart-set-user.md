Dart's client SDK now sets the user the way Swift, Kotlin and JavaScript do. `StreamAgents(...)` and `Backend(...)` take no user. `setUser(StreamUser(id:, name:, image:), token:)`, `setGuest(guest)` and `clearUser()` change who one client acts for, `forgetGuest` clears the store and the user, and `withUser`/`withGuest` are gone. `Backend` holds one identity replaced whole by `setUser`, the app's clients by kind and the built ones by `kind:apiKey:user.id`, which stay connected until `disconnect()`. `useChat`/`useVideo` keep the app's client across `setUser`, and `session.chat()` / `VoiceSession.join()` refuse a client connected as another user. The deviations are Dart's: `setGuest` rather than a `setUser` overload, and `ArgumentError` for an empty id rather than a configuration error.

Dart also renews a guest's token while the app runs, as `2026-11-30-guest-renewal.md` describes: the provider `setGuest` acts with renews through the guest's store after a refusal, a guest from a store asks for guests anonymously, a secret is spent once, and a renewal answered with somebody new is a `StateError`.

Swift's sign-out disconnecting built clients (#2736) reaches Dart in its own PR.

The Go SDK is server-side and has no device user to set, so there is no Go change to follow.
