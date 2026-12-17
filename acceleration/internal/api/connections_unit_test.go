package api

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRevokeBudgetDefaultsToRevokeTimeoutWhenZero(t *testing.T) {
	require.Equal(t, revokeTimeout, (&Server{}).revokeBudget())
	require.Equal(t, 250*time.Millisecond, (&Server{revokeTimeout: 250 * time.Millisecond}).revokeBudget())
}
