`TtsOptions.chunk_schedule` is removed from `acceleration/api/openapi.yaml`. No model used it, and a request that set it got no model. The router now ignores the field. An SDK that has the field on its TTS options removes it when it regenerates its client. The SDK also removes it from a helper that sets it.

These descriptions changed, with no change to a field, a type or a status:

- `CommandReceipt.state` lists the states of a command: `queued`, `thinking`, `writing`, `tools`, `completed`, `failed`, `cancelled` and `interrupted`.
- `AgentConnectorBinding.require_approval`, `Campaign.paused_reason` and `ModelCallTiming.error_code` are shorter. Some of their sentences moved to the descriptions of the types `AgentConnectorBinding`, `Campaign` and `ModelCallTiming`.
- The descriptions of `createSession`, `updateUser`, `createGuestUser` and `createConnectorEventDestination` have shorter sentences and the same facts.
