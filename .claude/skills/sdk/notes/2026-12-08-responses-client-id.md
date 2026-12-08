`CreateResponseRequest` gains `client_id`, the install a question came from, as `RespondRequest` has it. A client tool called while answering a question that names one is addressed to that install: its step opens as `awaiting_client`, or `awaiting_approval` with `target_client_id` when the tool has an `approval`. Without it, such a tool is asked of nobody in a conversation kept in Stream Chat and runs until its timeout. An edit (`replaces` with text) takes it too; a regenerate does not.

Swift and Kotlin now send their install id on every `responses.create`, the asked-again question included. It is the id Stream's AI components keep (`AIClientIdentity`), read from where they keep it, because their approver matches it against `target_client_id`:

- iOS: `UserDefaults.standard`, key `io.getstream.ai.client-id`, `ios-<UUID>`.
- Android: `noBackupFilesDir/io.getstream.ai.client-id`, `android-<UUID>`. Kotlin sends none when `StreamAgents` was given no `Context`.

Still to do:

- JavaScript, in the browser: the SDK has no install id of its own. `useAgentConversation` takes the app's `approver: { userId, clientId }`, which the README fills from stream-chat-react's `AIClientIdentity.installId()`. `createResponse` (`responses.ts`) should send that `clientId` as `client_id`, and `responses.create` should take one for an app not on the hook. A server asking for a person has no install and sends none.
- Dart: `stream_agents_core` has no install id and does not depend on `stream_chat_flutter_ai`, whose `AIClientIdentity.installId()` (0.3.0) is the id the Flutter approver matches. `Responses.create` (`sessions.dart`, `asked`) should send it. The PR that added the field wrote it into Dart's generated client by hand, as the generator writes an optional string (no Flutter toolchain there): if `dart run tool/generate.dart --check` disagrees, regenerate first.

The server-side SDKs need only the regenerated field.
