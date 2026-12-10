package audiofloor

import (
	"bytes"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
	"github.com/GetStream/Vision-Agents/acceleration/internal/testenv/parallel"
)

// asking is an agent that has its transcriber ask about each pause, ending turns by hearer's
// choice of a point.
type asking struct {
	hearer   *Hearer
	mu       sync.Mutex
	speaking bool
	// gaveWay says the agent has given the floor up over what it is saying, and heard that the
	// caller had heard it when they began: unset, they began before it could be heard.
	gaveWay bool
	heard   bool
	asked   int
	ruled   []Ruled
	// overheard are the rulings over the agent handed over at once.
	overheard []Ruled
	// hearing counts the times the agent was told the caller is in an utterance.
	hearing int
	// reply is the turn the agent is saying, which a ruling to stop over it ends.
	reply string
	// onSpeaking, when set, runs once when Speaking() is polled.
	onSpeaking func()
	// rejectOverheard, when set, decides whether Overheard rejects a ruling (e.g. an early
	// streaming partial not yet taking the floor) and returns false.
	rejectOverheard func(Ruled) bool
	// preSpeculated records pre-EOT texts handed to PreSpeculate, and preCancelled counts
	// CancelPreSpeculate calls.
	preSpeculated []string
	preCancelled  int
	// pausedCh and resumedCh record PlayoutPauser lifecycle signals in tests.
	pausedCh  chan struct{}
	resumedCh chan struct{}
}

func (a *asking) PausePlayout(string) {
	a.mu.Lock()
	speaking, ch := a.speaking, a.pausedCh
	a.mu.Unlock()
	if !speaking || ch == nil {
		return
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (a *asking) ResumePlayout(string) {
	a.mu.Lock()
	ch := a.resumedCh
	a.mu.Unlock()
	if ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (a *asking) PreSpeculate(_ stt.Participant, text string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.preSpeculated = append(a.preSpeculated, text)
}

func (a *asking) CancelPreSpeculate(stt.Participant) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.preCancelled++
}

func (a *asking) preSpecs() ([]string, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.preSpeculated...), a.preCancelled
}

func (a *asking) Hearing(stt.Participant) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.hearing++
}

func (a *asking) heardSoFar() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.hearing
}

func (a *asking) Hearer() *Hearer { return a.hearer }

func (a *asking) Speaking() bool {
	a.mu.Lock()
	speaking, hook := a.speaking, a.onSpeaking
	a.onSpeaking = nil
	a.mu.Unlock()
	if hook != nil {
		hook()
	}
	return speaking
}

func (a *asking) Overheard(_ stt.Participant, ruled Ruled) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.rejectOverheard != nil && a.rejectOverheard(ruled) {
		return false
	}
	a.overheard = append(a.overheard, ruled)
	a.reply = ""
	return true
}

func (a *asking) GivenWay() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.gaveWay
}

func (a *asking) HeardBefore(time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.heard
}

// givesWay has the agent give the floor up over what it is saying, as on a shortening.
func (a *asking) givesWay() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.gaveWay = true
}

// heardIt has the caller begin over the agent, having heard it.
func (a *asking) heardIt() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.heard = true
}

func (a *asking) overheardSoFar() []Ruled {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Ruled(nil), a.overheard...)
}

// speaks has the agent talking, or not.
func (a *asking) speaks(speaking bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.speaking = speaking
}

func (a *asking) Moment(stt.Participant) harness.FlowTurn {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked++
	return harness.FlowTurn{Instructions: "You book ferry crossings.", Speaking: a.speaking, Reply: "Your crossing is", ReplyID: a.reply}
}

func (a *asking) Ruled(_ stt.Participant, ruled Ruled) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ruled = append(a.ruled, ruled)
}

func (a *asking) rulings() []Ruled {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Ruled(nil), a.ruled...)
}

// PausesSuite is a transcriber whose agent has it ask about each pause.
type PausesSuite struct {
	transcribing
	agent *asking
}

func TestPausesSuite(t *testing.T) {
	parallel.RunParallelSuite(t, 4, func(int) *PausesSuite { return new(PausesSuite) })
}

func (s *PausesSuite) SequentialTests() map[string]bool {
	return map[string]bool{
		"TestACheckOverTheAgentHasTheDeploymentsWait":                            true,
		"TestACheckOverTheAgentPastTheWaitIsADeadlineMissed":                     true,
		"TestALateSecondCheckAfterAwaitFailsIsNotReportedAsActed":                true,
		"TestALateSecondCheckStoppingOverAgentAfterAwaitFailsDoesNotStrandStop":  true,
		"TestANoisyWordlessTailEndsTheTurnWithinTheBound":                        true,
		"TestAPausesCheckKeepsItsOwnDeadline":                                    true,
		"TestAPausesWordsAnsweredBusyAreBusyNotAConnection":                      true,
		"TestARetryAfterHoldsTheInterimsAndTheChecksOverTheAgentButNotThePauses": true,
		"TestAwaitFailingDuringStandsOverPollDoesNotLaunchRecheck":               true,
		"TestPreSpeculateFiresWhenAwaitWordsArriveDuringCheckTwo":                true,
		"TestSpeechResumingBeforeAwaitFailsResetsTheNextPause":                   true,
		"TestStaleOutOfOrderPauseCheckDoesNotCorruptNewerPauseInARow":            true,
	}
}

func (s *PausesSuite) SetupTest() {
	s.transcribing.SetupTest()
	s.agent = &asking{hearer: NewHearer(s.client, EndOfTurn{}, slog.New(slog.DiscardHandler))}
	s.transcriber.AskOnPauses(s.agent)
	s.ending(0.999)
}

// ending has the server answer p_eot, with the floor free, and a ruling to respond.
func (s *PausesSuite) ending(pEOT float64) {
	s.server.mu.Lock()
	defer s.server.mu.Unlock()
	s.server.decision = fmt.Sprintf(`{"answer":"respond","answer_probability":%v,"p_eot":%v,"options":[],"decide_ms":1,"ruling":{"disposition":"respond","floor":"continue"}}`, pEOT, pEOT)
}

// counts are the server's decisions, those that wrote words too, and its transcripts.
func (s *PausesSuite) counts() (decisions, withWords, transcripts int) {
	s.server.mu.Lock()
	defer s.server.mu.Unlock()
	return len(s.server.turns), s.server.withWords, len(s.server.audio) - len(s.server.turns)
}

// Languages are an add-on: an agent that names none is registered with none, not a guess,
// and its pauses are asked about and its words written all the same, in whatever language
// the server heard.
func (s *PausesSuite) TestAnAgentWithNoLanguagesIsAskedAboutAsIs() {
	s.languages = nil
	s.reopen(time.Now)
	s.transcriber.AskOnPauses(s.agent)
	s.ending(0.999)
	s.server.mu.Lock()
	s.server.words, s.server.language = "Duas passagens para Bilbau, por favor.", "Portuguese"
	s.server.mu.Unlock()
	s.say(1000, true)
	s.say(220, false)
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	s.Equal("Duas passagens para Bilbau, por favor.", end.Text)
	rulings := s.agent.rulings()
	s.Require().Len(rulings, 1, "the pause was asked about")
	s.Equal(harness.Decided{Disposition: harness.Respond, Floor: harness.Continue}, rulings[0].Ruling)
	decisions, withWords, _ := s.counts()
	s.Equal([2]int{1, 1}, [2]int{decisions, withWords})
	s.Require().NotEmpty(s.server.registered)
	s.Nil(s.server.registered[len(s.server.registered)-1].Languages, "registered with no languages, none invented")
}

// The first check of a pause, at the policy's first check counted from the voice's last
// frame, is the one request the pause costs: the decision and the words of the whole
// utterance in one pass. A turn it ends goes out as one final, its ruling handed over first.
func (s *PausesSuite) TestAPauseIsOneRequestAndItsWordsTheFinal() {
	s.say(1000, true)
	s.say(160, false)
	decisions, _, _ := s.counts()
	s.Zero(decisions, "not before the first check")
	s.say(60, false)
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	s.Equal(int64(1), end.Utterance)
	s.Equal("Two tickets to Bilbao, please.", end.Text)
	rulings := s.agent.rulings()
	s.Require().Len(rulings, 1, "handed over before the final")
	s.Equal(harness.Decided{Disposition: harness.Respond, Floor: harness.Continue}, rulings[0].Ruling)
	s.Equal("Two tickets to Bilbao, please.", rulings[0].Words)
	s.InDelta(float64(200), float64(rulings[0].Paused.Milliseconds()), 40, "asked 200 ms after the voice")
	s.True(rulings[0].Ended)
	s.InDelta(end.AudioDurationMs, rulings[0].AudioMs, 1, "the ruling says what audio its words are of, as the final does")
	s.Equal(end.ProcessingTimeMs, rulings[0].WordsMs)
	decisions, withWords, transcripts := s.counts()
	s.Equal([3]int{1, 1, 0}, [3]int{decisions, withWords, transcripts})
	s.InDelta(float64(300+1000+200)*SampleRate/1000-104, float64(s.requests()[0]), float64(2*frameSamples), "the whole utterance")
	s.Equal("en,pt-BR", s.server.registered[0].Languages[0]+","+s.server.registered[0].Languages[1], "the callers' languages")

	s.say(4000, false)
	s.none()
	decisions, _, _ = s.counts()
	s.Equal(1, decisions, "an ended utterance is asked about no more")
}

func (s *PausesSuite) TestAPauseCheckAboveTheSoftBarStartsPreSpeculationAndCancelsOnResume() {
	s.ending(0.70)
	s.say(1000, true)
	s.say(220, false)
	s.answered()

	s.Eventually(func() bool {
		specs, _ := s.agent.preSpecs()
		return len(specs) == 1
	}, 2*time.Second, 10*time.Millisecond, "soft p_eot with words in hand starts pre-EOT speculation")

	specs, cancelled := s.agent.preSpecs()
	s.Require().Equal([]string{"Two tickets to Bilbao, please."}, specs)
	s.Zero(cancelled)
	s.Empty(s.agent.rulings(), "turn has not reached the official end-of-turn bar yet")

	// Caller resumes speaking: pre-EOT speculation is cancelled.
	s.say(100, true)
	_, cancelled = s.agent.preSpecs()
	s.Equal(1, cancelled, "resuming speech cancels pre-EOT speculation")
}

func (s *PausesSuite) TestAPauseCheckBelowTheSoftBarDoesNotStartPreSpeculation() {
	s.ending(0.40)
	s.say(1000, true)
	s.say(220, false)
	s.answered()
	s.say(40, false)

	specs, cancelled := s.agent.preSpecs()
	s.Empty(specs, "p_eot below the soft bar must not pre-speculate")
	s.Zero(cancelled)
}

// A check over the agent is about the reply it was asked over, which its stop ends: it is
// reported once its words are in, with that reply's turn though the agent is on none by then,
// every option's probability, and that it was acted on.
func (s *PausesSuite) TestACheckOverTheAgentIsReportedForTheReplyItStopped() {
	var mu sync.Mutex
	var reported []Checked
	s.agent.hearer.OnCheck(func(c Checked) {
		mu.Lock()
		defer mu.Unlock()
		reported = append(reported, c)
	})
	s.transcriber.interims = true
	s.say(1000, true)
	s.True(next[stt.Transcript](&s.transcribing).Interim)

	s.agent.mu.Lock()
	s.agent.speaking, s.agent.reply = true, "turn-7"
	s.agent.mu.Unlock()
	s.server.mu.Lock()
	s.server.decision = `{"answer":"stop","answer_probability":0.9,"decide_ms":1,"options":[{"name":"stop","p":0.9},` +
		`{"name":"shorten","p":0.06},{"name":"continue","p":0.03},{"name":"ignore","p":0.01}],"ruling":{"disposition":"wait","floor":"stop"}}`
	s.server.words = "No, no, stop."
	s.server.mu.Unlock()
	s.say(120, true)
	s.Require().Eventually(func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(reported) == 1
	}, 5*time.Second, time.Millisecond)

	mu.Lock()
	checked := reported[0]
	mu.Unlock()
	s.Equal("turn-7", checked.Turn, "the reply it stopped, as it was when asked")
	s.agent.mu.Lock()
	s.Empty(s.agent.reply, "the agent had given that reply up by the time the check was reported")
	s.agent.mu.Unlock()
	s.True(checked.OverAgent)
	s.True(checked.Acted, "its stop was handed to the agent")
	s.Zero(checked.Paused)
	s.Equal([]Option{{Name: "stop", P: 0.9}, {Name: "shorten", P: 0.06}, {Name: "continue", P: 0.03}, {Name: "ignore", P: 0.01}},
		checked.Answer.Options)
	s.Positive(checked.Latency)
}

