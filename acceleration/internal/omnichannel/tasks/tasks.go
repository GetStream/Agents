// Package omnitasks defines typed async tasks for omnichannel episode closing and summarization.
package omnitasks

import (
	"context"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

const (
	// TypeSummarizeEpisode summarizes a single closed episode and updates its Stream Chat card.
	TypeSummarizeEpisode tasks.TaskType = "omnichannel:summarize_episode"
	// TypeCloseIdleEpisodes closes idle thread episodes and summarizes them.
	TypeCloseIdleEpisodes tasks.TaskType = "omnichannel:close_idle_episodes"
	// TypeWriteCard writes an opened episode's Stream Chat card off the request path.
	TypeWriteCard tasks.TaskType = "omnichannel:write_card"

	summarizeTimeout = 2 * time.Minute
	summarizeRetries = 3

	writeCardTimeout = 45 * time.Second
	writeCardRetries = 3

	sweepTimeout = 2 * time.Minute
	sweepRetries = 1
)

// SummarizeEpisode generates and writes the summary for a single closed episode.
type SummarizeEpisode struct {
	Episode     store.ClosedEpisode `json:"episode"`
	Author      string              `json:"author"`
	Attribution routing.Attribution `json:"attribution,omitempty"`
}

func (SummarizeEpisode) TaskType() tasks.TaskType { return TypeSummarizeEpisode }
func (SummarizeEpisode) Queue() tasks.Queue       { return tasks.QueueMaintenance }
func (SummarizeEpisode) Scope() tasks.Scope       { return tasks.ScopeGlobal }
func (SummarizeEpisode) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(summarizeTimeout),
		tasks.WithMaxRetry(summarizeRetries),
	}
}

// CloseIdleEpisodes sweeps idle episodes and re-claims any whose summary lease expired.
type CloseIdleEpisodes struct{}

func (CloseIdleEpisodes) TaskType() tasks.TaskType { return TypeCloseIdleEpisodes }
func (CloseIdleEpisodes) Queue() tasks.Queue       { return tasks.QueueMaintenance }
func (CloseIdleEpisodes) Scope() tasks.Scope       { return tasks.ScopeGlobal }
func (CloseIdleEpisodes) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(sweepTimeout),
		tasks.WithMaxRetry(sweepRetries),
	}
}

// Closer performs episode sweeping and summarization.
type Closer interface {
	SummarizeAsyncEpisode(ctx context.Context, episode store.ClosedEpisode, author string) error
	Sweep(ctx context.Context) error
}

// SummarizeEpisodeHandler adapts Closer to async.Handler[SummarizeEpisode].
type SummarizeEpisodeHandler struct {
	Closer Closer
}

func (h *SummarizeEpisodeHandler) Handle(ctx context.Context, task SummarizeEpisode) error {
	if task.Attribution.APIKey != "" || task.Attribution.UserID != "" || task.Attribution.CallerKind != "" {
		ctx = routing.WithAttribution(ctx, task.Attribution)
	}
	return h.Closer.SummarizeAsyncEpisode(ctx, task.Episode, task.Author)
}

// CloseIdleEpisodesHandler adapts Closer to async.Handler[CloseIdleEpisodes].
type CloseIdleEpisodesHandler struct {
	Closer Closer
}

func (h *CloseIdleEpisodesHandler) Handle(ctx context.Context, _ CloseIdleEpisodes) error {
	return h.Closer.Sweep(ctx)
}

// WriteCard writes an opened episode's card into the person's omni-channel.
type WriteCard struct {
	Episode   store.Episode         `json:"episode"`
	Contact   store.ContactMapEntry `json:"contact"`
	AgentName string                `json:"agent_name"`
	New       bool                  `json:"new"`
}

func (WriteCard) TaskType() tasks.TaskType { return TypeWriteCard }
func (WriteCard) Queue() tasks.Queue       { return tasks.QueueMedia }
func (WriteCard) Scope() tasks.Scope       { return tasks.ScopeShard }
func (WriteCard) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(writeCardTimeout),
		tasks.WithMaxRetry(writeCardRetries),
	}
}

// CardWriter persists an opened episode's card into Stream Chat.
type CardWriter interface {
	WriteAsyncCard(ctx context.Context, task WriteCard) error
}

// WriteCardHandler adapts CardWriter to async.Handler[WriteCard].
type WriteCardHandler struct {
	Writer CardWriter
}

func (h *WriteCardHandler) Handle(ctx context.Context, task WriteCard) error {
	return h.Writer.WriteAsyncCard(ctx, task)
}
