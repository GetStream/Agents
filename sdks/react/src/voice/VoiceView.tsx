import { type AgentFailure, isLive, type SessionState, type ToolApprovalRequest } from "@stream-io/stream-agents";
import { useStateStore } from "@stream-io/stream-agents/react";
import type { VoiceSession, VoiceState } from "@stream-io/stream-agents/video";
import { type ComponentType, useEffect, useMemo, useRef, useState } from "react";

import { cx } from "../internal/utils.js";
import { useAgentStrings } from "../strings.js";
import { CallAudio } from "./CallAudio.js";
import type { VoiceCaption } from "./captions.js";
import { phaseLabel, troubleText, visualizationState } from "./presence.js";
import type { VoiceAgentState } from "./types.js";
import { VoiceCaptions, type VoiceCaptionsProps } from "./VoiceCaptions.js";
import { VoiceControls, type VoiceControlsProps } from "./VoiceControls.js";
import { VoiceIndicator, type VoiceIndicatorProps, type VoiceVisual } from "./VoiceIndicator.js";
import { VoiceToolApprovalCard, type VoiceToolApprovalCardProps } from "./VoiceToolApprovalCard.js";
import { useVoicePresence } from "./useVoicePresence.js";

/**
 * The views of a `VoiceView`, one per slot: the counterpart of iOS's `VoiceViewFactory`. Pass the
 * slots to change as `viewFactory`; the rest are `DefaultVoiceViewFactory`'s.
 */
export type VoiceViewFactory = {
  readonly TopBar: ComponentType;
  readonly Indicator: ComponentType<VoiceIndicatorProps>;
  readonly ToolApproval: ComponentType<VoiceToolApprovalCardProps>;
  readonly Captions: ComponentType<VoiceCaptionsProps>;
  readonly Controls: ComponentType<VoiceControlsProps>;
};

/** The views a `VoiceView` shows unless told otherwise. */
export const DefaultVoiceViewFactory: VoiceViewFactory = Object.freeze({
  TopBar: () => null,
  Indicator: (props: VoiceIndicatorProps) => <VoiceIndicator {...props} />,
  ToolApproval: (props: VoiceToolApprovalCardProps) => <VoiceToolApprovalCard {...props} />,
  Captions: (props: VoiceCaptionsProps) => <VoiceCaptions {...props} />,
  Controls: (props: VoiceControlsProps) => <VoiceControls {...props} />,
});

export type VoiceViewProps = {
  /** The call with the agent, from `VoiceSession.start` or `VoiceSession.of`. */
  readonly voice: VoiceSession;
  /** How the agent is drawn. `glow` by default. */
  readonly visual?: VoiceVisual | undefined;
  /**
   * Joins the call as the view shows. Off by default: a browser asks for the microphone and plays
   * the agent only after a click, such as on the Talk button.
   */
  readonly autoStart?: boolean | undefined;
  /** The visual's colors while the agent talks or works. The theme's accent color by default. */
  readonly indicatorColors?: readonly string[] | undefined;
  /** The visual's colors while the person talks. */
  readonly listeningColors?: readonly string[] | undefined;
  /** The views to change. The rest are `DefaultVoiceViewFactory`'s. */
  readonly viewFactory?: Partial<VoiceViewFactory> | undefined;
  /**
   * Called as the person hangs up, such as to close the screen. Hanging up closes a session made
   * with `VoiceSession.start`, so another call takes a new one.
   */
  readonly onHangUp?: (() => void) | undefined;
  readonly className?: string | undefined;
};

const callShown = ({ call, failure, isMuted }: VoiceState) => ({ call, failure, isMuted });

/**
 * Where this device is with the call: on it whenever the call says so, however it got there;
 * joining while a join this view asked for is under way; able to start only while the session
 * is live, since a session that ended has no call to join; and failed once nothing is under way
 * and the last join, or the session under the call, failed.
 */
export const callProgress = (
  { call, failure }: Pick<VoiceState, "call" | "failure">,
  isJoining: boolean,
  isSessionLive: boolean,
): {
  readonly isOnCall: boolean;
  readonly isJoining: boolean;
  readonly isActive: boolean;
  readonly canStart: boolean;
  readonly failed: boolean;
} => {
  const isOnCall = call !== undefined;
  const joining = !isOnCall && isJoining;
  return {
    isOnCall,
    isJoining: joining,
    isActive: isOnCall || joining,
    canStart: isSessionLive,
    failed: !isOnCall && !joining && isSessionLive && failure !== undefined,
  };
};

