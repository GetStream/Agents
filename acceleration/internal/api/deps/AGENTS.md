# internal/api/deps

This package holds `Container`, the struct with the core layers one process runs on. `Server.deps` (`internal/api/openapi.go`) builds it. A resource that needs only core layers passes `deps.Container` directly; a resource with feature-specific layers embeds `deps.Container` in its own `<feature>.Deps` struct (see `internal/api/sessions/deps.go`).

Every command below runs from `acceleration/`.

## Rules

- **Keep `Container` to core process-wide components only.** Do not add feature- or resource-specific services (such as audio floor, DLC, voices, knowledge, campaigns, simulations, connectors, phone, or channels) to `Container`; embed `deps.Container` in that resource's own `Deps` struct instead. `TestContainerImportsOnlyCorePackages` enforces the package allowlist.
- **This package does not import `internal/api`, any resource package, or `humabind`.** `TestContainerImportsOnlyCorePackages` checks every repo import of this package.
- **The getter of a required layer panics and names the layer; the getter of an optional layer returns nil.** A panic for an optional layer would break a deployment that runs without it. `go test ./internal/api/deps -run 'TestContainerSuite/(TestAMissing|TestALayerADeploymentMayLackIsNil)' -v` checks this.

## Tests

`go test ./internal/api/deps`. Testify suites, no mocks (`.claude/skills/go-testing/SKILL.md`).
