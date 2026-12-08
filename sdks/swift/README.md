# Swift SDK

One iOS package for talking to an agent from a phone. `StreamAgentsCore` (`core/`) is the
generated client, the session socket and the conversation state, the Stream Chat channel a
text conversation is kept in, and `AIAppearance`, the colors, fonts, icons and texts every view
here is drawn with. It depends on `stream-chat-swift` 5.17+ (`StreamChat`) and the
`StreamCore` and `StreamCoreUI` it stands on. `StreamAgentsVoice` (`voice/`) is `VoiceSession`,
which joins the agent's call over Stream Video, and the views that show a voice agent
(`VoiceView`, `VoiceIndicator`, `VoiceCaptions`, `VoiceControls`, `VoiceGlow`, `VoiceWave`). It is the only module that depends on
`stream-video-swift` (`StreamVideo`). `User` and `RawJSON` are StreamCore's, and
`import StreamAgentsCore` brings them in.

The views are `StreamAgentsUI` (`ui/`): Stream Chat's AI components on this SDK's own types,
which render what the router writes into a conversation: the reply streaming in, each round of
the model's reasoning, each tool call, and the question a tool asks before it runs.
`AgentSessionView(state:)` and `MessageList(state:)` show an `AgentSessionState`. A reply's generated UI is drawn by
`StreamAgentsOpenUI` and `StreamAgentsA2UI`, one product per format, so an app links only the
ones its agent writes.

iOS 15 is the floor. `AgentSession` and `VoiceSession` are `ObservableObject`s, so a view holds
one with `@StateObject` or `@ObservedObject`, and observing a `VoiceSession` follows its
conversation too. It is iOS only, because Stream Video is and Stream Chat's macOS build does
not compile under Swift 6.

An app adds it with Swift Package Manager from this repository,
`https://github.com/GetStream/Vision-Agents.git`, and takes the `StreamAgentsCore` product,
`StreamAgentsUI` for the views, and `StreamAgentsVoice` too if it talks to an agent on a call. An
app that only writes to an agent takes `StreamAgentsCore`, and `StreamAgentsUI` if it shows the
conversation, and does not compile or link Stream Video. SwiftPM still downloads
`stream-video-swift` for it, since the package declares it. Its
manifest is the `Package.swift` at the root of the repository, the only place SwiftPM looks, and
its versions are the repository's `v` tags, which release the Python packages too. The tags from
before the first one with Swift in it (0.7.0 or later) have no manifest, so keep them out of the
range. SwiftPM clones the whole repository the first time, about 300 MB, and only fetches what
is new after that. The examples reach the package by path, so they build against the checkout.

## Using them

```swift
import StreamAgentsCore
import StreamChat   // for Token

let agents = StreamAgents(apiKey: "your_api_key")
agents.setUser(User(id: "jlahey")) { completion in
    Task {
        do { completion(.success(try Token(rawValue: try await yourBackend.agentToken()))) }
        catch { completion(.failure(error)) }
    }
}

// In writing. No call is joined, nothing is transcribed or spoken. It opens watched: the
// socket is open when this returns, so session.turns grows as the reply streams in, the
// session's tools run here, and every event is on session.events(), a stream of its own for
// each caller (`for try await event in session.events()`).
let session = try await agents.agent("myagent").sessions.create()
let turn = try await session.responses.create("What are your opening hours?")
// session.responses.items(responseID: turn.id) reads back what the agent did.

// Or with no socket at all: ask, then read the turn back.
var unwatched = SessionOptions()
unwatched.watch = false
let quiet = try await agents.agent("myagent").sessions.create(unwatched)
let asked = try await quiet.responses.create("And on Sundays?")
// quiet.say(...) and the rest of what needs the socket throw AgentsError.configuration.

// Out loud, with `import StreamAgentsVoice`. The agent joins a call and so does this device.
let voice = try await VoiceSession.start(agents: agents, agent: "myagent")
await voice.join()

// Or a chat moved onto its call, on the chat's own session and socket.
try await session.startVoice()
let onCall = try VoiceSession(session)
await onCall.join()

// The Stream Chat channel the session is kept in.
let channel = try await session.chat()
```

