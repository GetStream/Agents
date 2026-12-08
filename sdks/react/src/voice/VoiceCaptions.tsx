import { cx } from "../internal/utils.js";
import type { VoiceCaption } from "./captions.js";

export type VoiceCaptionsProps = {
  /** What is being said, a sentence at a time. */
  readonly caption: VoiceCaption | undefined;
  /** Whether it shows: while it is said, and a moment after. It fades otherwise. */
  readonly isVisible: boolean;
  readonly className?: string | undefined;
};

/** Closed captions of the call: the sentence being said, the person's set apart from the agent's. */
export const VoiceCaptions = ({ caption, className, isVisible }: VoiceCaptionsProps) => (
  <div className={cx("str-agents__voice-captions", className)}>
    <p
      className={cx(
        "str-agents__voice-captions__text",
        caption?.isPerson && "str-agents__voice-captions__text--person",
        isVisible && "str-agents__voice-captions__text--visible",
      )}
    >
      {caption?.text ?? ""}
    </p>
  </div>
);
