# Stream Agents for React Native

`@stream-io/stream-agents-react-native` is the React Native views of a conversation with an
agent: the message list, the composer, tool calls and their approvals, reasoning, generated UI and
a voice visualization. They render `AgentSessionState` from `@stream-io/stream-agents/chat`, and
are the counterpart of `@stream-io/stream-agents-react` on the web, of `StreamAgentsUI` and
`StreamAgentsVoice` on iOS and of the Kotlin SDK's `ui` and `voice` modules on Android.

```bash
npx expo install @stream-io/stream-agents @stream-io/stream-agents-react-native stream-chat \
  use-sync-external-store react-native-reanimated react-native-worklets react-native-gesture-handler \
  react-native-keyboard-controller react-native-safe-area-context react-native-svg
```

React 19 and React Native 0.80 or newer, with Reanimated's Babel plugin
(`react-native-worklets/plugin` on Reanimated 4, which needs `react-native-worklets`). The package
ships native code (see «Native code»), so an Expo app needs a development build, not Expo Go.

The views and much of their code come from stream-chat-react-native 10.1.3-beta.2's AI
components (`stream-chat-react-native/ai-components`, `stream-chat-expo/ai-components`), ported
onto `AgentSessionState`: their look, their behaviour and their tests, without the conversation
controller, its transport and its stores. Their native modules came with them, renamed.

## A conversation in three lines

```tsx
import { AgentSessionView, useAgentSessionState } from "@stream-io/stream-agents-react-native";

// Without a sessionId it starts a new conversation; with one, it carries that one on.
function Conversation({ sessionId }: { sessionId?: string }) {
  const state = useAgentSessionState(client.agent("support"), { sessionId });
  return state ? <AgentSessionView state={state} /> : null;
}
```

Keep one `AgentSessionState` (from `@stream-io/stream-agents/chat`) per conversation and call
`state.close()` when the screen goes away. `useAgentSessionState` does both: it makes the state in
an effect and closes it when the component goes, so React's Strict Mode, which runs effects twice,
leaves no session open.

It is undefined until the state is made, and while the agent is: pass `undefined` until there
is a client. A new conversation starts, the old one closed, when the agent's name or `sessionId`
changes; `client.agent()` makes a new handle on every call, so a new handle for the same agent
keeps the conversation. Its other options (`tools`, `session`, `closeOnDispose`, `signIn` and so
on) are read when the state is made. To start over for something else, such as another signed-in
user, give the component a new React `key`.

Made by hand, the state belongs in an effect that closes the same state, or in a store, not in a
`useState` initialiser: `create` opens the session at once, and Strict Mode can run an
initialiser twice and drop one result, whose session nothing would close.

The app's root needs react-native-gesture-handler's
`GestureHandlerRootView` (code blocks and tables scroll sideways) and
react-native-keyboard-controller's `KeyboardProvider` (the list makes room for the keyboard, and
the composer rides it).

`AgentSessionView` takes:

| Prop               | What it is                                                                       |
| ------------------ | -------------------------------------------------------------------------------- |
| `state`            | The conversation                                                                 |
| `suggestions`      | Prompts offered on an empty conversation                                          |
| `showToolCalls`    | Whether a reply lists its tool calls. True by default                            |
| `actions`          | What a message's actions do (`MessageListActions`)                                |
| `ui`               | An `AIUIHost`, for replies that answer with UI (see «Generated UI»)               |
| `componentFactory` | The views to change (see «Changing a view»)                                       |
| `style`            | The style of the view around them all                                             |

Every action answers at once and shows a failure in the view, never by throwing.

A screen of its own can put `MessageList` and `MessageComposer` together itself. Hand both the
same `MessageComposerState` (`composerState`), so that editing a question (`actions={["edit"]}`)
puts its text in the composer, and sending it saves the edit, as `AgentSessionView` does.

## Changing a view

The views come from `DefaultAgentSessionComponentFactory`, an object with one component per
slot. Pass the slots to change as `componentFactory`; the rest stay the defaults:

```tsx
<AgentSessionView
  componentFactory={{ ReplyActions: AIReplyActionsView, TopBar: MyHeader }}
  state={state}
/>
```

The slots are `TopBar`, `EmptyView`, `ConnectingView`, `ConnectionFailedView`, `OfflineBanner`,
`Footer`, `SuggestionsView`, `MessageList`, `MessageComposer`, `UserMessage`,
`AssistantMessage`, `Attachment`, `ReplyActions`, `ToolAuthorization` and `OtherPart`. Reply
actions (copy, share, regenerate, rate) are hidden by default, as on iOS: give `ReplyActions` to show
them. `OtherPart` shows a step of a reply this version does not know, as a line that says so, as
on iOS.

