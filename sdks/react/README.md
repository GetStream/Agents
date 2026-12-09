# Stream Agents for React

`@stream-io/stream-agents-react` is the views of a conversation with an agent: the message list,
the composer, tool calls and their approvals, reasoning, generated UI, and a voice call. They
render `AgentSessionState` from `@stream-io/stream-agents/chat`, and are the counterpart of
`StreamAgentsUI` and `StreamAgentsVoice` on iOS and of the Kotlin SDK's `ui` and `voice` modules
on Android.

```bash
npm install @stream-io/stream-agents @stream-io/stream-agents-react stream-chat use-sync-external-store
```

React 18 or newer.

## A conversation in three lines

```tsx
import "@stream-io/stream-agents-react/styles.css";

const state = AgentSessionState.create(client.agent("support"));
<AgentSessionView state={state} />;
```

`AgentSessionState` comes from `@stream-io/stream-agents/chat`, `AgentSessionView` from this
package. Keep one state per conversation and call `state.close()` when the screen goes away.
In a component, `useAgentSessionState` does both: it makes the state in an effect and closes it
when the component goes, so React's Strict Mode, which runs effects twice, leaves no session open.

```tsx
import { AgentSessionView, useAgentSessionState } from "@stream-io/stream-agents-react";

// Without a sessionId it starts a new conversation; with one, it carries that one on.
function Conversation({ sessionId }: { sessionId?: string }) {
  const state = useAgentSessionState(client.agent("support"), { sessionId });
  return state ? <AgentSessionView state={state} /> : null;
}
```

It is undefined until the state is made, and while the agent is: pass `undefined` until there
is a client. A new conversation starts, the old one closed, when the agent's name or `sessionId`
changes; `client.agent()` makes a new handle on every call, so a new handle for the same agent
keeps the conversation. Its other options (`tools`, `session`, `closeOnDispose`, `signIn` and so
on) are read when the state is made. To start over for something else, such as another signed-in
user, give the component a new React `key`.

Made by hand, the state belongs in an effect that closes the same state, not in a `useState`
initialiser: `create` opens the session at once, and Strict Mode can run an initialiser twice
and drop one result, whose session nothing would close.

`AgentSessionView` takes:

| Prop               | What it is                                                                       |
| ------------------ | -------------------------------------------------------------------------------- |
| `state`            | The conversation                                                                 |
| `suggestions`      | Prompts offered on an empty conversation                                          |
| `showToolCalls`    | Whether a reply lists its tool calls. True by default                            |
| `actions`          | What a message's actions do (`MessageListActions`)                                |
| `ui`               | An `AIUIHost`, for replies that answer with UI (see «Generated UI»)               |
| `componentFactory` | The views to change (see «Changing a view»)                                       |

Every action answers at once and shows a failure in the view, never by throwing.

`AgentSessionView`, `MessageList` and `MessageComposer` render in the browser only: the store
hook they read state with has no server snapshot, so `renderToString` throws on them. In a
server-rendered app, mount them on the client (Next.js: a `"use client"` component loaded with
`ssr: false`). The views that take their values as props, such as `AssistantMessageItem` or
`AIUIView`, render on a server too.

## Images in replies

A model writes the replies, so an image in one can point at any address, and loading it sends a
request there, with whatever the model put in its query. So no image in the agent's Markdown
loads by default: each shows as a link to its address, which opens only when the person follows
it. `AIMarkdownImageUrlProvider` sets which ones load, for the replies, the thinking and the
text of the UI the agent writes inside it: `imageUrl` gets the address of each image served
over `https` and returns the URL to load, or `null` to show it as a link:

```tsx
<AIMarkdownImageUrlProvider imageUrl={(url) => (url.hostname === "images.example.com" ? url : null)}>
  <AgentSessionView state={state} />
</AIMarkdownImageUrlProvider>
```

`aiUIPublicMediaURL`, the default of the generated UI's `mediaUrl`, loads every image on a
public host. `AIMarkdown` and `StreamingMessageView` also take `imageUrl` as a prop, over the
provider's. It is the counterpart of iOS's `aiMarkdownImageLoading`.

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
them. `OtherPart` shows a step of a reply this version does not know, and shows nothing by
default.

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
are scaled to 1280 px on their longest side and sent as JPEG.

