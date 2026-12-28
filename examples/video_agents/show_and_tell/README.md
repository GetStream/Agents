# Show and tell

An agent on a Stream call that sees your camera and your shared screen. Hold something up and
ask "What am I holding up?", or share a window and ask "What's on my screen?".

```
main.go   stores the agent, turns video on, creates a call, joins it and prints a link to it
```

The agent runs on Gemini Live 1 (`gemini/gemini-live-1`), a speech-to-speech model that takes
images. `calls.video` in its config is what lets it see:

```json
{"calls": {"video": {"enabled": true, "frames_per_second": 1, "max_frames_per_session": 600}}}
```

It sees each camera and each shared screen once a second, and one more frame when the picture
changes a lot. After 600 frames in a session it sees no more, and keeps talking. Every frame is
image input to the model, so it adds to the cost of the call. The released Go SDK has no field
for `calls.video` yet, so `main.go` sends it as JSON.

## Run it

Start the router from the repo root, as `AGENTS.md` says, with these in the repo-root `.env`:

```bash
ROUTER_AUTH_MODE=noauth # trust the customer id the example sends
DEVELOPMENT=true        # noauth needs it
GOOGLE_API_KEY=...      # Gemini Live
STREAM_API_KEY=...      # the Stream app the router runs in
STREAM_API_SECRET=...
```

Then, with the id of that Stream app as the customer id (any other id cannot join its calls):

```bash
cd examples/video_agents/show_and_tell
STREAM_ACCELERATION_URL=http://localhost:8080 \
STREAM_ACCELERATION_CUSTOMER_ID=<your Stream app id> \
go run .
```

Open the link it prints, turn your camera on, hold something up and ask what it is. What you
say and what the agent answers are printed as the call goes. Ctrl-C ends the call.
