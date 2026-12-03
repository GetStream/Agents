# internal/slowclient

Limits on HTTP clients that stall, for the servers the router runs in `cmd/router`: the API, peer, pprof, metrics and async-worker health servers.

## API

- `Listener(listener, timeout)` gives each connection a send timeout. A write fails once it has waited `timeout` with the client taking none of its bytes, and net/http then closes the connection. The clock starts with each write and starts again each time the client takes bytes, so a slow but steady reader, an SSE stream between events and an idle WebSocket are not cut. A write deadline a handler sets (a WebSocket's per-message one) still applies when it is earlier. Put it under any TLS listener, so it also times what TLS writes on its own.
- `UnreadBodies(handler, wait)` gives a request whose handler did not read its body to the end a read deadline of `wait` once the handler returns. net/http reads up to 256 KiB of such a body before it reuses the connection, and nothing else limits that read. It turns on full duplex for a body of at most 256 KiB, so net/http does that read after the handler returns, not when a large answer starts going out.

## Rules

- **Never set a read deadline on a connection whose request body was read to the end.** net/http then reads the connection in the background to see the client go away, and a read that times out there cancels the connection's context, and with it every later request on it.
- **The timeouts come from the caller**, with their source in a comment: `cmd/router` uses nginx's `send_timeout` and `client_body_timeout` defaults, 60 s each.
- The sandbox egress proxy has its own copy of the send timeout (`sandbox/egress/answer.go`, `sendDeadline`), which also switches off for a blind tunnel and reports a stall.

## Tests

From `acceleration/`: `go test -race ./internal/slowclient/ && go test -race -run TestListenerTimeoutsSuite ./cmd/router/`. The send timeout is tested on the fake clock over `net.Pipe`; the bodies and the router's listeners on the real clock.
