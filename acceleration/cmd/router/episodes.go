package main

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
	"github.com/GetStream/Vision-Agents/acceleration/internal/omnichannel"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// shouldSweepEpisodes reports whether this router has any episodes to sweep: connectors are
// enabled, at least one agent config enables episode_cards, or an open/unsummarized episode
// already exists in Postgres (AI-2771). With none, the idle-episode sweeper stays off so
// nothing is swept, written, or asked of Stream.
func shouldSweepEpisodes(ctx context.Context, settings config.Config, pgStore *store.Store) (bool, error) {
	if pgStore == nil {
		return false, nil
	}
	if settings.Connectors.Enabled {
		return true, nil
	}
	return pgStore.Episodes.AnyToSweep(ctx)
}

// startEpisodeSweeper starts the closer's idle sweeper only when shouldSweepEpisodes is true.
func startEpisodeSweeper(ctx context.Context, settings config.Config, pgStore *store.Store, closer *omnichannel.Closer) (bool, error) {
	due, err := shouldSweepEpisodes(ctx, settings, pgStore)
	if err != nil || !due {
		return false, err
	}
	closer.Start()
	return true, nil
}
