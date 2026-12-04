# Official Flutter client for Stream Agents

> Talk to a Stream agent from Flutter: open a conversation, follow it as it happens, answer the
> agent's tool calls on the device, keep the conversation in Stream Chat, and talk to the agent
> out loud over Stream Video.

[![Pub](https://img.shields.io/pub/v/stream_agents.svg)](https://pub.dev/packages/stream_agents)

**Quick Links**

- [Register](https://dashboard.getstream.io/signup/) to get an API key for Stream
- [Agent Skills](https://getstream.io/agent-skills/) to build with Stream from your AI coding agent

## Overview

Stream Agents runs AI agents in Stream's backend. An agent is set up there, with its
instructions, tools and knowledge, and the backend does the rest: it runs the model, and on a
call it joins, listens, answers and speaks. An app opens a conversation with an agent, in
writing or out loud, and shows it to the person. This package is the app's side, for Flutter:
it connects the app to the agent and keeps the conversation in sync. The model and the audio and
video processing run in Stream's backend, not on the device.

It has three parts, all behind one import:

| Part | What it adds |
| --- | --- |
| core | The API client, the session socket, and the conversation as state an app can render. |
| chat | The Stream Chat channel a conversation is kept in, on one shared client, and the transport that shows it with Stream Chat's AI components in one call. |
| rtc | Joining the agent's call over Stream Video, so the conversation can be spoken. |

It ships no conversation views. A conversation shows with Stream Chat's AI components,
[`stream_chat_flutter_ai`](https://pub.dev/packages/stream_chat_flutter_ai), and
`aiConversation(session)` connects them to a session.

## Getting Started

### Add dependency

Add this to your `pubspec.yaml`, using the latest version
[![Pub](https://img.shields.io/pub/v/stream_agents.svg)](https://pub.dev/packages/stream_agents):

```yaml
dependencies:
  stream_agents: ^0.8.0
  stream_chat: ^10.4.0 # for the Channel, Message and client types
  stream_chat_flutter_ai: ^0.3.0 # the conversation's UI
```

Then run:

```shell
flutter pub get
```

### Platform setup

A written conversation needs none. For a call, the app declares the microphone, and the camera
if it lets the agent see.

**Android** (`AndroidManifest.xml`): `RECORD_AUDIO`, `MODIFY_AUDIO_SETTINGS`, `CAMERA`,
`BLUETOOTH_CONNECT`, `INTERNET` and `ACCESS_NETWORK_STATE`.

**iOS** (`Info.plist`): `NSMicrophoneUsageDescription` and `NSCameraUsageDescription`.

See [Stream Video's Flutter setup](https://getstream.io/video/docs/flutter/) for the rest of
what a Stream Video app needs.

### Create the client

Create one `StreamAgents` for the app and reuse it, then say who is signed in with `setUser`.
The token is a Stream user token from your backend, signed with your Stream secret. It is asked
once, then again after a 401 or when Stream Chat or Stream Video say the token expired. The name
and image are what chat and the call show.

```dart
import 'package:stream_agents/stream_agents.dart';

final agents = StreamAgents(apiKey: 'your_api_key');
agents.setUser(
  const StreamUser(id: 'jlahey', name: 'Jim Lahey'),
  token: () => yourBackend.agentToken(),
);
```

Call `setUser` again when somebody else signs in, `setGuest(guest)` to act as a guest, and
`clearUser()` to sign out.

### Start a conversation

```dart
final session = await agents.agent('support').sessions.create();
await session.responses.create('What are your opening hours?');
```

`sessions.create` opens the session and follows it: it returns once the socket is open, so the
device's tools are answered from the first turn. `SessionOptions(startVoice: true)` puts the agent
on the session's call instead of holding it in writing. `chat()` and `voice()` are the same call
with `startVoice` false and true, and `voice()` always follows the session, since the call's
transcript and tools are what it is for.

`SessionOptions(watch: false)` opens it without a socket, for a caller reading and writing turns
over HTTP alone: no tool is declared, turns go in through `responses.create` and are read back
from `responses.items`, and `interrupt`, `events` and `addTools` throw a `StateError`.

`session.conversation` is a `LiveValue<Conversation>`: the current transcript and what the
agent is doing, plus a stream of every change. A widget renders it with a `StreamBuilder`:

```dart
StreamBuilder<Conversation>(
  stream: session.conversation.stream,
  initialData: session.conversation.value,
  builder: (context, snapshot) {
    final turns = snapshot.requireData.turns;
    return ListView(children: [for (final turn in turns) Text(turn.text)]);
  },
);
```

A socket that drops is opened again by itself, carrying on after the last event it read, and so
is one gone quiet, a phone that lost or changed its network, and one let go after 10 seconds in
the background. Meanwhile `session.isConnected` is false and `session.failure` null, and the
transcript, `events()` and the tools carry on once it is back. Both are `LiveValue`s: show
"reconnecting" while `isConnected` is false with no failure, and why it stopped when `failure`
is set, which happens only when the router refuses the socket for good.

### Give the agent a tool that runs on the device

```dart
final lookup = AgentTool(
  name: 'lookup_order',
  description: "Look up one of the caller's orders by its order number.",
  parameters: AgentTool.strings({'order_id': 'the order number'}, required: ['order_id']),
  run: (arguments) async => orders.find('${arguments['order_id']}'),
);

final session = await agents.agent('support').sessions.create(SessionOptions(tools: [lookup]));
```

The agent only sees what the tool returns. A tool that throws tells the model it failed, in the
error's message (a `StateError`'s without "Bad state:"), cut to 1,024 characters.

A call the router stops waiting for, because its timeout passed or the person interrupted it, is
cancelled, as is every call still running when the session closes, detaches, is deleted or loses
its socket. What the tool returns after that is not sent. `AgentTool.isCancelled` says so, and
`AgentTool.cancelled` completes then, for the tool to end what it waits on:

```dart
run: (arguments) async {
  final response = await client.send(
    http.AbortableRequest('GET', uri, abortTrigger: AgentTool.cancelled),
  );
  return response.stream.bytesToString();
},
```

Dart has no reflection, so to read the arguments into a class of your own, give the tool its
`fromJson`. The model is still shown `parameters`; arguments that do not read, such as a missing
one, tell the model the tool failed, as a `run` that throws does:

```dart
class WeatherLookup {
  WeatherLookup.fromJson(Map<String, Object?> json) : location = json['location']! as String;
  final String location;
}

final weatherLookup = AgentTool.typed<WeatherLookup>(
  name: 'weather_lookup',
  description: 'Look up the current weather for a location',
  parameters: AgentTool.strings({'location': 'a city or region'}, required: ['location']),
  fromJson: WeatherLookup.fromJson,
  run: (lookup) => weather.today(lookup.location),
);
```

A running session takes more tools, such as the ones a card shown in it brings, and gives them
back. The model is offered the change from the next turn, once the reply in progress and its tool
calls have finished, so never wait for either from inside one of the session's own tools:

```dart
await session.addTools([reserveTable]);
await session.removeTool('reserve_table');
```

A name the session already has is refused: remove it first, then add the new tool.

## Showing the conversation

`aiConversation(session)` makes the `AIConversation` of a session for Stream Chat's AI
components: the messages as the router keeps them, each reply with its steps and the whole of
its thinking, what the agent is doing while it works, and what the person asks sent to the
session, photos included. It opens the session's channel first, and throws if it can't.

```dart
final conversation = await aiConversation(session);

Column(
  children: [
    Expanded(child: AIConversationView.conversation(conversation: conversation)),
    ChatComposer.conversation(conversation: conversation),
  ],
);
```

Dispose of the conversation when the screen goes; closing the session stays yours. Replies are
rated, not written again or edited, since the router can't rewind a conversation. `signIn:` opens
a connector's sign-in page and says whether the person connected their account; without it, the
person is not offered to sign in.

An incognito session shows from its socket, gone once it closes. To set the conversation up
further, make it from `AgentTransport.open(session)` yourself, with `transport.approver()` as its
approver. `AgentTransport.images(files)` makes the photos a question is asked with, for an app
that asks the session itself.

## Keeping the conversation in Stream Chat

A text or voice session is kept in a Stream Chat channel unless it is incognito.
`session.chat()` returns that channel, so an app can render the conversation with
`stream_chat_flutter_ai` or read it with `stream_chat`. It is not watched yet.

```dart
import 'package:stream_chat/stream_chat.dart' as stream;

final stream.Channel channel = await session.chat();
await channel.watch();
```

The channel opens on the app's own client when it hands one over, connected as the same user:

```dart
agents.useChat(yourChatClient);
```

Otherwise the SDK connects a `StreamChatClient` with the agents' API key, user and token the
first time a session asks, and reuses it for that user's sessions on the same `StreamAgents`.
Signing out (`clearUser` or `forgetGuest`), or `setUser` with another user, disconnects the
client the SDK connected for the last user, and so does `agents.disconnect()`; the same user with
a new token keeps it. The app's own is left alone.

An approval card tapped in that channel is answered with
`session.decideShown(shown, allowed: allowed)`, where `shown` is
`session.shownToolCall(channel.state!.messages, toolCallId)`. `shownToolCall` reads the call
only from a reply the agent wrote, still waiting and asking this user, since anybody in the
channel can post a card, and an allowed call runs with the arguments it shows.

Asking an incognito session for its channel throws a `ConfigurationException`, since it keeps
none.

Show an incognito session from its socket instead: `session.turnMessages` is the conversation in
the channel's shape. Read it again whenever `conversation`, `approvals` or `isConnected` changes:

```dart
final session = await agents.agent('support').chat(const SessionOptions(incognito: true));

for (final message in session.turnMessages) {
  final parts = AIMessagePart.parseAll(message.steps); // stream_chat_flutter_ai
  // For each part with a reasoning step, message.reasoning[part.id] is its whole thinking.
}
```

### Following the agent's reasoning

The router stores only the start of each reasoning step. `LiveReasoning` puts the whole of it
back together from the live `message.updated` events:

```dart
final reasoning = LiveReasoning();
channel.client.on(stream.EventType.messageUpdated).listen((event) {
  if (event.message case final message?) reasoning.read(message);
});

// The thinking of reasoning step r1 of a reply, so far:
final text = reasoning[(message: replyId, step: 'r1')];
```

## Talking out loud

A voice session puts the agent on a Stream Video call. `VoiceSession` joins this device to the
same call, so the conversation is spoken.

```dart
final voice = await VoiceSession.start(agents, agent: 'support');
await voice.join();
```

`voice.call`, `voice.isMuted`, `voice.isCameraEnabled` and `voice.failure` are `LiveValue`s: the
call once joined, whether the device is muted, whether the camera is on, and why joining or a
change failed. The app draws the call's controls over them, with `setMuted`, `setCameraEnabled`
and `end`.
`voice.session` is the `AgentSession`, with the same transcript as a written conversation. To show
the agent while it talks, use `AIVoiceGlowView` or `AIVoiceWaveView` from `stream_chat_flutter_ai`,
with `voice.agentState`: connecting until this device has joined, then speaking, listening or
thinking.

A chat moved onto its call with `session.startVoice()` joins it on the chat's own session, so
its tools and approvals stay on one socket:

```dart
await session.startVoice();
final voice = VoiceSession.of(session);
await voice.join();
```

`voice.leave()` leaves the call. It ends a session this device started with `start`, lets go of
one it attached to with `attach`, and leaves one handed over with `of` as it was, still
followed. `voice.end()` leaves the call and ends the session, however it came.

### Let the agent look through the camera

```dart
await voice.join(camera: true); // or later: await voice.setCameraEnabled(true);
```

With the camera on, when the agent's vision skill asks what the camera shows, the session
answers with pictures of the call's own video, taken then, as JPEGs. Nothing is taken until the
agent asks. To show the video, render the participants of `voice.call.value` with
`stream_video_flutter`.

### The Stream Video client

The call is joined on the app's own client when it hands one over, connected as the same user:

```dart
agents.useVideo(yourStreamVideo);
```

Otherwise the SDK connects a `StreamVideo` with the agents' API key, user and token the first
time a session joins, and reuses it for that user's calls on the same `StreamAgents`.
Signing out (`clearUser` or `forgetGuest`), or `setUser` with another user, disconnects the
client the SDK connected for the last user, and so does `agents.disconnect()`; the same user with
a new token keeps it. The app's own is left alone.

## Main types

- `StreamAgents` - the client: `agent(name)`, `sessions`, `guestUser`, `setUser`, `setGuest`,
  `clearUser`, `useChat`, `useVideo`, `disconnect`
- `AgentSession` - one conversation: `responses`, `conversation`, `events()`, `decide`,
  `addTools`, `removeTool`, `fork`, `update`, `chat`, `close`, `delete`
- `Conversation`, `Turn`, `ConversationState` - the transcript and what the agent is doing
- `LiveValue<T>` - a current value and a stream of its changes, with no state-management package
- `AgentTool`, `ToolOutput` - tools the agent can call on the device
- `Sessions`, `Responses` - past conversations and their turns
- `SessionOptions` - tools, memory, time zone, incognito and the other settings for a session
- `LiveReasoning` - an agent's reasoning, put back together from the channel's live updates
- `VoiceSession` - the call, and its state as `LiveValue`s
- `AgentsException` - what a failed call throws: `RouterException`, `TransportException` and
  the others, and the `FellBehindException` a listener of `events()` gets when it falls behind

## License

Apache License 2.0. See [LICENSE](LICENSE).
