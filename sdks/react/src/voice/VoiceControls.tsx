import { cx } from "../internal/utils.js";
import { useAgentStrings } from "../strings.js";
import { IconHangUp, IconMicrophone, IconMicrophoneOff } from "./icons.js";

export type VoiceControlsProps = {
  /** Whether this device is on the call, or joining it. */
  readonly isActive: boolean;
  /** Whether joining failed, so starting again is retrying. */
  readonly failed: boolean;
  readonly isMuted: boolean;
  /** Whether the microphone can be muted yet: once on the call. */
  readonly canMute: boolean;
  /** Whether the call can be started: not once its session has ended. True by default. */
  readonly canStart?: boolean | undefined;
  /** Joins the call. */
  readonly onStart: () => void;
  readonly onToggleMute: () => void;
  /** Leaves the call. */
  readonly onHangUp: () => void;
  readonly className?: string | undefined;
};

/**
 * The call's buttons: a button that starts it, or retries it once joining failed, and, on the
 * call, mute and hang up. The counterpart of iOS's `VoiceControls`.
 */
export const VoiceControls = ({
  canMute,
  canStart = true,
  className,
  failed,
  isActive,
  isMuted,
  onHangUp,
  onStart,
  onToggleMute,
}: VoiceControlsProps) => {
  const strings = useAgentStrings();
  if (!isActive) {
    return (
      <div className={cx("str-agents__voice-controls", className)}>
        <button
          aria-label={failed ? strings.retryVoiceCall : strings.startVoiceCall}
          className="str-agents__button str-agents__button--primary str-agents__voice-controls__start"
          disabled={!canStart}
          onClick={onStart}
          type="button"
        >
          <IconMicrophone />
          {failed ? strings.retry : strings.talk}
        </button>
      </div>
    );
  }
  const muteLabel = isMuted ? strings.unmuteMicrophone : strings.muteMicrophone;
  return (
    <div className={cx("str-agents__voice-controls", className)}>
      <button
        aria-label={muteLabel}
        aria-pressed={isMuted}
        className="str-agents__voice-controls__button"
        disabled={!canMute}
        onClick={onToggleMute}
        title={muteLabel}
        type="button"
      >
        {isMuted ? <IconMicrophoneOff /> : <IconMicrophone />}
      </button>
      <button
        aria-label={strings.hangUp}
        className="str-agents__voice-controls__button str-agents__voice-controls__button--hang-up"
        onClick={onHangUp}
        title={strings.hangUp}
        type="button"
      >
        <IconHangUp />
      </button>
    </div>
  );
};
