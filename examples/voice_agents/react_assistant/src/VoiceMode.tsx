import type { Session, SessionState, Turn } from "@stream-io/stream-agents";
import { previewMessage, type UIPart } from "@stream-io/stream-agents/chat";
import { useStateStore } from "@stream-io/stream-agents/react";
import type { VoiceState } from "@stream-io/stream-agents/video";
import { AIUIHost, aiUIActionJSON, aiUIDocumentOf, AIUIView, useAgentStrings } from "@stream-io/stream-agents-react";
import { createA2UIRenderer } from "@stream-io/stream-agents-react/a2ui";
import { createOpenUIRenderer } from "@stream-io/stream-agents-react/openui";
import { VoiceControls, VoiceIndicator, VoiceView, type VoiceControlsProps, type VoiceViewFactory } from "@stream-io/stream-agents-react/voice";
import type { Call } from "@stream-io/video-client";
import { useCallback, useContext, useEffect, useMemo, useRef } from "react";

import { latestCallUITurn, type ChatScreen } from "./chatScreen";
import { CameraIcon, CameraOffIcon, CloseIcon } from "./icons";
import { useStore } from "./store";
import { ChatScreenContext, tripComponents } from "./tripComponents";

/** The colors the glow takes while the person is talking. The agent's are the brand's. */
const PERSON_COLORS = ["#ff2626"];

/**
 * Talking to Juno, over the conversation that was open: in its pane beside the sidebar on a wide
 * window, over everything on a narrow one.
 *
 * What is said on the call is written into the conversation's channel, so the chat shows it once
 * voice mode is closed. The session's socket stays open the whole time and runs this page's tools,
 * and a tool that asks first asks here, on a card over the call. Stream's `VoiceView` joins the
 * call, shows the agent and the captions, and plays it.
 *
 * The camera button shows Juno what the camera is pointing at: the session answers the vision
 * skill's requests to look with what the camera showed, and the preview is that view.
 */
export function VoiceMode({ screen, session }: { screen: ChatScreen; session: Session }) {
  const { voice, voiceFailure, turnsBeforeCall } = useStore(screen);
  // The UI of what is said on the call: the chat's, from before it, the chat showed already.
  const latestTurn = useCallback(({ turns }: SessionState) => [latestCallUITurn(turns, turnsBeforeCall)] as const, [turnsBeforeCall]);
  const [latestVoiceTurn] = useStateStore(session.state, latestTurn);
  const strings = useAgentStrings();
  const root = useRef<HTMLDivElement>(null);

  useEffect(() => {
    // Escape is voice mode's own only while nothing else has the focus: beside the sidebar on a
    // wide window it would otherwise hang up on somebody clearing the search box.
    const onKey = (event: KeyboardEvent) => {
      const focused = document.activeElement;
      const isOurs = !focused || focused === document.body || root.current?.contains(focused);
      if (event.key === "Escape" && isOurs) screen.hangUp();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [screen]);

  return (
    <div aria-label="Talking to Juno" className="voice-mode" ref={root} role="dialog">
      {voice ? (
        <VoiceView
          autoStart
          className="voice-view"
          listeningColors={PERSON_COLORS}
          onHangUp={() => screen.hangUp()}
          viewFactory={VOICE_VIEWS}
          voice={voice}
        />
      ) : (
        // Until voice has started on the session, which a new conversation opens first.
        <div className="str-agents voice-view">
          <BackToChat />
          <div className="str-agents__voice__stage">
            <VoiceIndicator label={voiceFailure ? "" : strings.voiceConnecting} state={voiceFailure ? "idle" : "connecting"} />
          </div>
        </div>
      )}
      {voiceFailure && <p className="voice-failure">{voiceFailure}</p>}
      {latestVoiceTurn && <VoiceLiveUICard session={session} turn={latestVoiceTurn} />}
    </div>
  );
}

/** The way back to the chat, over the call, which hangs up. */
function BackToChat() {
  const screen = useContext(ChatScreenContext);
  return (
    <div className="voice-top">
      <button aria-label="Back to chat" className="icon-button" onClick={() => screen?.hangUp()} title="Back to chat" type="button">
        <CloseIcon />
      </button>
    </div>
  );
}

const callShown = ({ call, isCameraEnabled }: VoiceState) => ({ call, isCameraEnabled });

/** Stream's call buttons, with the camera's beside them, and what the camera shows above. */
function CallControls(props: VoiceControlsProps) {
  const screen = useContext(ChatScreenContext);
  // Shown by `VoiceView`, which is there only once voice mode has its call.
  const voice = useStore(screen!).voice!;
  const { call, isCameraEnabled } = useStateStore(voice.state, callShown);
  const label = isCameraEnabled ? "Stop showing Juno" : "Show Juno the camera";
  return (
    <>
      {call && isCameraEnabled && <CameraPreview call={call} />}
      <div className="call-controls">
        {props.isActive && (
          <button
            aria-label={label}
            aria-pressed={isCameraEnabled}
            className={`control${isCameraEnabled ? " on" : ""}`}
            disabled={!call}
            // Why the camera would not start, `VoiceView` says.
            onClick={() => void voice.setCameraEnabled(!isCameraEnabled).catch(() => undefined)}
            title={label}
            type="button"
          >
            {isCameraEnabled ? <CameraIcon /> : <CameraOffIcon />}
          </button>
        )}
        <VoiceControls {...props} />
      </div>
    </>
  );
}

const VOICE_VIEWS: Partial<VoiceViewFactory> = { TopBar: BackToChat, Controls: CallControls };

/** What the camera shows, which is what Juno sees when it looks. */
function CameraPreview({ call }: { call: Call }) {
  const video = useRef<HTMLVideoElement>(null);
  useEffect(() => {
    const subscription = call.camera.state.mediaStream$.subscribe((stream) => {
      if (video.current) video.current.srcObject = stream ?? null;
    });
    return () => subscription.unsubscribe();
  }, [call]);
  return <video aria-label="What Juno sees" autoPlay className="camera-preview" muted playsInline ref={video} />;
}

/** The UI the agent made on the call, over it, with the app's trip components. */
function VoiceLiveUICard({ session, turn }: { session: Session; turn: Turn & { readonly ui: NonNullable<Turn["ui"]> } }) {
  const host = useMemo(
    () =>
      new AIUIHost({
        components: tripComponents,
        renderers: [createOpenUIRenderer(), createA2UIRenderer()],
        send: async (action) => {
          await session.responses.create(action.label, { uiAction: aiUIActionJSON(action) });
        },
      }),
    [session],
  );
  const part = useMemo<UIPart>(
    () => ({
      type: "ui",
      format: turn.ui.format,
      content: turn.ui.content,
      isStreaming: turn.ui.status === "streaming",
      version: turn.ui.version,
    }),
    [turn.ui],
  );

  const uiDocument = useMemo(() => aiUIDocumentOf(part), [part]);

  useEffect(() => {
    host.receive([previewMessage({ id: turn.id, role: "assistant", text: turn.text, isGenerating: part.isStreaming, parts: [part] })]);
  }, [host, part, turn.id, turn.text]);

  return (
    <div className="voice-live-ui">
      <AIUIView document={uiDocument} host={host} messageId={turn.id} />
    </div>
  );
}
