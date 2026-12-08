The Kotlin Compose UI SDK renamed its public view-layer components to consistent `Agent*` / `AI*` / `*Composer` names and reordered the session screen's parameters so the primary override slots sit near the top:

- `SessionScreen` -> `AgentSessionScreen`
- `VoiceScreen` -> `AgentVoiceScreen`
- `MarkdownMessage` -> `AIMessageItem`
- `MessageInput` -> `MessageComposer` (and the session screen's `messageInput` slot -> `messageComposer`)

`AgentSessionScreen`'s parameter order now puts `messageList` and `messageComposer` directly after `state`, `modifier`, `showToolCalls`, `emptyContent`, and `footer` (which `messageList`'s default reads), ahead of `suggestions`, `topBar`, `connectingContent`, `connectionFailedContent`, `componentFactory`, `contentWindowInsets`, and `containerColor`.

The other client UI SDKs (Swift `StreamAgentsUI` / `StreamAgentsVoice`, Dart `stream_agents_ui` / `stream_agents_voice`, and JS/React) should align their view-layer component and slot names to match when updating their UI layers.

JS/React now follows Swift's names, which differ from these in five places: `@stream-io/stream-agents-react` (`sdks/react`) has `AgentSessionView` (Kotlin `AgentSessionScreen`), `AgentSessionComponentFactory` (`SessionComponentFactory`), `AssistantMessageItem` (`AIMessageItem`), `SuggestionsView` (`Suggestions`) and, in `./voice`, `VoiceView` (`AgentVoiceScreen`). `MessageList`, `MessageComposer`, `UserMessageItem`, `ToolCallsPanel`, `ToolApprovalCard`, `ToolAuthorizationCard`, `SessionErrorState`, `OfflineBanner`, `VoiceGlow`, `VoiceWave`, `VoiceCaptions`, `VoiceControls`, `VoiceIndicator` and `VoiceToolApprovalCard` match on all three. They render the core's `AgentSessionState` (`@stream-io/stream-agents/chat`). JS's reply tool call is `AIToolCall` (`AIToolCallStatus`, `AIToolApproval`, `AIToolAuthorization`), since `ToolCall`, `ToolCallStatus` and `ToolApproval` were already the core's. React Native (`stream-chat-expo`'s AI components) has not moved yet. Kotlin and Swift still disagree on those five names.
