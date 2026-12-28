package sttrouter

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/policy"
	"github.com/GetStream/Vision-Agents/acceleration/internal/pricing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing/gatetest"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

// RefusalsSuite covers when the refusals of a session's lease end it, on a fake clock: the lease
// is asked for as the session opens and every 30 s after.
type RefusalsSuite struct {
	suite.Suite
}

func TestRefusalsSuite(t *testing.T) {
	suite.Run(t, new(RefusalsSuite))
}

var (
	paidModel = routing.ProviderConfig{Provider: "stub", Model: "paid", Price: routing.Price{PerAudioHour: 1}}
	// otherModel costs twice as much.
	otherModel = routing.ProviderConfig{Provider: "stub", Model: "other", Price: routing.Price{PerAudioHour: 2}}
	// cheapModel costs a millionth of a dollar a minute, the least a lease holds.
	cheapModel = routing.ProviderConfig{Provider: "stub", Model: "cheap", Price: routing.Price{PerAudioHour: 0.00006}}
	freeModel  = routing.ProviderConfig{Provider: "stub", Model: "free", Local: true}
	// ownKeyModel is the paid model on the customer's own key.
	ownKeyModel = routing.ProviderConfig{Provider: "stub", Model: "paid", BYOK: true}
)

// speech is that much caller audio at the rate every transcriber is fed.
func speech(ms int) stt.PcmData {
	return stt.PcmData{Samples: make([]int16, stt.SampleRate*ms/1000), SampleRate: stt.SampleRate, Channels: 1}
}

// asked runs body on a fake clock with a session on the model, whose gate it is given.
func (s *RefusalsSuite) asked(model routing.ProviderConfig, first error, body func(gate *gatetest.Answers, session *Session)) {
	outer := s.T()
	synctest.Test(outer, func(t *testing.T) {
		s.SetT(t)
		defer s.SetT(outer)
		discard := slog.New(slog.NewTextHandler(io.Discard, nil))
		prices, err := routing.Prices(routing.Config{routing.STT: {Providers: []routing.ProviderConfig{paidModel, otherModel, cheapModel, freeModel}}}, discard)
		s.Require().NoError(err)
		gate := &gatetest.Answers{}
		gate.Refuse(first)
		writer := gate.Writer()
		defer writer.Close(context.Background())
		session := newSession(t.Context(), &quietSTT{emitter: stt.NewEmitter(64)}, model, routing.Owner{CustomerID: "acme"},
			routing.NewRecorderOn(routing.STT, writer, prices, discard), nil, nil)
		// A check that fails in body leaves no goroutine for the bubble to wait for.
		defer session.Close() //nolint:errcheck // closed and checked below when body passes
		body(gate, session)
		s.NoError(session.Close())
		synctest.Wait()
		s.Zero(gate.Held(), "nothing is held once it ended")
	})
}

// renewals answers each of the next renewals of the lease in turn.
func (s *RefusalsSuite) renewals(gate *gatetest.Answers, answers ...error) {
	for _, answer := range answers {
		gate.Refuse(answer)
		time.Sleep(30 * time.Second)
		synctest.Wait()
	}
}

// goesOn checks that the session takes audio still.
func (s *RefusalsSuite) goesOn(session *Session) {
	before := s.taken(session)
	s.Require().NoError(session.ProcessAudio(speech(20), stt.Participant{}))
	s.Require().EqualValues(before+20, s.taken(session), "the audio was taken, not dropped")
}

// taken is how many milliseconds of audio the model serving the session took.
func (s *RefusalsSuite) taken(session *Session) float64 {
	session.mu.Lock()
	defer session.mu.Unlock()
	if streamed := session.streamed[session.provider]; streamed != nil {
		return streamed.total
	}
	return 0
}

