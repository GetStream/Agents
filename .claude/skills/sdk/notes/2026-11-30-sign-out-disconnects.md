Swift's sign-out now disconnects the Stream Chat and Video clients the SDK built for the user. `clearUser()` and `forgetGuest(store:)` used to forget the user and leave those clients connected as them until `agents.disconnect()`, so a signed-out user's chat and call events kept arriving on the device, and a `setUser` with somebody else built a second `StreamVideo` beside the first, which Stream Video warns against.

What Swift does now, and what the other client SDKs should check:

- **Signing out disconnects what was built.** `clearUser` and `forgetGuest` disconnect every client built for the user. The app's own clients, handed over with `use`, are never disconnected, as before.
- **Another user disconnects the last one's.** `setUser` with a different user id disconnects the clients built for the previous one. The same user with a new token keeps them.
- **The next client waits.** A client built after that waits for the disconnect to finish, so two clients of one kind are never connected at once.

JavaScript documents the opposite on purpose: its `clearUser` says the clients `session.chat()` and `session.video()` built "stay connected as them until `disconnect`". Kotlin (`Backend.clearUser`) needs checking; Dart follows Swift (see `2026-11-30-dart-set-user.md`).

The Go SDK holds no chat or video client, so there is nothing to follow there.