The list reuses its rows: a view scrolled out of sight renders another message next, so state a
view of your own keeps has to start afresh for a new `message.id` (such as with a `key`).

The composer has its own factory, `MessageComposerFactory`, with the slots
`LeadingComposerView`, `ComposerInputView`, `ComposerInputTrailingView`,
`TrailingComposerView` and `ComposerPickerView`. A composer of your own goes in the
`MessageComposer` slot:

```tsx
const Composer = (props: MessageComposerProps) => (
  <MessageComposer {...props} chatOptions={[thinkHarderChatOption(useAgentStrings())]} />
);
<AgentSessionView componentFactory={{ MessageComposer: Composer }} state={state} />;
```

The composer sends the trimmed text, and nothing when there is neither text nor a photo. Photos
come from `react-native-image-picker` or `expo-image-picker`, whichever the app has, and go inline
as JPEG data URIs at a quality of 0.7; `images` turns them into what is sent instead, such as
smaller copies or uploads. `header` shows above the composer, riding the keyboard with it.

## Voice

`@stream-io/stream-agents-react-native/voice` draws a voice agent as it listens, thinks and
speaks: `VoiceGlow` and `VoiceWave`, which follow `state` (`idle`, `connecting`, `listening`,
`thinking`, `speaking`) and an `audioLevel` shared value, such as `useDictationAudioLevel()`'s.
They need `@shopify/react-native-skia`, which draws them:

```tsx
import { VoiceGlow } from "@stream-io/stream-agents-react-native/voice";

<VoiceGlow audioLevel={level} state="listening" style={{ height: 240, width: 240 }} />;
```

Neither has a size of its own. Reduce Motion is honoured.

## Generated UI

A reply can answer with UI, as the agent's `ui:` key says. Give `AgentSessionView` an `AIUIHost`
with the renderer of each format the agent writes:

```tsx
import { createA2UIRenderer } from "@stream-io/stream-agents-react-native/a2ui";

const [ui] = useState(
  () =>
    new AIUIHost({
      renderers: [createA2UIRenderer()],
      send: (action) => state.createResponse(action.label, { uiAction: aiUIActionJSON(action) }),
    }),
);
<AgentSessionView state={state} ui={ui} />;
```

`/a2ui` needs `@a2ui/web_core`. An app's own components join through `components` on the host
(`defineAIUIComponent`), and its tools through `tools`. There is no OpenUI renderer for React
Native yet.

## Connector sign-ins

A tool call that waits for the person's account shows a sign-in card. `authSessionSignIn()` opens
the provider's page in the system's sign-in browser (`ASWebAuthenticationSession` on iOS, Auth Tab
or Custom Tabs on Android) for `AgentSessionState`'s `signIn`; the router sends it back to the
sessions' `returnUrl`, an address of the app's own scheme:

```ts
const state = useAgentSessionState(agent, {
  session: { returnUrl: "myapp://connected" },
  signIn: authSessionSignIn({ callbackScheme: "myapp" }),
});
```

Closing the page leaves the card, to try again. On Android, when the browser falls back to Custom
Tabs, the app must handle its scheme itself.

## Theming

The views take their colors, sizes and styles from an `AgentTheme`, `defaultAgentTheme` unless an
`AgentThemeProvider` above them says otherwise. Pass the parts to change as `style`; the rest
stay those of the provider above, else the defaults:

```tsx
<AgentThemeProvider style={{ colors: { accent_blue: "#7C3AED" }, message: { userMessageBackground: "#F3E8FF" } }}>
  <AgentSessionView state={state} />
</AgentThemeProvider>
```

A view of your own reads it with `useAgentTheme()`, and the icons with `useAIIcons()`; give icons
of your own as the theme's `icons`. It is the counterpart of iOS's `AIAppearance`.

## Strings

The English defaults are in `defaultAgentStrings`, one object. Change any of them, such as to
another language, with `AgentStringsProvider`; a view of your own reads them with
`useAgentStrings`:

```tsx
<AgentStringsProvider strings={{ send: "Envoyer", thinkingFor: (d) => `Réflexion… ${d}` }}>
  <AgentSessionView state={state} />
</AgentStringsProvider>
```

## Dictation