const sessionShown = (state: SessionState) => ({ approvals: state.approvals, failure: state.failure, isSessionLive: isLive(state) });

/**
 * A spoken conversation with an agent: its glow or wave, moving with whoever talks, what it is
 * doing, the captions, a tool's question, and the buttons to start, mute and hang up. It plays
 * the agent too. The counterpart of iOS's `VoiceView`.
 *
 * ```tsx
 * const voice = await VoiceSession.start(client.agent("support"));
 * <VoiceView voice={voice} />
 * ```
 */
export const VoiceView = ({
  autoStart = false,
  className,
  indicatorColors,
  listeningColors,
  onHangUp,
  viewFactory,
  visual = "glow",
  voice,
}: VoiceViewProps) => {
  const strings = useAgentStrings();
  const factory = useMemo(() => (viewFactory ? { ...DefaultVoiceViewFactory, ...viewFactory } : DefaultVoiceViewFactory), [viewFactory]);
  const { call, failure, isMuted } = useStateStore(voice.state, callShown);
  const { approvals, failure: agentFailure, isSessionLive } = useStateStore(voice.session.state, sessionShown);
  // Whether a join this view asked for is under way: the call's own status says connecting
  // before anyone asked to join. `attempt` lets only the latest join end it.
  const [joining, setJoining] = useState(false);
  const attempt = useRef(0);
  // Only what the agent reports going wrong since this view opened is about this call.
  const [openedAt] = useState(() => Date.now());
  const presence = useVoicePresence(voice.session, call);

  const start = () => {
    const mine = ++attempt.current;
    setJoining(true);
    // A failure stays in `voice.state.failure`, which shows. Joined or not, `call` says where
    // this device is once the join is over.
    voice
      .join()
      .catch(() => undefined)
      .finally(() => {
        if (attempt.current === mine) setJoining(false);
      });
  };
  const started = useRef(false);
  useEffect(() => {
    if (autoStart && !started.current) {
      started.current = true;
      start();
    }
    // Once, as the view shows.
  }, [autoStart]);

  const progress = callProgress({ call, failure }, joining, isSessionLive);
  const state: VoiceAgentState = call ? visualizationState(presence.phase) : progress.isJoining ? "connecting" : "idle";
  const label = call ? phaseLabel(presence.phase, strings) : progress.isJoining ? strings.voiceConnecting : "";
  const reason = failure?.message ?? troubleOf(agentFailure, openedAt, strings);
  const request: ToolApprovalRequest | undefined = approvals[0];
  const caption: VoiceCaption | undefined = call ? presence.caption : undefined;

  return (
    <div className={cx("str-agents", "str-agents__voice", className)}>
      <factory.TopBar />
      <div className="str-agents__voice__stage">
        <factory.Indicator
          audioLevel={presence.audioLevel}
          colors={indicatorColors}
          label={label}
          listeningColors={listeningColors}
          state={state}
          visual={visual}
        />
      </div>
      {reason && (
        <p className="str-agents__voice__failure" role="alert">
          {reason}
        </p>
      )}
      {request && (
        <factory.ToolApproval
          key={request.id}
          onDecide={(allowed) => voice.session.decide(request.id, { allowed })}
          request={request}
        />
      )}
      <factory.Captions caption={caption} isVisible={!!caption && presence.isCaptionVisible} />
      <factory.Controls
        canMute={progress.isOnCall}
        canStart={progress.canStart}
        failed={progress.failed}
        isActive={progress.isActive}
        isMuted={isMuted}
        onHangUp={() => {
          attempt.current++;
          setJoining(false);
          voice.leave().catch(() => undefined);
          onHangUp?.();
        }}
        onStart={start}
        onToggleMute={() => {
          voice.setMuted(!isMuted).catch(() => undefined);
        }}
      />
      {call && <CallAudio call={call} />}
    </div>
  );
};

const troubleOf = (failure: AgentFailure | undefined, since: number, strings: ReturnType<typeof useAgentStrings>) =>
  failure && failure.at >= since ? troubleText(failure.context, strings) : undefined;