// Over the agent, a caller voiced for overAfter is asked about without waiting for a pause,
// the decision and the words in one request, then every interval while they talk on and the
// agent speaks: a ruling to stop is handed over at once with the words (Overheard), the
// words are shown as an interim, and the utterance goes on, to end at a pause as ever. With
// the agent quiet nothing is asked until a pause.
func (s *PausesSuite) TestACallerTalkingOverTheAgentIsAskedAboutWithoutAPause() {
	s.transcriber.interims = true
	s.say(1000, true)
	first := next[stt.Transcript](&s.transcribing)
	s.True(first.Interim)
	decisions, _, _ := s.counts()
	s.Zero(decisions, "nothing asked while the agent is quiet and the caller talks on")

	s.agent.speaks(true)
	s.server.mu.Lock()
	s.server.decision = `{"answer":"stop","answer_probability":0.9,"options":[],"decide_ms":1,"ruling":{"disposition":"wait","floor":"stop"}}`
	s.server.words = "No, no, stop."
	s.server.mu.Unlock()
	s.say(120, true)
	s.Eventually(func() bool { return len(s.agent.overheardSoFar()) == 1 }, 5*time.Second, time.Millisecond,
		"asked within overPoll of the agent speaking: the caller has been voiced for overAfter")
	ruled := s.agent.overheardSoFar()[0]
	s.True(ruled.Overheard)
	s.True(ruled.Speaking)
	s.Equal(harness.Stop, ruled.Ruling.Floor)
	s.Equal("No, no, stop.", ruled.Words)
	s.InDelta(float64(300+1100), ruled.AudioMs, 40, "the utterance so far")
	s.InDelta(ruled.AudioMs-float64(preroll.Milliseconds()), float64(time.Since(ruled.Began).Milliseconds()), 100,
		"the caller began at the utterance's first voiced frame, as long before the check as the utterance so far less its preroll")
	shown := next[stt.Transcript](&s.transcribing)
	s.True(shown.Interim)
	s.Equal("No, no, stop.", shown.Text)
	decisions, withWords, transcripts := s.counts()
	s.Equal([3]int{1, 1, 1}, [3]int{decisions, withWords, transcripts}, "the decision and the words in one request; the interim before the agent spoke")

	s.say(220, true)
	s.none()
	s.Len(s.agent.overheardSoFar(), 1, "not before the interval")
	s.say(100, true)
	s.Eventually(func() bool { return len(s.agent.overheardSoFar()) == 2 }, 5*time.Second, time.Millisecond, "asked again after the interval")
	s.True(next[stt.Transcript](&s.transcribing).Interim, "each check's words are shown")
	s.say(300, true)
	s.Eventually(func() bool { return len(s.agent.overheardSoFar()) == 3 }, 5*time.Second, time.Millisecond)
	s.True(next[stt.Transcript](&s.transcribing).Interim)

	s.agent.speaks(false)
	s.ending(0.999)
	s.say(220, false)
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	s.Equal(int64(1), end.Utterance, "the utterance went on through the checks over the agent, and ended at its pause")
	s.Len(s.agent.rulings(), 1)
}

// The agent is told the caller is in an utterance every interval while it lasts, voiced or in
// a pause the model is waiting on, whether or not any words have been written of it: a caller
// whose words come only at the turn's end, with interims off or the words so far unstable, is
// not a silent line the agent should fill. Once the utterance has ended it is told nothing.
func (s *PausesSuite) TestTheAgentIsToldTheCallerIsTalkingUntilTheTurnEnds() {
	s.ending(0.1)
	s.say(1000, true)
	voiced := s.agent.heardSoFar()
	s.GreaterOrEqual(voiced, 3, "told while the caller talked")
	s.say(900, false)
	s.Greater(s.agent.heardSoFar(), voiced, "told while the model waited on the pause")
	s.ending(0.999)
	// The next check ends the turn, once the pause's last check has answered: a frame at a
	// time, as each check's answer may come after the frames it was asked in have been sent,
	// and its final a moment after the answer.
	if _, _, ended := s.holding(600, false); !ended {
		for !next[stt.Transcript](&s.transcribing).Final() {
		}
	}
	told := s.agent.heardSoFar()
	s.say(2000, false)
	s.Equal(told, s.agent.heardSoFar(), "told nothing once the turn had ended")
}

// An utterance a check over the agent stopped it in goes on, uncut, and ends by the free
// floor's end-of-turn policy like any other once the agent has stopped: a pause whose words are
// the stop's alone and which the model waits on ("No, [pause] Porto.") does not end it, and the
// words after the pause are the same utterance's. Ended there, the next utterance began where
// the speech gate had last heard voice, after the unvoiced P, and "Porto" was heard "Corto".
func (s *PausesSuite) TestAnUtteranceThatStoppedTheAgentEndsByThePolicy() {
	s.agent.speaks(true)
	s.server.mu.Lock()
	s.server.decision = `{"answer":"stop","answer_probability":0.9,"options":[],"decide_ms":1,"ruling":{"disposition":"wait","floor":"stop"}}`
	s.server.words = "No."
	s.server.mu.Unlock()
	s.say(400, true)
	s.Eventually(func() bool { return len(s.agent.overheardSoFar()) == 1 }, 5*time.Second, time.Millisecond, "the stop was never asked about")
	s.agent.speaks(false)
	s.ending(0.17)
	s.say(400, false)
	s.none()
	s.server.mu.Lock()
	s.server.words = "No, Porto."
	s.server.mu.Unlock()
	s.say(600, true)
	s.ending(0.999)
	s.say(300, false)
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	s.Equal(int64(1), end.Utterance, "one utterance, through the pause the model waited on")
	s.Equal("No, Porto.", end.Text)
}

// A check over the agent that answers once its utterance has ended, a pause check over the
// agent having ended it with a ruling of its own, is about an utterance that is over: it is not
// acted on, and the final's ruling is the one that stands. Acted on, a check that misheard
// "don't stop" as "let's stop" stopped the agent after the pause check had heard it right.
func (s *PausesSuite) TestACheckOverTheAgentAnsweredAfterItsUtteranceEndedIsNotActedOn() {
	s.agent.speaks(true)
	s.server.mu.Lock()
	s.server.unfinishedDecision = `{"answer":"stop","answer_probability":0.9,"options":[],"decide_ms":1,"ruling":{"disposition":"wait","floor":"stop"}}`
	s.server.words = "Don't stop."
	// Late, and inside the 250 ms a check over the agent has.
	s.server.unfinishedAfter = 200 * time.Millisecond
	s.server.mu.Unlock()
	s.say(400, true)
	s.Eventually(func() bool {
		s.transcriber.mu.Lock()
		defer s.transcriber.mu.Unlock()
		return s.transcriber.over.inFlight
	}, 5*time.Second, time.Millisecond, "the caller was never asked about over the agent")
	// The agent is quiet by the pause, which ends the utterance by its bars.
	s.agent.speaks(false)
	s.say(220, false)
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	s.Equal(int64(1), end.Utterance)
	s.Eventually(func() bool {
		s.transcriber.mu.Lock()
		defer s.transcriber.mu.Unlock()
		return !s.transcriber.over.inFlight
	}, 5*time.Second, time.Millisecond, "the check over the agent never answered")
	s.Empty(s.agent.overheardSoFar(), "a check about an utterance that has ended is not acted on")
	s.Len(s.agent.rulings(), 1)
	s.none()
}

// A check still out when speech resumes is waited for, the model having been asked about the
// pause as it was: a ruling that ended the turn stands, the final goes out with its words,
// and the speech is the next utterance's; one that did not ends the pause as speech does,
// and the next pause is asked about afresh, its words with it. Either way the words written
// at a pause the caller spoke through are shown as the words so far.
func (s *PausesSuite) TestACheckOutWhenSpeechResumesIsWaitedFor() {
	s.transcriber.interims = true
	s.server.mu.Lock()
	s.server.decideAfter = 150 * time.Millisecond
	s.server.mu.Unlock()
	s.ending(0.1)
	s.say(1000, true)
	s.True(next[stt.Transcript](&s.transcribing).Interim)
	s.say(220, false)
	s.say(400, true)
	s.answered()
	shown := next[stt.Transcript](&s.transcribing)
	s.True(shown.Interim, "the pause's words, though the caller went on")
	s.InDelta(float64(300+1000+200), shown.AudioDurationMs, 40)
	s.say(220, false)
	s.answered()
	decisions, withWords, _ := s.counts()
	s.Equal([2]int{2, 2}, [2]int{decisions, withWords}, "the next pause is asked about afresh, with its words")
	s.True(next[stt.Transcript](&s.transcribing).Interim)

	s.ending(0.999)
	s.say(400, true)
	s.say(220, false)
	s.say(400, true)
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	s.Equal(int64(1), end.Utterance, "the ruling that ended the turn stands, though the caller went on before it came")
	s.say(400, true)
	s.say(220, false)
	again := next[stt.Transcript](&s.transcribing)
	s.Equal(int64(2), again.Utterance, "the speech that resumed is the next utterance")
}

// A turn a check ended is over whatever comes next. Speech that resumes before its words are
// written, the caller going on or somebody else in the room, is the next utterance's: the
// final goes out with the words when they come, rather than being thrown away with the pause
// as if the model had never ruled, which left a turn open for as long as the room talked.
func (s *PausesSuite) TestATurnACheckEndedIsOverThoughSpeechResumesBeforeItsWords() {
	s.server.mu.Lock()
	s.server.wordsAfter = 300 * time.Millisecond
	s.server.mu.Unlock()
	s.say(1000, true)
	s.say(220, false)
	s.answered()
	s.say(200, true)
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	s.Equal(int64(1), end.Utterance)
	s.Equal("Two tickets to Bilbao, please.", end.Text)
	s.Len(s.agent.rulings(), 1, "the ruling handed over")

	s.say(800, true)
	s.say(220, false)
	again := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, again.Mode)
	s.Equal(int64(2), again.Utterance, "the speech that resumed is the next utterance")
	decisions, withWords, _ := s.counts()
	s.Equal([2]int{2, 2}, [2]int{decisions, withWords})
}

// A pause the model waits on is asked about again every interval, for the decision alone,
// and the turn it ends goes out with the first check's words.
func (s *PausesSuite) TestAPauseTheModelWaitsOnIsAskedAgainForTheDecisionAlone() {
	s.ending(0.5)
	s.say(1000, true)
	s.say(220, false)
	s.answered()
	s.none()
	s.ending(0.999)
	s.say(200, false)
	s.none()
	s.say(120, false)
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	s.Equal("Two tickets to Bilbao, please.", end.Text)
	s.InDelta(500, float64(s.agent.rulings()[0].Paused.Milliseconds()), 40, "the second check, 300 ms after the first")
	decisions, withWords, transcripts := s.counts()
	s.Equal([3]int{2, 1, 0}, [3]int{decisions, withWords, transcripts})
}

// The session's choice of a point reads each check: a point that asks for two checks in a
// row ends the turn on the second, 300 ms after the first, with the first check's words.
func (s *PausesSuite) TestTheSessionsPointReadsEachCheck() {
	s.agent.hearer = NewHearer(s.client, EndOfTurn{MaxWaitMs: 1400}, slog.New(slog.DiscardHandler))
	s.say(1000, true)
	s.say(220, false)
	s.answered()
	s.none()
	s.say(320, false)
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	ruled := s.agent.rulings()[0]
	s.Equal("max_wait_ms:1400", ruled.Ending.Name)
	s.Equal(2, ruled.InARow)
	s.InDelta(500, float64(ruled.Paused.Milliseconds()), 40)
	decisions, withWords, _ := s.counts()
	s.Equal([2]int{2, 1}, [2]int{decisions, withWords})
}

