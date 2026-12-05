# internal/metagraph

The one client for Meta's Graph API in the router's Go code. It knows Graph's host and version
(`graph.facebook.com`, v25.0), follows Graph's paging, and reads Meta's error answer. It builds no
HTTP client: its caller passes the connection's own client from `core.Transports.Client`, which
puts the token on each request, checks where the request goes (egress) and moves a connection whose
token Meta refuses. Its caller today is the channel bridge's template read and send
(`../channelbridge/template.go`).

Meta publishes no Go SDK, and a third-party Go library brings its own HTTP client and auth, which
would go around `core.Transports`. So this package is small and our own.

## Flow

```
caller: metagraph.New(transports.Client(ref, scheme), timeout)
Pages(ctx, "<waba_id>/message_templates", query)
  GET https://graph.facebook.com/v25.0/<path>?<query>     each request within timeout
  each answer goes to the caller; it stops after an answer that is not 2xx,
    after an error and when the caller stops
  nextPage(answer): paging.next, https on graph.facebook.com only, access_token dropped,
    a query that cannot be read refused; none: the last page
  past 10 pages with a next page still named: ErrMorePages
Post(ctx, target, body)                     target: the manifest's reply URL; Content-Type JSON
ReadRefusal(body)                           code, error_subcode, fbtrace_id; never Meta's message
```

## Rules

- **The token goes to Graph alone.** The client's transport puts the token on every request, so a
  `paging.next` is followed only over HTTPS on `graph.facebook.com`, with no user info before the host. Meta's paging links repeat the
  request's query (https://developers.facebook.com/docs/graph-api/results), and Graph's own examples
  put the token there as `access_token`. The client sends the token in the Authorization header, and
  Meta's `paging.next` then holds none (a probe of v25.0 on December 3, 2026). An `access_token` in a
  link is still dropped, and a link whose query cannot be read is refused, since `Query()` would drop
  an unreadable pair and that pair could be the token. Check: `go test -run 'TestClientSuite/(TestANextPage|TestATokenInANextPage)' ./internal/metagraph`.
- **An error names the host only.** A failed request's error says the method and the host. It keeps a
  cancelled context or a `net.Error` and replaces any other error (`requestFailure`), since net/http
  quotes an unparsable redirect `Location` in its text, and a token refresh inside the transport can
  return its own `*url.Error` with its URL. Check: `go test -run 'TestClientSuite/TestARequest' ./internal/metagraph`.
- **One read is at most 10 pages, and one answer at most 1 MiB.** Every page is another request
  with the token. 10 is our choice. The 1 MiB is `core.MaxAnswerBytes`, the one cap that `core.Transports` and the
  channel bridge read an answer with too.
- **Meta's message stays out.** `ReadRefusal` keeps `code`, `error_subcode` and `fbtrace_id`. Meta's
  `message` and `error_data.details` can hold a person's text or a URL with a token, so no caller
  logs them or tells them to the model. An answer with no code (a gateway's page) is no refusal.
- **The caller decides what a request means.** The template's name filter, `b.refused` on a refusal,
  the texts for the model and the log throttle live in `channelbridge`.

## Open

- `internal/channels/whatsapp.go` still posts to Graph on its own (v23.0, the line's token, not
  `core.Transports`). Its WhatsApp line moves onto the channel bridge in T62 (AI-921).
- `channelbridge/media.go` looks a photo up on Graph at the URL the connection's manifest resolves
  (`media_lookup`), as the connector media path does for any provider; it does not use this package.

## Tests

From `acceleration/`: `go test ./internal/metagraph`. The bridge's requests end to end:
`go test -tags integration -run 'TestWhatsAppChannelSuite' ./internal/api`.
