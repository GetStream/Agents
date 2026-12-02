// Package lntasks defines typed async tasks for limit notices and cost anomaly sweeps.
package lntasks

import (
	"context"
	"encoding/json"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

const (
	// TypePostNotice posts a single recorded notice (money limit, balance, or cost anomaly).
	TypePostNotice tasks.TaskType = "limitnotice:post_notice"
	// TypeSweepNotices retries any unposted notices in the notices table.
	TypeSweepNotices tasks.TaskType = "limitnotice:sweep_notices"
	// TypeCheckAnomalies scans for daily cost anomalies and records notices.
	TypeCheckAnomalies tasks.TaskType = "limitnotice:check_anomalies"

	postNoticeTimeout = 30 * time.Second
	postNoticeRetries = 5

	sweepTimeout = 2 * time.Minute
	sweepRetries = 1
)

// PostNotice posts a single notice to Slack / configured poster.
type PostNotice struct {
	OrganizationID string          `json:"organization_id"`
	Kind           string          `json:"kind"`
	DedupeKey      string          `json:"dedupe_key"`
	Payload        json.RawMessage `json:"payload"`
}

func (PostNotice) TaskType() tasks.TaskType { return TypePostNotice }
func (PostNotice) Queue() tasks.Queue       { return tasks.QueueMaintenance }
func (PostNotice) Scope() tasks.Scope       { return tasks.ScopeGlobal }
func (PostNotice) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(postNoticeTimeout),
		tasks.WithMaxRetry(postNoticeRetries),
	}
}

// Notice converts the task payload into store.Notice.
func (p PostNotice) Notice() store.Notice {
	return store.Notice{
		OrganizationID: p.OrganizationID,
		Kind:           p.Kind,
		DedupeKey:      p.DedupeKey,
		Payload:        p.Payload,
	}
}

// SweepNotices claims and posts any unposted notices.
type SweepNotices struct{}

func (SweepNotices) TaskType() tasks.TaskType { return TypeSweepNotices }
func (SweepNotices) Queue() tasks.Queue       { return tasks.QueueMaintenance }
func (SweepNotices) Scope() tasks.Scope       { return tasks.ScopeGlobal }
func (SweepNotices) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(sweepTimeout),
		tasks.WithMaxRetry(sweepRetries),
	}
}

// CheckAnomalies runs a daily cost-anomaly check pass.
type CheckAnomalies struct{}

func (CheckAnomalies) TaskType() tasks.TaskType { return TypeCheckAnomalies }
func (CheckAnomalies) Queue() tasks.Queue       { return tasks.QueueMaintenance }
func (CheckAnomalies) Scope() tasks.Scope       { return tasks.ScopeGlobal }
func (CheckAnomalies) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(sweepTimeout),
		tasks.WithMaxRetry(sweepRetries),
	}
}

// Sender posts individual notices and sweeps unposted notices.
type Sender interface {
	SendNotice(ctx context.Context, notice store.Notice) error
	SweepOnce(ctx context.Context) error
}

// AnomalyChecker runs cost anomaly detection.
type AnomalyChecker interface {
	CheckOnce(ctx context.Context) error
}

// PostNoticeHandler adapts Sender to async.Handler[PostNotice].
type PostNoticeHandler struct {
	Sender Sender
}

func (h *PostNoticeHandler) Handle(ctx context.Context, task PostNotice) error {
	return h.Sender.SendNotice(ctx, task.Notice())
}

// SweepNoticesHandler adapts Sender to async.Handler[SweepNotices].
type SweepNoticesHandler struct {
	Sender Sender
}

func (h *SweepNoticesHandler) Handle(ctx context.Context, _ SweepNotices) error {
	return h.Sender.SweepOnce(ctx)
}

// CheckAnomaliesHandler adapts AnomalyChecker to async.Handler[CheckAnomalies].
type CheckAnomaliesHandler struct {
	Checker AnomalyChecker
}

func (h *CheckAnomaliesHandler) Handle(ctx context.Context, _ CheckAnomalies) error {
	return h.Checker.CheckOnce(ctx)
}