## Voice

`@stream-io/stream-agents-react/voice` is a call with the agent over `VoiceState` from
`@stream-io/stream-agents/video`. It needs `@stream-io/video-client`:

```tsx
import { VoiceState } from "@stream-io/stream-agents/video";
import { VoiceView } from "@stream-io/stream-agents-react/voice";

<VoiceView voice={VoiceState.forSession(state)} onHangUp={() => setVoiceShown(false)} />;
```

`VoiceState.forSession(state)` carries the `AgentSessionState`'s own conversation on over its
call, the same one each time for one state, and closing the state leaves the call too. It shows
the agent as a glow (or `visual="wave"`) that moves with whoever talks, what the agent is doing,
captions, a tool's question, what went wrong, and the buttons to start, mute and hang up, and it
plays the agent. A browser opens the microphone only after a click, so the call starts from the
Talk button unless `autoStart` is set. Hanging up takes the agent back to writing; pass
`onHangUp` to close the screen. For a voice session of your own, `VoiceState.create(() =>
VoiceSession.start(client.agent("support")))`, and for a story, `VoiceState.preview(...)`.
Change its parts with `viewFactory` (`TopBar`, `Indicator`, `ToolApproval`, `Captions`,
`Controls`). `VoiceGlow`, `VoiceWave` and `useAudioLevel` are exported for a screen of your own,
and `voice.audioLevel()` is the level they take.

## Generated UI

A reply can answer with UI: OpenUI or A2UI, as the agent's `ui:` key says. Give
`AgentSessionView` an `AIUIHost` with the renderer of each format the agent writes:

```tsx
import { createOpenUIRenderer } from "@stream-io/stream-agents-react/openui";

const ui = new AIUIHost({
  renderers: [createOpenUIRenderer()],
  send: (action) => state.createResponse(action.label, { uiAction: aiUIActionJSON(action) }),
});
<AgentSessionView state={state} ui={ui} />;
```

`/openui` needs `@openuidev/react-lang`, `@openuidev/react-ui` (and its peer `zustand`) and
`zod`; `/a2ui`
(`createA2UIRenderer`) needs `@a2ui/web_core` and `@a2ui/react`. Both load when a reply first
shows their UI. An app's own components join through `components` on the host, and its tools
through `tools`.

## Connector sign-ins

A tool call that waits for the person's account shows a sign-in card. `popupSignIn()` opens it
in a popup, from the click itself, for `AgentSessionState`'s `signIn`; the router sends the
popup back to the sessions' `returnUrl`, a page of the app's own origin that runs
`completeConnectorSignIn()`, which tells the card how it went and closes the popup:

```ts
const state = AgentSessionState.create(agent, {
  session: { returnUrl: `${location.origin}/connected.html` },
  signIn: popupSignIn(),
});
// connected.html
completeConnectorSignIn();
```

The handoff token never sits in the popup's address: the launch page asks this window for it,
and only the popup at the page's origin is answered. A blocked popup fails on the card. The
return page reports the connection, not which sign-in it ended, so a sign-in opened in the popup
another is waiting in takes its place, and with sign-ins in popups of their own names, an
outcome goes to the one whose popup the return page closes. The return page tells the window
that opened it alone, so a sign-in waiting in another tab never takes its outcome; only when a
provider's page severed the popup from its opener is every tab of the origin told.

## Theming

Every color, radius, space and font the stylesheet uses is a custom property, named as in
Stream's design tokens with the `--str-agents__` prefix and declared on `:root` with no
specificity (`:where(:root)`). Override the ones to change, anywhere:

```css
:root {
  --str-agents__accent-primary: #7c3aed;
  --str-agents__radius-lg: 20px;
  --str-agents__typography-font-family-sans: "Inter", sans-serif;
}
```

`--str-agents__composer-control-size` (2rem, a round button) is how tall the composer's controls
are. Set it to the height of a bigger view put in `LeadingComposerView` or
`TrailingComposerView`, so the text and the buttons line up with it.

