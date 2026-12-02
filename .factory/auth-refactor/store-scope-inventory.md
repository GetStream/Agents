# Store scope inventory (T1, store-mandatory-app-id)

Taken on `origin/main` 18162be98 for the branch `auth-refactor-t1-store-app-scope`.

- `acceleration/internal/store` has 650 exported repository methods that take a `ctx`.
- About 310 of them take no app, customer, organization or `AppScope` argument.
- Most of those are workers, sweeps and lookups by an unguessable token, which no customer request reaches.
- 88 are called from a handler in `internal/api`. This file classifies those 88.

Classes:
- **(a)** scoped already, by an argument or by the `CustomerID` of the row it is handed (the insert or the WHERE uses it);
- **(a′)** scoped through a parent row that the handler first read under the caller's customer. The child table has no `customer_id`;
- **(b)** legitimately global, with the reason;
- **(c)** takes a customer-reachable id unscoped, and the handler checks ownership after the fetch.

Counts of the 88: (a) 50, (a′) 16, (b) 19, (c) 3. All three (c) are fixed on the branch.

## (c) Scoped after the fetch: fixed

| Method | Where the owner was checked after the fetch | Now |
| --- | --- | --- |
| `ChannelThreads.Get(channelID)` | `internal/api/threadhooks.go:577` read any customer's thread, then `:586` dropped it when `thread.CustomerID != customerID` | `ChannelThreads.Get(ctx, customerID, channelID)`. Another customer's thread reads as `ErrNoChannelThread`, so the session is not held as a thread, as before. |
| same | `internal/api/scheduled_thread_delivery.go:51` read it, then `:62` refused it when `thread.CustomerID != delivery.CustomerID` | Read under the task's customer. Another customer's thread is `ReasonThreadGone`, as before. The person check stays. |
| `ConnectorConnections.SelectByIdentity(connectorID, …)` | `internal/api/connector_events.go:419` read every customer's connections, then `:424` filtered them by `customerID` | `SelectByIdentity(ctx, customerID, …)` filters in SQL. The operator's provider app, whose events are no single customer's, calls `SelectByIdentityUnscoped`. |

The unscoped readers keep working, renamed `ChannelThreads.GetUnscoped` (following `AgentConfigs.GetUnscoped`). These callers learn the customer from the row:
- the provider webhook (`threadhooks.go:73`, `:464`, `:533`);
- the channel bridge;
- the check that a new session id is no thread channel's (`session/manager.go:484`). That check is global on purpose: a session id is unique across customers.

## (a′) Scoped through a parent: follow-up (defence in depth)

None of these can reach another customer's rows today: the parent is read with the caller's customer first. Scoping them in SQL means joining the parent or adding a `customer_id` column.
- **`CampaignContacts.Select`, `InsertMany`, `Update`, `Delete`, `DeleteAll`, `Get` and `Stop`, plus `CampaignContacts.Stages`, `CampaignAttempts.Made`, `Campaigns.Totals` and `Campaigns.Analytics`:** the parent is the campaign, from `Server.campaign` → `Campaigns.Get(ctx, customerID, id)` (`internal/api/campaigns.go:164`). `campaign_contacts` and `campaign_attempts` have only `campaign_id`.
- **`SimulationCases.Select(runID)`:** the run comes from `SimulationRuns.Get(ctx, customerID, id)` (`internal/api/simulations.go:213`).
- **`ConnectorToolPins.Select(connectionID, connectedAt)`:** the connection was resolved under the customer (`connection_tool_approvals.go:112`, `connection_tools.go:586`).
- **`ConnectorBrokenRevisions.Get`:** connector ids come from the customer's own connection.
- **`ChannelTurns.Take` and `Release`:** keyed by the Stream app and the cid of a thread or channel already resolved.

## (b) Legitimately global

- **`AgentConfigs.GetUnscoped`:** message hooks with no owner scope. `configOwnerOf` decides first (`messagehooks.go:807`).
- **`ChannelThreads.GetUnscoped` and `ChannelThreadMessages.Claim`:** provider webhooks and delivery dedupe. The customer comes from the row.
- **`ChatInbounds.Claim`, `Finish` and `Prune`:** worker queue.
- **`ConnectorAuthorizationAttempts.Get`, `GetByState`, `Consume` and `HandOff`:** the consent flow, reached by a browser with no customer credential. The attempt id or OAuth state is unguessable, and the launch also needs the handoff token (`authorizations.go:647`, `:697`, `:799`).
- **`ConnectorDefinitions.LatestBuiltin`:** built-in definitions are the deployment's.
- **`ConnectorOAuthClients.GetByProviderApp` and `ConnectorConnections.SelectByIdentityUnscoped`:** the operator's provider app, whose events are shared by every customer's connections to that connector.
- **`DeliveriesSeen.First` and `Forget`:** webhook dedupe keyed by the hook's own scope.
- **`Buckets.Rollup` and `Requests.CountByModel`:** aggregates across the deployment (rollup job, model popularity).
- **`PriceChanges.*` and `PriceEntries.*`:** the deployment price list, behind the manage key.
- **`UseCases.GetByID` and `SelectInStatus`:** 10DLC review by staff, behind the ops key.
- **`Sessions.Exists`:** session ids are unique across customers. `anotherCustomersSession` (`phone.go:1048`) asks exactly whether another customer holds one.

## (a) Scoped already

- **By the row's `CustomerID`:** every Insert, Upsert, Save and Update listed in the call scan (agent configs, router configs, skills, simulations, scheduled tasks and runs, voices, custom models, knowledge documents, recordings, conversation documents, provider keys, connector connections, OAuth clients, config tokens, audit events, event destinations, opt-outs, business profiles, telephony suspensions, user phones, guests, limits, grants, usage resets, audit entries, agent logs).
  - The private save and update helpers filter `customer_id = row.CustomerID`, for example `agent_config.go:448`, `router_config.go:125` and `scheduled_task.go:497`.
- **By a filter carrying the organization:** `Limits.Select`, `LimitGrants.Select` and `Activities.List`.
- **By an id that is the tenant itself:** `Policies.Get(scope, id)` (the caller passes its own app or organization id) and `Apps.Get(customerID)` (`guests.go:100`).

## Not changed, noted

- **`internal/api/callhooks.go:223`** compares `number.CustomerID` with the hook's customer after `NumberRungInApp`. That query is already scoped to the Stream app, and the comparison separates customers that share one Stream app. A deployment-wide hook is cross-customer by design.
- **`internal/session/connector_approval.go:230` and `session/manager.go:2106`:** session-layer ownership checks on in-memory state, not store reads. They are outside this slice.
- **`refuseChannelOutside` and `refuseUserOutside` (`internal/api/calls.go`):** not store reads. See the T1 history entry of 2026-12-02: they stay.
