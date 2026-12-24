package agent_test

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/loopback"
	"github.com/GetStream/Vision-Agents/acceleration/internal/socketedge"
)

// GatedEdgeSuite runs a native reply on the real audio socket and loopback edges, which this
// package's own tests cannot build.
type GatedEdgeSuite struct {
	suite.Suite
}

func TestGatedEdgeSuite(t *testing.T) {
	suite.Run(t, new(GatedEdgeSuite))
}

// cuttingSocket is an audio socket on which the caller cuts in while a chunk is on its way to it.
type cuttingSocket struct {
	*socketedge.Edge
	cutIn func()
}

func (e *cuttingSocket) PublishAudioGated(pcm audio.PcmData, marks agent.PlayoutMarks, abandoned func() bool) error {
	if e.cutIn != nil {
		e.cutIn()
	}
	return e.Edge.PublishAudioGated(pcm, marks, abandoned)
}

// cuttingLoopback is a loopback on which the caller cuts in while a chunk is on its way to it.
type cuttingLoopback struct {
	*loopback.Edge
	cutIn func()
}

func (e *cuttingLoopback) PublishAudioGated(pcm audio.PcmData, marks agent.PlayoutMarks, abandoned func() bool) error {
	if e.cutIn != nil {
		e.cutIn()
	}
	return e.Edge.PublishAudioGated(pcm, marks, abandoned)
}

// The socket's gate drops the late chunk, so the dead air before the cut is not counted as speech
// and history keeps the third of the reply that was heard. Nothing of the late chunk is sent.
func (s *GatedEdgeSuite) TestALateChunkTheAudioSocketGetsAfterACutIsNotCountedAsHeard() {
	synctest.Test(s.T(), func(t *testing.T) {
		var sent atomic.Int64
		socket, err := socketedge.New(socketedge.Options{SampleRate: 16_000, Send: func(pcm []byte) error {
			sent.Add(int64(len(pcm)))
			return nil
		}})
		require.NoError(t, err)
		require.NoError(t, socket.Join(t.Context()))
		defer func() { _ = socket.Leave() }()
		edge := &cuttingSocket{Edge: socket}
		a, _ := agent.StartLateNativeReply(t, edge)
		defer a.Close()

		edge.cutIn = a.Interrupt
		agent.PublishTheLateChunkAndCut(a)

		require.Equal(t, []llm.Message{{Role: llm.Assistant, Content: agent.ThirdOfTheLateReply}}, a.History())
		// Two seconds on the fake clock is as long as the late chunk would take to go out.
		time.Sleep(2 * time.Second)
		require.Equal(t, int64(16_000*2), sent.Load(), "the socket sent more than the first second of the reply, at two bytes a sample")
	})
}

func (s *GatedEdgeSuite) TestALateChunkTheLoopbackGetsAfterACutIsNotCountedAsHeard() {
	synctest.Test(s.T(), func(t *testing.T) {
		var overheard float64
		edge := &cuttingLoopback{Edge: loopback.New(loopback.Options{Published: func(pcm audio.PcmData) { overheard += pcm.DurationMs() }})}
		a, _ := agent.StartLateNativeReply(t, edge)
		defer a.Close()

		edge.cutIn = a.Interrupt
		agent.PublishTheLateChunkAndCut(a)

		require.Equal(t, []llm.Message{{Role: llm.Assistant, Content: agent.ThirdOfTheLateReply}}, a.History())
		require.InDelta(t, 1000, overheard, 0.5, "the other end heard the late chunk after the cut")
	})
}