// A check is asked once the one before has answered, so a slow answer makes the next check
// late. It is still the one after the last: a point of two checks in a row ends the turn on
// it, rather than at the cap.
func (s *PausesSuite) TestACheckAfterASlowAnswerIsStillTheNextInTheRow() {
	s.agent.hearer = NewHearer(s.client, EndOfTurn{MaxWaitMs: 1400}, slog.New(slog.DiscardHandler))
	s.server.mu.Lock()
	s.server.decideAfter = 300 * time.Millisecond
	s.server.mu.Unlock()
	s.say(1000, true)
	s.say(220, false)
	// The caller stays quiet for twice the interval while the first check is answered.
	s.say(600, false)
	s.answered()
	s.server.mu.Lock()
	s.server.decideAfter = 0
	s.server.mu.Unlock()
	s.say(40, false)
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	ruled := s.agent.rulings()[0]
	s.Equal(2, ruled.InARow)
	s.True(ruled.Ended)
	s.InDelta(860, float64(ruled.Paused.Milliseconds()), 40, "the second check, as soon as the first had answered")
}

// Speech after a pause the model waited on begins another pause, whose first check writes
// the whole utterance again; the check of the pause before answers no one.
func (s *PausesSuite) TestSpeechAfterAPauseBeginsAnother() {
	s.ending(0.5)
	s.say(1000, true)
	s.say(220, false)
	s.answered()
	s.idle()
	s.say(600, true)
	s.ending(0.999)
	s.say(220, false)
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(int64(1), end.Utterance)
	_, withWords, _ := s.counts()
	s.Equal(2, withWords)
	requests := s.requests()
	s.Greater(requests[1], requests[0]+500*SampleRate/1000, "the whole utterance, the second time too")
	s.Len(s.agent.rulings(), 1)
}

// The utterance a check ended is over: the next speech is the next utterance, with none of
// its audio.
func (s *PausesSuite) TestTheNextUtteranceBeginsAfterTheOneACheckEnded() {
	s.say(1000, true)
	s.say(220, false)
	s.Equal(int64(1), next[stt.Transcript](&s.transcribing).Utterance)
	s.say(100, false)
	s.say(600, true)
	s.say(220, false)
	again := next[stt.Transcript](&s.transcribing)
	s.Equal(int64(2), again.Utterance)
	s.InDelta(float64(100+40+600+200), again.AudioDurationMs, 60, "from where the last ended")
}

// The answers of the server's frames over the agent: at a pause it says what to do about the
// floor, with no p_eot.
const (
	stopping   = `{"answer":"stop","answer_probability":0.9,"options":[],"decide_ms":1,"ruling":{"disposition":"respond","floor":"stop"}}`
	continuing = `{"answer":"continue","answer_probability":0.9,"options":[],"decide_ms":1,"ruling":{"disposition":"ignore","floor":"continue"}}`
)

// final is the next final, past the words shown meanwhile.
func (s *PausesSuite) final() stt.Transcript {
	s.T().Helper()
	for {
		if said := next[stt.Transcript](&s.transcribing); said.Mode == stt.ModeFinal {
			return said
		}
	}
}

// pausing has the caller quiet for ms, a check at a time: frames come faster than the server
// answers, and a check is asked only once the one before has.
func (s *PausesSuite) pausing(ms int) {
	for ; ms > 0; ms -= 100 {
		s.say(100, false)
		s.answered()
	}
}

// sayingWords has the caller talk until words of the utterance are written while they talk,
// an interim: a caller saying words, where a noise the speech gate opened on has none. The
// test turns interims on before any audio.
func (s *PausesSuite) sayingWords() {
	s.T().Helper()
	s.say(int((interimEvery+100*time.Millisecond)/time.Millisecond), true)
	said := next[stt.Transcript](&s.transcribing)
	s.Require().True(said.Interim, "the words so far: %+v", said)
}

// noFinal is none for a caller whose words so far are shown: interims may come, a final not.
func (s *PausesSuite) noFinal() {
	s.T().Helper()
	for {
		select {
		case event := <-s.transcriber.Events():
			said, ok := event.(stt.Transcript)
			s.Require().False(ok && !said.Interim, "a final: %+v", event)
		case <-time.After(100 * time.Millisecond):
			return
		}
	}
}

// Over the agent the model's answer at a pause says what to do about the floor, and not whether
// the caller has finished: it has no p_eot. A pause the agent talks through, in words the caller
// began before they could hear it, ends at the policy's cap, on the ruling of its one check,
// which stands until then: it costs one request, not one every interval to the cap.
func (s *PausesSuite) TestOverTheAgentAPauseEndsAtTheCap() {
	s.transcriber.interims = true
	s.server.mu.Lock()
	s.server.speakingDecision = continuing
	s.server.words = "Uh-huh."
	s.server.mu.Unlock()
	s.sayingWords()
	s.agent.speaks(true)
	s.say(280, true)
	s.pausing(2300)
	s.noFinal()
	s.Empty(s.agent.rulings(), "a check over the agent ended the turn before the cap")
	s.pausing(500)
	s.Equal("Uh-huh.", s.final().Text)
	ruled := s.agent.rulings()[0]
	s.True(ruled.Speaking)
	s.Equal(harness.Decided{Disposition: harness.Ignore, Floor: harness.Continue}, ruled.Ruling)
	s.GreaterOrEqual(ruled.Paused, 2500*time.Millisecond, "the cap ended the turn")
	decisions, withWords, transcripts := s.counts()
	s.Equal([3]int{2, 2, 1}, [3]int{decisions, withWords, transcripts}, "one check while the caller talked over the agent, one at the pause whose ruling stood to the cap, and the words so far")
	s.True(s.server.turns[0].Speaking)
}

// shortening is the server's ruling over the agent that the caller added one more item for
// the request being answered, at a pause (respond) and while they talk on (wait).
const (
	shortening  = `{"answer":"shorten","answer_probability":0.99,"options":[],"decide_ms":1,"ruling":{"disposition":"respond","floor":"shorten"}}`
	shortenedOn = `{"answer":"shorten","answer_probability":0.99,"options":[],"decide_ms":1,"ruling":{"disposition":"wait","floor":"shorten"}}`
)

// Once the agent has given way, the floor is the caller's, and a ruling at their pause that
// they take it ends their turn. On the TPU, "And in Lisbon." over a forecast was ruled shorten
// as it was said, the agent shortened the forecast, and the pause's first check, over the
// tail, ruled it shorten again: with the floor free the checks that followed heard "And in
// Lisbon." with no conversation and waited (p_eot 0.04 to 0.23), and it was answered 2.12 s
// after the caller's voice, against 0.35 s before #1829.
func (s *PausesSuite) TestAShortenedFollowUpIsAnsweredAtItsPausesFirstCheck() {
	s.server.mu.Lock()
	s.server.unfinishedDecision, s.server.speakingDecision = shortenedOn, shortening
	s.server.words = "And in Lisbon."
	s.server.mu.Unlock()
	s.ending(0.05)
	s.agent.speaks(true)
	s.say(800, true)
	s.Eventually(func() bool { return len(s.agent.overheardSoFar()) > 0 }, 5*time.Second, time.Millisecond,
		"the shortening was never handed over")
	s.agent.givesWay()
	s.pausing(200)
	end := s.final()
	s.Equal("And in Lisbon.", end.Text)
	s.Equal(int64(1), end.Utterance)
	ruled := s.agent.rulings()[0]
	s.True(ruled.Speaking, "the check over the agent's tail ended the turn")
	s.Equal(harness.Decided{Disposition: harness.Respond, Floor: harness.Shorten}, ruled.Ruling)
	s.Less(ruled.Paused, 300*time.Millisecond, "at the pause's first check")
}

// Once the agent has given way, a ruling at the caller's pause that it go on ends nothing: on
// a call, "Last four 9821," shortened the reply in flight, and the check at the comma, over its
// tail, ruled continue with its words written as nothing. The caller goes on, and it is one
// utterance.
func (s *PausesSuite) TestOnceTheAgentGaveWayARulingThatItGoOnEndsNothing() {
	nothing := ""
	s.server.mu.Lock()
	s.server.speakingDecision, s.server.speakingWords = continuing, &nothing
	s.server.unfinishedDecision = continuing
	s.server.words = "Last four 9821, 14 Cedar Lane."
	s.server.mu.Unlock()
	s.agent.speaks(true)
	s.agent.givesWay()
	s.say(800, true)
	s.pausing(200)
	s.say(800, true)
	s.agent.speaks(false)
	s.pausing(200)
	end := s.final()
	s.Equal(int64(1), end.Utterance, "one utterance, through the pause at the comma")
	s.Equal("Last four 9821, 14 Cedar Lane.", end.Text)
}

// A ruling over the agent stands while it talks on, and once it is quiet the pause is the
// caller's: it is asked about at once with the floor free, not at the next interval, nor at
// the cap.
func (s *PausesSuite) TestAPauseOverTheAgentIsAskedAboutOnceItIsQuiet() {
	s.transcriber.interims = true
	s.server.mu.Lock()
	s.server.speakingDecision = continuing
	s.server.mu.Unlock()
	s.sayingWords()
	s.agent.speaks(true)
	s.say(280, true)
	s.pausing(200)
	s.pausing(300)
	s.idle()
	decisions, _, _ := s.counts()
	s.Equal(2, decisions, "one check while the caller talked over the agent, and one at the pause, whose ruling stands while it talks on")
	s.agent.speaks(false)
	s.pausing(200)
	end := s.final()
	s.Equal(int64(1), end.Utterance)
	ruled := s.agent.rulings()[0]
	s.False(ruled.Speaking, "ended with the floor free")
	s.Less(ruled.Paused, 800*time.Millisecond, "asked about as soon as the agent was quiet, %v into the pause", ruled.Paused)
}

// warnings is what the transcriber warns of, from goroutines of its own.
type warnings struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (w *warnings) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *warnings) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

// An utterance that ends with no words sends nothing, and is a warning only where words were
// lost: the model ruled them to be answered and the server wrote none, saying no why. A murmur
// over the agent the server wrote nothing of, as it ruled it ignored, is no warning: on a call,
// every "uh-huh" over the agent would be one.
func (s *PausesSuite) TestOnlyWordsLostAreAWarning() {
	warned := &warnings{}
	s.transcriber.logger = slog.New(slog.NewTextHandler(warned, &slog.HandlerOptions{Level: slog.LevelWarn}))
	nothing := ""
	s.server.mu.Lock()
	s.server.speakingDecision, s.server.speakingWords, s.server.blanked = continuing, &nothing, "ignored"
	s.server.mu.Unlock()
	s.agent.speaks(true)
	s.say(280, true)
	s.pausing(2800)
	s.none()
	s.Empty(warned.String(), "a murmur over the agent")

	s.server.mu.Lock()
	s.server.words, s.server.blanked = "", "language"
	s.server.mu.Unlock()
	s.agent.speaks(false)
	s.say(400, true)
	s.pausing(300)
	s.none()
	s.Empty(warned.String(), "a voice in another language")

	s.server.mu.Lock()
	s.server.blanked = ""
	s.server.mu.Unlock()
	s.say(400, true)
	s.pausing(300)
	s.none()
	s.Contains(warned.String(), "came back with no words", "words ruled to be answered, with no reason for none")
}

// An utterance begun over the agent, while the caller could hear it, that the model rules the
// agent may talk through ends at its pause's first check, on that one request: a murmur, a
// cough, the agent's own voice heard back. What the caller says next is an utterance of its
// own. Run on to the cap, a murmur cost a check every interval, and the agent's echo took the
// caller's question that came after it in with it: with the floor free the model heard both
// and waited on them, and the question was answered 1.5 s later.
func (s *PausesSuite) TestATalkOverTheAgentGoesOnThroughEndsAtItsPause() {
	s.server.mu.Lock()
	s.server.speakingDecision, s.server.unfinishedDecision = continuing, continuing
	s.server.words = "Here are the forecasts you asked for."
	s.server.mu.Unlock()
	s.agent.heardIt()
	s.agent.speaks(true)
	s.say(800, true)
	s.pausing(200)
	end := s.final()
	s.Equal(int64(1), end.Utterance)
	ruled := s.agent.rulings()[0]
	s.True(ruled.Speaking)
	s.Equal(harness.Decided{Disposition: harness.Ignore, Floor: harness.Continue}, ruled.Ruling)
	s.Less(ruled.Paused, 300*time.Millisecond, "at the pause's first check")
	s.server.mu.Lock()
	pauseChecks := 0
	for _, turn := range s.server.turns {
		if turn.Speaking && !turn.Unfinished {
			pauseChecks++
		}
	}
	s.server.words = "Sorry, what was the second one?"
	s.server.mu.Unlock()
	s.Equal(1, pauseChecks, "one request for the pause")

	s.say(800, true)
	s.pausing(200)
	again := s.final()
	s.Equal(int64(2), again.Utterance, "the caller's own utterance")
	s.Equal("Sorry, what was the second one?", again.Text)
}