The composer's microphone dictates into the text, on the device's own speech recognition. A screen
of its own uses the same through `useDictation`, `useDictationState`, `useDictationTranscript`,
`useDictationAudioLevel` and `dictationStore`; `isDictationAvailable` says whether the app was
built with it.

## Native code

The package has three native parts, each renamed from the kit's:

| Name                    | Kind                         | What it does                                                                                     |
| ----------------------- | ---------------------------- | ------------------------------------------------------------------------------------------------ |
| `StreamAgentsAgent`     | Turbo module, iOS and Android | The install id (`AIClientIdentity`), kept on the device, and the system sign-in browser (`authSessionSignIn`) |
| `StreamAgentsDictation` | Turbo module, iOS and Android | Speech recognition for the composer's microphone, with the audio level                            |
| `StreamAgentsPerfText`  | Fabric component, Android     | Draws a code block's highlighted text in one native view, as fast as it streams                 |

Codegen names the library `StreamAgentsSpec`; the Android package is
`io.getstream.agents.reactnative`, the iOS pod `stream-agents-react-native`.

**Expo**: add the plugin to `app.json`, then make a new development build:

```json
{ "plugins": [["@stream-io/stream-agents-react-native", { "enableDictation": true }]] }
```

It adds what dictation needs and nothing else: the microphone and speech recognition usage texts
on iOS (`dictationMicrophoneUsageDescription`, `dictationSpeechRecognitionUsageDescription`), and
`RECORD_AUDIO` on Android. `enableDictation: false` asks for none of them, and leaves the
dictation module out of the iOS build.

**Bare React Native**: autolinking finds the package; run `pod install`. For dictation on iOS,
put `$StreamAgentsEnableDictation = true` above `use_native_modules!` in the Podfile and add
`NSMicrophoneUsageDescription` and `NSSpeechRecognitionUsageDescription` to `Info.plist`; on
Android, add `RECORD_AUDIO` to the manifest. With `react-native-image-picker` installed the
composer has a Camera row, which needs `NSCameraUsageDescription` in `Info.plist` (iOS ends the
app without it) and `CAMERA` in the manifest.

## Names on iOS and Android

The names follow iOS, as `@stream-io/stream-agents-react`'s do. The last column is what
stream-chat-react-native's AI components called each view, for an app moving over; "none" means
there is no public view of that name.

| Here                                            | iOS (`StreamAgentsUI`, `StreamAgentsVoice`) | Android (`ui`, `voice`)      | stream-chat-react-native  |
| ----------------------------------------------- | ------------------------------------------- | ---------------------------- | ------------------------- |
| `AgentSessionView`                              | `AgentSessionView`                          | `AgentSessionScreen`         | none                      |
| `AgentSessionComponentFactory`                  | `AgentSessionComponentFactory`              | `SessionComponentFactory`    | `AIConversation`'s props  |
| `MessageList`, `MessageListActions`             | the same                                    | `MessageList`                | `AIConversation`          |
| `UserMessageItem`                               | `UserMessageItem`                           | `UserMessage` slot           | `AIUserMessage`           |
| `AssistantMessageItem`, `AIMessagePartView`     | `AssistantMessageItem`, `AIMessagePartView` | `AssistantMessage` slot, `AIMessageItem` | `AIAssistantMessage`, `AIMessagePart` |
| `UnsupportedPartView`                           | `UnsupportedPartView`                       | none                         | inside `AIMessagePart`    |
| `StreamingMessageView`                          | `StreamingMessageView`                      | none                         | `StreamingMessageView`    |
| `StreamingReasoningView`, `AIThinkingView`      | `StreamingReasoningView`, `AIThinkingView`  | none                         | `AIReasoning`, `AIThinking` |
| `AITypingIndicatorView`                         | `AITypingIndicatorView`                     | none                         | `AITypingIndicatorView`   |
| `AIReplyActionsView`                            | `AIReplyActionsView`                        | `ReplyActions` slot          | `AIReplyActions`          |
| `AIBranchSwitcher`                              | `AIBranchSwitcher`                          | none                         | `AIBranchSwitcher`        |
| `AIMessageAttachmentView`                       | `AIMessageAttachmentView`                   | `Attachment` slot            | `AIMessageAttachment`     |
| `AIToolCallView`, `ToolCallsPanel`              | `AIToolCallView`, `ToolCallsPanel`          | `ToolCallsPanel`             | `AIToolCall`              |
| `ToolApprovalCard`                              | `ToolApprovalCard`                          | `ToolApprovalCard`           | `AIToolApproval`          |
| `ToolAuthorizationCard`                         | `ToolAuthorizationCard`                     | `ToolAuthorizationCard`      | `AIToolAuthorization`     |
| `SourcesRow`                                    | `SourcesRow`                                | none                         | none                      |
| `authSessionSignIn`                             | `AIWebAuthentication.signIn`                | none                         | `createAuthSessionAuthorizer` |
| `SessionErrorState`, `OfflineBanner`            | the same                                    | the same                     | none                      |
| `SuggestionsView`                               | `SuggestionsView`                           | `Suggestions`                | `AISuggestions`           |
| `MessageComposer`                               | `MessageComposer`                           | `MessageComposer`            | `ComposerView`            |
| `MessageComposerState`                          | `MessageComposerState`                      | none                         | the composer store        |
| `SpeechToTextButton`                            | `SpeechToTextButton`                        | none                         | `SpeechToTextButton`      |
| `AIMarkdown`, `AIChart`                         | none                                        | none                         | `Markdown`                |
| `AIUIHost`, `AIUIView` and the other `AIUI*`    | the same                                    | none                         | the same                  |
| `AgentThemeProvider`, `useAgentTheme`, `AgentTheme` | `AIAppearance`                          | `AgentTheme`                 | `StreamTheme`, `useTheme`, `Theme` |
| `VoiceGlow`, `VoiceWave`                        | `AIVoiceGlowView`, `AIVoiceWaveView`        | `VoiceGlow`, `VoiceWave`     | `VoiceGlow`, `VoiceWave`  |

