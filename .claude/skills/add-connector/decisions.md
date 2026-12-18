# The decision record

Write it in the Linear ticket, after the research (`discovery.md`) and before the manifest.
Each decision names the research answer it rests on. A reviewer agent reads it before you
write code.

| Decision | Default | Take another value only when |
|---|---|---|
| `client.registration` | `customer`: each customer's own app. `dcr` or `cimd` when the provider registers clients on the fly and has no low client limit | `operator` (Stream's app) only when the research shows the provider lets Stream's app serve every customer. The app then lives in a company account, with one client for each environment |
| `schemes` | Only the schemes whose token the provider's MCP server took in a live probe | — |
| `owners` | `[user]` for a token that is one person's. `[app]` for a channel, since the bridge delivers a message only to an app connection | Both, when the provider has both an app token and a person's token for the same tools |
| `sensitive` | `true` when the tools read private data: one person's messages, a company's CRM records | Write the reason either way |
| `scopes.list` | The scopes the offered tools need (their `needs_scopes`), plus the one a refresh needs | A restricted scope needs a written reason |
| Read or write | The read-only server or toolset, when the provider offers one | Write tools only for a use case that needs them |
| `read_only_tools` | Only tools the provider documents as having no side effect, indirect calls included | — |
| Framework | Use the fields the manifest has | A new field is a general mechanism, not one connector's special case. Ask the router owners, and change every reader of the old behaviour |
| CLI, dashboard, docs | What changes in each (`surfaces.md`) | "Not needed, because ..." |

Also check the record against the decisions already made for connectors: the customer's own
app is the default, and both app connections and user connections are supported.
