# internal/connectors/internaltest

An internal connector for tests: `internal_data.yaml`, a manifest with `internal: true` that no router build ships. It sets each rule an internal connector may have: `internal`, `sensitive`, `owner_email` with an `id_token` `email` capture, `identity: [sub]`, `revoke_on_delete`, a rotating refresh and `rate_limit.per: user`. Its hosts are under `example.com` and nothing calls them.

## Use

Seed it beside the built-ins, and use an app whose settings say `internal_connectors`, since no other app sees it:

```go
s.Require().NoError(s.store.ConnectorDefinitions.Seed(ctx, providers.FS))
s.Require().NoError(s.store.ConnectorDefinitions.Seed(ctx, internaltest.FS))
```

A unit test reads it with `fs.ReadFile(internaltest.FS, internaltest.ID+".yaml")`.

## Rules

- **Test code only.** Import it only from `_test.go` files. The router seeds `providers.FS` alone (`cmd/router/main.go`, `openStore`).
- **One internal connector, here.** A test that needs an internal or sensitive built-in reads this one; do not add another to a test file or to `providers/`.
- **A change is a new `revision`**, as for a built-in (`internal/connectors/providers/AGENTS.md`): suites in one test database seed it, and the seeder refuses a changed manifest at a stored revision.
