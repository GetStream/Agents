# hipaa_baa on an agent, and a data policy for its llm

`agent.yaml` takes `hipaa_baa` at its top level, and `llm` as text, as before, or as a mapping:

```yaml
hipaa_baa: true
llm:
  default: llm-fast
  data_policy:
    allow_training: false
    retention: none
```

On a sync, `hipaa_baa` is sent as `hipaa_baa`, `llm.default` as `llm`, and `llm.data_policy` as
`llm_data_policy`. A `hipaa_baa` that is left out is not sent, so the stored one stays, and
`false` turns it off. A mapping with no `data_policy`, and an `llm` that is text, send no
`llm_data_policy`, so the stored one stays; `data_policy: {}` sends an empty object, which removes
it. An unknown key in either mapping is an error that names it, since a misspelt rule would
otherwise be dropped. That includes `hipaa_baa` under `llm.data_policy`: it is the agent's.

The router refuses a sync whose `llm` does not exist, whose models do not meet the policy, or whose
agent uses what no vendor with a signed business associate agreement provides, with a 400
`validation_failed`. The SDK checks none of it.

Both fields are also on the create, update and patch of an agent config, and in its answer.
`llm.data_policy` is new on a router config and on the start frame of the LLM socket.

The `data_policy` of a router config, a direct call, and an app or organization policy takes
`hipaa_baa` too, since none of them has an agent.
