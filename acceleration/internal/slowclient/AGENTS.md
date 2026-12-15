# internal/slowclient

Limits on HTTP clients that stall, for the servers the router runs in `cmd/router` (the API, peer, pprof, metrics and async-worker health servers) and the usage service in `cmd/usage` (its API and metrics servers).

## API

- `Listener(listener, timeout)` gives each connection a send timeout. Each attempt to write gets `timeout` from its start. If an attempt reaches its deadline after the kernel took some of its bytes into the send buffer, the next attempt gets a fresh `timeout`; if it took none, the write fails and net/http closes the connection. So within one write, a client is cut between one and nearly two timeouts after the kernel last took bytes; a handler that pauses between writes delays the cut by its pause. An SSE stream between events and an idle WebSocket are never cut, since they have nothing to write. A write deadline set by a handler (a WebSocket's per-message one) still applies when it is earlier. Put it under any TLS listener, so it also times what TLS writes on its own.
- A client is cut when a write attempt that starts on a full send queue gets nothing in for the whole `timeout`: one that stops reading for that long (a paused player) is cut, and one that keeps reading but frees less than about a third of the server's send buffer per `timeout` can be. The limit is mainly the server's send queue, which drains as the client's ACKs arrive: Linux wakes a writer blocked on a full send buffer only once about a third of the queue has drained, while an attempt that starts with space free takes bytes at once. The threshold is an estimate that depends on how large the send buffer has grown. On loopback it grows to about 4 MB, and a client reading 3.2 MB/s left writes waiting 450-500 ms (AI-4865), so the risk is near 25 KB/s at 60 s. With a 3 s timeout and a client in another container on the same host, 192 KiB/s was not cut and 128 KiB/s was, after 12 s: a step of 384-576 KiB, a third of a send buffer of about 1.2-1.7 MB, so near 6-10 KB/s at 60 s for that buffer. On a real network the send buffer usually stays at tens to hundreds of KB, so by the same rule around 0.1-5 KB/s (not measured), except for a client that read fast first and slowed down later, which keeps the larger buffer.
- `UnreadBodies(handler, wait)` sets a read deadline of `wait` once a handler returns without reading its request body to the end. net/http reads up to 256 KiB of such a body before it reuses the connection, and nothing else limits that read. For a body of at most 256 KiB it also turns on full duplex, which makes net/http do that read after the handler returns, not when a large answer starts going out.

## Rules

- **Never set a read deadline on a connection whose request body was read to the end.** net/http then reads the connection in the background to see when the client goes away. A read that times out there cancels the connection's context, and with it every later request on it.
- **The timeouts come from the caller**, with their source in a comment: `cmd/router` uses nginx's `send_timeout` and `client_body_timeout` defaults, 60 s each.
- The sandbox egress proxy has its own copy of the send timeout (`sandbox/egress/answer.go`, `sendDeadline`). On its listener a blind tunnel switches it off once its 200 is written (`untime`), and in a grant's tunnel it logs a stall.

## Tests

From `acceleration/`: `go test -race ./internal/slowclient/ && go test -race -run TestListenerTimeoutsSuite ./cmd/router/`. The send timeout is tested on the fake clock over `net.Pipe`; the bodies and the router's listeners on the real clock.