The dark theme is the class `str-agents__theme-dark` on any ancestor of the views. Every class
starts with `str-agents__`, so a rule of the app's own can reach any part. The voice glow takes
its color from `--str-agents__accent-primary` while the agent talks or works, unless `VoiceView`'s
`indicatorColors` (`colors` on `VoiceIndicator`, `VoiceGlow` and `VoiceWave`) says otherwise.
While the person talks it shows `listeningColors`, `DEFAULT_LISTENING_COLORS` by default.

## Strings

The English defaults are in `defaultAgentStrings`, one object. Change any of them, such as to
another language, with `AgentStringsProvider`; a view of your own reads them with
`useAgentStrings`:

```tsx
<AgentStringsProvider strings={{ send: "Envoyer", thinkingFor: (d) => `Réflexion… ${d}` }}>
  <AgentSessionView state={state} />
</AgentStringsProvider>
```

## Names on iOS and Android

The names follow iOS. The last column is what stream-chat-react's AI components called each
view, for an app moving over; "none" means there is no public view of that name.

| Here                                            | iOS (`StreamAgentsUI`, `StreamAgentsVoice`) | Android (`ui`, `voice`)      | stream-chat-react         |
| ----------------------------------------------- | ------------------------------------------- | ---------------------------- | ------------------------- |
| `AgentSessionView`                              | `AgentSessionView`                          | `AgentSessionScreen`         | `AIConversation`          |
| `AgentSessionComponentFactory`                  | `AgentSessionComponentFactory`              | `AgentSessionComponentFactory` | its `components` prop     |
| `MessageList`, `MessageListActions`             | the same                                    | `MessageList`                | inside `AIConversation`   |
| `UserMessageItem`                               | `UserMessageItem`                           | `UserMessage` slot           | `AIUserMessage`           |
| `AssistantMessageItem`, `AIMessagePartView`     | `AssistantMessageItem`, `AIMessagePartView` | `AssistantMessage` slot, `AIMessageItem` | `AIAssistantMessage`, `AIMessagePart` |
| `StreamingMessageView`                          | `StreamingMessageView`                      | none                         | `StreamingMessage`        |
| `StreamingReasoningView`, `AIThinkingView`      | `StreamingReasoningView`, `AIThinkingView`  | none                         | `AIReasoning`, `AIThinking` |
| `AITypingIndicatorView`                         | `AITypingIndicatorView`                     | none                         | `AITypingIndicator`       |
| `AIReplyActionsView`                            | `AIReplyActionsView`                        | `ReplyActions` slot          | `AIReplyActions`          |
| `AIMessageAttachmentView`                       | `AIMessageAttachmentView`                   | `Attachment` slot            | `AIMessageAttachment`     |
| `AIToolCallView`, `ToolCallsPanel`              | `AIToolCallView`, `ToolCallsPanel`          | `ToolCallsPanel`             | `AIToolCall`              |
| `ToolApprovalCard`                              | `ToolApprovalCard`                          | `ToolApprovalCard`           | `AIToolApprovalCard`      |
| `ToolAuthorizationCard`                         | `ToolAuthorizationCard`                     | `ToolAuthorizationCard`      | `AIToolAuthorizationCard` |
| `SourcesRow`                                    | `SourcesRow`                                | none                         | inside `AIMessageParts`   |
| `popupSignIn`, `completeConnectorSignIn`        | `AIWebAuthentication.signIn`                | none                         | `createPopupAuthorizer`, `completeConnectorSignIn` |
| `SessionErrorState`, `OfflineBanner`            | the same                                    | the same                     | none                      |
| `SuggestionsView`                               | `SuggestionsView`                           | `Suggestions`                | `AISuggestions`           |
| `MessageComposer`, `MessageComposerInputView`   | the same                                    | `MessageComposer`            | `AIMessageComposer`       |
| `MessageComposerState`                          | `MessageComposerState`                      | none                         | `createAIMessageComposerStore` |
| `MessageComposerPickerView`, `ChatOptionsList`  | `MessageComposerPickerViewOptions`, `ChatOption` | none                    | `ChatOptions`, `ChatOptionsList` |
| `SelectedAttachmentsRow`                        | none                                        | none                         | `AttachmentPreview`       |
| `SpeechToTextButton`, `useSpeechToText`         | `SpeechToTextButton`                        | none                         | `useSpeechToText`         |
| `AIMarkdown`, `AIChart`                         | none                                        | none                         | `AIMarkdown`              |
| `AIMarkdownImageUrlProvider`                    | `aiMarkdownImageLoading`                    | none                         | none                      |
| `AIUIHost`, `AIUIView` and the other `AIUI*`    | the same                                    | none                         | the same                  |
| `VoiceView`, `VoiceViewFactory`                 | `VoiceView`, `VoiceViewFactory`             | `VoiceScreen`, `VoiceComponentFactory` | none                      |
| `VoiceIndicator`, `VoiceCaptions`, `VoiceControls`, `VoiceToolApprovalCard` | the same | the same              | none                      |
| `VoiceGlow`, `VoiceWave`                        | `VoiceGlow`, `VoiceWave`                    | `VoiceGlow`, `VoiceWave`     | `VoiceGlow`, `VoiceWave`  |

