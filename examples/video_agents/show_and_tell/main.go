// Command show_and_tell puts an agent that can see on a Stream call.
//
// It stores the agent show_and_tell on Gemini Live 1 with calls.video on, creates a call,
// has the agent join it and prints a link to join it from a browser. Turn your camera on, or
// share your screen, and ask "What am I holding up?" or "What's on my screen?".
//
//	go run .
//
// Needs a router (see acceleration/README.md) with GOOGLE_API_KEY, and STREAM_API_KEY and
// STREAM_API_SECRET of the Stream app it runs in. The repo-root .env is read for all three.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"

	"github.com/joho/godotenv"

	"github.com/GetStream/stream-agents-go/acceleration"
	"github.com/GetStream/stream-agents-go/agents"
	"github.com/GetStream/stream-agents-go/edge"
	"github.com/GetStream/stream-agents-go/stream"
)

const name = "show_and_tell"

// video lets the agent see each camera and shared screen once a second, up to 600 frames a
// session. The released Go SDK has no field for calls.video yet, so it goes up as JSON.
const video = `{"calls": {"video": {"enabled": true, "frames_per_second": 1, "max_frames_per_session": 600}}}`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	_ = godotenv.Load("../../../.env")

	voice := acceleration.AgentModeVoice
	config, err := agents.DefineAgent(ctx, stream.Backend{}, acceleration.AgentConfigRequest{
		Name:         name,
		Mode:         &voice,
		Sts:          text("gemini/gemini-live-1"),
		Instructions: text("You are on a video call. When the caller asks about something they show you on camera or on a shared screen, say what you see in one or two sentences. If you can't make it out, ask them to hold it closer."),
		Greeting:     &acceleration.Greeting{Text: "Hi! Show me something and I'll tell you what I see."},
	})
	if err != nil {
		return err
	}
	client, err := stream.Backend{}.Client()
	if err != nil {
		return err
	}
	patched, err := client.PatchAgentConfigWithBodyWithResponse(ctx, config.Id, "application/json", strings.NewReader(video))
	if err != nil {
		return err
	}
	if patched.JSON200 == nil {
		return fmt.Errorf("turning video on: %s: %s", patched.Status(), patched.Body)
	}

	calls, err := edge.New(edge.Options{})
	if err != nil {
		return err
	}
	call, err := calls.CreateCall(ctx, edge.Call{Type: "default"}, edge.User{ID: name})
	if err != nil {
		return err
	}

	agent := stream.Accelerated(stream.Config{Agent: name})
	if _, err := agent.Join(ctx, stream.Call{Voice: true, CallType: call.Type, CallID: call.ID}); err != nil {
		return err
	}
	defer agent.Leave(context.WithoutCancel(ctx))

	link, err := calls.MonitorURL(call, edge.User{ID: "you", Name: "You"})
	if err != nil {
		return err
	}
	fmt.Printf("\n  Join the call, turn your camera on and ask what you're holding up:\n  %s\n\n", link)

	for event := range agent.Events() {
		switch event.Kind {
		case "heard":
			fmt.Printf("you:   %s\n", event.Text)
		case "responded":
			if event.Text != "" {
				fmt.Printf("agent: %s\n", event.Text)
			}
		case "error":
			fmt.Fprintln(os.Stderr, "error:", event.Error)
		}
	}
	return nil
}

func text(value string) *string { return &value }
