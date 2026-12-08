The Kotlin Compose UI SDK renamed its public view-layer components to consistent `Agent*` / `AI*` / `*Composer` names and reordered the session screen's parameters so the primary override slots sit near the top:

- `SessionScreen` -> `AgentSessionScreen`
- `VoiceScreen` -> `AgentVoiceScreen`
- `MarkdownMessage` -> `AIMessageItem`
- `MessageInput` -> `MessageComposer` (and the session screen's `messageInput` slot -> `messageComposer`)

`AgentSessionScreen`'s parameter order now puts `messageList` and `messageComposer` directly after `state`, `modifier`, `showToolCalls`, `emptyContent`, and `footer` (which `messageList`'s default reads), ahead of `suggestions`, `topBar`, `connectingContent`, `connectionFailedContent`, `componentFactory`, `contentWindowInsets`, and `containerColor`.

The other client UI SDKs (Swift `StreamAgentsUI` / `StreamAgentsVoice`, Dart `stream_agents_ui` / `stream_agents_voice`, and JS/React) should align their view-layer component and slot names to match when updating their UI layers.
