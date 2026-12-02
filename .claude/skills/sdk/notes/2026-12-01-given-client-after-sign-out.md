An app-given Stream Chat or Video client still connected once no user is set is refused, as one
connected as somebody other than the user set already is. With nobody set, a connected client
can only be the last user's, who signed out, and opening a conversation or joining a call on it
acts as them. Dart refuses it in `session.chat()` and `VoiceSession.join()` with a `StateError`
naming the client's user; a client the SDK builds already needs a user.

What the others need:

- **Swift**: `chat()` in `core/Sources/StreamAgents/Chat.swift` and the video check in
  `VoiceSession.swift` skip the check when `backend.user` is nil (`if let ..., let user =
  backend.user`). Refuse a connected client when it is nil.
- **Kotlin**: `AgentSession.open` in `Chat.kt` (`connected != null && user != null`) and the
  video check in `VoiceSession.kt` (`user != null &&`) do the same. Kotlin's `adopt` already
  refuses an unhanded client when no user is set.
- **JavaScript**: check whether an app-given client is compared with the user at all.

Server-side SDKs hold no Stream clients and have nothing to change.
