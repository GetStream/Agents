package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/options"
)

func TestConversationRetentionDefaultsToNinetyDaysWhenUnset(t *testing.T) {
	window, enabled := ResolveConversationRetention("", "")

	require.True(t, enabled)
	require.Equal(t, 90*24*time.Hour, window)
	require.Equal(t, 2160*time.Hour, window)
}

func TestConversationRetentionAppSettingAppliesWhenOrgIsUnset(t *testing.T) {
	window, enabled := ResolveConversationRetention("", "30d")
	require.True(t, enabled)
	require.Equal(t, 30*24*time.Hour, window)

	window, enabled = ResolveConversationRetention("", "365d")
	require.True(t, enabled)
	require.Equal(t, 365*24*time.Hour, window)

	window, enabled = ResolveConversationRetention("", "24h")
	require.True(t, enabled)
	require.Equal(t, 24*time.Hour, window)
}

func TestConversationRetentionOrgSettingAppliesWhenAppIsUnset(t *testing.T) {
	window, enabled := ResolveConversationRetention("30d", "")
	require.True(t, enabled)
	require.Equal(t, 30*24*time.Hour, window)

	window, enabled = ResolveConversationRetention("3650d", "")
	require.True(t, enabled)
	require.Equal(t, 3650*24*time.Hour, window)
}

func TestConversationRetentionShorterFiniteDurationWinsBetweenOrgAndApp(t *testing.T) {
	window, enabled := ResolveConversationRetention("30d", "180d")
	require.True(t, enabled)
	require.Equal(t, 30*24*time.Hour, window)

	window, enabled = ResolveConversationRetention("180d", "30d")
	require.True(t, enabled)
	require.Equal(t, 30*24*time.Hour, window)

	window, enabled = ResolveConversationRetention("365d", "730d")
	require.True(t, enabled)
	require.Equal(t, 365*24*time.Hour, window)
}

func TestConversationRetentionNoneDisablesPruningUnlessAnotherScopeSetsAFiniteFloor(t *testing.T) {
	_, enabled := ResolveConversationRetention("", options.RetentionNone)
	require.False(t, enabled)

	_, enabled = ResolveConversationRetention(options.RetentionNone, "")
	require.False(t, enabled)

	_, enabled = ResolveConversationRetention(options.RetentionNone, options.RetentionNone)
	require.False(t, enabled)

	// An app can tighten an organization that disabled pruning.
	window, enabled := ResolveConversationRetention(options.RetentionNone, "30d")
	require.True(t, enabled)
	require.Equal(t, 30*24*time.Hour, window)

	// An app cannot weaken its organization's finite ceiling with "none".
	window, enabled = ResolveConversationRetention("30d", options.RetentionNone)
	require.True(t, enabled)
	require.Equal(t, 30*24*time.Hour, window)
}

func TestConversationPruneOptionsFillSafeDefaults(t *testing.T) {
	opts := (ConversationPruneOptions{}).withDefaults()

	require.Equal(t, defaultConversationSessionBatch, opts.SessionBatchSize)
	require.Equal(t, defaultConversationBatch, opts.BatchSize)
	require.Equal(t, defaultConversationMaxBatches, opts.MaxBatches)
}
