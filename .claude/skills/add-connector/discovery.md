# Research the provider

Answer these questions in the Linear ticket before you write a manifest. Answer them for this
provider. Do not copy the answers of a connector that looks the same: Stream's own Slack,
Google and HubSpot apps looked like GitHub's, and none of them could serve another customer.

Each answer has a source:

- a vendor page and the date you opened it, or
- a live probe: the command, the UTC time and what the provider answered. Never paste a token
  or a secret.

A question you cannot answer is `unverified`, with the reason (for example "the docs page
answers 403 to our fetcher"). An `unverified` answer marked "main path" below blocks the
decision record: probe it live first.

## 1. Who registers the app (main path)

- Can one app that Stream registers serve the users of many customers? What does the provider
  ask for that: a marketplace listing, an app review, a verification, a security assessment?
  What does an app that is not listed get: an install limit, a warning screen, its own
  workspace only?
- Must each customer register an app of their own? Which steps does that take at the
  provider, and which of them need an admin there (Gong's tech admin adds the MCP client
  first)?
- Does the provider register a client on the fly (`dcr`, `cimd`)? Does it limit how many
  clients one server may register?
- Which account plan has the feature? (A Salesforce trial org had no hosted MCP server.)
- How does an install bind to the customer's unit at the provider: a workspace, an org, a
  team, a phone number?

## 2. Who the agent acts as (main path)

- Can the agent act as the app, a bot or a service account? As one person, with that
  person's rights? Both?
- Which credentials does the provider's **MCP server** take? Probe it: get a token from each
  sign-in method, then call `initialize` and `tools/list` with it. A token the token endpoint
  issues is not proof. (Salesforce's MCP server refuses a client credentials token.)
- What does the token answer look like? Record the keys of a live answer, not the example in
  the docs. Every `capture` path reads from it.
- How do refresh, rotation, expiry and revoke work? Does the provider send an event when a
  person revokes the app or a workspace uninstalls it?
- Does the server refuse a bad token on `tools/list`? (Instacart's does not.)

## 3. Scopes

- List the tools you will offer, and the scope each one needs, from the provider's tool or
  API reference.
- Which scopes does the provider call restricted or sensitive? Which broader scope covers a
  narrower one?

## 4. The MCP server and its tools

- Is there an official MCP server? Which other servers exist, and who runs them?
- List its tools live (`tools/list`), with their descriptions. Which only read? Does the
  provider offer a read-only server or toolset?
- Do the tool descriptions tell the model what to do? (Slack's told it to save drafts instead
  of posting.)
- Which of our use cases do the tools not cover? Is an HTTP tool source, an `api_base` for
  direct calls, or a sandbox grant needed?
- Does a "read" tool have side effects? (A BigQuery SELECT can call a remote function.)

## 5. Messages (only for a channel)

See `channels.md`.

## 6. How others do it

How do two or three other agent platforms connect this provider: their own app or the
customer's, which sign-in, which scopes? Name the page you read.

## 7. Test accounts

- Which account will the live check use, and who owns it?
- A second account at the provider, outside Stream's own workspace or org, for the isolation
  and "another customer" checks.