## Dependencies

Five runtime dependencies, each for something the views draw that React Native has no API for:

| Package                    | Range (locked)     | Licence | Why                                                                                       |
| -------------------------- | ------------------ | ------- | ----------------------------------------------------------------------------------------- |
| `@legendapp/list`          | `^3.9.2` (3.9.2)   | MIT     | The message list: virtualised, with keyboard-aware scrolling and rows that keep their place |
| `@stream-io/state-store`   | `^1.4.0` (1.4.0)   | MIT     | The dictation store (`dictationStore`), as the core's stores are                            |
| `simple-markdown`          | `^0.7.3` (0.7.3)   | MIT     | A reply is Markdown; it parses it into native views                                         |
| `linkifyjs`                | `^4.4.0` (4.4.0)   | MIT     | Finds the web and email addresses a reply writes without a link                             |
| `react-syntax-highlighter` | `^16.1.0` (16.1.2) | MIT     | Highlights code blocks, one language at a time                                              |

Peers: `react` 19, `react-native` 0.80 or newer, `@stream-io/stream-agents`, `stream-chat` 9 or 10
(the conversation is kept in a Stream Chat channel), `use-sync-external-store` (which
`@stream-io/stream-agents/react` reads stores with), `react-native-reanimated`,
`react-native-gesture-handler`, `react-native-keyboard-controller`,
`react-native-safe-area-context` and `react-native-svg`. Optional peers, each needed only for
what it does: `@shopify/react-native-skia` for `/voice`, and with `victory-native` for charts
(without them a chart shows as its code); `@a2ui/web_core` for `/a2ui`; `expo-image-picker` or
`react-native-image-picker` for the composer's photos (without either it offers none);
`expo-clipboard` or `@react-native-clipboard/clipboard` for copying a reply (without either it
offers no copy); `expo` for the config plugin.

## Working on this package

It is part of the repository's Yarn workspace. Metro and Jest read its TypeScript source, and the
core's: the build writes only the declarations, for an app's type checker.

```bash
yarn install                 # at the repository root
cd sdks/react-native
yarn typecheck
yarn test                    # Jest with @react-native/jest-preset and React Native Testing Library
yarn build                   # dist/: the declarations
```

Nothing here builds the native code: an app does, with `pod install` and Gradle, or an Expo
development build.

### Releasing

The **Release React Native SDK** workflow (`release-sdk-react-native.yml`) publishes to npm, run
by hand from `main` or by a release of the whole repository. It works as the JS SDK's does (see
"Releasing" in `sdks/js/README.md`), with the same rules (`release.config.mjs`) on commits scoped
`sdk-react-native`: `feat(sdk-react-native):`, `fix(sdk-react-native):` and
`perf(sdk-react-native):` move the patch, a breaking change the minor. A commit scoped `sdk-js`
releases only the core. Tags are `sdk-react-native-v*`, which the podspec names as its source.
`prepublishOnly` builds the declarations in `dist/`, so the core's `dist/` is built first. The
`release-sdks` skill has the one-time npm setup.
