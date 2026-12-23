package ttsrouter

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"

	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

func TestASessionRemembersOnlyItsLastSettledUtterances(t *testing.T) {
	provider := newStubTTS()
	session := newSession(context.Background(), provider, routing.ProviderConfig{Provider: "stub", Model: "stub-model"},
		routing.Owner{CustomerID: "acme"}, routing.NewRecorder(routing.TTS, nil, nil, nil, slog.New(slog.DiscardHandler)),
		slog.New(slog.DiscardHandler))
	defer session.Close()

	for i := range finishedKept + 10 {
		id := fmt.Sprintf("u%d", i)
		// The voice refuses every second text, so those utterances are never settled.
		provider.refuse = nil
		if i%2 == 1 {
			provider.refuse = errors.New("refused")
		}
		if err := session.Synthesize(tts.Request{ID: id, Text: "hello", Final: true}); err == nil {
			session.settle(tts.SynthesisComplete{SynthesisID: id})
		}
	}

	session.mu.Lock()
	defer session.mu.Unlock()
	// A late refusal must not change what the session keeps, so the oldest and the newest settled
	// utterance each get one here.
	session.forget("u0", new(pending))
	session.forget(fmt.Sprintf("u%d", finishedKept+9), new(pending))
	if len(session.finished) != finishedKept || len(session.voiced) != finishedKept || len(session.current) != finishedKept {
		t.Fatalf("a session kept %d settled utterances, not the last %d", len(session.voiced), finishedKept)
	}
	if _, kept := session.voiced["u0"]; kept {
		t.Fatal("the oldest settled utterance was kept")
	}
}
