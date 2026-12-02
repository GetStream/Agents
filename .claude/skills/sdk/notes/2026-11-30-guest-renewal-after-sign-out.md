A guest renewal still running when the guest signs out must not write them back to the store. Dart did: `forgetGuest(store)` cleared the store, then the renewal (the app's own `guestUser(store:)` of an expired guest, or the one a refused request starts through the token provider) was answered and wrote the guest and their next refresh secret back. The next launch's `guestUser(store:)` then signed the signed-out guest in again, so on a shared device the next person got the last one's conversations. The same holds for a fresh guest ("not me") minted while the last one is renewed: the renewal overwrote the new guest.

What Dart does now (`Guests.generationOf` / `Guests.replaced` in `guests.dart`, `Backend.guest`, `Backend.forgetGuest`):

- **Each store has a generation**, counted up by `forgetGuest` before it clears the store and again once it is cleared, and by any mint of somebody new (no refresh secret spent) before it is written. A clear that fails takes its first count back (`Guests.restore`), so a renewal in flight still writes.
- **A renewal behind a refused request compares against the count when the guest was set**, not when it starts: the token provider runs on a later turn, so it can start after `forgetGuest` has returned.
- **`forgetGuest` forgets the guests handed out of the store** (`Guests.forget`), so one set again keeps the token they came with and a user with their id is not asked for anonymously.
- **A renewal compares it before writing.** `guest()` takes the generation before it reads the store, and a renewal that finds it changed writes nothing and throws a `GuestRenewalException` ("the guest was signed out while their token was renewed"), an `Exception` so `VoiceSession.join` reports it in `VoiceState.failure`. The check and the write are one synchronous step, so a clear issued after it lands after the write.
- **Renewals do not count it up**, so two callers sharing one renewal (one secret, one request) both still write. A `guestUser(store:)` started after the sign-out reads the new generation and writes.
- **The request the renewal was for fails**, since the token provider throws, rather than going through as the guest who signed out.

What the others need:

- **Swift**: done. `Guests.generation`, `replaced`, `restore`, `forget` and `write(_:to:renewing:somebodyNew:)` in `Guests.swift`, with `Backend.forgetGuest(_:)` and the count `token(for:)` takes when the guest is set. One deviation: the count is one per backend rather than per store, because a Swift `GuestStore` may be a struct with no identity to key it by, so signing out of one store also stops a renewal through another on the same backend.
- **Kotlin**: #2777 checks, for a renewal behind a refused request only, that the store still holds what was read (`Backend.guest` in `Guests.kt`). The app's own `guestUser(store)` renewal is not checked, and it shares its renewal with a refused request's, so a sign-out during it still writes the guest back. The re-read also leaves a window (a clear issued during it), and a refused request's renewal that shares one with the app's `guestUser` and resumes after the app's call has written sees the store changed and fails. A generation as above covers all three.
- **JavaScript**: `guestUser` in `src/guests.ts` writes `store?.write(...)` after the mint whatever `forgetGuest(store)` did meanwhile. Same race for a renewal of an expired guest.

The Go SDK mints guests on a backend and holds no store, so there is nothing to follow there.