// Over the agent a check at a pause ends nothing before the cap. On a call the caller
// dictated "Last four 9821, 14 Cedar Lane" while a reply was in flight, and the check 200 ms
// into the pause at the comma ended the utterance on its first half, its words written as
// nothing: they were never heard. The utterance goes on through the pause, and ends by the bars
// once the agent is quiet, all its words in one final.
func (s *PausesSuite) TestAPauseOverTheAgentDoesNotEndTheUtterance() {
	nothing := ""
	s.server.mu.Lock()
	s.server.speakingDecision, s.server.speakingWords = continuing, &nothing
	s.server.unfinishedDecision = continuing
	s.server.words = "Last four 9821, 14 Cedar Lane."
	s.server.mu.Unlock()
	s.agent.speaks(true)
	s.say(800, true)
	// The caller's words so far are written by the check over the agent, which answers on a
	// goroutine of its own: the pause comes once it has. Sent at once, the pause could come
	// first, and its check found nothing written and ended the utterance as a noise.
	s.Eventually(func() bool {
		s.transcriber.mu.Lock()
		defer s.transcriber.mu.Unlock()
		return !s.transcriber.over.inFlight
	}, 5*time.Second, time.Millisecond, "the check over the agent never answered")
	s.pausing(200)
	s.say(800, true)
	s.agent.speaks(false)
	s.pausing(200)
	end := s.final()
	s.Equal(int64(1), end.Utterance, "one utterance, through the pause at the comma")
	s.Equal("Last four 9821, 14 Cedar Lane.", end.Text)
	s.Len(s.agent.rulings(), 1)
}

// An utterance none of which has been written by its pause over the agent is a noise the speech
// gate opened on before the reply, not a caller going on with their turn, and ends at that check
// as one begun over the agent does: what the caller says next is an utterance of its own. Left
// standing, a room's babble that never paused for the cap ran on through the reply and took
// the caller's next line in with it, answered a babble cycle late (6 of 15 restaurant
// confirmations on the TPU, against none before) or cut at the utterance limit.
func (s *PausesSuite) TestANoiseBegunBeforeTheReplyEndsAtItsPausesFirstCheck() {
	nothing := ""
	s.server.mu.Lock()
	s.server.speakingDecision, s.server.speakingWords = continuing, &nothing
	s.server.unfinishedDecision, s.server.unfinishedWords = continuing, &nothing
	s.server.mu.Unlock()
	s.say(280, true)
	s.agent.speaks(true)
	s.say(280, true)
	s.pausing(200)
	s.none()
	s.agent.speaks(false)
	s.say(800, true)
	s.pausing(200)
	end := s.final()
	s.Equal(int64(2), end.Utterance, "the caller's line is an utterance of its own")
	s.Equal("Two tickets to Bilbao, please.", end.Text)
}

// A stop ruled at a pause over the agent is acted on at once, with the pause's words, as one
// ruled while the caller talks on is (Overheard): a "stop" too short for a check over the agent
// without a pause, voiced for less than overAfter, is ruled on at its pause alone. The turn
// ends by the bars once the agent is quiet.
func (s *PausesSuite) TestAStopAtAPauseOverTheAgentIsActedOnAtOnce() {
	s.server.mu.Lock()
	s.server.speakingDecision = stopping
	s.server.words = "Stop."
	s.server.mu.Unlock()
	s.agent.speaks(true)
	s.say(280, true)
	s.pausing(200)
	s.Eventually(func() bool { return len(s.agent.overheardSoFar()) == 1 }, 5*time.Second, time.Millisecond, "the stop was not acted on")
	ruled := s.agent.overheardSoFar()[0]
	s.Equal(harness.Stop, ruled.Ruling.Floor)
	s.Equal("Stop.", ruled.Words)
	s.True(ruled.Overheard)
	s.Equal(int64(1), ruled.Utterance)
	s.False(ruled.Began.IsZero(), "when the caller began the stop")
	s.Empty(s.agent.rulings(), "a stop is no end of the turn")
	s.none()

	s.agent.speaks(false)
	s.pausing(300)
	end := s.final()
	s.Equal("Stop.", end.Text)
	s.Equal(int64(1), end.Utterance)
	s.False(s.agent.rulings()[0].Speaking, "the turn was ended by a check with the floor free")
}

// A check at a pause while the agent talks is asked the question over the agent, whether the
// caller stops or shortens it, and is reported as one, with how far into the pause it was and
// the reply it was about.
func (s *PausesSuite) TestAPauseCheckOverTheAgentIsReportedAsOneOverTheAgent() {
	var mu sync.Mutex
	var reported []Checked
	s.agent.hearer.OnCheck(func(c Checked) {
		mu.Lock()
		defer mu.Unlock()
		reported = append(reported, c)
	})
	s.server.mu.Lock()
	s.server.speakingDecision = stopping
	s.server.words = "Stop."
	s.server.mu.Unlock()
	s.agent.mu.Lock()
	s.agent.speaking, s.agent.reply = true, "turn-3"
	s.agent.mu.Unlock()
	s.say(280, true)
	s.pausing(200)
	s.Require().Eventually(func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(reported) > 0
	}, 5*time.Second, time.Millisecond)

	mu.Lock()
	checked := reported[0]
	mu.Unlock()
	s.True(checked.OverAgent, "asked whether the caller stops the agent")
	s.InDelta(200, float64(checked.Paused.Milliseconds()), 40, "at the pause's first check")
	s.Equal("turn-3", checked.Turn)
	s.Equal(harness.Stop, harness.Floor(checked.Answer.Ruling.Floor))
	s.Require().Eventually(func() bool { return len(s.agent.overheardSoFar()) == 1 }, 5*time.Second, time.Millisecond,
		"the stop was handed to the agent")
	handed := s.agent.overheardSoFar()[0]
	s.Equal(harness.Stop, handed.Ruling.Floor)
	s.Equal("Stop.", handed.Words)
	s.True(checked.Acted, "reported as the handoff it was")
	s.Empty(checked.Point, "no bar over the agent")
}

// A stop waiting for its pause's words that the utterance ending forgets is reported all the
// same, not acted on.
func (s *PausesSuite) TestAStopForgottenAsItsUtteranceEndsIsReportedNotActedOn() {
	var mu sync.Mutex
	var reported []Checked
	s.agent.hearer.OnCheck(func(c Checked) {
		mu.Lock()
		defer mu.Unlock()
		reported = append(reported, c)
	})
	s.transcriber.mu.Lock()
	s.transcriber.pendingStop = &pendingStop{
		utterance: 1,
		epoch:     1,
		ruled:     Ruled{Utterance: 1},
		checked:   Checked{Participant: "alice", OverAgent: true, Acted: true},
	}
	s.transcriber.newUtteranceLocked()
	s.transcriber.mu.Unlock()
	s.transcriber.reportDroppedStops()
	mu.Lock()
	defer mu.Unlock()
	s.Require().Len(reported, 1)
	s.False(reported[0].Acted)
	s.True(reported[0].OverAgent)
}

// overEcho is a bare "no, no" said over the agent's forecast on a line that hears the agent
// back, as the server writes a pause's words: the agent's own voice, then the caller's.
const overEcho = "Tomorrow in Lisbon, it will be sunny. No, no."

// stopAtAPause has the caller say words over the agent, voiced for less than a check over
// the agent waits for, and pause: the server rules at the pause's first check that the agent
// stop, with words written.
func (s *PausesSuite) stopAtAPause(words string) {
	s.T().Helper()
	s.server.mu.Lock()
	s.server.speakingDecision = stopping
	s.server.words = words
	s.server.mu.Unlock()
	s.agent.speaks(true)
	s.say(280, true)
	s.say(240, false)
	s.transcriber.mu.Lock()
	asked := s.transcriber.pause.checks
	s.transcriber.mu.Unlock()
	s.Require().Equal(1, asked, "the pause was not asked about")
}

// handedOver says the stop ruled at the pause reached the agent once, with the pause's words.
func (s *PausesSuite) handedOver() {
	s.T().Helper()
	s.Require().Eventually(func() bool { return len(s.agent.overheardSoFar()) > 0 }, 2*time.Second, time.Millisecond,
		"the stop was thrown away with the pause")
	// Never returns without waiting for its last check, so the check reads agent: the next
	// test's SetupTest replaces s.agent.
	agent := s.agent
	s.Never(func() bool { return len(agent.overheardSoFar()) > 1 }, 100*time.Millisecond, time.Millisecond, "handed over twice")
	ruled := s.agent.overheardSoFar()[0]
	s.Equal(harness.Stop, ruled.Ruling.Floor)
	s.Equal(overEcho, ruled.Words, "the pause's words, which the agent tells its own echo by")
	s.True(ruled.Overheard)
	s.InDelta(200, float64(ruled.Paused.Milliseconds()), 40, "ruled at the pause's first check")
	s.Equal(int64(1), ruled.Utterance)
	s.False(ruled.Began.IsZero(), "when the caller began the stop")
	s.Empty(s.agent.rulings(), "a stop is no end of the turn")
}

// A stop ruled at a pause over the agent is handed over with the pause's words though the
// caller is voiced again while its check is out: on a line that hears the agent back, or in a
// noisy room, the speech gate opens again almost at once, which ends the pause and not what
// was ruled on it. Thrown away with the pause, a bare "no, no" over the agent's forecast, ruled
// a stop at its 200 ms pause, left the agent talking to the end of its reply.
func (s *PausesSuite) TestAStopAtAPauseOverTheAgentIsHandedOverThoughSpeechResumesWhileItsCheckIsOut() {
	s.server.mu.Lock()
	s.server.decideAfter = 150 * time.Millisecond
	s.server.mu.Unlock()
	s.stopAtAPause(overEcho)
	s.say(200, true)
	s.handedOver()
}

// So is one whose check answered before speech resumed, its words still to come.
func (s *PausesSuite) TestAStopAtAPauseOverTheAgentIsHandedOverThoughSpeechResumesBeforeItsWords() {
	s.server.mu.Lock()
	s.server.wordsAfter = 300 * time.Millisecond
	s.server.mu.Unlock()
	s.stopAtAPause(overEcho)
	s.answered()
	s.Empty(s.agent.overheardSoFar(), "not before its words")
	s.say(200, true)
	s.handedOver()
}

// A stop at a pause whose words come back empty is not handed over, the caller voiced again or
// not: there is nothing to tell the agent's own echo from the caller by, and nothing heard is
// no reason to stop.
func (s *PausesSuite) TestAStopAtAPauseWithNoWordsIsNotHandedOver() {
	s.server.mu.Lock()
	s.server.wordsAfter = 300 * time.Millisecond
	s.server.mu.Unlock()
	s.stopAtAPause("")
	s.answered()
	s.say(200, true)
	agent := s.agent
	s.Never(func() bool { return len(agent.overheardSoFar()) > 0 }, 600*time.Millisecond, time.Millisecond,
		"a stop with no words was handed over")
}

// A stop at a pause whose words come only once its utterance has ended, a later pause's check
// having ended it with a ruling of its own, is about an utterance that is over: it is not
// handed over, as a check over the agent answered that late is not (overtaken), and the
// final's ruling is the one that stands.
func (s *PausesSuite) TestAStopAtAPauseIsNotHandedOverOnceItsUtteranceHasEnded() {
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	s.T().Cleanup(release)
	s.server.mu.Lock()
	s.server.wordsGate = gate
	s.server.mu.Unlock()
	s.agent.heardIt()
	s.stopAtAPause(overEcho)
	s.answered()
	// The caller goes on, and at their next pause the model lets the agent talk on, which ends
	// the utterance, as they had heard the agent when they began it.
	s.server.mu.Lock()
	s.server.speakingDecision = continuing
	s.server.words = "Tomorrow in Lisbon, it will be sunny with a high of 24."
	s.server.mu.Unlock()
	s.say(200, true)
	s.say(240, false)
	end := s.final()
	s.Equal(int64(1), end.Utterance)
	s.Require().Len(s.agent.rulings(), 1)
	s.say(20, false)
	release()
	agent := s.agent
	s.Never(func() bool { return len(agent.overheardSoFar()) > 0 }, 300*time.Millisecond, time.Millisecond,
		"a stop about an utterance that has ended was handed over")
}

