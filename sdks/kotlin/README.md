# Kotlin SDK

Android libraries for talking to an agent from an Android app, split so apps only pull in
the Compose chat UI or WebRTC voice stack they actually use:

| Module | Artifact | Package | What it ships |
| --- | --- | --- | --- |
| `:core` | `io.getstream:stream-agents-android-core` | `io.getstream.agents.android.core` | Headless client: HTTP, socket, sessions, responses, conversation `StateFlow`, tools, guests, scheduled tasks, router search, Stream Chat channel. **No** Compose, **no** WebRTC, **no** `RECORD_AUDIO`. |
| `:ui` | `io.getstream:stream-agents-android-ui` | `io.getstream.agents.android.ui` | Jetpack Compose chat UI and state (`AgentSessionState`, `AgentSessionScreen`, `MessageList`, `MessageComposer`, `AIMessageItem` (Markdown/LaTeX), tool cards, `StreamAITheme`). Depends on `:core`. **No** WebRTC, **no** `RECORD_AUDIO`. |
| `:voice` | `io.getstream:stream-agents-android-voice` | `io.getstream.agents.android.voice` | Real-time voice over Stream Video/WebRTC (`VoiceSession`, `VoiceAgentState`, `VoiceState`, `AgentVoiceScreen`, `VoiceGlow`, `VoiceWave`, `rememberVoiceState`). Depends on `:core` and `stream-video-android-core`, and declares `RECORD_AUDIO`. |
| `:openui` / `:a2ui` | `io.getstream:stream-agents-android-openui` / `-a2ui` | `io.getstream.agents.android.openui` / `.a2ui` | OpenUI and A2UI renderers (`OpenUIRenderer`, `A2UIRenderer`) for the generative UI host (`AIUIHost`) in `:ui`. Depend on `:ui`. |

All of them need `minSdk 24` and `compileSdk 37`, which is what Stream's SDKs require.

The SDK and Stream Chat are published to Stream's Maven repository rather than Maven Central:

```kotlin
dependencyResolutionManagement {
    repositories {
        google()
        mavenCentral()
        maven("https://stream-io-repo.com")
    }
}

dependencies {
    implementation("io.getstream:stream-agents-android-core:<version>")
    // Optional: Jetpack Compose chat UI (no WebRTC)
    implementation("io.getstream:stream-agents-android-ui:<version>")
    // Optional: real-time voice over WebRTC + Compose voice UI
    implementation("io.getstream:stream-agents-android-voice:<version>")
}
```

## Using them

```kotlin
val agents = StreamAgents(apiKey = "your_api_key")
agents.setUser(User(id = "jlahey")) { yourBackend.agentToken() }

// In writing. No call is joined, nothing is transcribed or spoken. It returns with the
// socket open, so the conversation is already being watched.
val chat = agents.agent("docs").sessions.create()
chat.responses.create("What are your opening hours?")
// chat.conversation is a StateFlow: the question shows at once, the turns grow as the reply
// streams in, and its state says what the agent is doing.

// The Stream Chat channel the conversation is kept in.
val channel: ChannelClient = chat.chat(context)

// Its messages, as Stream Chat's state keeps them, live and after a reconnect. Hold the flow
// while the conversation is shown; ChatClient's loadOlderMessages(cid, 30) pages back into it.
val state: StateFlow<ChannelState?> = chat.channelState(context, viewModelScope)

// Out loud. The agent joins a call and so does this device.
val voice = VoiceSession.start(context, agents, options = SessionOptions(agent = "docs"))
voice.join()

// Or the chat moves onto its call, on its own session: leaving the call leaves the chat going.
chat.startVoice()
val onCall = VoiceSession.of(context, chat)
onCall.join()

// Signing out: forgets the user, so nothing more is done for them, detaches their live
// sessions (each socket closes and its tools stop answering; the conversations stay on the
// router) and closes the Stream Chat and Video clients the SDK built.
agents.clearUser()
agents.disconnect()
```