## Dependencies

Four runtime dependencies, each for something the views draw that the browser has no API for:

| Package                    | Range (locked) | Maintainer                   | Licence | Size, minified and gzipped | Why                                                                                   |
| -------------------------- | -------------- | ---------------------------- | ------- | -------------------------- | ------------------------------------------------------------------------------------- |
| `react-markdown`           | `^10.1.0` (10.1.0) | unified collective (remarkjs) | MIT | 56 kB with `remark-gfm`    | A reply is Markdown; it renders it to React elements without `dangerouslySetInnerHTML` |
| `remark-gfm`               | `^4.0.1` (4.0.1)   | unified collective (remarkjs) | MIT | (in the line above)       | Tables, task lists and strikethrough, which models write and plain Markdown lacks      |
| `react-syntax-highlighter` | `^16.1.0` (16.1.2) | react-syntax-highlighter org  | MIT | 16 kB, then each language | Highlights code blocks; loaded on the first code block, one language at a time         |
| `chart.js`                 | `^4.5.1` (4.6.2)   | Chart.js org                  | MIT | 78 kB                     | Draws the charts a reply can hold (`AIChart`); loaded on the first chart               |

Sizes are of what the package imports, bundled with React left out.

Both lazy ones are split out of the main bundle, so a conversation with no code and no chart
never downloads them. A link or an image a reply names opens only when it is `http`, `https` or,
for an attachment, `blob` or an image, audio or video `data:` URL: that check is the package's
own, with no sanitiser dependency. An image in a reply's Markdown loads only as «Images in
replies» says.

Peers: `react` and `react-dom` 18 or newer, `@stream-io/stream-agents`, `stream-chat` 9 or 10
(the conversation is kept in a Stream Chat channel) and `use-sync-external-store` (which
`@stream-io/stream-agents/react` reads stores with). Optional peers, each needed only by its
entry: `@stream-io/video-client` for `/voice`; `@openuidev/react-lang`, `@openuidev/react-ui`
and `zod` 4.2 or newer for `/openui`, with `zustand`, a peer of `@openuidev/react-ui`; `@a2ui/web_core` and
`@a2ui/react` for `/a2ui`.

## Working on this package

It is part of the repository's Yarn workspace, and builds against `sdks/js/dist`:

```bash
yarn install                 # at the repository root
yarn sdk:build               # build @stream-io/stream-agents, then this package
cd sdks/react
yarn typecheck
yarn test                    # vitest and happy-dom
yarn build                   # dist/: one module per source file, the types, and styles.css
```

The stylesheet is `src/styles/*.css`, joined in name order into `dist/styles.css`.
`00-tokens.css` and `10-components.css` were converted once from stream-chat-react 15.1.0's and
are edited by hand from here on. A test checks that every custom property the stylesheet reads
is defined, but those the voice views set as they animate.

### Releasing

The **Release React SDK** workflow (`release-sdk-react.yml`) publishes to npm, run by hand from
`main` or by a release of the whole repository. It works as the JS SDK's does (see "Releasing" in
`sdks/js/README.md`), with the same rules (`release.config.mjs`) on commits scoped `sdk-react`:
`feat(sdk-react):`, `fix(sdk-react):` and `perf(sdk-react):` move the patch, a breaking change the
minor. A commit scoped `sdk-js` releases only the core. Tags are `sdk-react-v*`. `prepublishOnly`
builds `dist/`, so the core's `dist/` is built first. The `release-sdks` skill has the one-time
npm setup.