// The checks in a row a point asks for are counted from a pause's first check with the floor
// free: one asked over the agent has no p_eot to count. Counted as the pause's first, it left
// the run of an earlier pause going into this one, and a point of two checks in a row ended
// the turn on one.
func (s *PausesSuite) TestChecksInARowAreCountedFromThePausesFirstWithTheFloorFree() {
	s.agent.hearer = NewHearer(s.client, EndOfTurn{MaxWaitMs: 1400}, slog.New(slog.DiscardHandler))
	s.transcriber.interims = true
	s.server.mu.Lock()
	s.server.speakingDecision = continuing
	s.server.mu.Unlock()
	s.sayingWords()
	s.pausing(200)
	s.say(400, true)
	s.noFinal()
	s.agent.speaks(true)
	s.pausing(200)
	s.agent.speaks(false)
	s.pausing(300)
	s.noFinal()
	s.Empty(s.agent.rulings(), "the turn ended on one check with the floor free")
	s.pausing(300)
	s.Equal(stt.ModeFinal, s.final().Mode)
	// The first with the floor free was asked as soon as the agent was quiet, 220 ms in.
	s.Equal(520*time.Millisecond, s.agent.rulings()[0].Paused, "the second check in a row with the floor free ended it")
}

// An utterance is never let go of in silence: the words of the pause that ended it may come
// back empty where a check over the agent wrote some of it, as the server wrote nothing of
// "Last four: ninety-eight twenty-one." at its end on a call, and the final is those words.
func (s *PausesSuite) TestAFinalWithNoWordsKeepsWhatACheckOverTheAgentWrote() {
	over := "Last four: ninety-eight twenty-one."
	s.server.mu.Lock()
	s.server.unfinishedDecision, s.server.unfinishedWords = continuing, &over
	s.server.words = ""
	s.server.mu.Unlock()
	s.agent.speaks(true)
	s.say(800, true)
	s.Eventually(func() bool {
		s.server.mu.Lock()
		defer s.server.mu.Unlock()
		return slices.ContainsFunc(s.server.turns, func(turn Turn) bool { return turn.Unfinished })
	}, 5*time.Second, time.Millisecond, "the caller was never asked about over the agent")
	s.Eventually(func() bool {
		s.transcriber.mu.Lock()
		defer s.transcriber.mu.Unlock()
		return !s.transcriber.over.inFlight
	}, 5*time.Second, time.Millisecond, "the check over the agent never answered")
	s.agent.speaks(false)
	s.pausing(200)
	end := s.final()
	s.Equal(over, end.Text)
	s.Equal(int64(1), end.Utterance)
	s.Len(s.agent.rulings(), 1)
}

// A pause whose words the server wrote none of on purpose, saying why, keeps none of what a
// check over the agent wrote either. The pause heard the whole utterance, a voice in another
// language; the check over the agent heard less of it and wrote it as words in the caller's
// ("They got ill."), which were the final and answered.
func (s *PausesSuite) TestAFinalTheServerBlankedOnPurposeKeepsNothingACheckOverTheAgentWrote() {
	over := "They got ill."
	s.server.mu.Lock()
	s.server.unfinishedDecision, s.server.unfinishedWords = continuing, &over
	s.server.words = ""
	s.server.mu.Unlock()
	s.agent.speaks(true)
	s.say(800, true)
	s.Eventually(func() bool {
		s.transcriber.mu.Lock()
		defer s.transcriber.mu.Unlock()
		return s.transcriber.over.words == over
	}, 5*time.Second, time.Millisecond, "the check over the agent never wrote its words")
	s.server.mu.Lock()
	s.server.blanked = "language"
	s.server.mu.Unlock()
	s.agent.speaks(false)
	s.pausing(200)
	s.none()
	s.Empty(s.agent.rulings())
}

// A noise the model hears no words in ends nothing it sends: no final, no ruling.
func (s *PausesSuite) TestNoWordsAreNothingHeard() {
	s.server.mu.Lock()
	s.server.words = ""
	s.server.mu.Unlock()
	s.say(400, true)
	s.say(3000, false)
	s.none()
	s.Empty(s.agent.rulings())
	_, withWords, transcripts := s.counts()
	s.Equal([2]int{1, 0}, [2]int{withWords, transcripts})
}

// A turn a check ended waits for its words however long they take, past the transcriber's
// own end: a long utterance takes seconds to write, and asking for its words again would
// only take longer.
func (s *PausesSuite) TestATurnACheckEndedWaitsForItsWords() {
	s.server.mu.Lock()
	s.server.wordsAfter = 300 * time.Millisecond
	s.server.mu.Unlock()
	s.say(1000, true)
	s.say(220, false)
	s.answered()
	s.say(int((endAfter+checkGrace)/time.Millisecond)+200, false)
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	s.Len(s.agent.rulings(), 1)
	_, withWords, transcripts := s.counts()
	s.Equal([2]int{1, 0}, [2]int{withWords, transcripts})
}

// Words asked for alone, at a pause no check could rule on, are of an utterance that is
// over once a later check has ended it: they are dropped rather than sent after its final,
// where they would be taken for the next utterance's and answered again.
func (s *PausesSuite) TestWordsAskedForAloneAreDroppedOnceACheckEndedTheUtterance() {
	gate := make(chan struct{})
	s.server.mu.Lock()
	s.server.failingDecides = 1
	s.server.transcribeGate = gate
	s.server.mu.Unlock()
	s.say(1000, true)
	s.say(220, false)
	s.answered()
	// The check failed, so the pause's words are asked for alone, of a server that is slow.
	s.say(20, false)
	s.Eventually(func() bool {
		s.server.mu.Lock()
		defer s.server.mu.Unlock()
		return s.server.held == 1
	}, 5*time.Second, time.Millisecond)

	// The caller goes on, and the next pause's check ends the utterance on its own words.
	s.say(600, true)
	s.say(220, false)
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	s.Equal(int64(1), end.Utterance)
	s.Len(s.agent.rulings(), 1)

	// The slow words come back: nothing of the utterance follows its final.
	close(gate)
	s.none()
}

// A pause the server can't rule on is left to the words alone, as with no agent.
func (s *PausesSuite) TestAPauseTheServerCantRuleOnIsLeftToTheWordsAlone() {
	s.server.mu.Lock()
	s.server.failDecide = true
	s.server.mu.Unlock()
	s.say(1000, true)
	s.say(220, false)
	s.answered()
	s.say(int(endAfter/time.Millisecond), false)
	for _, mode := range []stt.Mode{stt.ModeReplacement, stt.ModeFinal} {
		s.Equal(mode, next[stt.Transcript](&s.transcribing).Mode)
	}
	s.Empty(s.agent.rulings())
}

// A second check that returns after the first check's words failed is ignored: it does not
// report Acted=true, and the pause falls back to ending on the words alone.
func (s *PausesSuite) TestALateSecondCheckAfterAwaitFailsIsNotReportedAsActed() {
	var mu sync.Mutex
	var reported []Checked
	s.agent.hearer.OnCheck(func(c Checked) {
		mu.Lock()
		defer mu.Unlock()
		reported = append(reported, c)
	})
	wordsGate := make(chan struct{})
	releaseWords := sync.OnceFunc(func() { close(wordsGate) })
	s.T().Cleanup(releaseWords)
	s.ending(0.1)
	s.server.mu.Lock()
	s.server.wordsGate = wordsGate
	s.server.wordsBusy = true
	s.server.mu.Unlock()

	s.say(1000, true)
	s.say(220, false)
	s.answered()

	decideGate := make(chan struct{})
	releaseDecide := sync.OnceFunc(func() { close(decideGate) })
	s.T().Cleanup(releaseDecide)
	s.ending(0.999)
	s.server.mu.Lock()
	s.server.decideGate = decideGate
	s.server.mu.Unlock()
	s.say(300, false)
	s.Require().Eventually(func() bool {
		s.server.mu.Lock()
		defer s.server.mu.Unlock()
		return s.server.decideHeld == 1
	}, 5*time.Second, time.Millisecond, "the second check never reached the server")

	beforeBusy := testutil.ToFloat64(transcribeFailures.WithLabelValues("busy"))
	releaseWords()
	s.Require().Eventually(func() bool {
		return testutil.ToFloat64(transcribeFailures.WithLabelValues("busy")) > beforeBusy
	}, 5*time.Second, time.Millisecond, "await did not record the words failure")

	releaseDecide()
	s.Require().Eventually(func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(reported) == 2
	}, 5*time.Second, time.Millisecond, "the late second check was never reported")

	mu.Lock()
	second := reported[1]
	mu.Unlock()
	s.False(second.Acted, "a late check returning after await failed must not report Acted=true")

	s.say(int(endAfter/time.Millisecond), false)
	for _, mode := range []stt.Mode{stt.ModeReplacement, stt.ModeFinal} {
		s.Equal(mode, next[stt.Transcript](&s.transcribing).Mode)
	}
	s.Empty(s.agent.rulings())
}

// A second check over the agent that rules a stop after the first check's words already failed
// must not strand the stop in t.stopping and must report Acted=false immediately.
func (s *PausesSuite) TestALateSecondCheckStoppingOverAgentAfterAwaitFailsDoesNotStrandStop() {
	var mu sync.Mutex
	var reported []Checked
	s.agent.hearer.OnCheck(func(c Checked) {
		mu.Lock()
		defer mu.Unlock()
		reported = append(reported, c)
	})
	wordsGate := make(chan struct{})
	releaseWords := sync.OnceFunc(func() { close(wordsGate) })
	s.T().Cleanup(releaseWords)
	s.ending(0.1)
	s.server.mu.Lock()
	s.server.wordsGate = wordsGate
	s.server.wordsBusy = true
	s.server.mu.Unlock()

	s.say(1000, true)
	s.say(220, false)
	s.answered()

	s.agent.speaks(true)
	decideGate := make(chan struct{})
	releaseDecide := sync.OnceFunc(func() { close(decideGate) })
	s.T().Cleanup(releaseDecide)
	s.server.mu.Lock()
	s.server.speakingDecision = `{"answer":"stop","answer_probability":0.9,"options":[],"decide_ms":1,"ruling":{"disposition":"wait","floor":"stop"}}`
	s.server.decideGate = decideGate
	s.server.mu.Unlock()
	s.say(300, false)
	s.Require().Eventually(func() bool {
		s.server.mu.Lock()
		defer s.server.mu.Unlock()
		return s.server.decideHeld == 1
	}, 5*time.Second, time.Millisecond, "the second check never reached the server")

	beforeBusy := testutil.ToFloat64(transcribeFailures.WithLabelValues("busy"))
	releaseWords()
	s.Require().Eventually(func() bool {
		return testutil.ToFloat64(transcribeFailures.WithLabelValues("busy")) > beforeBusy
	}, 5*time.Second, time.Millisecond, "await did not record the words failure")

	releaseDecide()
	s.Require().Eventually(func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(reported) == 2
	}, 5*time.Second, time.Millisecond, "the late second check was never reported")

	mu.Lock()
	second := reported[1]
	mu.Unlock()
	s.False(second.Acted, "a late stop returning after await failed must report Acted=false")
	s.transcriber.mu.Lock()
	s.Nil(s.transcriber.pendingStop, "no stop may be stranded after await exited")
	s.transcriber.mu.Unlock()
	s.Empty(s.agent.overheardSoFar())
}