`StreamAgents(apiKey = ...)` reaches Stream's hosted router in the nearest healthy region; pass `url` for another router. To pin one
region, pass `url = Backend.regionUrl("europe-west4")`. A local router running in `noauth` mode
(`ROUTER_AUTH_MODE=noauth` and `DEVELOPMENT=true`) is reached with `appId` (or its alias
`customerId`) and optional `organizationId`:
`StreamAgents(url = "http://localhost:8080", appId = "acme", organizationId = "org-1")`. Pass
`apiKey` beside it and the key is Stream's alone, so chat and video connect on a local router too.

An app targeting SDK 37 reaches a router on the local network (the emulator's `10.0.2.2`, or a
Mac on the same Wi-Fi) only with `android.permission.ACCESS_LOCAL_NETWORK`, declared in the
manifest and asked for at runtime. Without it the connection times out rather than failing.

Stream is set up once. The key, and the user and token `setUser` is given, are what the router,
Stream Chat and Stream Video all connect with. Nothing connects when the user is set: the first
session to ask for `chat()` or `join()` builds the client, and every session after it shares
that one, so the user is one connection and one presence to Stream however many conversations
are open. Leaving a call or closing a session disconnects nothing. Signing out (`clearUser` or
`forgetGuest`), or setting another user, disconnects the clients built for the last one, and so
does `agents.disconnect()`. It also detaches every session still following a conversation for
the last user, as `detach()` does: the socket closes, `conversation` stops changing and the
tools stop answering, while the conversation stays on the router. The same user with a new
token keeps all of it. The next user's clients open once those are gone, waiting no longer
than the `OkHttpClient`'s connect and read timeouts for one that is still opening.

An app that already has a `ChatClient` or a `StreamVideo` hands it over, connected as the same
user, and it is used instead of a second one and never disconnected here:

```kotlin
agents.use(ChatClient.instance())
agents.use(StreamVideo.instance())
```

Both are one per process on Android. One the app built without handing it over is used if it is
connected as the user `setUser` named, and refused otherwise, rather than replaced.

The agent is named rather than configured, and nothing here mints a token. Both are the same
fact: writing configs and minting tokens are server-side only, so the app is told which agent it
talks to and is handed the user's token by its own backend.

`AgentSession` owns a coroutine scope and `close()` ends it, so the usual home is a `ViewModel`
that closes it in `onCleared`. Closing stops the session and keeps what it recorded and
remembered; `detach()` lets go of it without stopping it, for a screen that only follows a
conversation others are watching too; `delete()` (or `agents.sessions.delete(id)`) deletes it,
turns and memories included. Always do one of the three: nothing ends a session for you, and
one that is dropped keeps its socket open, opened again when it drops, and
stays a watcher on the router until the session ends or the process does.

A session's socket that drops, because the network went, the app was in the background or
the router restarted, is opened again by itself and carries on after the last event it read.
One that went quiet counts as dropped too: it asks for the router's healthchecks, and once one
has come, three of their intervals (30 seconds) with nothing read is a lost connection.
Give the client a context, `StreamAgents(url = ..., context = applicationContext)`, and it also
watches the network: the socket is let go of when the network goes, no attempt is made until it
is back, and the first after it is at once. One moving to another network, such as from Wi-Fi to
cellular, is let go of and opened again at once on the new one. It needs `ACCESS_NETWORK_STATE`, which the library's
manifest brings. It watches the app too: once the app is in the background the socket is kept
for 10 seconds, so a reply in flight can finish, then let go of, and opened again as soon as the
app is back. That goes for a session started while the app is already in the background, such
as from a push or a worker, too. A session moved onto a call keeps its socket in the background.
Meanwhile `isConnected` is false, `failure` stays null, `events()` collects on, approvals wait
and tools keep running. A tool's result is kept until the router says the call settled, and sent
again on the socket that comes back, so one written into a connection that was dropping is not
lost. Opening the socket again is tried at once, then at waits growing to 25 seconds, each a
random point in its second half so phones dropped together don't all ask at once, with no time
limit. The waits start over only once a socket stayed open 10 seconds, so a router that takes it
and closes it at once is asked again less and less often. A question the router stopped answering on its way down is asked once more, which a
conversation kept in Stream Chat shows as the person's message a second time. It stops when
the session ends, when it is closed or detached, or for good when the router refuses it back,
which `failure` says. A call's socket is opened again too, once a look at the session says the
call is still on, but not when the router closes it on its way down (1012), which takes the call
with it and which `failure` says.

