# internal/api/deps

This package holds `Deps`, the struct with what one process runs on. `Server.deps` (`internal/api/deps.go`) builds it. It implements the `Deps` interface that `sessions/controller` declares.

Every command below runs from `acceleration/`.

## Rules

- **This package does not import `internal/api`, `internal/api/sessions` or `humabind`.** Check it with `go list -f '{{join .Imports "\n"}}' ./internal/api/deps | grep -E 'internal/api$|/sessions|humabind'`, which must print nothing.
- **The getter of a required layer panics and names the layer; the getter of an optional layer returns nil.** A panic for an optional layer would break a deployment that runs without it. `go test ./internal/api/deps -run 'TestLayersSuite/(TestAMissing|TestALayerADeploymentMayLackIsNil)' -v` checks this.

## Tests

`go test ./internal/api/deps`. Testify suites, no mocks (`.claude/skills/go-testing/SKILL.md`).
