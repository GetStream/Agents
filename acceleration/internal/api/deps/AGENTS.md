# internal/api/deps

This package holds `Container`, the struct with the core layers one process runs on. `Server.deps` (`internal/api/openapi.go`) builds it with `deps.New(deps.Options{...})`. Its fields are unexported so callers always go through the getters and facades (`Store()`, `Logger()`, `ConfigFor()`). A resource that needs only core layers passes `deps.Container` directly; a resource with feature-specific layers embeds `deps.Container` in its own `<feature>.Deps` struct (see `internal/api/sessions/deps.go`).

Every command below runs from `acceleration/`.

## Rules

- **Keep `Container` to core process-wide components only.** Do not add feature- or resource-specific services (such as audio floor, DLC, voices, knowledge, campaigns, simulations, connectors, phone, or channels) to `Container`; embed `deps.Container` in that resource's own `Deps` struct instead. `TestContainerImportsOnlyCorePackages` enforces the package allowlist.
- **This package does not import `internal/api`, any resource package, or `humabind`.** `TestContainerImportsOnlyCorePackages` checks every repo import of this package.
- **`Logger` falls back to `slog.Default()` when unwired; deployment layers (`Sessions`, `Store`, `Stream`, `Tasks`) return nil.** Whether a deployment layer is required depends on the operation, not the layer itself (for example, `querySessions` runs without `SessionManager`, while `createSession` guards its route with `humabind.Require`). `go test ./internal/api/deps -run 'TestContainerSuite/(TestAMissingLoggerFallsBackToTheDefault|TestALayerADeploymentMayLackIsNil)' -v` checks this.

## Tests

`go test ./internal/api/deps`. Testify suites, no mocks (`.claude/skills/go-testing/SKILL.md`).