The channel from `chat(context)` is what Stream Chat's AI components show: the reply
streaming in, its reasoning and tool calls, and the approvals waiting on the person. On a call,
`voice.call` is the Stream `Call` that Stream Video's Compose views render.

An approval card tapped in that channel is answered with
`chat.decide(chat.shownToolCall(messages, toolCallId) ?: return, allowed)`. `shownToolCall` reads
the call only from a reply the agent wrote, still waiting and asking this person, since anybody
in the channel can post a card, and an allowed call runs with the arguments it shows.

An `incognito` session has no channel, so `chat(context)` throws. Show it from its socket
instead: `chat.turnMessages` is a `Flow` of the conversation in the same shape, one
`TurnMessage` per question and reply, each reply's rounds of thinking and tool calls as steps
for `AIMessagePart.parts`, rounds numbered `r1`, `r2` across the reply, the whole of each round
in `reasoning`, its UI under `customData["ai_ui"]`, and a call waiting in `approvals` shown
`awaiting_approval` for the user `setUser` named:

```kotlin
val chat = agents.agent("docs").chat(SessionOptions(incognito = true))
chat.turnMessages.collect { messages ->
    for (message in messages) {
        val parts = AIMessagePart.parts(message.steps.map { it.type to it.fields })
        // reasoningText(step) is message.reasoning[step.id]
    }
}
```

`chat.conversation`'s turns hold the same as `Turn.steps` (`TurnStep.Reasoning`,
`TurnStep.ToolCall`) and `Turn.isDone`, folded from the socket's `reasoning_delta` and
`tool_call.*` frames. A `TurnStep.ToolCall` holds its call's latest `ToolCallState`: running,
waiting for the person or how it ended, with its title, progress and custom data.
`turn.toolCalls` is a turn's calls in the order the agent made them, for a view under a reply. A round of thinking is timed from when the model was asked or
went on after writing, not from its first words.

There is no `say`: the router takes it only from a backend and refuses it from an end user's
device (`server_side_only`), so have the agent speak fixed words from your backend.

`sessions.create` opens a conversation and watches it. `SessionOptions(startVoice = true)` puts
the agent on the session's call as well; `agents.agent("docs").chat(...)` and `.voice(...)` are
the same call with `startVoice` false and true, and `.voice(...)` always watches, since the call's
transcript and tools are what it is for. `SessionOptions(watch = false)` opens one with no
socket and declares no tools: its turns go through `responses.create` and come back from
`responses.items()`, and `interrupt`, `decide` and `addTools` throw
`AgentsException.Configuration`. The router's row is `.session` either way.

### Remembering the user

`memory` has the agent remember the user `setUser` named: what it learned about them before is
recalled in this session, and what it learns here is kept for their next one. It is always that
user's; a device recalls nobody else's, and an `incognito` session remembers nothing.

```kotlin
val chat = agents.agent("docs").sessions.create(
    SessionOptions(memory = SessionOptions.Memory(filter = mapOf("topic" to "billing"))),
)
```

`filter` narrows what is recalled with your own labels and never widens it past the user;
`appId` narrows it to one of your apps sharing a memory account. Both only narrow: a device may
set them or leave them out, so neither keeps the user's other memories out of reach. Memories a
user must not reach across groups, such as workspaces, need a user id per group, which your
backend names. Left null, nothing is remembered.

`timezone` names the user's zone, which the phone knows and the router does not, so the agent
reads "at six" in it and remembers it for the scheduled tasks that follow. Left out, it is the
phone's own zone, `TimeZone.getDefault().id`, when the phone names it the IANA way; a phone set
to a bare offset such as `GMT+05:30` sends none, since the router would refuse it. A zone you
name is sent as it is, and `null` sends none:

```kotlin
SessionOptions(timezone = "Europe/Amsterdam")
SessionOptions(timezone = null)
```

### A tool that runs on the phone