// Clearing the asker with AskOnPauses(nil) while an ended pause is waiting for its words must
// not panic in finish(), and the utterance's final transcript is still delivered.
func (s *PausesSuite) TestClearingAskerWhileEndedPauseAwaitsWordsDoesNotPanic() {
	wordsGate := make(chan struct{})
	releaseWords := sync.OnceFunc(func() { close(wordsGate) })
	s.T().Cleanup(releaseWords)
	s.ending(0.999)
	s.server.mu.Lock()
	s.server.wordsGate = wordsGate
	s.server.mu.Unlock()

	s.say(1000, true)
	s.say(220, false)
	s.answered()

	s.transcriber.AskOnPauses(nil)
	releaseWords()

	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	s.Equal("Two tickets to Bilbao, please.", end.Text)
	s.Empty(s.agent.rulings())
}

// If speech resumes while a second check is in flight and the first check's words fail, the
// epoch advances to idle so the late second check is ignored and the next pause is checked
// afresh rather than stuck in failed fallback.
func (s *PausesSuite) TestSpeechResumingBeforeAwaitFailsResetsTheNextPause() {
	wordsGate := make(chan struct{})
	releaseWords := sync.OnceFunc(func() { close(wordsGate) })
	s.T().Cleanup(releaseWords)
	s.ending(0.1)
	s.server.mu.Lock()
	s.server.wordsGate = wordsGate
	s.server.wordsBusy = true
	s.server.mu.Unlock()

	s.say(1000, true)
	s.say(220, false)
	s.answered()

	decideGate := make(chan struct{})
	releaseDecide := sync.OnceFunc(func() { close(decideGate) })
	s.T().Cleanup(releaseDecide)
	s.ending(0.999)
	s.server.mu.Lock()
	s.server.decideGate = decideGate
	s.server.mu.Unlock()
	s.say(300, false)
	s.Require().Eventually(func() bool {
		s.server.mu.Lock()
		defer s.server.mu.Unlock()
		return s.server.decideHeld == 1
	}, 5*time.Second, time.Millisecond)

	// Speech resumes while check #2 is in flight, then await(c1) fails.
	s.say(100, true)
	beforeBusy := testutil.ToFloat64(transcribeFailures.WithLabelValues("busy"))
	releaseWords()
	s.Require().Eventually(func() bool {
		return testutil.ToFloat64(transcribeFailures.WithLabelValues("busy")) > beforeBusy
	}, 5*time.Second, time.Millisecond)
	releaseDecide()

	// Next pause in the same utterance is checked afresh and ends immediately (not at endAfter).
	s.server.mu.Lock()
	s.server.wordsBusy = false
	s.server.mu.Unlock()
	s.say(240, false)
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	s.Equal("Two tickets to Bilbao, please.", end.Text)
	s.Len(s.agent.rulings(), 1)
}

// A check still in flight when cap+checkGrace elapses (before endAfter) must be ignored when
// it returns: checksPause marks the pause failed, so the late check reports Acted=false and
// the pause ends on the words alone.
func (s *PausesSuite) TestALateCheckAfterCapAndGraceFailsIsNotReportedAsActed() {
	var mu sync.Mutex
	var reported []Checked
	s.agent.hearer.OnCheck(func(c Checked) {
		mu.Lock()
		defer mu.Unlock()
		reported = append(reported, c)
	})
	decideGate := make(chan struct{})
	releaseDecide := sync.OnceFunc(func() { close(decideGate) })
	s.T().Cleanup(releaseDecide)
	s.ending(0.999)
	s.server.mu.Lock()
	// cap_ms=1000 so cap+checkGrace (2000ms) fires before endAfter (2500ms), keeping the epoch
	// alive while the in-flight check is still pending.
	s.server.info = `{"template":"t","end_of_turn":{"first_check_ms":200,"first_pause_logit":0.5,"interval_ms":300,"cap_ms":1000,` +
		`"default":"safe","presets":{"safe":1100,"fast":500},"frontier":[` + testFrontier + `]}}`
	s.server.decideGate = decideGate
	s.server.mu.Unlock()

	s.say(1000, true)
	s.say(220, false)
	s.Require().Eventually(func() bool {
		s.server.mu.Lock()
		defer s.server.mu.Unlock()
		return s.server.decideHeld == 1
	}, 5*time.Second, time.Millisecond)

	// Advance past cap + checkGrace (2000ms) but before endAfter (2500ms).
	s.say(1820, false)
	releaseDecide()
	s.Require().Eventually(func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(reported) == 1
	}, 5*time.Second, time.Millisecond)
	mu.Lock()
	first := reported[0]
	mu.Unlock()
	s.False(first.Acted, "a late check returning after cap+checkGrace must not report Acted=true")

	// Finish the pause at endAfter: falls back to words alone, no agent ruling.
	s.say(int(endAfter/time.Millisecond), false)
	for _, mode := range []stt.Mode{stt.ModeReplacement, stt.ModeFinal} {
		s.Equal(mode, next[stt.Transcript](&s.transcribing).Mode)
	}
	s.Empty(s.agent.rulings())
}

// Clearing the asker while standsOver is polling Speaking() must not launch a recheck with a
// nil asker; the pause falls back to ending on the words alone.
func (s *PausesSuite) TestClearingAskerDuringStandsOverPollDoesNotPanic() {
	s.agent.speaks(true)
	s.server.mu.Lock()
	s.server.speakingDecision = `{"answer":"stop","answer_probability":0.9,"options":[],"decide_ms":1,"ruling":{"disposition":"wait","floor":"stop"}}`
	s.server.mu.Unlock()
	s.say(280, true)
	s.say(240, false)
	s.answered()

	// Next poll of Speaking() reports false and clears the asker concurrently.
	s.agent.mu.Lock()
	s.agent.speaking = false
	s.agent.onSpeaking = func() { s.transcriber.AskOnPauses(nil) }
	s.agent.mu.Unlock()

	s.say(120, false)
	s.transcriber.mu.Lock()
	checks := s.transcriber.pause.checks
	s.transcriber.mu.Unlock()
	s.Equal(1, checks, "no recheck may be launched after AskOnPauses(nil) during standsOver")

	s.say(int(endAfter/time.Millisecond), false)
	for _, mode := range []stt.Mode{stt.ModeReplacement, stt.ModeFinal} {
		said := next[stt.Transcript](&s.transcribing)
		s.Equal(mode, said.Mode)
		s.Equal("Two tickets to Bilbao, please.", said.Text)
	}
	s.Empty(s.agent.rulings())
}

// Clearing the asker while checksHeld is polling Speaking() must not launch checkHeld with a
// nil asker; the utterance falls back to ending on the words alone without panicking.
func (s *PausesSuite) TestClearingAskerDuringChecksHeldPollDoesNotPanic() {
	s.say(1080, true)

	s.agent.mu.Lock()
	s.agent.speaking = false
	s.agent.onSpeaking = func() { s.transcriber.AskOnPauses(nil) }
	s.agent.mu.Unlock()

	s.say(40, true)
	s.transcriber.mu.Lock()
	asked := s.transcriber.still.asked
	s.transcriber.mu.Unlock()
	s.Zero(asked, "no held check may be launched after AskOnPauses(nil) during Speaking() poll")

	s.say(int(endAfter/time.Millisecond)+40, false)
	for _, mode := range []stt.Mode{stt.ModeReplacement, stt.ModeFinal} {
		said := next[stt.Transcript](&s.transcribing)
		s.Equal(mode, said.Mode)
		s.Equal("Two tickets to Bilbao, please.", said.Text)
	}
	s.Empty(s.agent.rulings())
}

// If await fails while standsOver is polling Speaking(), standsOver must not overwrite
// pauseFailedFallback with pauseWaitingNextCheck or launch a recheck.
func (s *PausesSuite) TestAwaitFailingDuringStandsOverPollDoesNotLaunchRecheck() {
	wordsGate := make(chan struct{})
	releaseWords := sync.OnceFunc(func() { close(wordsGate) })
	s.T().Cleanup(releaseWords)
	s.agent.speaks(true)
	s.server.mu.Lock()
	s.server.speakingDecision = `{"answer":"stop","answer_probability":0.9,"options":[],"decide_ms":1,"ruling":{"disposition":"wait","floor":"stop"}}`
	s.server.wordsGate = wordsGate
	s.server.wordsBusy = true
	s.server.mu.Unlock()

	s.say(280, true)
	s.say(240, false)
	s.answered()

	beforeBusy := testutil.ToFloat64(transcribeFailures.WithLabelValues("busy"))
	s.agent.mu.Lock()
	s.agent.speaking = false
	s.agent.onSpeaking = func() {
		releaseWords()
		s.Require().Eventually(func() bool {
			return testutil.ToFloat64(transcribeFailures.WithLabelValues("busy")) > beforeBusy
		}, 5*time.Second, time.Millisecond)
	}
	s.agent.mu.Unlock()

	s.say(120, false)
	s.transcriber.mu.Lock()
	checks, state := s.transcriber.pause.checks, s.transcriber.pause.state
	s.transcriber.mu.Unlock()
	s.Equal(1, checks, "no recheck may be launched after await failed during standsOver poll")
	s.Equal(pauseFailedFallback, state, "standsOver must not overwrite pauseFailedFallback")
}

// Speech that begins and ends while the previous utterance is in pauseEndedAwaitingWords
// must be carried into the next utterance rather than wiped when endedOnCheck runs.
func (s *PausesSuite) TestShortSpeechDuringPauseEndedAwaitingWordsIsNotDropped() {
	wordsGate := make(chan struct{})
	releaseWords := sync.OnceFunc(func() { close(wordsGate) })
	s.T().Cleanup(releaseWords)
	s.server.mu.Lock()
	s.server.wordsGate = wordsGate
	s.server.mu.Unlock()
	s.ending(0.999)

	// Utterance 1 speaks and pauses: check ends utterance 1 and blocks in await() on wordsGate.
	s.say(300, true)
	s.say(240, false)
	s.Require().Eventually(func() bool {
		s.transcriber.mu.Lock()
		defer s.transcriber.mu.Unlock()
		return s.transcriber.pause.state == pauseEndedAwaitingWords
	}, 2*time.Second, time.Millisecond)

	// Caller says a short utterance ("Yes", 260ms) and stops while utterance 1 still awaits words.
	s.say(260, true)
	s.say(80, false)

	// Release utterance 1's words; utterance 1 finishes, then utterance 2 must still be heard.
	s.server.mu.Lock()
	s.server.wordsGate = nil
	s.server.mu.Unlock()
	releaseWords()

	first := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, first.Mode)
	s.Equal(int64(1), first.Utterance)

	// Quiet frames complete utterance 2's pause; utterance 2 must be emitted rather than dropped.
	s.say(300, false)
	second := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, second.Mode)
	s.Equal(int64(2), second.Utterance)
}

// A stale checkOver from an earlier utterance finishing after a new utterance has started
// its own checkOver must not clear the newer utterance's inFlight flag.
func (s *PausesSuite) TestStaleCheckOverDoesNotClearNextUtteranceInFlight() {
	s.agent.speaks(false) // causes checkOver to return immediately without hitting the server
	s.transcriber.mu.Lock()
	s.transcriber.over = overChecks{utterance: 2, inFlight: true}
	s.transcriber.mu.Unlock()

	s.transcriber.running.Add(1)
	s.transcriber.checkOver(s.agent, overCheck{participant: stt.Participant{ID: "p"}, utterance: 1})

	s.transcriber.mu.Lock()
	inFlight := s.transcriber.over.inFlight
	s.transcriber.mu.Unlock()
	s.True(inFlight, "checkOver for utterance 1 must not clear utterance 2's inFlight flag")
}

// AloneSuite is a transcriber no agent asks on behalf of: transcription alone, or an agent
// that acts on nothing the model says. It asks about each pause for an agent of its own.
type AloneSuite struct{ transcribing }

func TestAloneSuite(t *testing.T) {
	suite.Run(t, new(AloneSuite))
}

// ending has the server answer p_eot, with the floor free, and a ruling to respond.
func (s *AloneSuite) ending(pEOT float64) {
	s.server.mu.Lock()
	defer s.server.mu.Unlock()
	s.server.decision = fmt.Sprintf(`{"answer":"respond","answer_probability":%v,"p_eot":%v,"options":[],"decide_ms":1,"ruling":{"disposition":"respond","floor":"continue"}}`, pEOT, pEOT)
}

