Swift now renews a guest's token while the app runs. `setUser(guest)` used to act as the guest with the token they were minted with, which the router stops taking a day later (`guestTokenValidity`). After that every request was refused, retried once with the same token and failed. `guestUser(store:)` could not renew them either while they were set: it sent their expired token, which the router refuses before the guest handler reads the refresh secret.

What Swift does now, and what the other client SDKs should check:

- **The token provider renews.** A guest from `guestUser(store:)` is acted as with a provider that hands out their token, and once the router refuses it (the provider is asked again after a 401), renews it through the store with the refresh secret.
- **A guest's renewal goes anonymously.** A guest mint while a guest from a store is set carries `Stream-Auth-Type: anonymous` and no token. The secret is the proof.
- **One secret, one renewal.** Two renewals at once, such as the app's own `guestUser(store:)` on launch and a refused request's, share one request; a second would spend a spent secret and be answered with somebody new.
- **Somebody new is not acted on.** A renewal answered with another guest id is an error that says to pass the new guest to `setUser`.

Kotlin does the same now (`Backend.setUser(guest)`, `Backend.renewing`). JavaScript (`setUser(guest)` with `user.token`) needs checking. Dart does the same (#2750, `Backend._tokenFor` in `sdks/dart/stream_agents/lib/src/core/backend.dart`, described in `2026-11-30-dart-set-user.md`). In a browser a page reload usually comes before the day is up, so JavaScript may matter less. The Go SDK mints guests on a backend and holds no device session, so there is nothing to follow there.