The agent runs in the backend; a tool you give it runs here. That is the point: it can read
what only the device knows, and the agent only ever sees the answer.

```kotlin
val lookup = AgentTool(
    name = "lookup_order",
    description = "Look up one of the caller's orders by its order number.",
    parameters = AgentTool.strings(mapOf("order_id" to "the order number"), required = listOf("order_id")),
) { arguments -> orders.find(arguments["order_id"]?.jsonPrimitive?.content.orEmpty()) }

val chat = agents.agent("docs").sessions.create(SessionOptions(tools = listOf(lookup)))
```

Or let a `@Serializable` class be the arguments and their schema. A property with no default
that is not nullable is required, `@SerialName` names it, and `@AgentTool.Describe` tells the
model what it is. Arguments that do not decode tell the model why, as a tool that throws does:

```kotlin
@Serializable
data class WeatherLookup(@AgentTool.Describe("a city or region") val location: String)

val weatherLookup = AgentTool.typed<WeatherLookup>(
    name = "weather_lookup",
    description = "Look up the current weather for a location",
) { args -> weather.today(args.location) }
```

Tools are answered inside `AgentSession` whether or not anybody collects `events()`, and a
`tool_cancel` cancels the coroutine running one. `displayTitle` is what the people in the
conversation see while it runs, and `executor = AgentTool.Executor.Client` shows the call as
waiting on the person's device.

A tool that throws is reported to the model, because the model is mid-sentence waiting for it and
can only say something useful if it is told. What it is told is the error's message, cut to 1,024
characters, so a tool may throw words meant for it. The model may repeat them to the person and
the conversation keeps them, and an error from a library a tool calls can name an internal host, a
table or a value from a record. To pass on only the words you wrote, throw those as an error of
your own and say something plain for anything else:

```kotlin
class ToolError(message: String) : Exception(message) // thrown with words meant for the model

agents.onToolError = { call, error -> if (error is ToolError) error.message.orEmpty() else "${call.name} failed" }
```

It covers every session of that `StreamAgents`, and a hook that throws tells the model only that
the tool failed.

A running conversation can be given more tools and have them taken back, such as the ones a card
shown in it brings:

```kotlin
chat.addTools(listOf(reserveTable))
chat.removeTool("reserve_table")
```

The router waits for the reply in progress and every call it made to finish, and the model is
offered the change from the next turn, so never call either from inside one of the session's own
tools. A name the session already has is refused with a 409: to change a tool, remove it and add
it again. The tools added are that session's alone, and only a session this device opened takes
them.

### A tool that shows the model a picture

Declare it with `AgentTool.withPictures` and return a `ToolOutput` to answer with pictures beside
the words, each a data URI or an https URL:

```kotlin
val snapshot = AgentTool.withPictures("photograph_room", "Take a photo of the room.") {
    ToolOutput(
        text = "the room, just now",
        images = listOf(ImageSource("data:image/jpeg;base64," + Base64.encodeToString(jpeg, Base64.NO_WRAP))),
    )
}
```

On a call the router hands the pictures to the agent's `vision` skill. In a chat, which has no
such worker, a model that sees images is shown them itself, with its next reply alone; one that
reads only text is told the tool failed. One socket message holds at most 5 MB, so shrink a
photo first.

### Showing the agent the camera

On a call, `voice.join(camera = true)` or `voice.setCameraEnabled(true)` lets the agent look
through the phone's back camera, with nothing declared. While the camera is on, what the call
publishes is sampled twice a second and the last eight frames kept; when the agent's `vision`
skill asks what the camera showed, `voice.session` answers with the frames taken at or before
the moment of the question, or says the camera showed nothing in the last five seconds, so the
agent asks the person to show it again. Turning the camera off forgets them.

The frames come through `call.videoFilter`. A filter the app set there, or Stream Video's
moderation blur, keeps running underneath, so what the agent sees is what the call publishes.

### Finding a conversation again

Lists come a page at a time. `query` takes a `filter`, a `sort`, a `limit` (up to 200, 25 when
left out) and a `cursor`. Pass a page's `nextCursor` back as `cursor`, with the same filter and
sort, for the next one:

```kotlin
val sessions = agents.agent("docs").sessions

val first = sessions.query(limit = 20)
val next = first.nextCursor?.let { sessions.query(limit = 20, cursor = it) }

// one project, or either of two
val health = sessions.query(filter = SessionFilter.ProjectId(eq = "health"))
val either = sessions.query(
    filter = SessionFilter.Or(SessionFilter.ProjectId("health"), SessionFilter.ProjectId("billing")),
)

// pinned conversations on top, then the most recent message first
val pinnedFirst = sessions.query(
    sort = listOf(SessionSort(SessionSortField.Pinned), SessionSort(SessionSortField.LastMessageAt)),
)

val found = sessions.search("billing", filter = SessionFilter.ProjectIdIn(listOf("health", "billing")))
```

A filter is one of `SessionFilter.ProjectId(eq)`, `SessionFilter.ProjectIdIn(values)` (1 to 50
projects), `SessionFilter.Agent(eq)`, or `SessionFilter.And(...)` and
`SessionFilter.Or(...)` over 1 to 10 of them, nested up to 3 deep. `toJson()` is what goes on
the wire: `{"$or": [{"project_id": {"$eq": "health"}}, {"project_id": {"$eq": "billing"}}]}`.
From `agents.agent("docs").sessions` the list is always narrowed to that agent. Only ever the
signed-in user's own conversations come back.

A sort is a list of `SessionSort(field, direction)`, `direction` being -1 for descending (the
default) or 1 for ascending. Leaving it out is the most recent message first. The orders the
router takes are `LastMessageAt` either way, and `Pinned` alone or followed by `LastMessageAt`.
Best match first is `search`'s own order, as it is the only one a text search takes. A cursor is
only good with the sort it came from.

`search` finds conversations by title, description, project and agent name, best match first.
It takes the same `filter`, `limit` and `cursor` and no sort.

`update` renames a conversation or relabels it, `chat.update(title = "Billing")` on an open one
and `sessions.update(id, title = "Billing")` on one that ended. A device may change `title`,
`description`, `custom` and `pinned` and nothing else; models and voice are your backend's.

`chat.pin()` and `chat.unpin()` pin an open conversation, `sessions.pin(id)` and
`sessions.unpin(id)` any of the user's, and `update(pinned = true)` does the same alongside a
rename. A pinned session carries `pinnedAt`, null otherwise. Pinning does not move a
conversation in the most-recent-message order; sort by `Pinned` to put them on top.

### Looking something up

`search` is the one routed modality a device may reach, because a question and its answer are
one round trip and the answer is for whoever asked:

```kotlin
val found = agents.router(config = "healthcare").search("perioperative antibiotic guidance")
```

The router comes from the client, never from a constructor of its own, and which model answers
is set in the `healthcare` router config rather than in the call.

### Going back, and branching off

`rewind` takes back every turn after the one kept, so the next message carries on from there.
`fork` branches a new session off one instead, leaving the original as it was. A turn's id is
the `id` of an `AgentResponse`, not the `turnId` a socket event carries:

```kotlin
val turns = chat.responses.list().items
chat.responses.rewind(turns[0])
val branch = agents.sessions.resume(chat.fork(ForkOptions(responseId = turns[0].id)).id)
```

A session, typed or spoken, is kept in Stream Chat unless it is `incognito`, and a conversation
kept there is rewound there too: the later turns are hidden in the channel and kept as a branch that can be
brought back. An open `AgentSession` keeps the transcript it already showed, so reload it from
`responses` after a rewind.

### Reminders

An agent with `scheduling.enabled` in its config can schedule tasks for the user it talks to.
The app lists them and does what a person does with a reminder; making one, and what the agent
is told when it comes due, is your backend's:

```kotlin
val tasks = agents.scheduledTasks
val task = tasks.list(ScheduledTaskQuery(state = ScheduledTask.State.Active)).items[0]
task.nextRunAt?.let { due ->
    // Snooze: 15 minutes past the run still to come.
    tasks.update(task.id, next = ScheduledTask.Next.After((due - Clock.System.now() + 15.minutes).toIsoString()))
}
tasks.pause(task.id)
val runs = tasks.runs(task.id)
```

