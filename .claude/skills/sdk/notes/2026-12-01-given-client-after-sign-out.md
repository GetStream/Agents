An app-given Stream Chat or Video client still connected once no user is set is refused, as one
connected as somebody other than the user set already is. With nobody set, a connected client
can only be the last user's, who signed out, and opening a conversation or joining a call on it
acts as them. Dart refuses it in `session.chat()` and `VoiceSession.join()` with a `StateError`
naming the client's user; a client the SDK builds already needs a user.

What the others need:

- **Swift**: done. `chat()` and `VoiceSession.join()` both go through
  `Backend.check(_:connectedAs:opening:)`, which refuses a client connected as anybody once no
  user is set.
- **Kotlin**: `AgentSession.open` in `Chat.kt` (`connected != null && user != null`) and the
  video check in `VoiceSession.kt` (`user != null &&`) do the same. Kotlin's `adopt` already
  refuses an unhanded client when no user is set.
- **JavaScript**: done, with one deviation. `StreamPeers.sameUser` (`sdks/js/src/stream.ts`)
  compares the app's client with the user set, and refuses one still connected once somebody
  signed out and nobody else signed in. An app that never calls `setUser`, which only a local
  router allows, is let be: the JavaScript tests and local examples hand over a client that way.

Server-side SDKs hold no Stream clients and have nothing to change.