// ends checks that the session answers refusal to its next audio, once, and ends.
func (s *RefusalsSuite) ends(session *Session, refusal error) {
	before := s.taken(session)
	s.Require().ErrorIs(session.ProcessAudio(speech(20), stt.Participant{}), refusal)
	s.NoError(session.ProcessAudio(speech(20), stt.Participant{}), "why is said once")
	// As a model that takes over as it ends does.
	session.failed.Store(false)
	s.NoError(session.ProcessAudio(speech(20), stt.Participant{}), "and not again after a failover")
	s.EqualValues(before, s.taken(session), "nothing more is taken")
	synctest.Wait()
	_, open := <-session.Events()
	s.False(open, "its events end")
	// Closed, it has let go of its lease.
	session.mu.Lock()
	session.lease = nil
	session.mu.Unlock()
	s.True(session.Unpaid(), "whatever its lease says after")
}

func (s *RefusalsSuite) TestOneRefusalChangesNothing() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		s.renewals(gate, policy.ErrNoCredits)
		s.goesOn(session)
		time.Sleep(29 * time.Second)
		s.goesOn(session)
	})
}

func (s *RefusalsSuite) TestTwoRefusalsInARowEndIt() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		s.renewals(gate, policy.ErrNoCredits, policy.ErrBudgetSpent)
		s.ends(session, policy.ErrBudgetSpent)
	})
}

func (s *RefusalsSuite) TestTheFirstMinuteRefusedCounts() {
	s.asked(paidModel, policy.ErrNoCredits, func(gate *gatetest.Answers, session *Session) {
		s.goesOn(session)
		s.renewals(gate, policy.ErrNoCredits)
		s.ends(session, policy.ErrNoCredits)
	})
}

func (s *RefusalsSuite) TestAGrantInBetweenStartsTheCountAgain() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		s.renewals(gate, policy.ErrNoCredits, nil, policy.ErrNoCredits)
		s.goesOn(session)
		s.renewals(gate, nil)
		s.True(session.RefusedSince().IsZero())
		s.renewals(gate, policy.ErrNoCredits, policy.ErrNoCredits)
		s.ends(session, policy.ErrNoCredits)
	})
}

func (s *RefusalsSuite) TestMoneyThatCouldNotBeCheckedNeverCounts() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		s.renewals(gate, gatetest.Unchecked{}, gatetest.Unchecked{}, gatetest.Unchecked{})
		s.goesOn(session)
		s.renewals(gate, policy.ErrNoCredits, gatetest.Unchecked{}, gatetest.Unchecked{})
		s.goesOn(session)
	})
}

func (s *RefusalsSuite) TestMoneyThatCouldNotBeCheckedDoesNotStartTheCountAgain() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		s.renewals(gate, policy.ErrNoCredits, gatetest.Unchecked{}, policy.ErrNoCredits)
		s.ends(session, policy.ErrNoCredits)
	})
}

func (s *RefusalsSuite) TestASuspensionEndsItAtOnce() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		s.renewals(gate, policy.ErrSuspended)
		s.ends(session, policy.ErrSuspended)
	})
}

func (s *RefusalsSuite) TestASuspensionAfterARefusalEndsItAtOnce() {
	s.asked(paidModel, policy.ErrNoCredits, func(gate *gatetest.Answers, session *Session) {
		s.renewals(gate, gatetest.Unchecked{}, policy.ErrSuspended)
		s.ends(session, policy.ErrSuspended)
	})
}

// takesOver puts another model in place of the one serving the session.
func (s *RefusalsSuite) takesOver(session *Session, model routing.ProviderConfig) {
	synctest.Wait()
	s.Require().True(session.swap(session.current(), &quietSTT{emitter: stt.NewEmitter(64)}, model))
	synctest.Wait()
}

func (s *RefusalsSuite) TestASuspensionThatEndedEndsNothing() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		s.renewals(gate, policy.ErrSuspended, nil)
		s.goesOn(session)
	})
}

func (s *RefusalsSuite) TestASuspensionIsNotForgottenForMoneyThatCouldNotBeChecked() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		s.renewals(gate, policy.ErrSuspended, gatetest.Unchecked{})
		s.ends(session, policy.ErrSuspended)
	})
}

func (s *RefusalsSuite) TestAModelThatBillsNothingTakingOverForgetsTheRefusals() {
	for _, model := range []routing.ProviderConfig{freeModel, ownKeyModel} {
		s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
			s.renewals(gate, policy.ErrNoCredits, policy.ErrNoCredits)
			s.takesOver(session, model)
			s.goesOn(session)
			s.True(session.RefusedSince().IsZero())
			s.NoError(session.lease.Err())
			s.renewals(gate, policy.ErrNoCredits)
			s.takesOver(session, paidModel)
			s.renewals(gate, policy.ErrNoCredits)
			s.goesOn(session)
		})
	}
}

