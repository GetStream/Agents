package authit

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// casesPath is the matrix every SDK reads, from this package's directory.
var casesPath = filepath.Join("..", "..", "testdata", "auth", "cases.yaml")

// TestMatrix runs every case the environment can run, and skips the rest with the reason.
// With AUTH_IT_URL unset it skips as a whole, so `go test ./...` stays offline.
func TestMatrix(t *testing.T) {
	env, err := FromEnvironment()
	if err != nil {
		t.Skip(err.Error())
	}
	file, err := Load(casesPath)
	if err != nil {
		t.Fatal(err)
	}
	runner := NewRunner(env, 30*time.Second)
	t.Logf("matrix at %s, mode %s, stage %s, %s", env.URL, env.Mode, env.Stage, map[string]string{"L": "local", "S": "staging"}[env.Where])
	for _, plan := range Select(file, env) {
		t.Run(plan.Case.ID, func(t *testing.T) {
			if plan.Reason != "" {
				t.Skip(plan.Reason)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			err := runner.Run(ctx, plan.Steps)
			switch {
			// A known gap is reported apart from pass and fail: skipped, with what happened.
			case plan.Gap && err != nil:
				t.Skipf("known gap (guests through the gateway): %v", err)
			case plan.Gap:
				t.Skipf("known gap now passes: take the gap marker off %s", plan.Case.ID)
			case err != nil:
				t.Errorf("%s: %v", plan.Case.Title, err)
			}
		})
	}
}
