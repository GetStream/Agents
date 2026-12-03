Swift's sign-out now detaches the sessions opened as the user who signed out (no spec change). `clearUser()`, `forgetGuest(store:)` and `setUser` with another user disconnected the Stream Chat and Video clients built for the last user, but every `AgentSession` they had open kept its socket, which was opened with their token. The signed-out user's transcript went on streaming into whatever screen held the session, and the router went on asking this device to run their tools, now with the next user's app state.

What Swift does now, and what the other client SDKs should check:

- **Signing out detaches.** `clearUser` and `forgetGuest` detach every session opened as the user, as `detach()` does: running tool calls are stopped, the socket is closed, and the session is left running on the router, so the user can attach to it again later. Nothing is stopped over HTTP.
- **Another user detaches the last one's.** `setUser` with a different user id detaches the sessions opened as the previous one. The same user with a new token keeps them. A session opened with no user (a local router before `setUser`) counts as nobody's, so any `setUser` detaches it.
- **Held weakly.** The backend's identity remembers each session with the user it was opened as, without keeping it alive (`Identity.opened`, `Backend.swift`).

Other SDKs need to update:

- Kotlin: `Backend.clearUser` and `setUser` (`Backend.kt`) leave open `AgentSession`s running, and the README says signing out "forgets the user, so nothing more is done for them".
- JavaScript: done. `clearUser()` and `setUser(other)` reach every open session through `Client.userChanged` (`client.ts`), and a session opened as anybody else, or as nobody, lets go with `reason: "signed_out"` (`Session.signOut` in `session.ts`). `client.disconnect()` also makes a session open its channel and call again on connected clients.
- Dart: `clearUser` and `setUser` (`backend.dart`) disconnect the clients built for the last user (#2789) and leave open sessions running.

The Go SDK holds no device session, so there is nothing to follow there.
