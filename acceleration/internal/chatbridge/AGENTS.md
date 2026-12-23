# internal/chatbridge

ChatBridge (protocol's `bridge/v1`): the gRPC service Chat shards call to hand the router staff activity on bridged thread channels. It accepts and queues events; `internal/channelbridge` sends them to WhatsApp.

## Flow

```
Chat shard -> Google load balancer (checks Chat's client certificate, sets x-stream-client-spiffe-id)
  -> h2c on chat.bridge_addr                          Server (chatbridge.go)
    allowed     the SPIFFE id must be one of chat.bridge_callers, else PERMISSION_DENIED;
                none at all is UNAUTHENTICATED; the health service needs none
    validDelivery  idempotency_key, app_id > 0 and channel_cid, else INVALID_ARGUMENT
    Apps        an app this router does not serve is IGNORED
    bridged     a channel that is not a thread channel of that app is IGNORED
    onChannel   freeze, unfreeze and delete are recorded on the thread and ACCEPTED here;
                any other event of a closed channel is IGNORED; a delete is remembered 3 days
    dedupe      deliveryKey (app, channel, event type, key): seen in 3 days is DUPLICATE
    queue       chatbridge:deliver task under that key, then the key is recorded: ACCEPTED
  -> Worker (worker.go), on the async runtime
    sends each event through channelbridge.Bridge; UserDeleted erases the user's bridge rows
```

## Rules

- The config refuses `chat.bridge_addr` without `chat.bridge_callers`, and a Server with no callers refuses every call, so a missing setting fails closed.
- Errors returned to Chat are fixed texts. Logs carry ids, never message text or the caller's id when it is refused.
- A handler that panics answers INTERNAL (`recovered`); the router keeps serving.
- UNAVAILABLE means Chat retries; ACCEPTED, DUPLICATE and IGNORED end Chat's retries.

## Test

- `go test ./internal/chatbridge` (ServerSuite: identity, validation, health).
- `go test -tags integration ./internal/chatbridge` (DeliverSuite, needs Postgres and Redis: see `internal/testenv`).
- `go test -tags integration -run 'TestWhatsAppChannelSuite/(TestAStaff|TestStaff)' ./internal/api` for the send path.
