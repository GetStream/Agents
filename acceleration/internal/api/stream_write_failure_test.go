//go:build integration

package api

import (
	"context"
	"crypto/rand"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

// blockingSamples is a reply chunk far larger than the kernel buffers of a loopback socket
// (a few MB on Linux and macOS), so writing it to a caller that reads nothing blocks.
const blockingSamples = 16 << 20

func (s *StreamsSuite) TestRepliesCompletedAfterAFailedWriteAreStillBilled() {
	conversation, id, call, model := s.converseOnACall()

	// The caller reads nothing, so the reply's first large chunk holds the writer. Behind it
	// the reply fills the session's buffer, the one event the session holds while it waits,
	// and the model's buffer, in that order. The first reply completes right behind the held
	// chunk, so the writer reads its completion after its write fails, and the second reply
	// is the model's last event.
	reply := []sts.Event{
		sts.ResponseStarted{ResponseID: "r1", Generation: 1, At: time.Now()},
		sts.AudioChunk{ResponseID: "r1", Generation: 1,
			Audio: audio.PcmData{Samples: make([]int16, blockingSamples), SampleRate: 24_000, Channels: 1}},
	}
	for index := range 2*sts.EmitterBuffer - 1 {
		if index == 10 {
			reply = append(reply, sts.ResponseComplete{ResponseID: "r1", Generation: 1,
				Usage: sts.Usage{InputTokens: 11, OutputTokens: 13}})
			continue
		}
		reply = append(reply, sts.AudioChunk{ResponseID: "r1", Generation: 1, Index: index + 1,
			Audio: audio.PcmData{Samples: []int16{1}, SampleRate: 24_000, Channels: 1}})
	}
	reply = append(reply,
		sts.ResponseStarted{ResponseID: "r2", Generation: 2, At: time.Now()},
		sts.ResponseComplete{ResponseID: "r2", Generation: 2, Usage: sts.Usage{InputTokens: 17, OutputTokens: 19}})
	for _, event := range reply {
		s.Require().True(model.emitter.SendWithin(event, settleFor), "the reply does not fit between the model and the writer")
	}
	s.Require().Eventually(func() bool { return len(model.emitter.Events()) == cap(model.emitter.Events()) },
		settleFor, 10*time.Millisecond, "the writer never blocked on the caller")

	s.reset(conversation)

	rows := s.callRows(routing.STS, call, 2)
	s.Equal([]int64{11, 17}, []int64{rows[0].InputTokens, rows[1].InputTokens})
	s.Equal([]int64{13, 19}, []int64{rows[0].OutputTokens, rows[1].OutputTokens})
	s.Contains(s.closeLine(id), " close_reason=client_gone ", "the socket's handler returned")
}

func (s *StreamsSuite) TestAReplyHeardInFullIsBilledOnce() {
	conversation, id, call, model := s.converseOnACall()

	model.emitter.Send(sts.ResponseStarted{ResponseID: "r1", Generation: 1, At: time.Now()})
	model.emitter.Send(sts.AudioChunk{ResponseID: "r1", Generation: 1,
		Audio: audio.PcmData{Samples: []int16{1, 2, 3}, SampleRate: 24_000, Channels: 1}})
	model.emitter.Send(sts.ResponseComplete{ResponseID: "r1", Generation: 1,
		Usage: sts.Usage{InputTokens: 11, OutputTokens: 13}})
	s.Equal("response_started", s.nextConversationFrame(conversation)["type"])
	s.Equal("response_complete", s.nextConversationFrame(conversation)["type"])
	s.Require().NoError(conversation.WriteMessage(websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, "")))
	_, _ = s.ending(conversation)

	rows := s.callRows(routing.STS, call, 1)
	s.EqualValues(11, rows[0].InputTokens)
	s.EqualValues(13, rows[0].OutputTokens)
	s.Contains(s.closeLine(id), " close_reason=client_closed close_code=1000 ")
}

func (s *StreamsSuite) TestTurnsSettledAfterAFailedWriteAreStillBilled() {
	call := rand.Text()
	listening, id := s.startNamed("/v1/stt/stream", frame{"target": "en-low-latency", "call_id": call})
	s.Require().Equal("started", s.nextFrame(listening)["type"])
	ears := s.ears()

	// As in the conversation above, a large first transcript holds the writer. The session's
	// buffer, the event the session holds and the transcriber's buffer fill behind it. The
	// first turn settles right behind the held transcript, so the writer reads it after its
	// write fails. Both buffers hold 64 events: the
	// session's events channel (sttrouter) and the stub's emitter (RouterSuite.routers).
	const buffered = 64
	heard := []stt.Event{stt.Transcript{Text: strings.Repeat("a", 2*blockingSamples), Mode: stt.ModeReplacement}}
	for index := range 2 * buffered {
		if index == 5 {
			heard = append(heard, stt.Transcript{Text: "first", Mode: stt.ModeFinal, AudioDurationMs: 1100})
			continue
		}
		heard = append(heard, stt.Transcript{Text: "still talking", Mode: stt.ModeReplacement})
	}
	heard = append(heard, stt.Transcript{Text: "second", Mode: stt.ModeFinal, AudioDurationMs: 1300})
	for _, event := range heard {
		s.Require().True(ears.emitter.SendWithin(event, settleFor), "the turns do not fit between the transcriber and the writer")
	}
	s.Require().Eventually(func() bool { return len(ears.emitter.Events()) == cap(ears.emitter.Events()) },
		settleFor, 10*time.Millisecond, "the writer never blocked on the caller")

	s.reset(listening)

	rows := s.callRows(routing.STT, call, 2)
	s.Equal([]int64{1100, 1300}, []int64{rows[0].AudioMs, rows[1].AudioMs})
	s.Contains(s.closeLine(id), " close_reason=client_gone ", "the socket's handler returned")
}

