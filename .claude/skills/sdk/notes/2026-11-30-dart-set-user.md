Dart's client SDK now sets the user the way Swift, Kotlin and JavaScript do. Nothing else needs to change for parity; one Kotlin gap turned up while comparing:

- **Dart matches.** `StreamAgents(...)` and `Backend(...)` take no user. `setUser(StreamUser(id:, name:, image:), token:)`, `setGuest(guest)` and `clearUser()` change who one client acts for, `forgetGuest` clears the store and the user, and `withUser`/`withGuest` are gone. `Backend` holds one identity replaced whole by `setUser`, the app's clients by kind and the built ones by `kind:apiKey:user.id`, which stay connected until `disconnect()`. `useChat`/`useVideo` keep the app's client across `setUser`, and `session.chat()` / `VoiceSession.join()` refuse a client connected as another user. The deviations are Dart's: `setGuest` rather than a `setUser` overload, and `ArgumentError` for an empty id rather than a configuration error.
- **Kotlin's video client drops the image.** `VoiceSession.kt:298` builds Stream Video's `User(id, name)` from the credentials, so a call shows no picture for a user given one. Swift and Dart pass the image to both chat and video; Kotlin's chat does too (`Chat.kt:121`).

Swift's sign-out disconnecting built clients (open as #2736) reaches Dart in its own PR once it merges.

The Go SDK is server-side and has no device user to set, so there is no Go change to follow.
