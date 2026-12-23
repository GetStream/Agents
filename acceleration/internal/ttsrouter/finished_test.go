package ttsrouter

import (
	"context"
	"fmt"
	"log/slog"
	"testing"

	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

func TestASessionRemembersOnlyItsLastSettledUtterances(t *testing.T) {
	session := newSession(context.Background(), newStubTTS(), routing.ProviderConfig{Provider: "stub", Model: "stub-model"},
		routing.Owner{CustomerID: "acme"}, routing.NewRecorder(routing.TTS, nil, nil, nil, slog.New(slog.DiscardHandler)),
		slog.New(slog.DiscardHandler))
	defer session.Close()

	for i := range finishedKept + 10 {
		session.settle(tts.SynthesisComplete{SynthesisID: fmt.Sprintf("u%d", i)})
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	// "u0" is forgotten by now, and a text of it is refused only here.
	session.forget("u0", new(pending))
	if len(session.finished) != finishedKept || len(session.voiced) != finishedKept {
		t.Fatalf("a session kept %d settled utterances, not the last %d", len(session.finished), finishedKept)
	}
	if _, kept := session.voiced["u0"]; kept {
		t.Fatal("the oldest settled utterance was kept")
	}
}
