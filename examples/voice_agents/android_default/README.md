# Stream Agents Default UI Example (Jetpack Compose)

A minimal Android sample app showcasing the out-of-the-box UI components in `io.getstream:stream-agents-android-ui` and `io.getstream:stream-agents-android-voice` (zero `stream-chat-android-ai-compose` dependencies):

- **`AgentSessionScreen`** — default message list, streaming Markdown + LaTeX + tables, starter suggestion chips, tool call activity cards, and chat composer.
- **`AgentVoiceScreen` + `VoiceControls`** — real-time voice mode with audio-reactive indicator, live captions, mute, and hang-up controls.
- **`StreamAITheme`** — built-in light and dark theme toggle.

## Running

Works immediately offline using `AgentSessionState.preview(...)` and `VoiceState.preview(...)` when `stream.apiKey` or `stream.userToken` is not set.

To connect to a live Stream Agent, copy `local.properties.example` to `local.properties` and add your credentials:

```properties
stream.apiKey=YOUR_API_KEY
stream.userId=hendricks
stream.userToken=YOUR_USER_TOKEN
stream.agentId=lix
```