func (s *RefusalsSuite) TestTheNextModelKeepsTheCount() {
	for _, next := range []routing.ProviderConfig{otherModel, cheapModel} {
		s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
			s.renewals(gate, policy.ErrNoCredits)
			s.takesOver(session, next)
			s.goesOn(session)
			s.renewals(gate, policy.ErrNoCredits)
			s.Require().ErrorIs(session.ProcessAudio(speech(20), stt.Participant{}), policy.ErrNoCredits)
		})
	}
}

func (s *RefusalsSuite) TestTheNextModelsMinuteIsHeldAtItsPrice() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		s.EqualValues(16_667, gate.Held())
		s.takesOver(session, otherModel)
		s.EqualValues(16_667, gate.Held(), "what was held is kept until then")
		s.renewals(gate, nil)
		s.EqualValues(33_333, gate.Held())
	})
}

func (s *RefusalsSuite) TestAModelThatBillsNothingIsNeverEnded() {
	for _, model := range []routing.ProviderConfig{freeModel, ownKeyModel} {
		s.asked(model, policy.ErrNoCredits, func(gate *gatetest.Answers, session *Session) {
			s.renewals(gate, policy.ErrNoCredits, policy.ErrNoCredits, policy.ErrNoCredits)
			s.goesOn(session)
		})
	}
}

func (s *RefusalsSuite) TestAModelThatBillsNothingTakingOverEndsNothing() {
	for _, model := range []routing.ProviderConfig{freeModel, ownKeyModel} {
		s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
			s.renewals(gate, policy.ErrNoCredits)
			s.takesOver(session, model)
			s.Zero(gate.Held(), "nothing is held for it")
			s.renewals(gate, policy.ErrNoCredits, policy.ErrNoCredits, policy.ErrNoCredits)
			s.goesOn(session)
		})
	}
}

func (s *RefusalsSuite) TestAPaidModelTakingOverFromOneThatBillsNothingIsHeldAndEnded() {
	s.asked(freeModel, nil, func(gate *gatetest.Answers, session *Session) {
		s.Zero(gate.Held())
		s.takesOver(session, paidModel)
		s.EqualValues(16_667, gate.Held())
		s.renewals(gate, policy.ErrNoCredits)
		s.goesOn(session)
		s.renewals(gate, policy.ErrNoCredits)
		s.Require().ErrorIs(session.ProcessAudio(speech(20), stt.Participant{}), policy.ErrNoCredits)
	})
}

// streams sends ms of audio in frames of a second, with no time passing, and lets a renewal it
// asked for run.
func (s *RefusalsSuite) streams(session *Session, ms int) {
	for ; ms > 0; ms -= 1_000 {
		s.Require().NoError(session.ProcessAudio(speech(min(ms, 1_000)), stt.Participant{}))
	}
	synctest.Wait()
}

func (s *RefusalsSuite) TestAudioAtRealTimeIsRenewedEveryThirtySeconds() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		// Three minutes of audio in 20 ms frames, as a call sends them.
		for range 9_000 {
			s.Require().NoError(session.ProcessAudio(speech(20), stt.Participant{}))
			time.Sleep(20 * time.Millisecond)
		}
		synctest.Wait()
		// The lease is asked for as the session opens and at each of the six 30 s ticks after.
		s.Equal(7, gate.Reserved())
	})
}

func (s *RefusalsSuite) TestAMinuteOfAudioSentAtOnceIsRenewedAtOnce() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		s.streams(session, 59_980)
		s.Equal(1, gate.Reserved(), "less than a minute waits for the tick")
		s.streams(session, 20)
		s.Equal(2, gate.Reserved(), "a full minute renews without waiting")
		s.streams(session, 59_980)
		s.Equal(2, gate.Reserved(), "the count starts again at the renewal")
		s.streams(session, 20)
		s.Equal(3, gate.Reserved())
	})
}

