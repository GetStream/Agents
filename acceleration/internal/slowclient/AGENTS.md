# internal/slowclient

Limits on HTTP clients that stall, for the servers the router runs in `cmd/router` (the API, peer, pprof, metrics and async-worker health servers) and the usage service in `cmd/usage` (its API and metrics servers).

## API

- `Listener(listener, timeout)` gives each connection a send timeout. A write fails once it has waited `timeout` and the client took none of its bytes, and net/http then closes the connection. The clock restarts each time the client takes some bytes, so a client that keeps reading is not cut. An SSE stream between events and an idle WebSocket are not cut either, since they have nothing to write. A write deadline set by a handler (a WebSocket's per-message one) still applies when it is earlier. Put it under any TLS listener, so it also times what TLS writes on its own.
- A client that frees no buffer space for the whole `timeout` is cut: one that stops reading for that long (a paused player), and one slow enough that its buffer opens only in large steps. On Linux a receive buffer that has grown to 6 MB opens its window again once 1/16 of it is free, so the server sees progress in steps of about 384-576 KB, and at 60 s a client slower than about 6-10 KB/s is cut (measured with a 3 s timeout, a server behind `Listener` and a client in another container: 192 KiB/s was not cut, 128 KiB/s was, after 12 s). With a default 128 KB buffer a step is about 8 KB.
- `UnreadBodies(handler, wait)` sets a read deadline of `wait` once a handler returns without reading its request body to the end. net/http reads up to 256 KiB of such a body before it reuses the connection, and nothing else limits that read. For a body of at most 256 KiB it also turns on full duplex, which makes net/http do that read after the handler returns, not when a large answer starts going out.

## Rules

- **Never set a read deadline on a connection whose request body was read to the end.** net/http then reads the connection in the background to see when the client goes away. A read that times out there cancels the connection's context, and with it every later request on it.
- **The timeouts come from the caller**, with their source in a comment: `cmd/router` uses nginx's `send_timeout` and `client_body_timeout` defaults, 60 s each.
- The sandbox egress proxy has its own copy of the send timeout (`sandbox/egress/answer.go`, `sendDeadline`). On its listener a blind tunnel switches it off once its 200 is written (`untime`), and in a grant's tunnel it logs a stall.

## Tests

From `acceleration/`: `go test -race ./internal/slowclient/ && go test -race -run TestListenerTimeoutsSuite ./cmd/router/`. The send timeout is tested on the fake clock over `net.Pipe`; the bodies and the router's listeners on the real clock.
