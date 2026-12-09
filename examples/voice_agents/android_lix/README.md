# LIX AI Assistant Example (Jetpack Compose)

A Dribbble-inspired AI assistant Android app (`LIX`) built on `io.getstream:stream-agents-android-ui` and `io.getstream:stream-agents-android-voice` (zero `stream-chat-android-ai-compose` dependencies), implementing all three screens:

1. **Welcome Home (`LixChatScreen` empty state)** — soft lavender gradient, `"Hi, Hendricks / How can I help today?"`, 2x2 suggestion card grid, and elevated `"Unlock more features with Pro"` composer card.
2. **Speaking to LIX (`LixVoiceScreen`)** — Stream Agents' audio-reactive `VoiceVisual.Glow` indicator tinted with LIX's purple-magenta-pink palette, large fading centered live transcript, `RECORD_AUDIO` permission handling, and 3-button voice footer.
3. **Active Chat (`LixChatScreen`)** — custom `AgentSessionComponentFactory` rendering the purple orb avatar, white rounded assistant bubbles, dark audio waveform voice-note bubble, fanned 3-card visual deck, and floating pill composer.

## Running

Works immediately offline using `AgentSessionState.preview(...)` and `VoiceState.preview(...)` (tap the Menu or Mic/Notes icons to switch between all 3 screens).

To connect to a live Stream Agent, add credentials to `local.properties`:

```properties
stream.apiKey=YOUR_API_KEY
stream.userId=hendricks
stream.userToken=YOUR_USER_TOKEN
stream.agentId=lix
```