`StreamAgents(apiKey:)` reaches Stream's hosted router in the nearest healthy region; pass `url:` for another router. To pin one
region, pass `url: try Backend.regionURL("europe-west4")`. The token
comes from a closure because your backend mints it and it expires: it is asked for once, then
again after a 401. The closure is Stream Chat's `TokenProvider`, so the one you hand
`ChatClient.connectUser` works here as it is; naming its `Token` needs `import StreamChat`. The key goes in the query string and the token in the `Authorization`
header, never in a URL. A router running locally with nothing in front of it is reached by
customer id instead: `StreamAgents(url: URL(string: "http://localhost:8080")!, customerID: "acme")`.

Stream is set up once. The key, the user and the token from `setUser` are the one identity for
the router, Stream Chat and Stream Video, so `join()` and `chat()` need nothing more. Each
builds one client per key and user, connected as that user and shared by every session, and
asks for a fresh token when Stream says the one it has expired. `agents.disconnect()` closes
them; closing a session does not. An app that already has a `ChatClient` or a `StreamVideo`
hands it over instead, and it is used rather than a second one, and never disconnected here:

```swift
agents.use(chatClient)
agents.use(streamVideo)   // from StreamAgentsVoice
```

One connected as somebody other than the user `setUser` named is refused, and so is one still
connected once no user is set, as after signing out: it can only be the last user's. Beside a customer id,
`apiKey:` is Stream's alone: the router is still reached by customer id, and chat and video
connect with the key.

### Showing a conversation

`AgentSessionState` is one session's conversation, made for a screen, and `StreamAgentsUI` shows it:

```swift
import StreamAgentsUI

@StateObject var state = AgentSessionState.create {
    try await agents.agent("myagent").sessions.create()
}

AgentSessionView(
    state: state,
    suggestions: ["Summarize today's notes", "What can you help with?"]
)
```

For voice calls (with `StreamAgentsVoice`), use `VoiceView(state: state.voice)` or a standalone
`VoiceState.create { try await VoiceSession.start(agents: agents, agent: "myagent") }`.

A text session is kept in its channel, which the router writes: the person's message, then the
reply, marked `ai_generated`, with `generating` true until it is done and its steps as
attachments in the order they happened. `state.messages` are the channel's messages as
`AIMessage`s: each reply with its steps, the whole of each round of its thinking, cited sources
(`MessagePart.Source`), and, while it is written, the UI the session's socket streamed for it.
`state.status` says what the agent is doing before the reply shows anything; `createResponse` asks
with `session.responses.create` (encoding attached photos at up to 1280 pixels and audio clips up
to 8 MiB), and `interrupt()` stops the agent. `decideTool` answers a tool that asks first, reading
the call from the agent's own reply, and a state made with `signIn`
(`AIWebAuthentication.signIn(callbackURLScheme:)`) offers connector sign-ins (and
`retryToolAuthorization(_:)` retries expired or failed ones). `AgentSessionState.create` opens the
session itself, or on the first message when `startsImmediately: false`.

Drop-in UI components in `StreamAgentsUI` include `AgentSessionView`, `MessageList`,
`UserMessageItem`, `AssistantMessageItem`, `MessageComposer`, `MessageComposerState`,
`SuggestionsView`, `ToolCallsPanel`, `ToolApprovalCard`, `ToolAuthorizationCard`,
`SessionErrorState`, `OfflineBanner`, and `SourcesRow` (`AIAppearance` lives in
`StreamAgentsCore`; `VoiceView`, `VoiceViewFactory`, `VoiceIndicator`, `VoiceCaptions`,
`VoiceControls`, `VoiceToolApprovalCard`, `VoiceGlow`, and `VoiceWave` live in
`StreamAgentsVoice`). Customize chat rendering with `AgentSessionComponentFactory` and composer
slots with `MessageComposerFactory`. Ones that read the channel themselves do it the same way. A step keeps only the opening of its
reasoning. The whole of it comes with the reply's live updates, a window at a time, and
`LiveReasoning` puts it back together: read every `MessageUpdatedEvent` into it, from
`chatClient.eventsController()`, and look a step up by its reply and its id: every reply numbers
its steps from `r1`. `LiveUI` puts the UI the socket streams on the reply being written.