// TestASpeakAfterAFailedWriteDoesNotHoldTheSocketOpen holds the writer with a caller that reads
// nothing, so the voice's events fill the session and the voice. The next speak makes the voice
// emit from inside Synthesize, on the goroutine that reads the caller, and so blocks it. The
// handler returns only if the writer keeps reading after the reset fails its write.
func (s *StreamsSuite) TestASpeakAfterAFailedWriteDoesNotHoldTheSocketOpen() {
	speaking, id := s.startNamed("/v1/tts/stream", frame{"target": "en-low-latency"})
	s.Require().Equal("started", s.nextFrame(speaking)["type"])
	voice := s.speaking()

	s.Require().True(voice.emitter.SendWithin(tts.AudioChunk{SynthesisID: "s0",
		Audio: audio.PcmData{Samples: make([]int16, blockingSamples), SampleRate: 24_000, Channels: 1}}, settleFor))
	// The relay, the voice's emitter and the session's events hold some 130 events between
	// them: send until the voice's own buffer stays full.
	for range 400 {
		if !voice.emitter.SendWithin(tts.AudioChunk{SynthesisID: "s0",
			Audio: audio.PcmData{Samples: []int16{1}, SampleRate: 24_000, Channels: 1}}, 300*time.Millisecond) {
			break
		}
	}
	s.Require().Eventually(func() bool { return len(voice.emitter.Events()) == cap(voice.emitter.Events()) },
		settleFor, 10*time.Millisecond, "the writer never blocked on the caller")

	line := "one more " + s.utils.uuid()
	s.Require().NoError(speaking.WriteJSON(frame{"type": "speak", "id": "s1", "text": line}))
	s.Require().Eventually(func() bool { return slices.Contains(s.voice.spoken(), line) },
		settleFor, 10*time.Millisecond, "the reader never reached Synthesize")

	s.reset(speaking)

	s.Contains(s.closeLine(id), " close_reason=client_gone ", "the socket's handler returned")
}

// reset drops the caller's connection with a reset, which fails the router's write in flight
// and its next read at once.
func (s *StreamsSuite) reset(connection *websocket.Conn) {
	tcp := connection.NetConn().(*net.TCPConn)
	s.Require().NoError(tcp.SetLinger(0))
	s.Require().NoError(tcp.Close())
}

// converseOnACall is converse on a call of its own, whose rows are the test's alone. It also
// returns the socket's request id, which names its access line.
func (s *StreamsSuite) converseOnACall() (*websocket.Conn, string, string, *stubConversation) {
	for len(conversing) > 0 {
		<-conversing
	}
	call := rand.Text()
	connection, id := s.startNamed("/v1/sts/stream", frame{"target": "stub/stub-sts", "call_id": call})
	s.Require().Equal("started", s.nextConversationFrame(connection)["type"])
	select {
	case model := <-conversing:
		return connection, id, call, model
	case <-time.After(settleFor):
		s.FailNow("no model was started")
		return nil, "", "", nil
	}
}

// callRows waits for the call's rows of the modality to number n, oldest first, and then
// checks that no row more shows up, so a row recorded twice fails the test.
func (s *StreamsSuite) callRows(modality routing.Modality, call string, n int) []store.Request {
	read := func() ([]store.Request, error) {
		var rows []store.Request
		err := s.store.ShardDB().NewSelect().Model(&rows).
			Where("customer_id = ? AND modality = ? AND call_id = ?", s.customerID(), string(modality), call).
			Order("started_at").Scan(context.Background())
		return rows, err
	}
	s.Require().Eventually(func() bool {
		rows, err := read()
		return err == nil && len(rows) >= n
	}, settleFor, 20*time.Millisecond, "%d rows of the call were never recorded", n)
	s.Never(func() bool {
		rows, err := read()
		return err == nil && len(rows) > n
	}, 200*time.Millisecond, 20*time.Millisecond, "the call has more than %d rows", n)
	rows, err := read()
	s.Require().NoError(err)
	s.Require().Len(rows, n)
	return rows
}
