//go:build integration

package llmrouter

import "testing"

// RefusedForNoRoom is the error a caller reads when its only fallback has no room for output
// under the per-request cap. The answer is checked in package llmrouter_test, which can import
// the package that turns the error into one.
func RefusedForNoRoom(t *testing.T) error {
	_, _, err := fallbackOutOfRoom(t)
	return err
}