func (s *RefusalsSuite) TestAudioSentFasterThanRealTimeEndsItOnceTwoMinutesWereRefused() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		gate.Refuse(policy.ErrNoCredits)
		s.streams(session, 60_000)
		s.goesOn(session)
		s.streams(session, 60_000)
		s.ends(session, policy.ErrNoCredits)
	})
}

func (s *RefusalsSuite) TestARenewalForTheAudioPutsOffTheNextTick() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		time.Sleep(10 * time.Second)
		s.streams(session, 60_000)
		s.Require().Equal(2, gate.Reserved())
		// This is 35 s after the session opened, past the tick it had before the early renewal.
		time.Sleep(25 * time.Second)
		synctest.Wait()
		s.Equal(2, gate.Reserved(), "the next tick is 30 s after the renewal")
		time.Sleep(5 * time.Second)
		synctest.Wait()
		s.Equal(3, gate.Reserved())
	})
}

func (s *RefusalsSuite) TestAMeterTheLeaseDoesNotHoldRenewsNothingEarly() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		session.lease.Used(pricing.Meter("characters"), 120_000)
		synctest.Wait()
		s.Equal(1, gate.Reserved())
	})
}

func (s *RefusalsSuite) TestAFrameNeverWaitsForARenewal() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		resume := gate.Stall()
		// The first minute starts a renewal that waits on the gate.
		s.streams(session, 60_000)
		// The second asks for the next renewal.
		s.streams(session, 60_000)
		// The third finds that renewal asked for already, and must not wait for it either.
		sent := make(chan struct{})
		go func() {
			defer close(sent)
			for range 60 {
				_ = session.ProcessAudio(speech(1_000), stt.Participant{})
			}
		}()
		synctest.Wait()
		select {
		case <-sent:
		default:
			s.Fail("a frame waited for the renewal")
		}
		resume()
		synctest.Wait()
		// Each of the three minutes of audio gets a renewal of its own, though the last two arrived
		// while the first renewal was under way.
		s.Equal(4, gate.Reserved(), "the session opened, then one renewal for each minute")
	})
}

func (s *RefusalsSuite) TestAudioTakenDuringARenewalCountsTowardTheNext() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		resume := gate.Stall()
		// The first minute starts a renewal that waits on the gate.
		s.streams(session, 60_000)
		// Less than a minute arrives while it is under way.
		s.streams(session, 59_000)
		resume()
		s.streams(session, 0)
		s.Require().Equal(2, gate.Reserved())
		// One more second makes a minute since that renewal started.
		s.streams(session, 1_000)
		s.Equal(3, gate.Reserved(), "the audio taken during the renewal counts toward the next")
	})
}

func (s *RefusalsSuite) TestATickAndAMinuteOfAudioDueTogetherRenewOnce() {
	// keep picks the tick or the audio's wake-up at random when both are ready, so the test runs
	// often enough for the tick to win some of the runs.
	for range 20 {
		s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
			resume := gate.Stall()
			// The first minute starts a renewal that waits on the gate.
			s.streams(session, 60_000)
			// While it waits, a second minute asks for the next renewal, and the tick is due too.
			s.streams(session, 60_000)
			time.Sleep(30 * time.Second)
			resume()
			synctest.Wait()
			s.Equal(3, gate.Reserved(), "one renewal for the second minute, whichever starts it")
		})
	}
}

func (s *RefusalsSuite) TestAFrameOfSeveralMinutesIsRenewedForEachMinute() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		s.Require().NoError(session.ProcessAudio(speech(150_000), stt.Participant{}))
		synctest.Wait()
		s.Equal(3, gate.Reserved(), "two full minutes renew at once")
		// The half minute left over counts toward the next renewal.
		s.streams(session, 30_000)
		s.Equal(4, gate.Reserved())
	})
}

func (s *RefusalsSuite) TestAFrameOfTwoMinutesEndsItWhenBothAreRefused() {
	s.asked(paidModel, nil, func(gate *gatetest.Answers, session *Session) {
		gate.Refuse(policy.ErrNoCredits)
		s.Require().NoError(session.ProcessAudio(speech(120_000), stt.Participant{}))
		synctest.Wait()
		s.ends(session, policy.ErrNoCredits)
	})
}
