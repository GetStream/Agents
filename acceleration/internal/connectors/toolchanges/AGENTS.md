# internal/connectors/toolchanges

The alert that tells Stream a provider changed a tool of a built-in connector. A session or a validate calls `Count` with the tools the provider lists with another schema digest than the connection pinned or the config granted. `Alert` turns the counter into the usage alert `connector_tool_changed`, which the router's metering loop runs (`startMeteringAlerts`, `cmd/router/metering.go`).

## What is counted

- `internal/session/connector_tools.go`: a session's grant by name, pinned on the connection, and a grant the config fixes at a digest. Both are counted after the open leaves the tool out and a second tools/list finds it at another digest. A session's `tool_patterns` grant is counted in `patternGrants`.
- `internal/api/connection_tools.go`: a validate's `changedTools`.

A custom connector is never counted, since the app's own server names its tools and the labels would have no bound. Nor is a tool the provider does not list, or one whose digest did not change. The digest is not a label, since Slack's digests differ for each signed-in user.

## The Sentry event

One event per connector and tool, at most once per limit (an hour in the router), at the warn level (Sentry level `error`). It carries the tags `usage_alert=connector_tool_changed` and `item=<connector>/<tool>`, and the fingerprint `usage_connector_tool_changed:<env>:<connector>/<tool>`. The router only sends the event; a Sentry rule outside this repository routes it to a person.

## Tests

From `acceleration/`: `go test ./internal/connectors/toolchanges`, `go test -run TestRefusalAlertsSuite/TestAChangedBuiltInToolIsSentToSentry ./cmd/router`, and with `-tags integration`: `-run 'TestAttachConnectorsSuite/(TestANamedGrantWhoseToolChanged|TestAPatternMatchedToolChanged|TestAToolAConfigGrantsAtAnOldDigest|TestAChangedToolOfACustom|TestAGrantedToolTheProviderDoesNotList|TestAToolLeftOutWithItsSchema|TestABuiltInWhoseToolsAllMatch)' ./internal/session` and `-run 'TestConnectionToolsSuite/TestAValidateCounts' ./internal/api`.
