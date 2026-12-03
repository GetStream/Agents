//go:build integration

package policytest

import (
	"testing"

	"github.com/uptrace/bun"

	"github.com/GetStream/Vision-Agents/acceleration/internal/policy"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// StartHooked is Start with hooks on the global database. They are added before the enforcer
// starts querying it, since bun adds a hook with no lock.
func StartHooked(t testing.TB, name string, hooks []bun.QueryHook, change ...func(*policy.Settings)) *Money {
	t.Helper()
	return start(t, name, func(opened *store.Store) {
		for _, hook := range hooks {
			opened.GlobalDB().AddQueryHook(hook)
		}
	}, change...)
}