A device moves a run only later: `next`, or a new `schedule`, that lands before the run still to
come is refused with a 400 whose code is `interval_too_short`, and so is `next` on a task with no
run to come. So a snooze is counted from when the run is due, not from now.

`update` also replaces the schedule, the title, where an occurrence is delivered (`deliverTo`,
empty for the conversation alone) and the quiet hours (both ends empty clears them); `resume`
starts a paused or failed task again and `delete` cancels it. A task runs on the user's clock,
so a schedule's `at` is a local time in the task's zone.

### Guests, and who this device is

```kotlin
val guest = agents.guestUser(GuestOptions(name = "Ada"), FileGuestStore(File(noBackupFilesDir, "guest.json")))
agents.setUser(guest)
```

The stored guest is reused on the next launch rather than minting a second one with an empty
history. Once its token expires the refresh secret stored beside it brings back the same guest;
it works once, so the store has to keep what each answer hands back. A guest passed to `setUser`
is renewed the same way once the router refuses their token, so an app left running past the day a
token lasts carries on. With no user set the guest is asked for anonymously; a router that admits no anonymous
callers, Stream's hosted one for now, throws `AgentsException.Configuration`, and your backend
mints the guest instead. Against a router with an api key, `setUser(user, TokenProvider)` is asked for a token
when one is needed and again after a 401, never on every request.

An app that kept its guest in `filesDir` moves the file before the first `guestUser`, so the
guest carries over and its secret stops being backed up:

```kotlin
val old = File(filesDir, "guest.json")
val kept = File(noBackupFilesDir, "guest.json")
if (old.exists() && !kept.exists()) {
    old.copyTo(kept)
    old.delete()
}
val guest = agents.guestUser(GuestOptions(name = "Ada"), FileGuestStore(kept))
```

## What is deliberately not here

The router is server-side only by default: a handful of operations are marked
`x-client-accessible` in the spec and everything else answers a device 403. This SDK uses twenty-four
of them plus the event socket, and `generate.py` fails if the list names anything the spec does
not open.

| Not here | Ask your backend for |
| --- | --- |
| Writing a config, syncing a folder, dispatching agents | The agent's name, which is all the app needs |
| A token for the user | The token `setUser` is given, which the router, Chat and Video all take |
| Moving a guest's history onto the account they signed up with | Nothing: the backend that authenticated them does it |
| Changing a session's models or voice | Your backend, which has the Go or Node SDK's `update` |
| Interrupting over HTTP | Nothing: `interrupt()` goes over the socket |
| Making a scheduled task, changing its instructions, or running one by hand | Your backend, acting for the user |

Every HTTP request sends `Authorization: Bearer <jwt>` (with `?api_key=` in `api_key` mode), and
every session socket handshake also offers `Sec-WebSocket-Protocol: stream-agents.v1,
stream-auth.<jwt>`. The token is the user's own JWT, or—against a local router running
`ROUTER_AUTH_MODE=noauth` with `DEVELOPMENT=true`—an unsigned token (`{"typ":"JWT"}`, `alg` unset,
empty signature) naming `app_id`, optional `organization_id`, and the user (`kind` `authenticated`
with `user_id`, or `anonymous` with no user). Credentials never go in the socket's query string.

## Regenerating the models

The spec at [`acceleration/api/openapi.yaml`](../../acceleration/api/openapi.yaml) is the source
of truth. The generated models are committed and `internal`; every public type is hand-written
in `core`, so a field the spec adds is invisible until it is wrapped.

```bash
uv run sdks/kotlin/generate.py --check   # does the list still agree with the spec?
uv run sdks/kotlin/generate.py           # regenerate, with openapi-generator in Docker
```

## Building and testing

Everything runs in Docker; nothing is installed on the host. The Gradle cache is a host
directory rather than a volume, so a second run starts warm.

