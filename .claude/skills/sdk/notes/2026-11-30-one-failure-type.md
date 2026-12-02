Every SDK publishes each `failure` as its one error type. `Conversation.failure` was the router's `error` frame text as a string; it is now a case that keeps `code` (`prompt_injection`, `prompt_injection_unchecked`, `invalid_image`, `invalid_request` for a frame the router could not read, empty for none), `context` (`stt`, `llm`, `tts`, `edge`) and a `message` that is never empty, so a program branches on `code` instead of the words. A voice session's `failure` holds what Stream Video, the microphone or the camera failed with as the transport case, whose text reads "could not get through" rather than "could not reach the router".

- Swift (#2798): `AgentsError.reported(code:context:message:)`, `.transport`, `.configuration`.
- Kotlin (#2809): `AgentsException.Reported`, `Transport`, `Configuration`, plus `CallFailed` and `ChatFailed` for a `Result.Failure` from Stream's SDKs.
- Dart: `ReportedException`, `TransportException`, `ConfigurationException` and `CallFailedException` under the sealed `AgentsException`. Dart throws `ArgumentError` for a value the caller wrote that is never valid and `StateError` for a call order that is always wrong, where Swift and Kotlin throw `configuration` for every refusal. A shown tool call that is not the agent's or not this user's, an empty id, and a Stream client connected as somebody else or let go while it opens are `ConfigurationException` in Dart as in Swift. Dart has no `ChatFailed`: its chat connect throws.

Not done anywhere but Dart: a Stream client let go while it opens (a sign-out racing a join). Dart refuses the waiting session with `ConfigurationException`; Swift and Kotlin hand it the client they are disconnecting.

JavaScript is server side and has its own error classes.
