package api

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A forced delete's reads can wait behind a refresh that holds a grant's credential lock for the
// resolver's whole bound, so their own bound must be longer, or a stuck refresh fails every
// forced delete.
func TestAForcedDeleteWaitsLongerThanARefreshHoldsALock(t *testing.T) {
	// retrieveTimeout in internal/connectors/resolver/resolver.go, unexported there.
	const refreshHoldsALock = 30 * time.Second

	require.Greater(t, forcedDeleteWait, refreshHoldsALock)
}