```bash
cd <repo>

# unit tests against a real loopback router, no mocks, and the release builds
docker run --rm --platform linux/amd64 -u root -v "$PWD":/repo \
  -v ~/.cache/stream-agents-kotlin/gradle-android:/gradle-home -e GRADLE_USER_HOME=/gradle-home \
  -w /repo/sdks/kotlin cimg/android:2026.08.1 \
  ./gradlew :core:testDebugUnitTest :core:apiCheck :core:assembleRelease :ui:testDebugUnitTest :ui:assembleRelease :voice:testDebugUnitTest :voice:assembleRelease

# the same, plus the live tests against a running router
docker run --rm --platform linux/amd64 -u root -v "$PWD":/repo \
  -v ~/.cache/stream-agents-kotlin/gradle-android:/gradle-home -e GRADLE_USER_HOME=/gradle-home \
  -e VISION_AGENTS_URL=http://host.docker.internal:8091 -e VISION_AGENTS_CUSTOMER_ID=examples \
  -w /repo/sdks/kotlin cimg/android:2026.08.1 ./gradlew :core:testDebugUnitTest

# the same, plus a device token's 403s against a router in api_key mode
docker run --rm --platform linux/amd64 -u root -v "$PWD":/repo \
  -v ~/.cache/stream-agents-kotlin/gradle-android:/gradle-home -e GRADLE_USER_HOME=/gradle-home \
  -e INTEGRATION_ROUTER_URL=http://host.docker.internal:8099 \
  -e INTEGRATION_ROUTER_KEY=vak_live_… -e INTEGRATION_ROUTER_SECRET=vas_live_… \
  -w /repo/sdks/kotlin cimg/android:2026.08.1 ./gradlew :core:testDebugUnitTest
```

`StreamClientsTest` is what keeps a second Stream connection from being opened: sessions asking
at once share one client, the app's own is used and left connected, and `disconnect` closes only
what was built. `PostureTest` drives every operation the SDK has against the loopback router and
fails if any is one the spec does not mark `x-client-accessible`. `KeyedRouterPostureTest` runs
only with `INTEGRATION_ROUTER_KEY` set; the router it needs is set up as in the
[JavaScript README](../js/README.md#working-on-this-package).

The unit tests are plain JVM tests, run by the Android Gradle plugin with no emulator.
`cimg/android` publishes no arm64 image, hence `--platform linux/amd64`.

## Releasing

`.github/workflows/publish-sdk-kotlin.yml` publishes `io.getstream:stream-agents-android-core`,
`io.getstream:stream-agents-android-ui`, and `io.getstream:stream-agents-android-voice`
to `https://stream-io-repo.com` with each release of the repository, and from `release-kotlin-*`
branches, whose `version` in `gradle.properties` must match the branch:

- **With the repository:** publishing a GitHub release tagged `vX.Y.Z` or `X.Y.Z` publishes
  `X.Y.Z` from the tagged commit, whatever `gradle.properties` says, and tags the commit
  `sdk-kotlin-vX.Y.Z`. The commit must be on `main`. Nothing is published for a pre-release, for
  another tag (`sdk-js-v*`, `sdks/go/v*`, `X.Y.Z-rc.1`), or when `X.Y.Z` is not newer than the
  last release or already published. A pre-release made a release later publishes nothing.
- **A snapshot:** push a branch named `release-kotlin-X.Y.Z-SNAPSHOT` that sets
  `version=X.Y.Z-SNAPSHOT`. Each push publishes `X.Y.Z-<yyyyMMddHHmm>-SNAPSHOT`, which expires
  after 7 days. `X.Y.Z` must be newer than the last release.
- **A Kotlin-only release,** such as a patch between releases of the repository: open a pull
  request to `main` from `release-kotlin-X.Y.Z` that sets `version=X.Y.Z`. It fails unless `X.Y.Z`
  is newer than the last release and not already published. Merging it publishes the release and
  tags the commit `sdk-kotlin-vX.Y.Z`. It makes no GitHub release.

Other merges into `main` publish nothing, even one that sets a new `version`: only the merge of a
pull request from a `release-kotlin-X.Y.Z` branch publishes. If a release merge's run says nothing
is published, re-run all its jobs: the lookup of its pull request can lag right after the merge.

The last release is the highest `sdk-kotlin-v*` tag.
