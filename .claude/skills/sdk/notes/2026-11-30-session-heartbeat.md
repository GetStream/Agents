The session events socket (`/v1/agents/sessions/{id}/events`) takes `heartbeat=true`. A socket that asks for it is sent `{"type": "heartbeat", "interval_ms": 10000}` every `interval_ms` from when it opens, whatever else it is sent. The spec gains only the query parameter and the socket's description: frames are not generated types in any SDK, so nothing regenerated reads it.

Why: a browser answers the router's WebSocket control pings itself and never shows them to the page. A page whose network went away without a close (a laptop sleeping, a change of wifi) keeps a socket that looks open until TCP gives up, which can take minutes. A frame the page reads on a schedule lets it notice within seconds.

What the frame is and is not:

- **No `cursor`.** A heartbeat belongs to the socket, not the session: it is not kept among the 256 frames a session keeps for a socket that resumes, and is never sent again to one. Keep the last cursor of the frames that carry one; a heartbeat does not move it.
- **Written by the node holding the socket**, whether it runs the session or relays it from another node. It proves the hop between the client and the router, the one a browser cannot see. Behind it, the relaying node closes the socket with 1011 when the node running the session gives the watcher back, or has not answered for 90 seconds (it crashed, or lost Redis). It is asked every 30 seconds, so the close comes within 2 minutes of the node going away. A socket that keeps beating but carries nothing else for longer than that is not a case to handle: treat 1011 as a drop and resume.
- **The interval is the router's.** Use `interval_ms` from the last heartbeat, and 10 000 ms before the first one arrives.

What a client SDK should do:

- **JavaScript** (`sdks/js/src/session.ts`): dial with `heartbeat=true` alongside `resumable=true`. Any frame read, heartbeat or not, restarts a timer of two to three intervals; when it fires, treat the socket as dropped: close it and hand it to the resume loop (`watch` → `redial`, not on `main` yet) with the same `cursor` and `request_id` it gives any other drop, under a cause of its own (for example `heartbeat_timeout`) in `session.connection`'s `reconnecting` state. Stop the timer while the socket is closing and while the page is offline. This is what the `online` and `visibilitychange` listeners in `reconnect.ts` cannot catch: a network that died while the tab stayed visible and the OS still reports online. Ignore the `heartbeat` frame otherwise: it is not an event an app sees.
- **Swift, Kotlin, Dart:** their WebSocket stacks can send or see pings (`URLSessionWebSocketTask.sendPing`, OkHttp's `pingInterval`), so they can tell a dead socket without this. Asking for heartbeats is still the cheaper way to detect one on a phone that changed network, once they resume their session sockets as JavaScript does.
- **Go and the server-side SDKs:** need no heartbeat. They see the control pings, and a server's network does not sleep.

Every relayed socket, heartbeat or not, is now closed with 1011 when the node running its session goes quiet. Before, it stayed open and silent for good. No SDK resumes its session socket yet: as of this note, JavaScript's `failureOf` (`sdks/js/src/socket.ts`) turns a 1011 into a `SocketClosedError` that ends the session, and Go has no resume path either. So today such a socket ends the session with an error about 2 minutes after its node went away, where before it hung. The resume loop that JavaScript is getting (`watch` → `redial`) must treat 1011 as a drop to resume, as it does 1012, and so must any SDK that adds one.

The dispatch socket (`/v1/dispatch`) has no heartbeat yet; `dispatch.connection` in JavaScript has the same blind spot.
