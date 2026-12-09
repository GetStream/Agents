# Working on the Swift SDK

How the package is built, generated and tested. Using it is in the [README](README.md).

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