// With no agent asking, the transcriber asks about each pause for an agent of its own, a
// plain voice assistant with no tools, registered once, and the utterance ends when the
// model says so, by the server's default preset: one final at the first check, its words
// from the same pass, rather than at the silence cap.
func (s *AloneSuite) TestWithNoAgentTheModelEndsTheUtteranceUnderTheTranscribersOwn() {
	s.ending(0.999)
	s.say(1000, true)
	s.say(220, false)
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	s.Equal(int64(1), end.Utterance)
	s.Equal("Two tickets to Bilbao, please.", end.Text)
	s.InDelta(float64(300+1000+200), end.AudioDurationMs, 40, "the whole utterance, 200 ms into the pause")

	s.server.mu.Lock()
	defer s.server.mu.Unlock()
	s.Require().Len(s.server.registered, 1)
	s.Equal(neutralInstructions, s.server.registered[0].Instructions)
	s.Empty(s.server.registered[0].Tools)
	s.Equal([]string{"en", "pt-BR"}, s.server.registered[0].Languages)
	s.Len(s.server.turns, 1)
	s.False(s.server.turns[0].Speaking)
	s.Empty(s.server.turns[0].Conversation)
	s.Equal(1, s.server.withWords)
	s.Len(s.server.audio, 1, "one request: the decision and the words in one pass")
}

// A pause the model waits on is checked again every interval, and the utterance ends at the
// cap whatever the model says, on the first check's words: never later than the silence cap
// it ended at before, and no words are asked for twice.
func (s *AloneSuite) TestWithNoAgentAPauseTheModelWaitsOnEndsAtTheCap() {
	s.ending(0.1)
	s.say(1000, true)
	s.say(220, false)
	s.answered()
	s.none()
	for quiet := 220; quiet < int(endAfter/time.Millisecond); quiet += 300 {
		s.say(300, false)
		s.answered()
	}
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	s.Equal("Two tickets to Bilbao, please.", end.Text)
	s.server.mu.Lock()
	defer s.server.mu.Unlock()
	s.Equal(1, s.server.withWords, "the words once, with the first check")
	s.Len(s.server.audio, len(s.server.turns), "no words asked for alone")
	s.GreaterOrEqual(len(s.server.turns), 8, "checked every interval to the cap")
}

// A server with no policy for its model can't rule on a pause: it is asked once, and from
// then on the session's utterances end on the words alone, at the silence cap, as they did
// before the model was asked.
func (s *AloneSuite) TestAServerWithNoPolicyIsAskedOnceAndTheWordsComeAlone() {
	s.server.mu.Lock()
	s.server.noPolicy = true
	s.server.mu.Unlock()
	for utterance := int64(1); utterance <= 2; utterance++ {
		s.say(1000, true)
		s.say(220, false)
		s.answered()
		s.say(40, false)
		said := next[stt.Transcript](&s.transcribing)
		s.Equal(stt.ModeReplacement, said.Mode)
		s.Equal(utterance, said.Utterance)
		s.say(int(endAfter/time.Millisecond), false)
		end := next[stt.Transcript](&s.transcribing)
		s.Equal(stt.ModeFinal, end.Mode)
		s.Equal(utterance, end.Utterance)
	}
	s.Equal(1, s.infos(), "asked for its policy once")
	s.server.mu.Lock()
	defer s.server.mu.Unlock()
	s.Empty(s.server.registered)
	s.Empty(s.server.turns)
	s.Len(s.server.audio, 2, "the words of each utterance, once")
}

// A check the server fails to answer leaves that pause to the words alone, and the next
// utterance is asked about again: a server that is busy or restarting costs a request, not
// the session's turn-taking.
func (s *AloneSuite) TestACheckThatFailsLeavesThePauseToTheWordsAloneAndTheNextAsksAgain() {
	s.ending(0.999)
	s.server.mu.Lock()
	s.server.failingDecides = 1
	s.server.mu.Unlock()
	s.say(1000, true)
	s.say(220, false)
	s.answered()
	s.say(40, false)
	s.Equal(stt.ModeReplacement, next[stt.Transcript](&s.transcribing).Mode)
	s.say(int(endAfter/time.Millisecond), false)
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	s.Equal(int64(1), end.Utterance)

	s.say(1000, true)
	s.say(220, false)
	again := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, again.Mode)
	s.Equal(int64(2), again.Utterance)
	s.server.mu.Lock()
	defer s.server.mu.Unlock()
	s.Len(s.server.turns, 1, "the second utterance's check, answered")
	s.Equal(1, s.server.withWords)
}

func (s *PausesSuite) TestSoftPauseDecisionsAndErrorRecovery() {
	initPaused := func() {
		s.agent.mu.Lock()
		s.agent.pausedCh, s.agent.resumedCh = make(chan struct{}, 4), make(chan struct{}, 4)
		s.agent.speaking, s.agent.reply = true, "reply-1"
		s.agent.mu.Unlock()
	}

	// Continue resumes immediately on line 1 while words remain gated.
	initPaused()
	gate := make(chan struct{})
	closeGate := func() {
		select {
		case <-gate:
		default:
			close(gate)
		}
	}
	defer closeGate()
	s.server.mu.Lock()
	s.server.wordsGate, s.server.words = gate, "Uh huh."
	s.server.unfinishedDecision = `{"answer":"continue","answer_probability":0.95,"options":[],"decide_ms":1,"ruling":{"disposition":"ignore","floor":"continue"}}`
	s.server.mu.Unlock()
	s.say(220, false)
	s.say(20, true)
	<-s.agent.pausedCh
	s.say(340, true)
	<-s.agent.resumedCh
	closeGate()
	s.Empty(s.agent.overheardSoFar())

	// Stop stays muted while line-2 words arrive for Overheard; errors resume with raw PCM intact.
	s.SetupTest()
	initPaused()
	stopGate := make(chan struct{})
	closeStop := func() {
		select {
		case <-stopGate:
		default:
			close(stopGate)
		}
	}
	defer closeStop()
	s.server.mu.Lock()
	s.server.wordsGate, s.server.words = stopGate, "Stop right there."
	s.server.unfinishedDecision = `{"answer":"stop","answer_probability":0.95,"options":[],"decide_ms":1,"ruling":{"disposition":"respond","floor":"stop"}}`
	s.server.mu.Unlock()
	s.say(220, false)
	s.say(360, true)
	<-s.agent.pausedCh
	s.answered()
	select {
	case <-s.agent.resumedCh:
		s.Require().Fail("premature resume while Stop awaits words")
	case <-time.After(40 * time.Millisecond):
	}
	closeStop()
	s.Require().Eventually(func() bool { return len(s.agent.overheardSoFar()) == 1 }, 2*time.Second, time.Millisecond)
	s.Empty(s.agent.resumedCh)

	s.SetupTest()
	initPaused()
	s.server.mu.Lock()
	s.server.failDecide = true
	s.server.mu.Unlock()
	before := s.transcriber.heard.Frames()
	s.say(220, false)
	s.say(360, true)
	<-s.agent.pausedCh
	<-s.agent.resumedCh
	s.Equal(before+int64((220+360)/20), s.transcriber.heard.Frames())
}

func (s *PausesSuite) TestStaleCheckOverDoesNotResumeNextUtterancesPlayoutPause() {
	// A stale checkOver from utterance 1 finishing after utterance 2 started must not unmute
	// utterance 2's playout pause, and a pause check must not unmute while checkOver holds
	// over.taking == true awaiting line-2 words.
	s.agent.mu.Lock()
	s.agent.resumedCh = make(chan struct{}, 4)
	s.agent.speaking = false // forces checkOver to hit the !turn.Speaking early return
	s.agent.mu.Unlock()

	s.transcriber.mu.Lock()
	s.transcriber.over = overChecks{utterance: 2, inFlight: true, taking: true}
	s.transcriber.mu.Unlock()

	s.transcriber.running.Add(1)
	s.transcriber.checkOver(s.agent, overCheck{participant: stt.Participant{ID: "p"}, utterance: 1})
	s.Empty(s.agent.resumedCh, "stale checkOver from utterance 1 must not unmute utterance 2")

	// While over.taking is true on utterance 2, resumePlayoutIfClear must keep playout muted.
	s.transcriber.resumePlayoutIfClear()
	s.Empty(s.agent.resumedCh, "pause check must not unmute while over-agent Stop/Shorten awaits words")

	// Once over.taking clears on utterance 2 (with no deferred stop), resume succeeds.
	s.transcriber.resumePlayoutForOver(2)
	s.Len(s.agent.resumedCh, 1)

	// If a pause check ends the utterance while over.taking is still held, endedOnCheck must
	// resume playout immediately instead of leaving it muted until maxPlayoutPause.
	s.transcriber.mu.Lock()
	s.transcriber.pause.state = pauseDone
	s.transcriber.over = overChecks{utterance: 2, inFlight: true, taking: true}
	s.transcriber.mu.Unlock()
	_, _, _, _, ok := s.transcriber.endedOnCheck()
	s.True(ok)
	s.Len(s.agent.resumedCh, 2, "endedOnCheck must unmute playout when over.taking was held")
}

func (s *PausesSuite) TestPreSpeculateDoesNotFireAfterConcurrentResumeCancelsPause() {
	// Serializing PreSpeculate/CancelPreSpeculate via preSpecMu and re-checking the pause epoch
	// ensures a concurrent resumed() cancellation prevents a stale PreSpeculate from launching
	// an orphaned speculative reply, and Close() cancels any active pre-speculation.
	p := stt.Participant{ID: "p"}
	s.transcriber.mu.Lock()
	s.transcriber.pause = pause{epoch: 5, state: pauseWaitingNextCheck, participant: p, preSpeculated: true}
	s.transcriber.mu.Unlock()

	// Caller resumes before startPreSpeculate runs for epoch 5.
	s.transcriber.resumed(100)
	s.transcriber.startPreSpeculate(s.agent, p, 5, "what is the weather")

	specs, cancelled := s.agent.preSpecs()
	s.Empty(specs, "stale PreSpeculate must not run after resumed() advanced the pause epoch")
	s.Equal(1, cancelled)

	// Active pre-speculation at Close() is also cancelled.
	s.transcriber.mu.Lock()
	s.transcriber.pause = pause{epoch: 6, state: pauseWaitingNextCheck, participant: p, preSpeculated: true}
	s.transcriber.mu.Unlock()
	s.Require().NoError(s.transcriber.Close())
	_, cancelledAfterClose := s.agent.preSpecs()
	s.Equal(2, cancelledAfterClose, "Close() must cancel an active pre-speculation")
}

func (s *PausesSuite) TestEndedOnCheckCarryoverPausesPlayoutOnNextUtterance() {
	// Voiced frames that began during pauseEndedAwaitingWords and are carried into utterance 2
	// by endedOnCheck() must still trigger PausePlayout() on the new utterance's onset.
	wordsGate := make(chan struct{})
	releaseWords := sync.OnceFunc(func() { close(wordsGate) })
	s.T().Cleanup(releaseWords)
	s.server.mu.Lock()
	s.server.wordsGate = wordsGate
	s.server.mu.Unlock()
	s.ending(0.999)

	s.agent.mu.Lock()
	s.agent.pausedCh = make(chan struct{}, 8)
	s.agent.resumedCh = make(chan struct{}, 8)
	s.agent.speaking = true
	s.agent.mu.Unlock()

	// Utterance 1 speaks while agent is silent so it ends cleanly and blocks in await().
	s.agent.speaks(false)
	s.say(300, true)
	s.say(240, false)
	s.Require().Eventually(func() bool {
		s.transcriber.mu.Lock()
		defer s.transcriber.mu.Unlock()
		return s.transcriber.pause.state == pauseEndedAwaitingWords
	}, 2*time.Second, time.Millisecond)

	// Agent starts speaking and caller begins talking while utterance 1 still awaits words.
	s.agent.speaks(true)
	s.say(120, true)
	s.Empty(s.agent.pausedCh, "t.voiced was still true from utterance 1 while awaiting words")

	// Release utterance 1's words; next frame consumes endedOnCheck() with rTalked > 0 and
	// must trigger PausePlayout() for utterance 2.
	s.server.mu.Lock()
	s.server.wordsGate = nil
	s.server.mu.Unlock()
	releaseWords()
	_ = next[stt.Transcript](&s.transcribing)

	s.say(20, true)
	select {
	case <-s.agent.pausedCh:
	case <-time.After(time.Second):
		s.Require().Fail("carryover onset from endedOnCheck() must call PausePlayout()")
	}
}

