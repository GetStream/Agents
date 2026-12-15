package auth_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// UserRecordKind spells the kinds of the users table, which store cannot be imported for here
// since it imports this package. The words must stay the ones the table holds.
func TestUserRecordKindSpellsTheKindsTheUsersTableHolds(t *testing.T) {
	for kind, want := range map[auth.Kind]string{
		auth.KindGuest:         store.UserKindGuest,
		auth.KindAuthenticated: store.UserKindAuthenticated,
		auth.KindServer:        store.UserKindAuthenticated,
	} {
		got, ok := kind.UserRecordKind()
		require.True(t, ok, kind)
		require.Equal(t, want, got, kind)
	}
	_, ok := auth.KindAnonymous.UserRecordKind()
	require.False(t, ok)
}
