Router changes the JavaScript API review found the SDKs cannot make alone. Written for the router refactor; nothing here is done.

- **One runner per client tool call.** Every watcher with the user's seat is sent `run: true` (`session/session.go` `askTool`, `seat.go`), so two tabs or devices both run a client tool; only the first result is kept. Elect one, or let a watcher name its device. A fresh watcher is sent again only calls awaiting approval, and `DecideCommandTool` takes a second approval of the same call.
- **A verified flag on a tool call's user.** For an anonymous token `user.id` is a header the caller chose (`auth/auth.go`), and `conversation.custom` is whatever the session's creator wrote, yet the SDK docs present both as facts a tool can authorize on.
- **An idempotency key on `POST /v1/spend/limits/grants`.** A caller retrying after a timeout grants twice.
- **A drain frame on the dispatch socket.** A worker that is stopping cannot ask to be passed over: `rejected` drops the call rather than reassigning it, so the JS worker keeps serving while its hosted calls finish.
- **Proof of the guest on `POST /v1/agents/guests/claim`.** It takes a bare guest id; the SDK now verifies the guest's token first, but the endpoint should require it.
- **An error, not a new guest, for a spent refresh secret.** Two tabs racing within the 30 s replay grace still turn one into a new guest, and a tab slower than that clears the guest's secrets. A 409 would let a client read the store again.
- **Refuse two workers hosting one tool name with different schemas.** The first schema is what the model sees and the call goes to the least busy host, which matters in a rolling deploy.
- **Sessions with no acting user.** One opened with a server credential and no `X-Stream-User-Id` has no owner, so per-user limits, listing and connections skip it.
- **The hosted proxy.** What it does with a token whose `exp` is null, with `X-Stream-User-Id` beside a server credential, and with the query string of a socket URL (a browser's token) in its logs was not checked: `acceleration/gateway` has no source here.
- **`EXAMPLE_BASE_URL`.** The SDKs (Go, Rust, PHP, JS) and `streamedge/demo.go` read an unprefixed variable to choose the host a signed token is sent to in a query string. A `STREAM_`-prefixed name would be harder to set by accident.
