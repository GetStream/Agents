An app-given Stream Chat or Video client still connected once no user is set is refused, as one
connected as somebody other than the user set already is. With nobody set, a connected client
can only be the last user's, who signed out, and opening a conversation or joining a call on it
acts as them. Dart refuses it in `session.chat()` and `VoiceSession.join()` with a `StateError`
naming the client's user; a client the SDK builds already needs a user.

What the others need:

- **Swift**: done. `chat()` and `VoiceSession.join()` both go through
  `Backend.check(_:connectedAs:opening:)`, which refuses a client connected as anybody once no
  user is set.
- **Kotlin**: done. `AgentSession.open` in `Chat.kt` and `VoiceSession.client()` both go through
  `Backend.checkConnectedAs(client, connected, what)`, which refuses a client connected as anybody
  once no user is set. Kotlin's `adopt` already refused an unhanded client when no user is set.
- **JavaScript**: check whether an app-given client is compared with the user at all.

Server-side SDKs hold no Stream clients and have nothing to change.
