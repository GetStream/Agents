The user a backend acts for is the `user_id` claim of its token. The router reads no `X-Stream-User-Id`, `Stream-Auth-Type` or `X-Customer-Id`, and `createScheduledTask` no longer declares an `X-Stream-User-Id` header (the generated clients are regenerated). The Go SDK's docs say so (`sdks/go/client/connections.go`, `sdks/go/README.md`), and `examples/voice_agents/crew_assistant` creates its task with a client acting for the user.

The other SDKs still name the old headers in hand-written code:

- Ruby: `Backend#credentials` and `#proxy_token` in `backend.rb` are never called, and `credentials` names the removed `CUSTOMER_HEADER`: delete them. Comments in `backend.rb` (`acting_for`), `client.rb` and `connections.rb` say the user goes in `X-Stream-User-Id`.
- PHP: `Backend::proxyToken()` and `userHeader()` are never called: delete them. The docblocks of `Backend.php` (the `$authenticate` parameter and `speakingFor`) and `Connections.php` name `stream-auth-type` and `X-Stream-User-Id`.
- JS: comments in `backend.ts` (the `authenticate` option, the deprecated acting-for option, `anonymous`) and `connections.ts` name `Stream-Auth-Type` and `X-Stream-User-Id`.
- Dart: comments in `core/backend.dart` (the class and `anonymous`) name `Stream-Auth-Type`.
- Kotlin: the comment on how a guest is asked for in `Backend.kt` names `Stream-Auth-Type`.
- .NET: comments in `Backend.cs` and `Connections.cs` name `X-Stream-User-Id`.
- Rust: comments in `backend.rs` and `connections.rs` name `X-Stream-User-Id`. The `Stream-Auth-Type` header in `stream.rs` goes to Stream Chat's API and stays.
- Python: the docstrings of `client.py` (the `user_id` argument of `agent` and of the router config method) say `X-Stream-User-Id`.

Each comment should say the user is the `user_id` claim of the token the SDK signs.
