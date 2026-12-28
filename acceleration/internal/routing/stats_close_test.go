package routing

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/GetStream/Vision-Agents/acceleration/internal/live"
)

func TestAStatRecordedAfterCloseIsLostLoudlyNotAPanic(t *testing.T) {
	recorder := newRecorder(STT, nil, &live.Client{}, nil, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	recorder.Close()
	before := testutil.ToFloat64(usageLost.WithLabelValues(lostShutdown))

	recorder.Record(ProviderConfig{}, Stat{})

	if got := testutil.ToFloat64(usageLost.WithLabelValues(lostShutdown)) - before; got != 1 {
		t.Fatalf("a stat recorded after Close was counted as lost %v times, want 1", got)
	}
}

func TestWriterWithNoTargetsAllocatesNoQueuesAndCloseReleasesQueues(t *testing.T) {
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))

	noop := NewWriter(WriterOptions{Logger: discard})
	if noop.queue != nil || noop.prepared != nil {
		t.Fatalf("no-op writer allocated queue buffers: queue=%v prepared=%v", noop.queue != nil, noop.prepared != nil)
	}
	if _, registered := writers.Load(noop); registered {
		t.Fatal("no-op writer was registered in global writers map")
	}
	if noop.enqueue(queued{}) {
		t.Fatal("no-op writer accepted an enqueued row")
	}
	noop.Close(context.Background())

	liveOnly := NewWriter(WriterOptions{Live: &live.Client{}, Logger: discard})
	if cap(liveOnly.prepared) != 0 {
		t.Fatalf("live-only writer allocated prepared buffer of cap %d, want 0", cap(liveOnly.prepared))
	}
	liveOnly.Close(context.Background())
	if liveOnly.queue != nil || liveOnly.prepared != nil {
		t.Fatalf("closed writer retained queue buffers: queue=%v prepared=%v", liveOnly.queue != nil, liveOnly.prepared != nil)
	}
}