A session from `sessions.create` is watched already, so its socket runs this phone's tools.
`agents.chat(...)` opens one the same way, held in writing, and `agents.voice(...)` opens a
`VoiceSession`, as `VoiceSession.start` does; both take the same `SessionOptions`.

A chat moved onto its call with `session.startVoice()` is joined with `VoiceSession(session)`,
which throws `AgentsError.configuration` while voice is off. It is the chat's own session, so
its socket goes on running the tools and holding `approvals`, and is resumed as a text session's
is. What `leave()` does to the session depends on how the voice session came: one from `start`
is closed, ending it; one from `attach`, which follows the session on a socket of its own, stops
following it and leaves it running; one from `VoiceSession(session)` is left as it was, still
followed, since the chat goes on. `end()` closes it in every case. A router from before #2845
sends the session the `left` of the agent voice moved it off, so right after `startVoice()` its
`state` reads `.ended` until the next event: run the router from #2845 on, or do not take that
for the call ending.

A session's socket that drops is opened again by itself and carries on after the last event
it read, a call's too: `isConnected` is false meanwhile, and `events()` reads on. That covers the router
restarting, a connection that went quiet (the router's healthchecks stopped coming), and the network
going, where it waits for the network to come back. In the background the socket is kept for as
long as iOS gives the app to finish what it was doing, then let go, and opened again when the app
comes back; a session on a call keeps it. A question the router stopped
answering on its way down is asked once more, which a conversation kept in Stream Chat shows as
the person's message a second time. It stops when the session ends, or for good when the router
refuses it back, which `failure` says. A call's socket also stops when the router goes down,
which takes the call with it, or once the call ended while the socket was away.

An incognito session has no channel, so `chat()` throws, and `AgentSessionState` shows it
from its socket in the same shape: one reply per question with its steps and the whole of each
round of thinking. A call waiting in `approvals` shows its question on its step, for the
session's user:

```swift
var options = SessionOptions()
options.incognito = true
let session = try await agents.agent("juno").sessions.create(options)
let state = AgentSessionState.fromSession(session)
```

### A tool that runs on the phone

The agent runs in the backend; a tool you give it runs here. That is the point — it can read
what only the device knows, and the agent only ever sees the answer.

```swift
let lookup = AgentTool(
    name: "lookup_order",
    description: "Look up one of the caller's orders by its order number.",
    parameters: .strings(["order_id": "the order number"], required: ["order_id"]),
    executor: .client,
    displayTitle: "Looking up your order"
) { arguments in
    await Orders.local.find(arguments["order_id"]?.stringValue ?? "")
}

// Watched once it returns: the socket is what carries tool calls to this device.
let session = try await agents.agent("myagent").sessions.create(SessionOptions(tools: [lookup]))
```

`executor: .client` shows the people in a persistent conversation that a device is running it,
and `displayTitle` is what the reply's tool attachment says it is doing.

### A tool that shows the model a picture

Return a `ToolOutput` to answer with pictures beside the words, each a data URI or an https URL:

```swift
let snapshot = AgentTool(name: "photograph_room", description: "Take a photo of the room.") { _ in
    ToolOutput(
        text: "the room, just now",
        images: [ImageSource(url: "data:image/jpeg;base64," + jpeg.base64EncodedString())])
}
```

On a call the router hands the pictures to the agent's `vision` skill. In a chat, which has no
such worker, a model that sees images is shown them itself, with its next reply alone; one that
reads only text is told the tool failed. One socket message holds at most 5 MB, so shrink a
photo first.

### Showing the agent the camera

On a call, turn the camera on and the agent can look through it:

```swift
await voice.join(camera: true)          // or later: await voice.setCameraEnabled(true)
```

The camera is the back lens. Its frames are sampled twice a second through the call's video
filter, which leaves each one as it was, and the last four seconds are kept. When the agent's
`vision` skill needs to see, the router asks for what the camera showed at the moment the
question was taken (`get_video_frames`), and `voice.session` answers with those frames. Nothing
is declared as a tool, so the model is never offered it, and a camera turned off forgets what it
showed. The agent needs the `vision` skill, and the call a subagent to run it on. The call's video
filter is this one, so an app's own is replaced while the camera is on.

### A tool that asks first

Give a tool an `approval` and each call waits for the person whose message it answers, in
`session.approvals`, until `decide` answers it. Allowed, the tool runs; declined, it never does,
and the model is told so.

```swift
let refund = AgentTool(
    name: "issue_refund",
    description: "Refund an order to the card it was paid with.",
    parameters: .strings(["order_id": "the order", "reason": "why"], required: ["order_id", "reason"]),
    approval: .init(title: "Refund this order?", reasonArgument: "reason", allowTitle: "Refund")
) { arguments in
    try await Refunds.issue(arguments["order_id"]?.stringValue ?? "")
}
```

The call's step carries the question, and `MessageList(state:)` asks it for the session's
user and answers with their choice. On a call screen that does not show the conversation,
`state.voice.pendingApproval` (`StreamAgentsVoice`) is the call waiting: show it with `ToolApprovalCard` and answer
with `state.voice.decideTool(_:allowed:)`, or read `session.approvals` and answer with
`session.decide(_:allowed:)` in views of your own.
The router addresses a client tool's question to the install the message came from, which a
device cannot name yet, so declare a tool that asks first with the default executor.

### Finding old conversations

Lists page by cursor: pass a page's `nextCursor` back as `cursor` for the next one.

```swift
let sessions = agents.agent("myagent").sessions
let page = try await sessions.query(
    filter: .or([.projectID("a"), .projectID("b")]),      // or .projectIDIn(["a", "b"])
    sort: [.pinned, .lastMessageAt()],                      // the pinned ones first
    limit: 20)
let next = try await sessions.query(
    filter: .or([.projectID("a"), .projectID("b")]), sort: [.pinned, .lastMessageAt()],
    limit: 20, cursor: page.nextCursor)                     // page.hasMore says whether to ask
let found = try await sessions.search("pricing", filter: .projectID("a"))

try await session.update(title: "Pricing questions")      // nil leaves a field as it is
try await sessions.update(page.items[0].id, title: "Old pricing")

try await session.pin()                                     // session.session.pinnedAt says when
try await sessions.unpin(page.items[0].id)                  // by id, for one read back from a query

try await sessions.close(page.items[0].id)                  // stops it, keeps the transcript
try await sessions.delete(page.items[0].id)                 // and this deletes it
```

A filter is a `SessionFilter`, which is sent as the router reads it: `.projectID` and
`.projectIDIn` match a project, `.agent` an agent by name, and `.and` and `.or` put up to 10
filters together, nested at most 3 deep. From `agent(...).sessions` every query is narrowed to
that agent, whatever the filter says at its top. The sort is `[.lastMessageAt()]` when left
out, most recently answered first; `.lastMessageAt(ascending: true)` turns it round, and
`.pinned` comes first and may be followed by `.lastMessageAt`. A cursor only continues the
filter and sort it came from. `search` takes the same filter and no sort, since it lists the
best match first. A pin does not move a conversation in the `lastMessageAt` order, and
`update(pinned:)` pins or unpins along with a rename. A device cannot filter by user or filter
or sort by review score: it only ever sees its own conversations, and reviews are for a backend.

### Looking something up

`search` is the one routed modality a device may reach, because a question and its answer are
one round trip and the answer is for whoever asked. The router comes from the client, and which
model answers is the router config's to say, not the call's:

```swift
let router = agents.router(config: "healthcare")   // routers/healthcare/router.yaml holds the target
let found = try await router.search("perioperative antibiotic guidance")
```

### Going back, and branching off

`rewind` takes back every turn after the one kept, so the next message carries on from there.
`fork` branches a new session off one instead, leaving the original as it was. A turn's id is
the `id` of a `Response`, not the `turnID` a socket event carries:

```swift
let turns = try await agents.sessions.responses(session.id).list().items
try await agents.sessions.responses(session.id).rewind(to: turns[0].id)
let branch = try await session.fork(ForkOptions(responseID: turns[0].id))
```

Follow the fork with `sessions.attach(_:)`. It keeps the parent's overwrites, or runs on the
config it names: models are the backend's to choose, and the router refuses a device that names them.

A session, typed or spoken, is kept in Stream Chat unless it is `incognito`, and a conversation
kept there cannot be rewound, since its transcript would bring the turns back; fork it at the response
instead. An open `AgentSession` keeps the transcript it
already showed, so reload it from `responses` after a rewind.

### Reminders

An agent with `scheduling.enabled` in its config can schedule tasks for the user it talks to.
The app lists them and does what a person does with a reminder; making one, and what the agent
is told when it comes due, is the backend's:

```swift
let page = try await agents.scheduledTasks.list()
try await agents.scheduledTasks.update(page.items[0].id, next: .in("PT15M"))   // snooze
try await agents.scheduledTasks.pause(page.items[0].id)
```

A task runs on the user's clock. A session is opened in the device's zone, `TimeZone.current`,
which the router remembers as the user's; `options.timezone` names another, and nil sends none.
A device whose zone has no IANA name, only an offset, sends none rather than one the router
would refuse.

### Guests

Somebody can talk to an agent before they sign up. Keep the guest in a store, so the next
launch is the same guest with the same history rather than a second one with none:

```swift
let store = FileGuestStore(url: URL.applicationSupportDirectory.appending(path: "guest.json"))
let guest = try await agents.guestUser(GuestOptions(name: "Ada"), store: store)
agents.setUser(guest)
```

A remembered guest whose token has expired comes back as the same guest with the refresh secret
the store keeps beside it. It works once, so the store keeps what each answer hands back; one
lost or already spent gets a new guest. A guest passed to `setUser` is renewed the same way once
the router refuses their token, so an app left running past the day a token lasts carries on.
`GuestOptions(fresh: true)` is a "not me" button, and `forgetGuest(store:)` is signing out.
With no user set the guest is asked for anonymously; a router that admits no anonymous callers,
Stream's hosted one for now, throws `.configuration`, and your backend mints the guest instead.

### When the app has a type of the same name

The module is `StreamAgentsCore` and its client `StreamAgents`. That matters only when the app
has a type of its own named like one of the SDK's, such as `Session`, `Page`, `Response`,
`Router`, `Agent` or `Turn`: the app's type wins everywhere in its own module, and the module's
name picks the SDK's. An app that wrote its own `AgentMessage` and `AgentTransport`, as the
quickstart had it before 0.9.0, keeps building on them.

```swift
struct Session { /* the app's own */ }

let page: StreamAgentsCore.Page<StreamAgentsCore.Session> = try await agents.sessions.query()
```

## What is deliberately not here

The router is server-side only by default: a handful of operations are marked
`x-client-accessible` in the spec and everything else answers a device 403. This SDK uses
twenty-two of them, and `generate.py` fails if the filter names anything the spec does not open —
which is what stops it growing a method that only ever fails.

What that leaves out, and where it went instead:

| Not here | Ask your backend for |
| --- | --- |
| Writing a config, defining skills, ingesting knowledge | The agent id, which is all the app needs |
| A Stream user token | The token `setUser` is handed, which also joins calls and opens chat |
| Moving a guest's history onto the account they signed up with | Nothing: the backend that authenticated them does it |
| What was said on an earlier call, the call records | Whatever of it the app should see |
| Transcription, a voice, a model on their own | Nothing: a pipeline of your own is a backend |

[`examples/voice_agents/swift_demo`](../../examples/voice_agents/swift_demo) shows both halves:
`configure/` writes the agent and `backend/` signs the user's Stream token.

Every request and socket handshake sends `Authorization: Bearer <jwt>`: the user's own token, or,
against a local router with no proxy in front, an unsigned token naming the app and the user
(kind `authenticated`, or `anonymous` with no user). A socket also offers the token as a
subprotocol.

**Somebody else's conversation.** A session belongs to whoever opened it, so `sessions.query()`
only ever lists this caller's own and `sessions.attach(_:)` does not find one opened elsewhere. On a
deployment verifying tokens, that boundary is the `user_id` the token names; a caller with no
token is anonymous, and an anonymous claim to a signed-in user's name reaches nothing.

## Regenerating the client

The spec at [`acceleration/api/openapi.yaml`](../../acceleration/api/openapi.yaml) is the
source of truth. The generated Swift is committed, like the Python and Go clients, so building
needs no code generation and no build-tool plugin to be trusted in Xcode.

```bash
uv run sdks/swift/generate.py --check   # does the filter agree with the spec, is the client up to date?
uv run sdks/swift/generate.py           # regenerate
```

The generator is the one Stream Chat and Stream Video generate their clients with, in
`tools/openapi` of the `chat` repository, so regenerating needs that repository checked out
beside this one (`../chat`) and Go. Its `DefaultAPI` and models run on StreamCore's
`DefaultAPITransport` and `DefaultAPIClientMiddleware`, which `Backend.swift` implements.

A spec change to the client part fails the `swift` CI job until the client is regenerated, and
only someone with access to the private `chat` repository can. Check `chat` out at the commit
in `core/generated.json`'s `generator` field before you regenerate, unless you mean to move the
generator. The check's rules are tested: `uv run --no-project --with pytest --with pyyaml pytest
-c /dev/null --rootdir=sdks/swift --confcutdir=sdks/swift sdks/swift/test_generate.py`.

The generated code is `internal`, and every type crossing the public API is hand-written in
`Models.swift`. That is what lets the spec churn without breaking anybody: a field added to
`Session` is a generated field nobody outside the module can see until it is wrapped.

One request body is hand-written too. The generator drops a field that is a string or an object,
which is every condition a session filter has, so the generated `SessionFilterPayload` keeps only
`$and`, `$or` and `text`. `SessionFilter` and `SessionQueryBody` in `Models.swift` encode the
query instead, and it is sent over the generated client's own request path.

Websockets are not generated — OpenAPI stops at the upgrade — so `SessionSocket.swift` is
hand-written against the contract in
[`acceleration/internal/api/sessionws.go`](../../acceleration/internal/api/sessionws.go).

## Tests

The package is iOS only, so the tests run on a simulator rather than with `swift test`, from
the root of the repository. One test target covers both modules, through the scheme Xcode makes
for the whole package:

```bash
xcodebuild test -scheme stream-agents-Package -destination 'platform=iOS Simulator,name=iPhone 17 Pro'
```

`DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer` is needed whenever
`xcode-select -p` points at `/Library/Developer/CommandLineTools`, which has no simulator.

The conversation's state machine is a value type (`Conversation`), so what a stream of frames
means for a transcript is tested on real router frames with no network and no mocks. Frames are
quoted verbatim from `frameOf`, so a change to the wire format on that side fails here.

Against a running router:

```bash
TEST_RUNNER_VISION_AGENTS_URL=http://localhost:8080 TEST_RUNNER_VISION_AGENTS_CUSTOMER_ID=examples \
  xcodebuild test -scheme stream-agents-Package -destination 'platform=iOS Simulator,name=iPhone 17 Pro'
```

That enables `LiveTests`, which creates a real session, asks the model something and waits for
a tool call to come back. `xcodebuild` hands a variable to the tests without its `TEST_RUNNER_`
prefix. Without `VISION_AGENTS_URL` they are skipped, which is the Swift answer to
`@pytest.mark.integration`.

`PostureTests` checks offline that every operation in the generated client is one the spec
marks `x-client-accessible`. Against a router in `api_key` mode (set up as in the
[JavaScript README](../js/README.md#working-on-this-package)) it also checks that a device token
is refused minting call and chat tokens, claiming a guest and reading configs. The same
`xcodebuild` invocation, with `TEST_RUNNER_INTEGRATION_ROUTER_KEY` and
`TEST_RUNNER_INTEGRATION_ROUTER_SECRET`.

`VoiceSession` and `chat()` are wrappers over Stream's SDKs, and are built rather than tested;
what they share is in `Backend` and tested there (`StreamCredentialsTests`).
