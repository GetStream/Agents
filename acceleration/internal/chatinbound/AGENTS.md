# internal/chatinbound

This package takes Stream Chat's own delivery of messages. `chatinbound.go` checks a delivery's signature. The endpoint (`api.receiveChatInbound`) records the key `<app>:message:<id>` in `deliveries_seen`, then queues a `chatinbound:dispatch_message` task on the shard's `events` queue (see `internal/chatinbound/tasks`).

## Flow

```
endpoint                                    api.receiveChatInbound
  signature, app served here, message.new, addressed, fresh (app mode)
  deliveries_seen hook <app>:message:<id>   (dedupes with webhook + retries)
  enqueue chatinbound:dispatch_message      (shard `events` queue, TaskID)
  enqueued: 200
  key recorded before: 200, nothing queued  (webhook or earlier delivery owns it)
  enqueue error: unrecord key, answer 503   (Stream Chat delivers it again)

worker (router serve)                       api.AnswerAsyncChatInbound -> routeArrivingMessage
  thread channel     answerThread claims the turn
  session here       answerOnce: Redis/in-memory marker, then answer
  worker here        answerOnce: Redis/in-memory marker, then AssignMessage
  session or worker  hand over; the peer runs the same steps
    on a peer
  error: asynq retries up to 5 times with backoff (5m timeout)
```

## Rules

- **200 means queued.** The endpoint answers 200 only after it has recorded the delivery key and queued the `chatinbound:dispatch_message` task. If queueing fails it removes the delivery key and answers 503, so Stream Chat sends the delivery again. When running with `async.backend: in_process` (no Redis configured), queued tasks live only in process memory and do not survive a process restart.
- **One key per message, whoever brings it.** The endpoint and the message webhook record the same key, `<app>:message:<id>`. Whichever comes second finds the key and does nothing (`TestAMessageTheWebhookBroughtIsNotQueuedWhenDelivered`, `TestTheWebhookOfAMessageDeliveredFirstIsNotActedOn`).
- **A message is answered at most once.** Before `answerOnce` hands a message to a session or a dispatch worker, it sets a marker in Redis (in memory with a 24h TTL when there is no Redis), `chatInboundSettledKey`. A second attempt finds the marker, on this router or another, and answers nothing (`TestAQueuedDeliveryInAChannelOfANamedTypeWhoseAnswerStartedIsNotAnswered`). `unanswered` removes the marker only when the failure proves nobody took the message, for example when no dispatch worker is connected.
- **The thread path is claimed by its turn.** `answerThread` claims the message's turn (`store.ChannelThreadMessages.Claim`, `store.ClaimTurn`), so a second attempt finds the turn taken.
- **Rolling upgrade drain.** `maintenance:drain_legacy_chat_inbound` drains any leftover `queued` rows in the legacy `chat_inbound` Postgres table into `chatinbound:dispatch_message` tasks and prunes expired rows.

## Tests

From `acceleration/`:

```bash
go test -race ./internal/chatinbound/...
go test -tags integration -run 'TestChatInbound' ./internal/api
```