func (s *PausesSuite) TestCheckOverReportsActedFalseWhenOverheardRejects() {
	var checked []Checked
	var checkedMu sync.Mutex
	s.agent.hearer.OnCheck(func(c Checked) {
		checkedMu.Lock()
		checked = append(checked, c)
		checkedMu.Unlock()
	})
	s.agent.mu.Lock()
	s.agent.speaking = true
	s.agent.rejectOverheard = func(Ruled) bool { return true }
	s.agent.mu.Unlock()
	s.server.mu.Lock()
	s.server.unfinishedDecision = `{"answer":"stop","answer_probability":0.95,"options":[],"decide_ms":1,"ruling":{"disposition":"respond","floor":"stop"}}`
	s.server.words = "uh huh"
	s.server.mu.Unlock()

	s.say(400, true)
	s.Eventually(func() bool {
		checkedMu.Lock()
		defer checkedMu.Unlock()
		return len(checked) == 1
	}, 2*time.Second, 10*time.Millisecond)
	checkedMu.Lock()
	s.False(checked[0].Acted, "Acted must reflect Overheard's actual return value")
	checkedMu.Unlock()
}

func (s *PausesSuite) TestStaleOutOfOrderPauseCheckDoesNotCorruptNewerPauseInARow() {
	// Under a 2-check-in-a-row point (1400 ms), two bugs previously corrupted inARow:
	// 1) a stale check from an ended utterance returning below bar after the next utterance's
	//    first check passed, and
	// 2) another transcriber sharing the same Hearer checking below bar between checks.
	sharedHearer := NewHearer(s.client, EndOfTurn{MaxWaitMs: 1400}, slog.New(slog.DiscardHandler))
	var reportedMu sync.Mutex
	reportedCount := 0
	sharedHearer.OnCheck(func(Checked) {
		reportedMu.Lock()
		reportedCount++
		reportedMu.Unlock()
	})
	s.agent.hearer = sharedHearer
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	s.T().Cleanup(release)
	s.server.mu.Lock()
	s.server.decideGate = gate
	s.server.mu.Unlock()

	// Utterance 1 launches Check 1 (held on decideGate) and times out past cap+checkGrace so
	// Utterance 1 ends on fallback while Check 1 is still in flight.
	s.say(600, true)
	s.say(220, false)
	s.Eventually(func() bool {
		s.server.mu.Lock()
		defer s.server.mu.Unlock()
		return s.server.decideHeld == 1
	}, 2*time.Second, time.Millisecond)
	s.say(int((endAfter+checkGrace)/time.Millisecond)+40, false)
	_ = next[stt.Transcript](&s.transcribing)

	// Utterance 2 enters its first pause with high p_eot -> Check 1 passes (1 of 2 in a row).
	s.ending(0.999)
	s.say(600, true)
	s.say(220, false)
	s.answered()

	// Release Utterance 1's stale Check 1 with low p_eot (0.1), and also have a second
	// transcriber sharing the same Hearer (even with the same participant ID) run a low-p_eot check.
	s.ending(0.1)
	release()
	other := NewTranscriber(s.client, DefaultModel, nil, slog.New(slog.DiscardHandler))
	otherAgent := &asking{hearer: sharedHearer}
	other.AskOnPauses(otherAgent)
	s.Require().NoError(other.Start(s.T().Context()))
	s.T().Cleanup(func() { _ = other.Close() })
	var at int
	var phase float64
	for range 30 {
		buf := make([]int16, frameSamples)
		for i := range buf {
			sec := float64(at) / SampleRate
			pitch := 150 + 30*math.Sin(2*math.Pi*0.5*sec) + 12*math.Sin(2*math.Pi*1.3*sec)
			phase += 2 * math.Pi * pitch / SampleRate
			val := 0.6*math.Sin(phase) + 0.25*math.Sin(2*phase) + 0.15*math.Sin(3*phase)
			env := 0.5 + 0.5*math.Pow(0.5+0.5*math.Sin(2*math.Pi*4.2*sec), 1.5)
			buf[i] = int16(24000 * val * env)
			at++
		}
		s.Require().NoError(other.ProcessAudio(stt.PcmData{Samples: buf, SampleRate: SampleRate, Channels: 1}, stt.Participant{ID: "p"}))
	}
	for range 12 {
		s.Require().NoError(other.ProcessAudio(stt.PcmData{Samples: make([]int16, frameSamples), SampleRate: SampleRate, Channels: 1}, stt.Participant{ID: "p"}))
	}
	// Wait deterministically until all 3 checks (Utterance 1 stale, Utterance 2 Check 1, and
	// other's check) have reported back on the client side.
	s.Eventually(func() bool {
		reportedMu.Lock()
		defer reportedMu.Unlock()
		return reportedCount >= 3
	}, 2*time.Second, time.Millisecond)

	// Utterance 2's second check at +300 ms must still complete 2-in-a-row and end the turn.
	s.ending(0.999)
	s.say(320, false)
	end := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, end.Mode)
	rulings := s.agent.rulings()
	s.Require().Len(rulings, 1)
	s.Equal(2, rulings[0].InARow, "neither stale Check 1 nor another transcriber's check may reset Utterance 2's inARow")
}

func (s *PausesSuite) TestOverAgentPauseDoesNotConsumeFirstPauseLogit() {
	// An over-agent pause must not increment freePauses; the first free-floor pause afterward
	// in the same utterance must still be counted as free pause #1.
	s.agent.speaks(true)
	s.server.mu.Lock()
	s.server.speakingDecision = `{"answer":"continue","answer_probability":0.95,"options":[],"decide_ms":1,"ruling":{"disposition":"ignore","floor":"continue"}}`
	s.server.unfinishedDecision = `{"answer":"continue","answer_probability":0.95,"options":[],"decide_ms":1,"ruling":{"disposition":"ignore","floor":"continue"}}`
	s.server.mu.Unlock()
	s.say(600, true)
	// Wait for checkOver to write words so Pause 1 stays standing over the agent within Utterance 1.
	s.Eventually(func() bool { return s.transcriber.wroteWords(1) }, 2*time.Second, time.Millisecond)

	s.say(220, false)
	s.Eventually(func() bool {
		s.transcriber.mu.Lock()
		defer s.transcriber.mu.Unlock()
		return s.transcriber.pause.state == pauseStandingOverAgent
	}, 2*time.Second, time.Millisecond, "over-agent pause must stay open in Utterance 1")
	beforeFree, _, _ := s.counts()

	s.agent.speaks(false)
	s.ending(0.1)
	s.say(300, true)
	s.say(220, false)
	s.Eventually(func() bool {
		decisions, _, _ := s.counts()
		return decisions > beforeFree
	}, 2*time.Second, time.Millisecond)
	s.answered()

	s.server.mu.Lock()
	lastSpeaking := s.server.turns[len(s.server.turns)-1].Speaking
	s.server.mu.Unlock()
	s.False(lastSpeaking, "second pause must have been evaluated on the free floor")

	s.transcriber.mu.Lock()
	utt, freePauses, freeNum := s.transcriber.pause.utterance, s.transcriber.freePauses, s.transcriber.pause.freePauseNum
	s.transcriber.mu.Unlock()
	s.Equal(int64(1), utt, "both pauses must belong to Utterance 1")
	s.Equal(1, freePauses)
	s.Equal(1, freeNum, "first free-floor pause after an over-agent pause must still be free pause #1")
}

func (s *PausesSuite) TestPreSpeculateFiresWhenAwaitWordsArriveDuringCheckTwo() {
	// Check 1 at 200 ms hits softEOT (0.70) while line-2 words are held on wordsGate.
	// Check 2 launches at 500 ms (p.state == pauseChecking), held on decideGate.
	// When line-2 words arrive in await during pauseChecking, PreSpeculate must still fire.
	wordsGate := make(chan struct{})
	releaseWords := sync.OnceFunc(func() { close(wordsGate) })
	s.T().Cleanup(releaseWords)
	decideGate := make(chan struct{})
	releaseDecide := sync.OnceFunc(func() { close(decideGate) })
	s.T().Cleanup(releaseDecide)

	s.ending(0.70)
	s.server.mu.Lock()
	s.server.wordsGate = wordsGate
	s.server.mu.Unlock()

	s.say(600, true)
	s.say(220, false)
	s.answered()

	// Advance 320 ms to launch Check 2 (now in pauseChecking, held on decideGate).
	s.server.mu.Lock()
	s.server.decideGate = decideGate
	s.server.mu.Unlock()
	s.say(320, false)
	s.Eventually(func() bool {
		s.transcriber.mu.Lock()
		defer s.transcriber.mu.Unlock()
		return s.transcriber.pause.state == pauseChecking && s.transcriber.pause.checks == 2
	}, 2*time.Second, time.Millisecond)

	// Release Check 1's line-2 words while Check 2 is in flight.
	releaseWords()
	s.Eventually(func() bool {
		specs, _ := s.agent.preSpecs()
		return len(specs) == 1
	}, 2*time.Second, time.Millisecond, "PreSpeculate must fire when await words arrive during pauseChecking")
	specs, _ := s.agent.preSpecs()
	s.Equal([]string{"Two tickets to Bilbao, please."}, specs)
	releaseDecide()
}

func (s *PausesSuite) TestFallbackTranscribePreservesWordsFromFirstCheckWhenFallbackFails() {
	// Check 1 writes words via DecideWords (await caches fallbackText/fallbackLang), then Check 2
	// fails (triggering fallback to transcribe()) while /v1/transcribe also fails: the utterance's
	// final must still emit Check 1's words and language instead of dropping them.
	s.ending(0.1)
	s.server.mu.Lock()
	s.server.words, s.server.language = "Check one words.", "English"
	s.server.mu.Unlock()

	s.say(600, true)
	s.say(220, false)
	s.answered()
	s.Eventually(func() bool {
		s.transcriber.mu.Lock()
		defer s.transcriber.mu.Unlock()
		return s.transcriber.fallbackText == "Check one words."
	}, 2*time.Second, time.Millisecond)

	// Now fail both /v1/decide and /v1/transcribe: wait for Check 2 to fail into
	// pauseFailedFallback, then silence through endAfter so transcribe() handles the final.
	s.server.mu.Lock()
	s.server.fail = true
	s.server.mu.Unlock()
	s.say(320, false)
	s.answered()
	s.say(int(endAfter/time.Millisecond), false)

	final := next[stt.Transcript](&s.transcribing)
	s.Equal(stt.ModeFinal, final.Mode)
	s.Equal("Check one words.", final.Text)
	s.Equal("English", final.Language)
}

func (s *PausesSuite) TestClosingTranscriberCancelsInFlightDecideWordsLineTwo() {
	cancelled := make(chan struct{}, 1)
	line1Sent := make(chan struct{}, 1)
	done := make(chan struct{})
	stop := sync.OnceFunc(func() { close(done) })
	s.T().Cleanup(stop)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/info":
			_, _ = w.Write([]byte(testInfo))
		case "/v1/agents":
			_, _ = w.Write([]byte(`{"agent":"agent-1"}`))
		case "/v1/decide":
			_, _ = w.Write([]byte(`{"answer":"respond","answer_probability":0.99,"p_eot":0.99,"options":[],"decide_ms":1,"ruling":{"disposition":"respond","floor":"continue"}}` + "\n"))
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			select {
			case line1Sent <- struct{}{}:
			default:
			}
			select {
			case <-r.Context().Done():
				select {
				case cancelled <- struct{}{}:
				default:
				}
			case <-done:
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	s.T().Cleanup(srv.Close)

	s.client = New(srv.URL, Opus, nil)
	s.reopen(time.Now)
	s.transcriber.AskOnPauses(&asking{hearer: NewHearer(s.client, EndOfTurn{}, slog.New(slog.DiscardHandler))})

	s.say(600, true)
	s.say(220, false)
	select {
	case <-line1Sent:
	case <-time.After(3 * time.Second):
		s.Require().Fail("line 1 was never sent")
	}

	s.Require().NoError(s.transcriber.Close())
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		s.Require().Fail("Close() did not cancel in-flight DecideWords line-2 HTTP request")
	}
}
